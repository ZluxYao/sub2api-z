package builtinmonitor

import (
	"context"
	"encoding/json"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
)

// Long-term record of who triggered upstream 503s. The official upstream error
// log keeps at most 30 days and can only be queried 30 days at a time, so a
// background collector copies 503 rows into daily per-user totals (UTC+8 days)
// using the administrator key from the dispatch settings.
const (
	who503Namespace  = "who503"
	who503Every      = 2 * time.Minute
	who503Overlap    = 10 * time.Minute // late log inserts are re-read and de-duplicated
	who503Backfill   = 30*24*time.Hour - time.Hour
	who503PageSize   = 500
	who503MaxPages   = 20
	who503KeepDays   = 400
	who503MaxRange   = 400
	who503DayBytes   = 200 * 1024 // host KV values are limited to 256 KiB
	who503SeenMax    = 5000
	who503ResultUser = 500
)

var (
	who503Zone = time.FixedZone("UTC+8", 8*3600)
)

type who503Row struct {
	ID             int64     `json:"id"`
	CreatedAt      time.Time `json:"created_at"`
	StatusCode     int       `json:"status_code"`
	Message        string    `json:"message"`
	Code           string    `json:"code"`
	ErrorCode      string    `json:"error_code"`
	UserID         *int64    `json:"user_id"`
	UserEmail      string    `json:"user_email"`
	APIKeyID       *int64    `json:"api_key_id"`
	APIKeyName     string    `json:"api_key_name"`
	APIKeyDeleted  bool      `json:"api_key_deleted"`
	AccountID      *int64    `json:"account_id"`
	AccountName    string    `json:"account_name"`
	RequestedModel string    `json:"requested_model"`
	Model          string    `json:"model"`
}

type who503Key struct {
	Name    string `json:"name,omitempty"`
	Count   int    `json:"count"`
	Deleted bool   `json:"deleted,omitempty"`
}

type who503User struct {
	Email      string                `json:"email,omitempty"`
	Count      int                   `json:"count"`
	Overloaded int                   `json:"overloaded,omitempty"`
	First      time.Time             `json:"first"`
	Last       time.Time             `json:"last"`
	Keys       map[string]*who503Key `json:"keys,omitempty"`
	Accounts   map[string]int        `json:"accounts,omitempty"`
	Models     map[string]int        `json:"models,omitempty"`
	// Trimmed means details were dropped to keep the day under the KV size limit.
	Trimmed bool `json:"trimmed,omitempty"`
}

type who503Day struct {
	Users map[string]*who503User `json:"users"`
}

type who503Meta struct {
	Cursor    time.Time           `json:"cursor"`
	Truncated bool                `json:"truncated,omitempty"`
	Seen      map[int64]time.Time `json:"seen,omitempty"`
	First     string              `json:"first,omitempty"` // earliest day kept
}

type who503State struct {
	mu      sync.Mutex
	loaded  bool
	running bool
	meta    who503Meta
	today   map[string]*who503Day // days touched recently, written back after each pass
	lastRun time.Time
	err     string
	rows    int
}

func who503DayKey(t time.Time) string { return t.In(who503Zone).Format("2006-01-02") }

// who503DayStore is the KV key of one day. Host KV keys allow only
// [A-Za-z0-9._-] (no "/"), so v0.5.28–0.5.31 "day/<date>" writes were all rejected.
func who503DayStore(day string) string { return "day." + day }

func (d *who503Day) add(r who503Row) {
	uid := "0"
	if r.UserID != nil && *r.UserID > 0 {
		uid = strconv.FormatInt(*r.UserID, 10)
	}
	u := d.Users[uid]
	if u == nil {
		u = &who503User{First: r.CreatedAt}
		d.Users[uid] = u
	}
	if r.UserEmail != "" {
		u.Email = clip(r.UserEmail, 200)
	}
	u.Count++
	if classify503(r.errorCode(), r.Message) == "overloaded" {
		u.Overloaded++
	}
	if r.CreatedAt.Before(u.First) {
		u.First = r.CreatedAt
	}
	if r.CreatedAt.After(u.Last) {
		u.Last = r.CreatedAt
	}
	if u.Trimmed {
		return
	}
	if r.APIKeyID != nil && *r.APIKeyID > 0 {
		if u.Keys == nil {
			u.Keys = map[string]*who503Key{}
		}
		id := strconv.FormatInt(*r.APIKeyID, 10)
		k := u.Keys[id]
		if k == nil {
			k = &who503Key{}
			u.Keys[id] = k
		}
		k.Count++
		if r.APIKeyName != "" {
			k.Name = clip(r.APIKeyName, 120)
		}
		k.Deleted = r.APIKeyDeleted
	}
	if r.AccountID != nil && *r.AccountID > 0 {
		if u.Accounts == nil {
			u.Accounts = map[string]int{}
		}
		u.Accounts[strconv.FormatInt(*r.AccountID, 10)]++
	}
	model := strings.TrimSpace(r.RequestedModel)
	if model == "" {
		model = strings.TrimSpace(r.Model)
	}
	if model != "" {
		if u.Models == nil {
			u.Models = map[string]int{}
		}
		u.Models[clip(model, 80)]++
	}
}

