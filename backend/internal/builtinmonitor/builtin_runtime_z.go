package builtinmonitor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
)

// sub2api-z: 原生内置版 account-monitor 运行时与直连 HTTP 接口，零独立进程/零 gRPC，
// 100% 复用原插件 UI、逻辑与既有 Redis KV，并自动兼容并接管旧插件配置。

// ErrFallbackAdminAccountTest signals that an API Key probe should fall back to
// the host /admin/accounts/:id/test SSE endpoint (e.g. Chat Completions-only accounts).
var ErrFallbackAdminAccountTest = errors.New("fallback to admin account test")

// BuiltinOptions configures native in-process lifecycle and persistence hooks.
type BuiltinOptions struct {
	LoadConfig             func(ctx context.Context) ([]byte, error)
	SaveConfig             func(ctx context.Context, raw []byte) error
	IsLegacyPluginActive   func(ctx context.Context) bool
	ResolveAdminCredential func(ctx context.Context) string
	DoNativeOAuthProbe     func(ctx context.Context, accountID int64, model, reasoning, instructions, prompt string) (*http.Response, error)
	DoNativeAPIKeyProbe    func(ctx context.Context, accountID int64, model, reasoning, instructions, prompt string) (*http.Response, error)
	OnRoundRecorded        func(accountID int64, round SyncRound, results []Result, model string)
	OnStateSynced          func(states []BuiltinLifecycleSnapshot)
}

const builtinAutoAdminSentinel = "__builtin_internal_admin__"

func (s *Service) ensureBuiltinAdminSentinelLocked() {
	if !s.builtinMode {
		return
	}
	if s.config.Dispatch == nil {
		d := defaultDispatch()
		s.config.Dispatch = &d
	}
	if strings.TrimSpace(s.config.Dispatch.AdminKey) == "" {
		s.config.Dispatch.AdminKey = builtinAutoAdminSentinel
	}
}

func (s *Service) resolveBuiltinAdminCredential(ctx context.Context, key string) string {
	trimmed := strings.TrimSpace(key)
	if trimmed != "" && trimmed != builtinAutoAdminSentinel {
		return trimmed
	}
	if s.builtinMode && s.builtinOpts.ResolveAdminCredential != nil {
		if resolved := strings.TrimSpace(s.builtinOpts.ResolveAdminCredential(ctx)); resolved != "" {
			return resolved
		}
	}
	if trimmed == builtinAutoAdminSentinel {
		return ""
	}
	return trimmed
}

// BuiltinLifecycleSnapshot exports an account's monitor state and recent rounds for Account Lifecycle sync.
type BuiltinLifecycleSnapshot struct {
	AccountID         int64
	MonitorStatus     string // normal | mild_degraded | degraded | unknown
	LastRoundResult   string // normal | wobble | degraded | error | ""
	LastCheckedAt     *time.Time
	StreakSince       *time.Time
	HealthyGroupIDs   []int64
	Region            string
	RenewalOff        bool
	StopCode          int
	StopReason        string
	StoppedAt         *time.Time
	RecentRounds      []SyncRound
	RecentResults     []Result
	DegradedSegments  []timelineRun
	TimelineSegments  []TimelineSegment
}

// StartBuiltin initializes the monitor service in-process without go-plugin or an external TCP port.
func (s *Service) StartBuiltin(ctx context.Context, host pluginv1.HostServiceClient, adminBaseURL string, opts BuiltinOptions) error {
	s.mu.Lock()
	s.builtinMode = true
	s.builtinOpts = opts
	s.manualRoot = ctx
	base := strings.TrimRight(strings.TrimSpace(adminBaseURL), "/")
	if base == "" {
		base = "http://127.0.0.1:8080/api/v1"
	}
	s.adminVerifyURL = base + "/admin/plugins"
	s.host = host
	s.mu.Unlock()

	s.diag.mu.Lock()
	s.diagHost = host
	s.diag.mu.Unlock()

	// Load initial config (auto-seeded from legacy plugin installation if first boot).
	if opts.LoadConfig != nil {
		if raw, err := opts.LoadConfig(ctx); err == nil && len(bytesTrimSpace(raw)) > 0 {
			resp, applyErr := s.ApplyConfig(ctx, &pluginv1.ApplyConfigRequest{ConfigJson: raw})
			if applyErr == nil && (resp == nil || resp.Applied) {
				s.mu.Lock()
				s.builtinConfigRaw = append([]byte(nil), raw...)
				s.ensureBuiltinAdminSentinelLocked()
				s.mu.Unlock()
			}
		}
	}
	s.mu.Lock()
	s.ensureBuiltinAdminSentinelLocked()
	s.mu.Unlock()

	// Always run one read-only refresh immediately so the UI shows live accounts and KV history at once.
	go func() {
		refreshCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		_ = s.refresh(refreshCtx)
		s.notifyLifecycleSync()
	}()

	// Start background scheduler loops immediately unless the legacy .s2plugin is still enabled
	// (in which case we wait cleanly in standby and take over automatically once disabled).
	go s.watchBuiltinLoops(ctx, host)
	return nil
}

