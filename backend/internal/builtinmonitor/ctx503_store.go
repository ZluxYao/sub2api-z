package builtinmonitor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
	"time"
)

const ctx503Namespace = "ctx503"

var ctx503Key = regexp.MustCompile(`^c\.[0-9]+\.[0-9]+$`)

// Large records are split: the first 200 KiB under the record key, the rest
// under p.<record key minus "c.">.<n>. Parts use another prefix so they never
// fill the c. listing used to rebuild the index.
func partKey503(key string, n int) string {
	return "p." + strings.TrimPrefix(key, "c.") + "." + strconv.Itoa(n)
}

func putRecord503(ctx context.Context, host pluginv1.HostServiceClient, key string, b []byte, ttl int64) (int, error) {
	parts := 0
	for off := part503; off < len(b); off += part503 {
		parts++
		chunk := b[off:min(len(b), off+part503)]
		if _, err := host.KVSet(ctx, &pluginv1.KVSetRequest{Namespace: ctx503Namespace, Key: partKey503(key, parts), Value: chunk, TtlSeconds: ttl}); err != nil {
			for n := 1; n <= parts; n++ {
				_, _ = host.KVDelete(ctx, &pluginv1.KVDeleteRequest{Namespace: ctx503Namespace, Key: partKey503(key, n)})
			}
			return 0, err
		}
	}
	_, err := host.KVSet(ctx, &pluginv1.KVSetRequest{Namespace: ctx503Namespace, Key: key, Value: b[:min(len(b), part503)], TtlSeconds: ttl})
	if err != nil {
		for n := 1; n <= parts; n++ {
			_, _ = host.KVDelete(ctx, &pluginv1.KVDeleteRequest{Namespace: ctx503Namespace, Key: partKey503(key, n)})
		}
	}
	return parts, err
}

// getRecord503 reads a record; parts < 0 means unknown (index rebuild) and
// reads parts until one is missing.
func getRecord503(ctx context.Context, host pluginv1.HostServiceClient, key string, parts int) ([]byte, bool, error) {
	v, err := host.KVGet(ctx, &pluginv1.KVGetRequest{Namespace: ctx503Namespace, Key: key})
	if err != nil || !v.GetFound() {
		return nil, false, err
	}
	b := append([]byte{}, v.Value...)
	if parts == 0 || len(b) < part503 {
		return b, true, nil
	}
	for n := 1; parts < 0 || n <= parts; n++ {
		pv, err := host.KVGet(ctx, &pluginv1.KVGetRequest{Namespace: ctx503Namespace, Key: partKey503(key, n)})
		if err != nil {
			return nil, false, err
		}
		if !pv.GetFound() {
			if parts < 0 {
				break
			}
			return nil, false, nil // a part expired or was lost: treat as gone
		}
		b = append(b, pv.Value...)
		if len(b) > maxRecord503 {
			return nil, false, errors.New("请求内容分片超过上限")
		}
	}
	return b, true, nil
}

func deleteRecord503(ctx context.Context, host pluginv1.HostServiceClient, m Context503Meta) error {
	for n := 1; n <= m.Parts; n++ {
		if _, err := host.KVDelete(ctx, &pluginv1.KVDeleteRequest{Namespace: ctx503Namespace, Key: partKey503(m.Key, n)}); err != nil {
			return err
		}
	}
	_, err := host.KVDelete(ctx, &pluginv1.KVDeleteRequest{Namespace: ctx503Namespace, Key: m.Key})
	return err
}