// fit keeps a day record below the KV limit: drop details of the smallest
// users first, then fold the smallest users into the "-1" (others) bucket.
// Sizes are tracked per user so large days are not re-encoded per step.
func (d *who503Day) fit() []byte {
	data, _ := json.Marshal(d)
	for len(data) > who503DayBytes {
		size := len(data)
		sizeOf := func(u *who503User) int { b, _ := json.Marshal(u); return len(b) }
		ids := make([]string, 0, len(d.Users))
		for id := range d.Users {
			if id != "-1" {
				ids = append(ids, id)
			}
		}
		sort.Slice(ids, func(i, j int) bool {
			a, b := d.Users[ids[i]], d.Users[ids[j]]
			return a.Count < b.Count || a.Count == b.Count && ids[i] > ids[j]
		})
		// The 50 largest users keep their details and their own row while possible.
		small := ids
		if len(small) > 50 {
			small = ids[:len(ids)-50]
		}
		for _, id := range append(append([]string{}, small...), ids[len(small):]...) {
			if size <= who503DayBytes {
				break
			}
			if len(small) < len(ids) && !contains(small, id) && len(d.Users) > 51 {
				break // fold small users before touching the largest ones
			}
			u := d.Users[id]
			if u.Keys != nil || u.Accounts != nil || u.Models != nil {
				before := sizeOf(u)
				u.Keys, u.Accounts, u.Models, u.Trimmed = nil, nil, nil, true
				size -= before - sizeOf(u)
			}
		}
		for _, id := range small {
			if size <= who503DayBytes {
				break
			}
			u := d.Users[id]
			other := d.Users["-1"]
			if other == nil {
				other = &who503User{First: u.First, Trimmed: true}
				d.Users["-1"] = other
			}
			other.Count += u.Count
			other.Overloaded += u.Overloaded
			if u.First.Before(other.First) {
				other.First = u.First
			}
			if u.Last.After(other.Last) {
				other.Last = u.Last
			}
			size -= sizeOf(u) + len(id) + 4
			delete(d.Users, id)
		}
		data, _ = json.Marshal(d)
		if len(ids) <= 1 || len(small) == len(ids) && size <= who503DayBytes {
			break
		}
	}
	return data
}

func (s *Service) who503Loop() {
	timer := time.NewTimer(20 * time.Second)
	for range timer.C {
		func() {
			defer s.guard("503 统计记录", nil)
			s.context503Maintenance()
			s.who503Collect(context.Background(), time.Now())
		}()
		timer.Reset(who503Every)
	}
}

func (s *Service) who503Get(ctx context.Context, host pluginv1.HostServiceClient, key string, out any) (bool, error) {
	v, err := host.KVGet(ctx, &pluginv1.KVGetRequest{Namespace: who503Namespace, Key: key})
	if err != nil {
		return false, err
	}
	if !v.GetFound() {
		return false, nil
	}
	return true, json.Unmarshal(v.Value, out)
}

func (s *Service) who503Set(ctx context.Context, host pluginv1.HostServiceClient, key string, data []byte) error {
	_, err := host.KVSet(ctx, &pluginv1.KVSetRequest{Namespace: who503Namespace, Key: key, Value: data})
	return err
}