func (s *Service) watchBuiltinLoops(ctx context.Context, host pluginv1.HostServiceClient) {
	tryStart := func() bool {
		if s.builtinOpts.IsLegacyPluginActive != nil && s.builtinOpts.IsLegacyPluginActive(ctx) {
			s.setError("检测到旧插件 local.account-monitor 仍在运行：内置版已加载全部界面与历史数据（只读浏览）；在「插件管理」停用旧插件后，内置版将在 10 秒内自动接管定时检测与调度，避免重复检测。")
			return false
		}
		s.mu.Lock()
		if s.state.Error != "" && strings.Contains(s.state.Error, "检测到旧插件 local.account-monitor 仍在运行") {
			s.state.Error = ""
		}
		if s.builtinLoopsStarted {
			s.mu.Unlock()
			return true
		}
		s.builtinLoopsStarted = true
		s.mu.Unlock()

		s.once.Do(func() {
			go s.startDiag(host)
			go s.loop()
			go s.directoryLoop()
			go s.dispatchLoop()
			go s.who503Loop()
			go s.supplierLoop()
		})
		go s.runLifecycleSyncLoop(ctx)
		return true
	}

	if tryStart() {
		return
	}
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if tryStart() {
				return
			}
		}
	}
}

func (s *Service) runLifecycleSyncLoop(ctx context.Context) {
	ticker := time.NewTicker(60 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.notifyLifecycleSync()
		}
	}
}

func (s *Service) notifyLifecycleSync() {
	if s.builtinOpts.OnStateSynced == nil {
		return
	}
	snapshots := s.ExportLifecycleStates()
	if len(snapshots) > 0 {
		s.builtinOpts.OnStateSynced(snapshots)
	}
}