func (s *Service) context503Host() (pluginv1.HostServiceClient, Context503Config) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.host, s.config.Context503
}
func (s *Service) context503Worker() {
	for c := range s.ctx503.queue {
		s.ctx503.queued.Add(-1)
		func() {
			defer s.guard("503 内容保存", nil)
			defer func() { c.mu.Lock(); c.done = false; c.releaseLocked(); c.mu.Unlock() }()
			r := c.record()
			s.mu.Lock()
			for _, a := range s.accounts {
				if a.ID == r.AccountID {
					r.AccountName = ctxClean(a.Name, 160)
					break
				}
			}
			s.mu.Unlock()
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			if err := s.store503(ctx, r); err != nil {
				s.ctx503.failed.Add(1)
				s.ctx503.mu.Lock()
				s.ctx503.storeError = "保存请求内容失败，请检查宿主 KV"
				s.ctx503.mu.Unlock()
				s.logDiag("warn", "ctx503", "保存请求内容失败", err.Error())
			}
		}()
	}
}
func (s *Service) loadIndex503(ctx context.Context, host pluginv1.HostServiceClient) error {
	w := &s.ctx503
	if w.loaded {
		return nil
	}
	if host == nil {
		return errors.New("宿主存储尚未就绪")
	}
	v, err := host.KVGet(ctx, &pluginv1.KVGetRequest{Namespace: ctx503Namespace, Key: "index"})
	if err != nil {
		return err
	}
	if v.GetFound() && ungzip503(v.Value, &w.index) == nil {
		w.loaded = true
		return nil
	}
	// 1000 is the host list ceiling and the configuration's maximum record count.
	keys, err := host.KVList(ctx, &pluginv1.KVListRequest{Namespace: ctx503Namespace, KeyPrefix: "c.", Limit: 1000})
	if err != nil {
		return err
	}
	records := []Context503Meta{}
	for _, key := range keys.GetKeys() {
		if !ctx503Key.MatchString(key) {
			continue
		}
		b, found, e := getRecord503(ctx, host, key, -1)
		if e != nil {
			return e
		}
		if !found {
			continue
		}
		var r Context503Record
		if ungzip503(b, &r) != nil {
			continue
		}
		r.Key = key
		r.StoredBytes = len(b)
		r.Parts = (len(b) - 1) / part503
		records = append(records, r.Context503Meta)
	}
	sort.Slice(records, func(i, j int) bool { return records[i].At.Before(records[j].At) })
	w.index = records
	if err = s.saveIndex503(ctx, host); err != nil {
		return err
	}
	w.loaded = true
	return nil
}
func (s *Service) saveIndex503(ctx context.Context, host pluginv1.HostServiceClient) error {
	b, err := gzip503(s.ctx503.index)
	if err != nil {
		return err
	}
	if len(b) > 256*1024 {
		return errors.New("请求内容索引超过上限")
	}
	_, err = host.KVSet(ctx, &pluginv1.KVSetRequest{Namespace: ctx503Namespace, Key: "index", Value: b})
	return err
}
func indexBytes503(rows []Context503Meta) int {
	n := 0
	for _, r := range rows {
		n += r.StoredBytes
	}
	b, _ := gzip503(rows)
	return n + len(b)
}