// who503Collect copies new 503 rows into the daily totals. Days are written
// before the cursor, so a failed cursor write can re-count at most one pass
// after a restart; within a process the in-memory cursor prevents that.
func (s *Service) who503Collect(ctx context.Context, now time.Time) {
	s.mu.Lock()
	host, key := s.host, ""
	if s.config.Dispatch != nil {
		key = s.config.Dispatch.AdminKey
	}
	s.mu.Unlock()
	w := &s.who503
	w.mu.Lock()
	if w.running || host == nil {
		w.mu.Unlock()
		return
	}
	if key == "" {
		w.err = ""
		w.mu.Unlock()
		return
	}
	w.running = true
	w.mu.Unlock()
	defer func() { w.mu.Lock(); w.running = false; w.mu.Unlock() }()

	fail := func(message string) {
		w.mu.Lock()
		w.err, w.lastRun = message, now
		w.mu.Unlock()
	}
	w.mu.Lock()
	if !w.loaded {
		var meta who503Meta
		if _, err := s.who503Get(ctx, host, "meta", &meta); err != nil {
			w.mu.Unlock()
			fail("读取 503 记录进度失败")
			return
		}
		w.meta, w.loaded = meta, true
		if w.meta.Seen == nil {
			w.meta.Seen = map[int64]time.Time{}
		}
	}
	meta := w.meta
	seen := make(map[int64]time.Time, len(meta.Seen))
	for id, at := range meta.Seen {
		seen[id] = at
	}
	w.mu.Unlock()

	earliest := now.Add(-who503Backfill)
	start := meta.Cursor
	if !meta.Truncated {
		start = start.Add(-who503Overlap)
	}
	if start.Before(earliest) {
		start = earliest
	}
	days := map[string]*who503Day{}
	var last time.Time
	added, truncated := 0, false
	detailBudget := 50
	associationRows := []who503Row{}
	for page := 1; ; page++ {
		var data struct {
			Items []who503Row `json:"items"`
			Pages int         `json:"pages"`
		}
		query := url.Values{"platform": {"openai"}, "status_codes": {"503"}, "view": {"all"}, "start_time": {start.UTC().Format(time.RFC3339Nano)},
			"end_time": {now.UTC().Format(time.RFC3339Nano)}, "page": {strconv.Itoa(page)}, "page_size": {strconv.Itoa(who503PageSize)}, "sort_by": {"created_at"}, "sort_order": {"asc"}}
		if err := s.adminCall(ctx, key, "GET", "/admin/ops/upstream-errors?"+query.Encode(), nil, &data); err != nil {
			if added == 0 {
				fail("读取 503 记录失败：" + err.Error())
				return
			}
			truncated = true // keep what was read; continue from there next pass
			break
		}
		associationRows = append(associationRows, data.Items...)
		for _, r := range data.Items {
			if r.ID <= 0 || r.CreatedAt.IsZero() {
				continue
			}
			last = r.CreatedAt
			if _, done := seen[r.ID]; done {
				continue
			}
			seen[r.ID] = r.CreatedAt
			day := who503DayKey(r.CreatedAt)
			d := days[day]
			if d == nil {
				if d = s.who503LoadDay(ctx, host, day); d == nil {
					fail("读取 503 日记录失败")
					return
				}
				days[day] = d
			}
			d.add(r)
			added++
		}
		if len(data.Items) == 0 || page >= data.Pages {
			break
		}
		if page >= who503MaxPages {
			truncated = true
			break
		}
	}
	associationRows = append(associationRows, s.olderAssociationRows503(ctx, key, start, now)...)
	s.associate503(ctx, key, associationRows, now, &detailBudget)
	for day, d := range days {
		if err := s.who503Set(ctx, host, who503DayStore(day), d.fit()); err != nil {
			fail("保存 503 日记录失败（" + day + "）")
			s.logDiag("warn", "who503", "保存 503 日记录失败（"+day+"）", err.Error())
			return
		}
	}
	next := who503Meta{Cursor: now, Truncated: truncated, First: meta.First}
	if truncated && !last.IsZero() {
		next.Cursor = last
	}
	for day := range days {
		if next.First == "" || day < next.First {
			next.First = day
		}
	}
	// Keep only IDs the next overlapping query can return again.
	keepAfter := next.Cursor.Add(-who503Overlap - time.Minute)
	next.Seen = map[int64]time.Time{}
	for id, at := range seen {
		if !at.Before(keepAfter) {
			next.Seen[id] = at
		}
	}
	if len(next.Seen) > who503SeenMax {
		ids := make([]int64, 0, len(next.Seen))
		for id := range next.Seen {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] > ids[j] })
		for _, id := range ids[who503SeenMax:] {
			delete(next.Seen, id)
		}
	}
	next.First = s.who503Expire(ctx, host, next.First, now)
	data, _ := json.Marshal(next)
	if err := s.who503Set(ctx, host, "meta", data); err != nil {
		s.logDiag("warn", "who503", "保存 503 记录进度失败（内存中继续）", err.Error())
	}
	w.mu.Lock()
	w.meta, w.err, w.lastRun = next, "", now
	w.rows += added
	w.mu.Unlock()
}

