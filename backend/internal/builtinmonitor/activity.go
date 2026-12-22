package builtinmonitor

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
)

// ProbeUse records a request attempt, independently of verdicts and host traffic.
// Keeping it separate preserves the host's authoritative business-use timestamp.
type ProbeUse struct {
	At     time.Time `json:"at"`
	Source string    `json:"source"`
}

func activityKey(id int64) string { return fmt.Sprintf("use-%d", id) }
func (s *Service) beginProbeUse(id int64, test TestCase) ProbeUse {
	use := ProbeUse{At: time.Now().UTC(), Source: "intelligence"}
	if test.MatchMode == "connection" {
		use.Source = "connection"
	}
	s.mu.Lock()
	s.activity[id] = &use
	s.mu.Unlock()
	return use
}
func (s *Service) saveProbeUse(host pluginv1.HostServiceClient, id int64, use ProbeUse) {
	if host == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	data, _ := json.Marshal(use)
	if _, err := host.KVSet(ctx, &pluginv1.KVSetRequest{Namespace: "activity", Key: activityKey(id), Value: data}); err != nil {
		s.setError("最近检测时间保存失败；本次时间仅在当前进程保留")
	}
}
func (s *Service) loadProbeUse(ctx context.Context, host pluginv1.HostServiceClient, id int64) {
	s.mu.Lock()
	_, loaded := s.activity[id]
	s.mu.Unlock()
	if loaded {
		return
	}
	value, err := host.KVGet(ctx, &pluginv1.KVGetRequest{Namespace: "activity", Key: activityKey(id)})
	if err != nil {
		return
	} // Optional display metadata must not stop detection; retry next refresh.
	var use *ProbeUse
	if value.GetFound() {
		var saved ProbeUse
		if json.Unmarshal(value.Value, &saved) != nil || saved.At.IsZero() || (saved.Source != "connection" && saved.Source != "intelligence") {
			return
		}
		use = &saved
	} else {
		// Recover recent connection tests from the previous version's log head.
		page, _, err := readLog(ctx, host, logKey(id, ""))
		if err != nil {
			return
		}
		for _, entry := range page.Entries {
			if legacyProbeUsed(entry.Result) && (use == nil || entry.At.After(use.At)) {
				source := "intelligence"
				if entry.Source == "connection" {
					source = "connection"
				}
				use = &ProbeUse{At: entry.At, Source: source}
			}
		}
	}
	s.mu.Lock()
	if _, loaded := s.activity[id]; !loaded {
		s.activity[id] = use
	}
	s.mu.Unlock()
}
func legacyProbeUsed(r Result) bool {
	return !r.At.IsZero() && (r.Status == "pass" || r.Status == "wrong" || r.Status == "limited" || r.Status == "timeout")
}
func (s *Service) latestProbeUseLocked(id int64) *ProbeUse {
	use := s.activity[id]
	for _, r := range s.histories[id] {
		if legacyProbeUsed(r) && (use == nil || r.At.After(use.At)) {
			use = &ProbeUse{At: r.At, Source: "intelligence"}
		}
	}
	return use
}