// Reserve incoming space before writing, so KV never exceeds its configured
// compressed-value budget, including the index. Failed deletion aborts the write.
func (s *Service) prune503(ctx context.Context, host pluginv1.HostServiceClient, cfg Context503Config, incoming *Context503Meta, now time.Time) error {
	w := &s.ctx503
	for {
		prospective := append([]Context503Meta{}, w.index...)
		if incoming != nil {
			prospective = append(prospective, *incoming)
		}
		b, err := gzip503(prospective)
		if err != nil {
			return err
		}
		tooOld := len(w.index) > 0 && w.index[0].At.Before(now.Add(-time.Duration(cfg.KeepDays)*24*time.Hour))
		if !tooOld && len(prospective) <= cfg.MaxRecords && indexBytes503(prospective) <= cfg.MaxStoreMB<<20 && len(b) <= 256*1024 {
			return nil
		}
		if len(w.index) == 0 {
			return errors.New("单条请求超过存储预算")
		}
		if err = deleteRecord503(ctx, host, w.index[0]); err != nil {
			return err
		}
		w.index = w.index[1:]
		if err = s.saveIndex503(ctx, host); err != nil {
			return err
		}
	}
}
func (s *Service) store503(ctx context.Context, r *Context503Record) error {
	host, cfg := s.context503Host()
	w := &s.ctx503
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := s.loadIndex503(ctx, host); err != nil {
		return err
	}
	b, err := encodeRecord503(r)
	if err != nil {
		return err
	}
	r.StoredBytes = len(b)
	r.Parts = (len(b) - 1) / part503
	if err = s.prune503(ctx, host, cfg, &r.Context503Meta, time.Now()); err != nil {
		return err
	}
	ttl := int64(time.Until(r.At.Add(time.Duration(cfg.KeepDays) * 24 * time.Hour)).Seconds())
	if ttl <= 0 {
		return nil
	}
	if _, err = putRecord503(ctx, host, r.Key, b, ttl); err != nil {
		return err
	}
	w.index = append(w.index, r.Context503Meta)
	sort.Slice(w.index, func(i, j int) bool { return w.index[i].At.Before(w.index[j].At) })
	if err = s.saveIndex503(ctx, host); err != nil {
		// Keep retryable in-memory index; remove the unindexed new value to avoid an orphan after restart.
		for i := range w.index {
			if w.index[i].Key == r.Key {
				w.index = append(w.index[:i], w.index[i+1:]...)
				break
			}
		}
		_ = deleteRecord503(ctx, host, r.Context503Meta)
		return err
	}
	w.storeError = ""
	return nil
}
func (s *Service) context503Maintenance() {
	defer s.guard("503 内容清理", nil)
	host, cfg := s.context503Host()
	if host == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	w := &s.ctx503
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := s.loadIndex503(ctx, host); err == nil {
		if err = s.prune503(ctx, host, cfg, nil, time.Now()); err != nil {
			w.storeError = "清理请求内容失败，将在下轮重试"
		}
	}
}

type Context503View struct {
	Items       []Context503Meta `json:"items"`
	Total       int              `json:"total"`
	Page        int              `json:"page"`
	Pages       int              `json:"pages"`
	Captured    int              `json:"captured"`
	StoredBytes int              `json:"stored_bytes"`
	Config      Context503Config `json:"config"`
	Skipped     uint64           `json:"skipped"`
	Busy        uint64           `json:"busy"`
	Failed      uint64           `json:"failed"`
	Early       uint64           `json:"early_released"`
	Error       string           `json:"error,omitempty"`
}