func (s *Service) who503LoadDay(ctx context.Context, host pluginv1.HostServiceClient, day string) *who503Day {
	d := &who503Day{}
	if _, err := s.who503Get(ctx, host, who503DayStore(day), d); err != nil {
		if _, ok := err.(*json.SyntaxError); !ok {
			return nil
		}
		s.logDiag("warn", "who503", "503 日记录损坏，已重新开始该日（"+day+"）", err.Error())
		d = &who503Day{}
	}
	if d.Users == nil {
		d.Users = map[string]*who503User{}
	}
	return d
}

// who503Expire deletes days older than the retention and returns the new first day.
func (s *Service) who503Expire(ctx context.Context, host pluginv1.HostServiceClient, first string, now time.Time) string {
	if first == "" {
		return ""
	}
	limit := who503DayKey(now.AddDate(0, 0, -who503KeepDays+1))
	t, err := time.ParseInLocation("2006-01-02", first, who503Zone)
	if err != nil {
		return limit
	}
	if first >= limit {
		return first
	}
	for day := first; day < limit; day = who503DayKey(t) {
		if _, err := host.KVDelete(ctx, &pluginv1.KVDeleteRequest{Namespace: who503Namespace, Key: who503DayStore(day)}); err != nil {
			return day // retried next pass
		}
		t = t.AddDate(0, 0, 1)
	}
	return limit
}

// ---- query ----

type Who503Item struct {
	ID    int64  `json:"id"`
	Name  string `json:"name,omitempty"`
	Count int    `json:"count"`
	// Deleted marks API keys removed in the original admin.
	Deleted bool `json:"deleted,omitempty"`
}

type Who503UserView struct {
	UserID     int64        `json:"user_id"` // 0 unknown, -1 merged small users
	Email      string       `json:"email,omitempty"`
	Count      int          `json:"count"`
	Overloaded int          `json:"overloaded"`
	First      time.Time    `json:"first"`
	Last       time.Time    `json:"last"`
	Keys       []Who503Item `json:"keys"`
	Accounts   []Who503Item `json:"accounts"`
	Models     []Who503Item `json:"models"`
	Trimmed    bool         `json:"trimmed,omitempty"`
}

type Who503Status struct {
	Enabled bool      `json:"enabled"` // administrator key configured
	Running bool      `json:"running"`
	LastRun time.Time `json:"last_run,omitempty"`
	Cursor  time.Time `json:"cursor,omitempty"`
	Since   string    `json:"since,omitempty"`
	Error   string    `json:"error,omitempty"`
	Catchup bool      `json:"catchup,omitempty"` // still copying a backlog
}

type Who503View struct {
	From   string           `json:"from"`
	To     string           `json:"to"`
	Total  int              `json:"total"`
	Users  []Who503UserView `json:"users"`
	More   int              `json:"more,omitempty"` // users beyond the returned list
	Days   []Who503DayTotal `json:"days"`
	Status Who503Status     `json:"status"`
}

type Who503DayTotal struct {
	Day   string `json:"day"`
	Count int    `json:"count"`
}

func (s *Service) who503Status() Who503Status {
	s.mu.Lock()
	enabled := s.config.Dispatch != nil && s.config.Dispatch.AdminKey != ""
	s.mu.Unlock()
	w := &s.who503
	w.mu.Lock()
	defer w.mu.Unlock()
	return Who503Status{Enabled: enabled, Running: w.running, LastRun: w.lastRun, Cursor: w.meta.Cursor, Since: w.meta.First, Error: w.err, Catchup: w.meta.Truncated}
}

func items(m map[string]int, names func(int64) string) []Who503Item {
	out := []Who503Item{}
	for k, n := range m {
		id, _ := strconv.ParseInt(k, 10, 64)
		item := Who503Item{ID: id, Count: n}
		if names != nil {
			item.Name = names(id)
		} else {
			item.Name = k
		}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Count > out[j].Count || out[i].Count == out[j].Count && out[i].Name < out[j].Name
	})
	return out
}