// StopBuiltin cancels background timers gracefully on server shutdown.
func (s *Service) StopBuiltin() {
	s.mu.Lock()
	cancel := s.cancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Handler returns the complete HTTP handler serving /account-monitor/ UI and /account-monitor/api/* endpoints.
func (s *Service) Handler() http.Handler {
	return s.webHandler()
}

func (s *Service) currentConfigJSON() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.builtinConfigRaw) > 0 && json.Valid(s.builtinConfigRaw) {
		return append([]byte(nil), s.builtinConfigRaw...)
	}
	raw, err := json.Marshal(s.config)
	if err != nil {
		return []byte("{}")
	}
	return raw
}

func (s *Service) serveBuiltinAPI(w http.ResponseWriter, r *http.Request, path string, fail func(int, string)) bool {
	if !s.builtinMode {
		return false
	}
	switch {
	case path == "config" && r.Method == http.MethodGet:
		_, _ = w.Write(s.currentConfigJSON())
		return true

	case path == "config" && r.Method == http.MethodPut:
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4*1024*1024))
		if err != nil || len(bytesTrimSpace(body)) == 0 || !json.Valid(body) {
			fail(http.StatusBadRequest, "配置必须是有效 JSON")
			return true
		}
		vResp, err := s.ValidateConfig(r.Context(), &pluginv1.ValidateConfigRequest{ConfigJson: body})
		if err != nil {
			fail(http.StatusBadRequest, err.Error())
			return true
		}
		if vResp != nil && !vResp.Valid {
			fail(http.StatusBadRequest, vResp.Message)
			return true
		}
		if s.builtinOpts.SaveConfig != nil {
			if err := s.builtinOpts.SaveConfig(r.Context(), body); err != nil {
				fail(http.StatusInternalServerError, fmt.Sprintf("保存配置失败: %v", err))
				return true
			}
		}
		aResp, err := s.ApplyConfig(r.Context(), &pluginv1.ApplyConfigRequest{ConfigJson: body})
		if err != nil {
			fail(http.StatusBadRequest, err.Error())
			return true
		}
		if aResp != nil && !aResp.Applied {
			fail(http.StatusBadRequest, aResp.Message)
			return true
		}
		s.mu.Lock()
		s.builtinConfigRaw = append([]byte(nil), body...)
		s.ensureBuiltinAdminSentinelLocked()
		s.mu.Unlock()
		_, _ = w.Write(body)
		return true

	case path == "status" && r.Method == http.MethodGet:
		hResp, err := s.Health(r.Context(), &pluginv1.HealthRequest{})
		if err != nil {
			fail(http.StatusInternalServerError, err.Error())
			return true
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"healthy":     hResp.GetHealthy(),
			"message":     hResp.GetMessage(),
			"status_json": hResp.GetStatusJson(),
		})
		return true

	case path == "test" && r.Method == http.MethodPost:
		tResp, err := s.TestConfig(r.Context(), &pluginv1.TestConfigRequest{})
		if err != nil {
			fail(http.StatusBadRequest, err.Error())
			return true
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success":     tResp.GetSuccess(),
			"message":     tResp.GetMessage(),
			"latency_ms":  tResp.GetLatencyMs(),
			"status_json": tResp.GetStatusJson(),
		})
		return true

	case path == "binding" && r.Method == http.MethodGet:
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":         0,
			"plugin_key": ID,
			"name":       "内置账号检测",
			"version":    Version,
			"state":      "enabled",
			"bindings": []map[string]any{
				{
					"capability":      capability,
					"platform":        "openai",
					"account_type":    "oauth",
					"enabled":         true,
					"rollout_percent": 100,
				},
			},
		})
		return true
	}
	return false
}

// ExportLifecycleStates returns per-account degradation status, streak, region, and recent history
// so sub2api-z's Account Lifecycle page stays automatically synchronized.
func (s *Service) ExportLifecycleStates() []BuiltinLifecycleSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().UTC()
	renewalOff := make(map[int64]bool, len(s.config.RenewalOffIDs))
	for _, id := range s.config.RenewalOffIDs {
		renewalOff[id] = true
	}
	ignoreHours := s.config.timelineStreakIgnore()

	seen := make(map[int64]bool, len(s.accounts))
	out := make([]BuiltinLifecycleSnapshot, 0, len(s.accounts))
	for _, a := range s.accounts {
		if a.ID <= 0 || seen[a.ID] {
			continue
		}
		seen[a.ID] = true
		snap := BuiltinLifecycleSnapshot{
			AccountID:       a.ID,
			MonitorStatus:   "unknown",
			HealthyGroupIDs: s.config.healthyGroupsFor(a.ID),
			Region:          s.config.AccountRegions[fmt.Sprint(a.ID)],
			RenewalOff:      renewalOff[a.ID],
			RecentRounds:    append([]SyncRound(nil), s.rounds[a.ID]...),
			RecentResults:   append([]Result(nil), s.histories[a.ID]...),
		}

		// Determine status from dispatch/status/channel/timeline.
		if s.dispatch != nil {
			if code := s.dispatch.status[a.ID]; code != "" {
				snap.MonitorStatus = builtinChannelToStatus(code)
			} else if entry := s.dispatch.entries[a.ID]; entry != nil {
				if entry.Phase == "cooldown" || entry.Phase == "retest" || entry.Channel == channelDown {
					snap.MonitorStatus = "degraded"
				} else if entry.Phase == "review" || entry.Channel == channelReview {
					snap.MonitorStatus = "mild_degraded"
				}
			}
		}
		if snap.MonitorStatus == "unknown" && a.Channel != "" {
			snap.MonitorStatus = builtinChannelToStatus(a.Channel)
		}

		// Timeline streak, full normal/degraded segments & degraded segments
		if runs := s.timelines[a.ID]; len(runs) > 0 {
			degrade, recover := s.config.timelineRules()
			builtSegs, _ := buildTimeline(runs, degrade, recover)
			snap.TimelineSegments = builtSegs
			for _, tr := range runs {
				if tr.State == "degraded" {
					snap.DegradedSegments = append(snap.DegradedSegments, tr)
				}
			}
			last := runs[len(runs)-1]
			if !last.Last.IsZero() {
				t := last.Last.UTC()
				snap.LastCheckedAt = &t
			}
			if snap.MonitorStatus == "unknown" {
				if last.State == "degraded" {
					snap.MonitorStatus = "degraded"
				} else if last.State == "normal" {
					snap.MonitorStatus = "normal"
				}
			}
			// Compute unbroken normal streak start
			ignoreDur := time.Duration(ignoreHours) * time.Hour
			var earliest time.Time
			for i := len(runs) - 1; i >= 0; i-- {
				r := runs[i]
				if r.State == "degraded" {
					if ignoreDur == 0 || r.Last.Sub(r.Start) >= ignoreDur {
						break
					}
				}
				if !r.Start.IsZero() {
					earliest = r.Start.UTC()
				}
			}
			if !earliest.IsZero() && snap.MonitorStatus == "normal" {
				snap.StreakSince = &earliest
			}
		}

		if len(snap.RecentRounds) > 0 {
			lastRd := snap.RecentRounds[len(snap.RecentRounds)-1]
			snap.LastRoundResult = lastRd.Result
			if !lastRd.At.IsZero() && (snap.LastCheckedAt == nil || lastRd.At.After(*snap.LastCheckedAt)) {
				t := lastRd.At.UTC()
				snap.LastCheckedAt = &t
			}
			if snap.MonitorStatus == "unknown" {
				if lastRd.Result == "degraded" {
					snap.MonitorStatus = "degraded"
				} else if lastRd.Result == "normal" || lastRd.Result == "wobble" {
					snap.MonitorStatus = "normal"
				}
			}
		}

		if stop := s.stops.held[a.ID]; stop != nil && stop.Code > 0 {
			snap.StopCode = stop.Code
			snap.StopReason = stop.Source
			if !stop.At.IsZero() {
				t := stop.At.UTC()
				snap.StoppedAt = &t
			}
		}
		_ = now
		out = append(out, snap)
	}
	return out
}

func builtinChannelToStatus(code string) string {
	switch strings.TrimSpace(code) {
	case channelNormal:
		return "normal"
	case channelReview:
		return "mild_degraded"
	case channelDown:
		return "degraded"
	default:
		return "unknown"
	}
}

func bytesTrimSpace(b []byte) []byte {
	return []byte(strings.TrimSpace(string(b)))
}

// BuiltinQuotaConfigSnapshot exports the read-only quota_stats + naming + status-mode config
// needed by AccountLifecycleService to compute the exact same 7-day normal-channel quota summary
// displayed in the /account-monitor/ header bar.
type BuiltinQuotaConfigSnapshot struct {
	Configured           bool
	CountBy              string
	PlanQuota            map[string]float64
	Estimate             bool
	UseLimit             bool
	StatusMode           bool
	StatusChannels       map[int64]string
	NamingChannels       map[string]int64
	AccountHealthyGroups map[string][]int64
}

// ExportQuotaConfigSnapshot returns a deep-copied snapshot of the monitor's quota_stats and channel mapping.
func (s *Service) ExportQuotaConfigSnapshot() BuiltinQuotaConfigSnapshot {
	if s == nil {
		return BuiltinQuotaConfigSnapshot{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	snap := BuiltinQuotaConfigSnapshot{
		CountBy:              "channel",
		PlanQuota:            map[string]float64{},
		StatusChannels:       map[int64]string{},
		NamingChannels:       map[string]int64{},
		AccountHealthyGroups: map[string][]int64{},
	}
	if s.config.QuotaStats != nil {
		if s.config.QuotaStats.CountBy != "" {
			snap.CountBy = s.config.QuotaStats.CountBy
		}
		snap.Estimate = s.config.QuotaStats.Estimate
		snap.UseLimit = s.config.QuotaStats.UseLimit
		for k, v := range s.config.QuotaStats.PlanQuota {
			if v > 0 {
				snap.PlanQuota[k] = v
			}
		}
		snap.Configured = len(snap.PlanQuota) > 0 || snap.Estimate
	}
	if s.config.Dispatch != nil && s.config.Dispatch.Enabled && s.config.Dispatch.Mode == "status" {
		snap.StatusMode = true
		if s.dispatch != nil {
			for id, ch := range s.dispatch.status {
				snap.StatusChannels[id] = ch
			}
		}
	}
	if s.config.Naming != nil {
		for code, gid := range s.config.Naming.Channels {
			if gid > 0 {
				snap.NamingChannels[code] = gid
			}
		}
	}
	for k, ids := range s.config.AccountHealthyGroups {
		if len(ids) > 0 {
			cp := make([]int64, len(ids))
			copy(cp, ids)
			snap.AccountHealthyGroups[k] = cp
		}
	}
	return snap
}