func filter503(m Context503Meta, q url.Values) bool {
	for key, v := range map[string]int64{"user_id": m.UserID, "key_id": m.APIKeyID, "account_id": m.AccountID} {
		if s := q.Get(key); s != "" && s != strconv.FormatInt(v, 10) {
			return false
		}
	}
	if v := q.Get("model"); v != "" && !strings.Contains(strings.ToLower(m.Model), strings.ToLower(v)) {
		return false
	}
	if v := q.Get("kind503"); v != "" && v != m.Kind503 {
		return false
	}
	if v := q.Get("status"); v != "" && v != strconv.Itoa(statusOf503(m)) {
		return false
	}
	for _, key := range []string{"from", "to"} {
		v := q.Get(key)
		if v == "" {
			continue
		}
		t, e := time.Parse(time.RFC3339Nano, v)
		if e != nil {
			t, e = time.ParseInLocation("2006-01-02", v, who503Zone)
			if key == "to" {
				t = t.Add(24*time.Hour - time.Nanosecond)
			}
		}
		if e != nil {
			return false
		}
		if key == "from" && m.At.Before(t) || key == "to" && m.At.After(t) {
			return false
		}
	}
	return true
}
func (s *Service) list503(ctx context.Context, q url.Values) (*Context503View, error) {
	host, cfg := s.context503Host()
	w := &s.ctx503
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := s.loadIndex503(ctx, host); err != nil {
		return nil, err
	}
	page, _ := strconv.Atoi(q.Get("page"))
	if page < 1 {
		page = 1
	}
	v := &Context503View{Items: []Context503Meta{}, Page: page, Config: cfg, Skipped: w.skipped.Load(), Busy: w.busy.Load(), Failed: w.failed.Load(), Early: w.early.Load(), Error: w.storeError, StoredBytes: indexBytes503(w.index)}
	for i := len(w.index) - 1; i >= 0; i-- {
		m := w.index[i]
		if m.At.Before(time.Now().Add(-time.Duration(cfg.KeepDays) * 24 * time.Hour)) {
			continue
		}
		if !filter503(m, url.Values{"from": q["from"], "to": q["to"]}) {
			continue
		}
		v.Captured++
		if !filter503(m, q) {
			continue
		}
		v.Total++
		if v.Total > (page-1)*20 && v.Total <= page*20 {
			v.Items = append(v.Items, m)
		}
	}
	v.Pages = (v.Total + 19) / 20
	return v, nil
}
func (s *Service) detail503(ctx context.Context, key string) (*Context503Record, error) {
	if !ctx503Key.MatchString(key) || len(key) > 256 {
		return nil, errors.New("请求记录标识无效")
	}
	host, cfg := s.context503Host()
	w := &s.ctx503
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := s.loadIndex503(ctx, host); err != nil {
		return nil, err
	}
	var meta *Context503Meta
	for _, m := range w.index {
		if m.Key == key {
			copy := m
			meta = &copy
			break
		}
	}
	if meta == nil || meta.At.Before(time.Now().Add(-time.Duration(cfg.KeepDays)*24*time.Hour)) {
		return nil, errors.New("请求内容已到期或已淘汰")
	}
	b, found, err := getRecord503(ctx, host, key, meta.Parts)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, errors.New("请求内容已到期或已淘汰")
	}
	var r Context503Record
	if err = ungzip503(b, &r); err != nil {
		return nil, errors.New("请求内容解压失败")
	}
	r.Context503Meta = *meta
	return &r, nil
}
func (s *Service) serveContext503(w http.ResponseWriter, r *http.Request, path string, fail func(int, string)) {
	if r.Method != "GET" {
		fail(405, "仅支持读取请求内容")
		return
	}
	var data any
	var err error
	if path == "context503" {
		for _, key := range []string{"from", "to"} {
			v := r.URL.Query().Get(key)
			if v != "" {
				_, e := time.Parse(time.RFC3339Nano, v)
				_, e2 := time.Parse("2006-01-02", v)
				if e != nil && e2 != nil {
					fail(400, "时间范围无效")
					return
				}
			}
		}
		data, err = s.list503(r.Context(), r.URL.Query())
	} else {
		data, err = s.detail503(r.Context(), strings.TrimPrefix(path, "context503/"))
	}
	if err != nil {
		fail(503, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(data)
}

// Association reads the same rows already fetched by who503. Work is capped per
// pass and independent of the daily de-duplication cursor, so failed details retry.
func (s *Service) associate503(ctx context.Context, adminKey string, rows []who503Row, now time.Time, budget *int) {
	defer s.guard("503 内容关联", nil)
	host, _ := s.context503Host()
	w := &s.ctx503
	w.mu.Lock()
	if err := s.loadIndex503(ctx, host); err != nil {
		w.mu.Unlock()
		return
	}
	snapshot := append([]Context503Meta{}, w.index...)
	if w.attempts == nil {
		w.attempts = make(map[int64]time.Time)
	}
	for id, at := range w.attempts {
		if now.Sub(at) > 30*time.Minute {
			delete(w.attempts, id)
		}
	}
	// Prioritize never-attempted/oldest-attempted rows so repeated failures cannot
	// consume all fifty slots on every pass. Do not reorder the caller's rows.
	rows = append([]who503Row(nil), rows...)
	sort.SliceStable(rows, func(i, j int) bool { return w.attempts[rows[i].ID].Before(w.attempts[rows[j].ID]) })
	w.mu.Unlock()
	pending := func(m Context503Meta) bool { return m.Association != "exact" && now.Sub(m.At) <= 30*time.Minute }
	for _, row := range rows {
		if *budget <= 0 {
			return
		}
		if row.CreatedAt.Before(now.Add(-30*time.Minute)) || row.ID <= 0 {
			continue
		}
		possible := false
		for _, m := range snapshot {
			if pending(m) && absDuration503(row.CreatedAt.Sub(m.At)) <= 5*time.Minute {
				possible = true
				break
			}
		}
		if !possible {
			continue
		}
		*budget--
		w.mu.Lock()
		w.attempts[row.ID] = now
		w.mu.Unlock()
		var detail struct {
			UpstreamErrors json.RawMessage `json:"upstream_errors"`
		}
		if err := s.adminCall(ctx, adminKey, "GET", fmt.Sprintf("/admin/ops/upstream-errors/%d", row.ID), nil, &detail); err != nil {
			continue
		}
		events := parseEvents503(detail.UpstreamErrors)
		matches := map[string]string{}
		for _, m := range snapshot {
			if !pending(m) || m.UpstreamRequestID == "" {
				continue
			}
			for _, ev := range events {
				if m.UpstreamRequestID == ev.RequestID && (ev.AccountID == 0 || ev.AccountID == m.AccountID) {
					matches[m.Key] = "exact"
				}
			}
		}
		if len(matches) == 0 {
			// A fallback is only accepted if exactly one capture AND one official row
			// in this batch have the same account/model/time tuple.
			candidates := []Context503Meta{}
			for _, m := range snapshot {
				if pending(m) && fallback503(m, row) {
					candidates = append(candidates, m)
				}
			}
			if len(candidates) == 1 {
				n := 0
				for _, other := range rows {
					if fallback503(candidates[0], other) {
						n++
					}
				}
				if n == 1 {
					matches[candidates[0].Key] = "inferred"
				}
			}
		}
		if len(matches) == 0 {
			continue
		}
		w.mu.Lock()
		for key, kind := range matches {
			if e := s.linkRecord503(ctx, host, key, kind, row, now); e != nil {
				w.storeError = "保存内容关联失败，将在下轮重试"
			}
		}
		snapshot = append(snapshot[:0], w.index...)
		w.mu.Unlock()
	}
}
func absDuration503(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}
func fallback503(m Context503Meta, r who503Row) bool {
	model := r.Model
	if model == "" {
		model = r.RequestedModel
	}
	return r.AccountID != nil && m.AccountID == *r.AccountID && m.Model != "" && m.Model == model && absDuration503(m.At.Sub(r.CreatedAt)) <= 5*time.Second
}

type event503 struct {
	RequestID string `json:"upstream_request_id"`
	AccountID int64  `json:"account_id"`
}

func parseEvents503(raw json.RawMessage) []event503 {
	var str string
	if json.Unmarshal(raw, &str) == nil {
		raw = []byte(str)
	}
	var parts []json.RawMessage
	if json.Unmarshal(raw, &parts) != nil {
		return nil
	}
	out := []event503{}
	for _, part := range parts {
		if json.Unmarshal(part, &str) == nil {
			part = []byte(str)
		}
		var e event503
		if json.Unmarshal(part, &e) == nil {
			out = append(out, e)
		}
	}
	return out
}

// Called with the storage lock. Persist detail before publishing association;
// failure leaves a retryable unmatched index and never claims a saved identity.
func (s *Service) linkRecord503(ctx context.Context, host pluginv1.HostServiceClient, key, kind string, row who503Row, now time.Time) error {
	w := &s.ctx503
	idx := -1
	for i := range w.index {
		if w.index[i].Key == key {
			idx = i
			break
		}
	}
	if idx < 0 || w.index[idx].Association == "exact" {
		return nil
	}
	old := w.index[idx]
	m := old
	m.Association = kind
	m.LogID = row.ID
	if row.UserID != nil {
		m.UserID = *row.UserID
	}
	if row.APIKeyID != nil {
		m.APIKeyID = *row.APIKeyID
	}
	m.UserEmail = ctxClean(row.UserEmail, 200)
	m.APIKeyName = ctxClean(row.APIKeyName, 120)
	stored, found, err := getRecord503(ctx, host, key, old.Parts)
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	var record Context503Record
	if err = ungzip503(stored, &record); err != nil {
		return err
	}
	record.Context503Meta = m
	b, err := encodeRecord503(&record)
	if err != nil {
		return err
	}
	m = record.Context503Meta
	m.StoredBytes = len(b)
	m.Parts = (len(b) - 1) / part503
	_, cfg := s.context503Host()
	ttl := int64(m.At.Add(time.Duration(cfg.KeepDays) * 24 * time.Hour).Sub(now).Seconds())
	if ttl <= 0 {
		return nil
	}
	// Keep total compressed bytes bounded even when added identity is incompressible.
	proposed := append([]Context503Meta{}, w.index...)
	proposed[idx] = m
	if indexBytes503(proposed) > cfg.MaxStoreMB<<20 {
		record.Raw = ""
		record.Truncated = true
		record.Note = "关联元数据增加后超过存储预算，已移除原文"
		b, err = encodeRecord503(&record)
		if err != nil {
			return err
		}
		m = record.Context503Meta
		m.StoredBytes = len(b)
		m.Parts = (len(b) - 1) / part503
		proposed[idx] = m
	}
	if indexBytes503(proposed) > cfg.MaxStoreMB<<20 {
		return errors.New("关联信息超过存储预算")
	}
	if _, err = putRecord503(ctx, host, key, b, ttl); err != nil {
		return err
	}
	// The record may now need fewer parts; remove the leftovers.
	for n := m.Parts + 1; n <= old.Parts; n++ {
		_, _ = host.KVDelete(ctx, &pluginv1.KVDeleteRequest{Namespace: ctx503Namespace, Key: partKey503(key, n)})
	}
	w.index[idx] = m
	if err = s.saveIndex503(ctx, host); err != nil {
		w.index[idx] = old
		return err
	}
	return nil
}

// who503's overlap is ten minutes. Pending content gets its own narrow retry
// window up to thirty minutes without changing/recounting who503's daily cursor.
func (s *Service) olderAssociationRows503(ctx context.Context, key string, start, now time.Time) []who503Row {
	w := &s.ctx503
	w.mu.Lock()
	earliest := start
	for _, m := range w.index {
		if m.Association != "exact" && now.Sub(m.At) <= 30*time.Minute && m.At.Add(-5*time.Second).Before(earliest) {
			earliest = m.At.Add(-5 * time.Second)
		}
	}
	w.mu.Unlock()
	if !earliest.Before(start) {
		return nil
	}
	rows := []who503Row{}
	for page := 1; page <= 20; page++ {
		var data struct {
			Items []who503Row `json:"items"`
			Pages int         `json:"pages"`
		}
		q := url.Values{"platform": {"openai"}, "status_codes": {"503"}, "view": {"all"}, "start_time": {earliest.UTC().Format(time.RFC3339Nano)}, "end_time": {start.Add(-time.Nanosecond).UTC().Format(time.RFC3339Nano)}, "page": {strconv.Itoa(page)}, "page_size": {"500"}, "sort_by": {"created_at"}, "sort_order": {"desc"}}
		if s.adminCall(ctx, key, "GET", "/admin/ops/upstream-errors?"+q.Encode(), nil, &data) != nil {
			break
		}
		rows = append(rows, data.Items...)
		if len(data.Items) == 0 || page >= data.Pages {
			break
		}
	}
	return rows
}

func statusOf503(m Context503Meta) int {
	if m.Status == 0 {
		return 503
	}
	return m.Status
}