// who503Query merges the stored days from..to (inclusive, UTC+8 dates).
func (s *Service) who503Query(ctx context.Context, from, to string) (*Who503View, error) {
	start, err1 := time.ParseInLocation("2006-01-02", from, who503Zone)
	end, err2 := time.ParseInLocation("2006-01-02", to, who503Zone)
	if err1 != nil || err2 != nil || end.Before(start) || end.Sub(start) > who503MaxRange*24*time.Hour {
		return nil, errInvalidRange
	}
	s.mu.Lock()
	host := s.host
	names := map[int64]string{}
	for _, a := range s.accounts {
		names[a.ID] = a.Name
	}
	s.mu.Unlock()
	view := &Who503View{From: from, To: to, Users: []Who503UserView{}, Days: []Who503DayTotal{}, Status: s.who503Status()}
	if host == nil {
		return view, nil
	}
	type merged struct {
		Who503UserView
		keys     map[string]*who503Key
		accounts map[string]int
		models   map[string]int
	}
	users := map[string]*merged{}
	if view.Status.Since != "" && from < view.Status.Since {
		start, _ = time.ParseInLocation("2006-01-02", view.Status.Since, who503Zone)
	}
	for t := start; !t.After(end); t = t.AddDate(0, 0, 1) {
		day := who503DayKey(t)
		var d who503Day
		found, err := s.who503Get(ctx, host, who503DayStore(day), &d)
		if err != nil {
			if _, ok := err.(*json.SyntaxError); !ok {
				return nil, err
			}
			continue
		}
		if !found {
			continue
		}
		total := 0
		for id, u := range d.Users {
			total += u.Count
			m := users[id]
			if m == nil {
				uid, _ := strconv.ParseInt(id, 10, 64)
				m = &merged{Who503UserView: Who503UserView{UserID: uid, First: u.First}, keys: map[string]*who503Key{}, accounts: map[string]int{}, models: map[string]int{}}
				users[id] = m
			}
			if u.Email != "" {
				m.Email = u.Email
			}
			m.Count += u.Count
			m.Overloaded += u.Overloaded
			m.Trimmed = m.Trimmed || u.Trimmed
			if u.First.Before(m.First) {
				m.First = u.First
			}
			if u.Last.After(m.Last) {
				m.Last = u.Last
			}
			for k, v := range u.Keys {
				e := m.keys[k]
				if e == nil {
					e = &who503Key{}
					m.keys[k] = e
				}
				e.Count += v.Count
				if v.Name != "" {
					e.Name = v.Name
				}
				e.Deleted = v.Deleted
			}
			for k, n := range u.Accounts {
				m.accounts[k] += n
			}
			for k, n := range u.Models {
				m.models[k] += n
			}
		}
		view.Total += total
		view.Days = append(view.Days, Who503DayTotal{Day: day, Count: total})
	}
	list := make([]*merged, 0, len(users))
	for _, m := range users {
		list = append(list, m)
	}
	sort.Slice(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		if (a.UserID > 0) != (b.UserID > 0) {
			return a.UserID > 0 // unknown and merged users last
		}
		return a.UserID < b.UserID
	})
	if len(list) > who503ResultUser {
		view.More = len(list) - who503ResultUser
		list = list[:who503ResultUser]
	}
	for _, m := range list {
		u := m.Who503UserView
		u.Keys = []Who503Item{}
		for k, v := range m.keys {
			id, _ := strconv.ParseInt(k, 10, 64)
			u.Keys = append(u.Keys, Who503Item{ID: id, Name: v.Name, Count: v.Count, Deleted: v.Deleted})
		}
		sort.Slice(u.Keys, func(i, j int) bool {
			return u.Keys[i].Count > u.Keys[j].Count || u.Keys[i].Count == u.Keys[j].Count && u.Keys[i].ID < u.Keys[j].ID
		})
		u.Accounts = items(m.accounts, func(id int64) string { return names[id] })
		u.Models = items(m.models, nil)
		view.Users = append(view.Users, u)
	}
	return view, nil
}

type who503Error string

func (e who503Error) Error() string { return string(e) }

const errInvalidRange = who503Error("日期范围无效（最多 400 天）")

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func (r who503Row) errorCode() string {
	if r.ErrorCode != "" {
		return r.ErrorCode
	}
	return r.Code
}
