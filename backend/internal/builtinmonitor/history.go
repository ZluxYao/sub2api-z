package builtinmonitor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
)

// Keep the answer-sensitive Suite for grading, manual plan validation and
// cooldown decisions. Only the display history spans answer edits.
func historyKey(t TestCase) string {
	data, _ := json.Marshal([]string{"history-v1", t.ID, historyIDOf(t), t.Prompt, t.MatchMode})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}

func (r Result) historyGroup() string {
	if r.HistoryKey != "" {
		return r.HistoryKey
	}
	return r.Suite
}

func (r Result) matchesHistory(key, legacy string) bool {
	if r.HistoryKey != "" {
		return r.HistoryKey == key
	}
	return r.Suite == legacy
}

// Older results contain a grading digest but no question ID. A previous
// answer is usable only when it reproduces that exact digest. Never guess
// from a display name, the order of tests, or the account's current policy.
func (c Config) linkHistory(rows []Result) bool {
	if !slices.ContainsFunc(rows, func(r Result) bool { return r.HistoryKey == "" }) {
		return false
	}
	c.migrateLegacySuites(rows)
	tests := c.QuestionBank
	if tests == nil {
		tests = c.Tests
	}
	keys := map[string]string{}
	link := func(t TestCase) {
		suite := c.suiteID(t)
		key := historyKey(t)
		if prev, ok := keys[suite]; ok && prev != key {
			keys[suite] = "" // indistinguishable pre-bank variants retain exact-suite matching
		} else {
			keys[suite] = key
		}
	}
	for _, t := range tests {
		link(t)
	}
	// Built-in answers can be recovered even if all recorded runs failed.
	// Current grades take priority over template variants with a shared legacy ID.
	templates := map[string]string{}
	for _, template := range DefaultConfig().Tests {
		templates[template.Prompt] = template.Expected
	}
	for _, t := range tests {
		if expected, ok := templates[t.Prompt]; ok && expected != t.Expected {
			t.Expected = expected
			if _, known := keys[c.suiteID(t)]; !known {
				link(t)
			}
		}
	}
	// A retained successful response can also prove the former answer of a
	// custom question. Bound the work for large imported banks and long replies.
	budget := 512
	type attempt struct{ suite, answer string }
	tried := map[attempt]bool{}
	for _, r := range rows {
		if _, known := keys[r.Suite]; known || r.HistoryKey != "" || tried[attempt{r.Suite, r.Answer}] || r.Status != "pass" || r.Answer == "" {
			continue
		}
		if len(tests) > budget {
			break
		}
		budget -= len(tests)
		tried[attempt{r.Suite, r.Answer}] = true
		for _, t := range tests {
			t.Expected = strings.TrimSpace(r.Answer)
			if c.suiteID(t) == r.Suite {
				link(t)
			}
		}
	}
	changed := false
	for i, r := range rows {
		if key := keys[r.Suite]; r.HistoryKey == "" && key != "" {
			rows[i].HistoryKey = key
			changed = true
		}
	}
	return changed
}

const historyRetryMessage = "旧检测记录关联暂未保存，将在下次刷新时重试"

func (s *Service) historySavedLocked(id int64) {
	delete(s.pendingHistory, id)
	if len(s.pendingHistory) == 0 && s.state.Error == historyRetryMessage {
		s.state.Error = ""
	}
}

// Save newly established links even when no further probes run before a
// restart. Serialize with result writes and never replace newer in-memory rows.
func (s *Service) flushHistoryLinks(ctx context.Context, host pluginv1.HostServiceClient) {
	s.mu.Lock()
	ids := make([]int64, 0, len(s.pendingHistory))
	for id := range s.pendingHistory {
		ids = append(ids, id)
	}
	s.mu.Unlock()
	if len(ids) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		s.flushHistoryLink(ctx, host, id)
	}
}

func (s *Service) flushHistoryLink(ctx context.Context, host pluginv1.HostServiceClient, id int64) {
	if !s.historyMu.TryLock() {
		return
	}
	defer s.historyMu.Unlock()
	s.mu.Lock()
	rev := s.pendingHistory[id]
	rows := append([]Result(nil), s.histories[id]...)
	s.mu.Unlock()
	if rev == 0 || len(rows) == 0 {
		return
	}
	data, err := json.Marshal(rows)
	if err != nil || len(data) > 256*1024 {
		s.setError("旧检测记录关联暂未保存，历史记录过大")
		return
	}
	_, err = host.KVSet(ctx, &pluginv1.KVSetRequest{Namespace: "history", Key: strconv.FormatInt(id, 10), Value: data})
	if err != nil {
		if ctx.Err() == nil {
			s.setError(historyRetryMessage)
		}
		return
	}
	s.mu.Lock()
	if s.pendingHistory[id] == rev {
		s.historySavedLocked(id)
	}
	s.mu.Unlock()
}
