package builtinmonitor

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"time"

	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
)

const logRetention = 30 * 24 * time.Hour
const logPageSize = 24
const logValueBudget = 240 * 1024

var logCursor = regexp.MustCompile(`^[0-9]{1,19}$`)

type logEntry struct {
	Result
	Question string `json:"question"`
	Source   string `json:"source"`
}

// The mutable head and immutable older pages are scoped to one account. Publish
// the head last so a failed rotation leaves the old chain readable on retry.
type logPage struct {
	Entries  []logEntry `json:"entries"`
	Previous string     `json:"previous,omitempty"`
}

func logKey(id int64, cursor string) string {
	if cursor == "" {
		cursor = "head"
	}
	return fmt.Sprintf("log-%d.%s", id, cursor)
}
func readLog(ctx context.Context, host pluginv1.HostServiceClient, key string) (logPage, bool, error) {
	v, err := host.KVGet(ctx, &pluginv1.KVGetRequest{Namespace: "runlog", Key: key})
	if err != nil {
		return logPage{}, false, err
	}
	if !v.GetFound() {
		return logPage{}, false, nil
	}
	var page logPage
	err = json.Unmarshal(v.Value, &page)
	return page, true, err
}
func writeLog(ctx context.Context, host pluginv1.HostServiceClient, key string, p logPage) error {
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = host.KVSet(ctx, &pluginv1.KVSetRequest{Namespace: "runlog", Key: key, Value: data, TtlSeconds: int64(logRetention / time.Second)})
	return err
}
func (s *Service) legacyLog(accountID int64, cutoff time.Time) []logEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.currentAccountLocked(accountID)
	if !ok {
		return nil
	}
	names := map[string]string{}
	for _, test := range s.config.manualTestsFor(a.ID, a.owners()...) {
		names[s.config.suiteID(test)] = test.Name
	}
	var entries []logEntry
	for _, r := range s.histories[a.ID] {
		if !r.At.Before(cutoff) {
			name := names[r.Suite]
			if name == "" {
				name = "旧版检测"
			}
			entries = append(entries, logEntry{r, name, "legacy"})
		}
	}
	return entries
}
func (s *Service) appendLog(ctx context.Context, host pluginv1.HostServiceClient, id int64, entry logEntry) error {
	s.logMu.Lock()
	defer s.logMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	key := logKey(id, "")
	page, found, err := readLog(ctx, host, key)
	if err != nil {
		return err
	}
	cutoff := time.Now().Add(-logRetention)
	for len(page.Entries) > 0 && page.Entries[0].At.Before(cutoff) {
		page.Entries = page.Entries[1:]
	}
	var batch []logEntry
	if !found {
		batch = s.legacyLog(id, cutoff)
	}
	entry.Answer = clip(entry.Answer, 512)
	entry.Detail = sanitizeDetail(entry.Detail)
	entry.ResponsePreview = sanitizeDetail(entry.ResponsePreview)
	batch = append(batch, entry)
	for _, r := range batch {
		candidate := logPage{Entries: append(append([]logEntry{}, page.Entries...), r), Previous: page.Previous}
		data, _ := json.Marshal(candidate)
		if len(page.Entries) > 0 && (len(page.Entries) >= logPageSize || len(data) > logValueBudget) {
			cursor := strconv.FormatInt(page.Entries[len(page.Entries)-1].At.UnixNano(), 10)
			if err := writeLog(ctx, host, logKey(id, cursor), page); err != nil {
				return err
			}
			page = logPage{Previous: cursor}
		}
		page.Entries = append(page.Entries, r)
	}
	return writeLog(ctx, host, key, page)
}
func (s *Service) recordDetection(ctx context.Context, host pluginv1.HostServiceClient, id int64, question, source string, r Result) bool {
	if r.HTTPStatus >= 400 && r.HTTPStatus <= 599 && id > 0 {
		s.stopOnProbe(id, r.HTTPStatus, source, r.At)
	}
	if r.Status == "error" || r.Status == "timeout" || r.Status == "limited" {
		sourceLabel := sourceNames[source]
		if source == "connection" {
			sourceLabel = "连接测试"
		}
		if sourceLabel == "" {
			sourceLabel = "检测"
		}
		message := r.Message
		if r.Message == httpMessage(503) {
			message += "（" + kind503Name(r.Kind503) + "）"
		}
		s.logDiag("warn", "probe", fmt.Sprintf("账号 %d · %s · %s · %s", id, sourceLabel, question, message), sanitizeDetail(r.Detail))
	}
	if err := s.appendLog(ctx, host, id, logEntry{r, question, source}); err != nil {
		s.setError("保存检测历史失败，已停止本轮检测")
		return false
	}
	return source == "connection" || s.persistResult(ctx, host, id, r)
}
func (s *Service) serveRunLog(w http.ResponseWriter, r *http.Request, parts []string, fail func(int, string)) {
	id, err := strconv.ParseInt(parts[1], 10, 64)
	cursor := ""
	if len(parts) == 3 {
		cursor = parts[2]
	}
	if err != nil || id <= 0 || (len(parts) == 3 && !logCursor.MatchString(cursor)) {
		fail(400, "日志参数无效")
		return
	}
	days := 7
	if raw := r.URL.Query().Get("days"); raw != "" {
		days, err = strconv.Atoi(raw)
		if err != nil || (days != 1 && days != 7 && days != 30) {
			fail(400, "日志时间范围无效")
			return
		}
	}
	now := time.Now()
	end := now
	if raw := r.URL.Query().Get("end"); raw != "" {
		end, err = time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			fail(400, "日志截止时间无效")
			return
		}
	}
	cutoff := end.Add(-time.Duration(days) * 24 * time.Hour)
	if retained := now.Add(-logRetention); cutoff.Before(retained) {
		cutoff = retained
	}
	s.mu.Lock()
	_, visible := s.currentAccountLocked(id)
	host := s.host
	s.mu.Unlock()
	if !visible {
		fail(404, "账号不在检测目录中")
		return
	}
	if host == nil {
		fail(503, "账号目录未连接")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	p, found, err := readLog(ctx, host, logKey(id, cursor))
	if err != nil {
		fail(503, "读取检测日志失败")
		return
	}
	if !found && cursor == "" {
		p.Entries = s.legacyLog(id, cutoff)
	}
	out := logPage{Entries: []logEntry{}}
	// The cursor is the newest timestamp in the preceding page.
	if ns, err := strconv.ParseInt(p.Previous, 10, 64); err == nil && !time.Unix(0, ns).Before(cutoff) {
		out.Previous = p.Previous
	}
	for i := len(p.Entries) - 1; i >= 0; i-- {
		if p.Entries[i].At.Before(cutoff) {
			out.Previous = ""
			continue
		}
		if p.Entries[i].At.After(end) {
			continue
		}
		out.Entries = append(out.Entries, p.Entries[i])
	}
	_ = json.NewEncoder(w).Encode(out)
}
