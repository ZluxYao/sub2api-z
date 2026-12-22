package service

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// sub2api-z: 从旧独立插件 local.account-monitor 只读预览并幂等导入数据到原生降智监控与生命周期时间线。

const legacyMonitorPluginKey = "local.account-monitor"

// LegacyPluginImportPreview summarizes what was discovered in the legacy plugin's config & KV.
type LegacyPluginImportPreview struct {
	PluginFound             bool     `json:"plugin_found"`
	PluginKey               string   `json:"plugin_key"`
	PluginVersion           string   `json:"plugin_version"`
	PluginState             string   `json:"plugin_state"`
	QuestionsCount          int      `json:"questions_count"`
	PoliciesCount           int      `json:"policies_count"`
	AccountRegionsCount     int      `json:"account_regions_count"`
	RenewalOffCount         int      `json:"renewal_off_count"`
	AccountPoliciesCount    int      `json:"account_policies_count"`
	DispatchStateCount      int      `json:"dispatch_state_count"`
	StoppedAccountsCount    int      `json:"stopped_accounts_count"`
	HistoryAccountsCount    int      `json:"history_accounts_count"`
	EstimatedRunsCount      int      `json:"estimated_runs_count"`
	TimelineAccountsCount   int      `json:"timeline_accounts_count"`
	DispatchEventsCount     int      `json:"dispatch_events_count"`
	DetectedHealthyGroupIDs []int64  `json:"detected_healthy_group_ids"`
	DetectedMildGroupID     *int64   `json:"detected_mild_group_id"`
	DetectedDegradedGroupID *int64   `json:"detected_degraded_group_id"`
	Warnings                []string `json:"warnings"`
}

// LegacyPluginImportRequest controls which sections of legacy plugin data to import.
type LegacyPluginImportRequest struct {
	ImportConfig        *bool `json:"import_config"`
	ImportQuestions     *bool `json:"import_questions"`
	ImportPolicies      *bool `json:"import_policies"`
	ImportAccountStates *bool `json:"import_account_states"`
	ImportHealthyGroups *bool `json:"import_healthy_groups"`
	ImportHistory       *bool `json:"import_history"`
	ImportDispatchLogs  *bool `json:"import_dispatch_logs"`
}

// LegacyPluginImportResult reports exact counts imported vs skipped.
type LegacyPluginImportResult struct {
	ConfigUpdated         bool     `json:"config_updated"`
	QuestionsImported     int      `json:"questions_imported"`
	QuestionsMatched      int      `json:"questions_matched"`
	PoliciesImported      int      `json:"policies_imported"`
	PoliciesMatched       int      `json:"policies_matched"`
	AccountStatesImported int      `json:"account_states_imported"`
	HealthyGroupsBound    int      `json:"healthy_groups_bound"`
	RunsImported          int      `json:"runs_imported"`
	RunsSkipped           int      `json:"runs_skipped"`
	DispatchLogsImported  int      `json:"dispatch_logs_imported"`
	DispatchLogsSkipped   int      `json:"dispatch_logs_skipped"`
	LifecycleEventsAdded  int      `json:"lifecycle_events_added"`
	Warnings              []string `json:"warnings"`
}

// --- Legacy plugin wire structs (tolerant subset matching sub2api/plugins/account-monitor) ---

type legacyPluginConfig struct {
	Dispatch        *legacyDispatchConfig   `json:"dispatch"`
	Timeline        *legacyTimelineConfig   `json:"timeline"`
	Naming          *legacyNamingRule       `json:"naming"`
	RenewalOffIDs   []int64                 `json:"renewal_off_ids"`
	AccountRegions  map[string]string       `json:"account_regions"`
	Policies        []legacyPluginPolicy    `json:"policies"`
	DefaultPolicyID string                  `json:"default_policy_id"`
	AccountPolicies map[string]string       `json:"account_policies"`
	StatusPolicies  map[string]string       `json:"status_policies"`
	Tests           []legacyPluginTestCase  `json:"tests"`
	QuestionBank    []legacyPluginTestCase  `json:"question_bank"`
	ManualTest      *legacyManualTestConfig `json:"manual_test"`
}

type legacyManualTestConfig struct {
	MaxConcurrency int `json:"max_concurrency"`
}

type legacyDispatchConfig struct {
	Enabled          bool                 `json:"enabled"`
	Mode             string               `json:"mode"`
	StopCodes        []int                `json:"stop_codes"`
	WindowSeconds    int                  `json:"window_seconds"`
	MinNormal        int                  `json:"min_normal"`
	LockedAccountIDs []int64              `json:"locked_account_ids"`
	Rules            []legacyDispatchRule `json:"rules"`
	DefaultRule      string               `json:"default_rule"`
}

type legacyDispatchRule struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Threshold503  int    `json:"threshold_503"`
	ReviewMinutes int    `json:"review_minutes"`
	PassRounds    int    `json:"pass_rounds"`
	FailRounds    int    `json:"fail_rounds"`
	CooldownDays  int    `json:"cooldown_days"`
	Obs503Fail    bool   `json:"obs_503_fail"`
}

type legacyTimelineConfig struct {
	DegradeRounds     int  `json:"degrade_rounds"`
	RecoverRounds     int  `json:"recover_rounds"`
	StreakIgnoreHours *int `json:"streak_ignore_hours"`
	UpgradeDays       *int `json:"upgrade_days"`
	ExpiryDays        *int `json:"expiry_days"`
}

type legacyNamingRule struct {
	Channels map[string]int64   `json:"channels"`
	Carry    map[string][]int64 `json:"carry"`
}

type legacyPluginPolicy struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Model           string   `json:"model"`
	Reasoning       string   `json:"reasoning"`
	IntervalMinutes int      `json:"interval_minutes"`
	JitterMinutes   int      `json:"jitter_minutes"`
	TimeoutSeconds  int      `json:"timeout_seconds"`
	Scheduled       bool     `json:"scheduled"`
	QuestionIDs     []string `json:"question_ids"`
}

type legacyPluginTestCase struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Enabled   bool   `json:"enabled"`
	Prompt    string `json:"prompt"`
	Expected  string `json:"expected"`
	MatchMode string `json:"match_mode"`
	Judge     string `json:"judge"`
}

type legacyDispatchState struct {
	Version int                             `json:"version"`
	Entries map[string]*legacyDispatchEntry `json:"entries"`
	Manual  []int64                         `json:"manual"`
	Status  map[string]string               `json:"status"`
}

type legacyDispatchEntry struct {
	Phase      string    `json:"phase"`
	Channel    string    `json:"channel"`
	Since      time.Time `json:"since"`
	PassStreak int       `json:"pass_streak"`
	FailStreak int       `json:"fail_streak"`
	Until      time.Time `json:"until"`
	Reason     string    `json:"reason"`
}

type legacyStopRecord struct {
	Code   int       `json:"code"`
	At     time.Time `json:"at"`
	Source string    `json:"source"`
}

type legacyDispatchEvent struct {
	At        time.Time `json:"at"`
	AccountID int64     `json:"account_id"`
	Name      string    `json:"name"`
	Kind      string    `json:"kind"`
	From      string    `json:"from"`
	To        string    `json:"to"`
	Text      string    `json:"text"`
}

type legacySyncRound struct {
	At     time.Time `json:"at"`
	Result string    `json:"result"`
	Source string    `json:"source"`
}

type legacyProbeResult struct {
	HTTPStatus      int       `json:"http_status"`
	At              time.Time `json:"at"`
	Status          string    `json:"status"`
	Model           string    `json:"model"`
	Suite           string    `json:"suite"`
	DurationMS      int64     `json:"duration_ms"`
	Answer          string    `json:"answer"`
	Message         string    `json:"message"`
	Detail          string    `json:"detail"`
	ResponsePreview string    `json:"response_preview"`
}

type legacyTimelineRun struct {
	State       string    `json:"state"`
	Start       time.Time `json:"start"`
	Last        time.Time `json:"last"`
	Rounds      int       `json:"rounds"`
	Wobble      int       `json:"wobble"`
	Failures503 int       `json:"failures_503"`
}

type legacyLoadedData struct {
	found         bool
	version       string
	state         string
	cfg           legacyPluginConfig
	dispatchState legacyDispatchState
	stops         map[int64]*legacyStopRecord
	events        []legacyDispatchEvent
	histories     map[int64][]legacyProbeResult
	rounds        map[int64][]legacySyncRound
	timelines     map[int64][]legacyTimelineRun
	warnings      []string
}

func (s *AccountMonitorService) loadLegacyPluginData(ctx context.Context) (*legacyLoadedData, error) {
	out := &legacyLoadedData{
		stops:     make(map[int64]*legacyStopRecord),
		histories: make(map[int64][]legacyProbeResult),
		rounds:    make(map[int64][]legacySyncRound),
		timelines: make(map[int64][]legacyTimelineRun),
		warnings:  []string{},
	}
	if s.legacySource == nil {
		out.warnings = append(out.warnings, "未挂载插件数据源")
		return out, nil
	}

	ver, st, rawCfg, found, err := s.legacySource.GetLegacyPluginInstallation(ctx, legacyMonitorPluginKey)
	if err != nil {
		out.warnings = append(out.warnings, fmt.Sprintf("读取旧插件配置失败: %v", err))
	}
	out.found = found
	out.version = ver
	out.state = st
	if len(rawCfg) > 0 {
		if unmarshalErr := json.Unmarshal(rawCfg, &out.cfg); unmarshalErr != nil {
			out.warnings = append(out.warnings, fmt.Sprintf("解析旧插件配置 JSON 失败: %v", unmarshalErr))
		}
	}

	kv := s.legacySource.GetLegacyPluginKVStore()
	if kv == nil {
		if found {
			out.warnings = append(out.warnings, "Redis 插件 KV 存储不可用，仅可读取配置，无法读取历史记录与状态时间线")
		}
		return out, nil
	}

	// 1. dispatch/state
	if raw, ok, getErr := kv.Get(ctx, legacyMonitorPluginKey, "dispatch", "state"); getErr == nil && ok && len(raw) > 0 {
		if json.Unmarshal(raw, &out.dispatchState) != nil {
			var legacyMap map[string]*legacyDispatchEntry
			if json.Unmarshal(raw, &legacyMap) == nil {
				out.dispatchState.Entries = legacyMap
			}
		}
	}
	// 2. dispatch/stops
	if raw, ok, getErr := kv.Get(ctx, legacyMonitorPluginKey, "dispatch", "stops"); getErr == nil && ok && len(raw) > 0 {
		var rawStops map[string]*legacyStopRecord
		if json.Unmarshal(raw, &rawStops) == nil {
			for k, rec := range rawStops {
				if id, parseErr := strconv.ParseInt(k, 10, 64); parseErr == nil && id > 0 && rec != nil {
					out.stops[id] = rec
				}
			}
		}
	}
	// 3. dispatch/events
	if raw, ok, getErr := kv.Get(ctx, legacyMonitorPluginKey, "dispatch", "events"); getErr == nil && ok && len(raw) > 0 {
		_ = json.Unmarshal(raw, &out.events)
	}
	// 4. history/*
	if keys, listErr := kv.List(ctx, legacyMonitorPluginKey, "history", "", 1000); listErr == nil {
		for _, k := range keys {
			id, parseErr := strconv.ParseInt(k, 10, 64)
			if parseErr != nil || id <= 0 {
				continue
			}
			if raw, ok, getErr := kv.Get(ctx, legacyMonitorPluginKey, "history", k); getErr == nil && ok && len(raw) > 0 {
				var rows []legacyProbeResult
				if json.Unmarshal(raw, &rows) == nil && len(rows) > 0 {
					out.histories[id] = rows
				}
			}
		}
	}
	// 5. rounds/*
	if keys, listErr := kv.List(ctx, legacyMonitorPluginKey, "rounds", "", 1000); listErr == nil {
		for _, k := range keys {
			id, parseErr := strconv.ParseInt(k, 10, 64)
			if parseErr != nil || id <= 0 {
				continue
			}
			if raw, ok, getErr := kv.Get(ctx, legacyMonitorPluginKey, "rounds", k); getErr == nil && ok && len(raw) > 0 {
				var rows []legacySyncRound
				if json.Unmarshal(raw, &rows) == nil && len(rows) > 0 {
					out.rounds[id] = rows
				}
			}
		}
	}
	// 6. timeline/*
	if keys, listErr := kv.List(ctx, legacyMonitorPluginKey, "timeline", "", 1000); listErr == nil {
		for _, k := range keys {
			id, parseErr := strconv.ParseInt(k, 10, 64)
			if parseErr != nil || id <= 0 {
				continue
			}
			if raw, ok, getErr := kv.Get(ctx, legacyMonitorPluginKey, "timeline", k); getErr == nil && ok && len(raw) > 0 {
				var rows []legacyTimelineRun
				if json.Unmarshal(raw, &rows) == nil && len(rows) > 0 {
					out.timelines[id] = rows
				}
			}
		}
	}

	if !out.found && len(out.histories) == 0 && len(out.timelines) == 0 && len(out.dispatchState.Entries) == 0 && len(out.dispatchState.Status) == 0 {
		out.warnings = append(out.warnings, "未在当前数据库中检测到旧插件 local.account-monitor 的安装记录或历史 KV 数据")
	}

	return out, nil
}

func (d *legacyLoadedData) questions() []legacyPluginTestCase {
	if len(d.cfg.QuestionBank) > 0 {
		return d.cfg.QuestionBank
	}
	return d.cfg.Tests
}

func (d *legacyLoadedData) detectedGroups() (healthy []int64, mild *int64, degraded *int64) {
	healthy = []int64{}
	if d.cfg.Naming == nil {
		return healthy, nil, nil
	}
	if gid := d.cfg.Naming.Channels["1"]; gid > 0 {
		v := gid
		mild = &v
	}
	if gid := d.cfg.Naming.Channels["2"]; gid > 0 {
		v := gid
		degraded = &v
	}
	seen := make(map[int64]bool)
	if gid := d.cfg.Naming.Channels["0"]; gid > 0 {
		seen[gid] = true
		healthy = append(healthy, gid)
	}
	for _, gid := range d.cfg.Naming.Carry["0"] {
		if gid > 0 && !seen[gid] {
			seen[gid] = true
			healthy = append(healthy, gid)
		}
	}
	sort.Slice(healthy, func(i, j int) bool { return healthy[i] < healthy[j] })
	return healthy, mild, degraded
}

// PreviewLegacyPluginImport inspects the installed legacy account-monitor plugin without mutating anything.
func (s *AccountMonitorService) PreviewLegacyPluginImport(ctx context.Context) (*LegacyPluginImportPreview, error) {
	data, err := s.loadLegacyPluginData(ctx)
	if err != nil {
		return nil, err
	}
	healthy, mild, degraded := data.detectedGroups()

	dispatchIDs := make(map[int64]bool)
	for k := range data.dispatchState.Entries {
		if id, e := strconv.ParseInt(k, 10, 64); e == nil && id > 0 {
			dispatchIDs[id] = true
		}
	}
	for k := range data.dispatchState.Status {
		if id, e := strconv.ParseInt(k, 10, 64); e == nil && id > 0 {
			dispatchIDs[id] = true
		}
	}
	for _, id := range data.dispatchState.Manual {
		if id > 0 {
			dispatchIDs[id] = true
		}
	}

	histAccounts := make(map[int64]bool)
	estRuns := 0
	for id, rds := range data.rounds {
		histAccounts[id] = true
		estRuns += len(rds)
	}
	for id, hist := range data.histories {
		histAccounts[id] = true
		if len(data.rounds[id]) == 0 {
			estRuns += len(clusterLegacyHistoryToRuns(id, hist))
		}
	}

	return &LegacyPluginImportPreview{
		PluginFound:             data.found || len(histAccounts) > 0 || len(data.timelines) > 0,
		PluginKey:               legacyMonitorPluginKey,
		PluginVersion:           data.version,
		PluginState:             data.state,
		QuestionsCount:          len(data.questions()),
		PoliciesCount:           len(data.cfg.Policies),
		AccountRegionsCount:     len(data.cfg.AccountRegions),
		RenewalOffCount:         len(data.cfg.RenewalOffIDs),
		AccountPoliciesCount:    len(data.cfg.AccountPolicies),
		DispatchStateCount:      len(dispatchIDs),
		StoppedAccountsCount:    len(data.stops),
		HistoryAccountsCount:    len(histAccounts),
		EstimatedRunsCount:      estRuns,
		TimelineAccountsCount:   len(data.timelines),
		DispatchEventsCount:     len(data.events),
		DetectedHealthyGroupIDs: healthy,
		DetectedMildGroupID:     mild,
		DetectedDegradedGroupID: degraded,
		Warnings:                data.warnings,
	}, nil
}

func boolOptDefaultTrue(b *bool) bool {
	if b == nil {
		return true
	}
	return *b
}

// ImportFromLegacyPlugin performs an idempotent, read-only import from local.account-monitor into native tables.
// Safety guarantee: NEVER modifies/deletes legacy plugin data and NEVER auto-enables dispatch_mode='active'.
func (s *AccountMonitorService) ImportFromLegacyPlugin(ctx context.Context, req LegacyPluginImportRequest) (*LegacyPluginImportResult, error) {
	if s.repo == nil {
		return nil, fmt.Errorf("monitor repository unavailable")
	}
	data, err := s.loadLegacyPluginData(ctx)
	if err != nil {
		return nil, err
	}
	res := &LegacyPluginImportResult{
		Warnings: append([]string{}, data.warnings...),
	}
	if !data.found && len(data.histories) == 0 && len(data.timelines) == 0 && len(data.dispatchState.Entries) == 0 && len(data.dispatchState.Status) == 0 {
		return res, nil
	}

	optConfig := boolOptDefaultTrue(req.ImportConfig)
	optQuestions := boolOptDefaultTrue(req.ImportQuestions)
	optPolicies := boolOptDefaultTrue(req.ImportPolicies)
	optStates := boolOptDefaultTrue(req.ImportAccountStates)
	optHealthy := boolOptDefaultTrue(req.ImportHealthyGroups)
	optHistory := boolOptDefaultTrue(req.ImportHistory)
	optLogs := boolOptDefaultTrue(req.ImportDispatchLogs)

	cfg, err := s.repo.GetConfig(ctx, MonitorPlatformOpenAI)
	if err != nil {
		return nil, err
	}

	// Build valid group ID set to avoid binding deleted groups.
	validGroups := make(map[int64]bool)
	if groups, gErr := s.repo.ListPlatformGroups(ctx, MonitorPlatformOpenAI); gErr == nil {
		for _, g := range groups {
			validGroups[g.ID] = true
		}
	}

	// 1. Import questions (deduplicated by normalized name + prompt)
	oldQIDToNew := make(map[string]int64)
	existingQs, err := s.repo.ListQuestions(ctx)
	if err != nil {
		return nil, err
	}
	findExistingQ := func(name, prompt string) (int64, bool) {
		nName := strings.TrimSpace(name)
		nPrompt := strings.TrimSpace(prompt)
		for _, eq := range existingQs {
			if strings.TrimSpace(eq.Prompt) == nPrompt || (nName != "" && strings.EqualFold(strings.TrimSpace(eq.Name), nName)) {
				return eq.ID, true
			}
		}
		return 0, false
	}
	if optQuestions {
		for _, lq := range data.questions() {
			if strings.TrimSpace(lq.Prompt) == "" || strings.TrimSpace(lq.Expected) == "" {
				continue
			}
			if eid, ok := findExistingQ(lq.Name, lq.Prompt); ok {
				oldQIDToNew[lq.ID] = eid
				res.QuestionsMatched++
				continue
			}
			role := MonitorRoleJudge
			if strings.EqualFold(strings.TrimSpace(lq.Judge), "observe") {
				role = MonitorRoleObserve
			}
			mode := normalizeLegacyMatchMode(lq.MatchMode)
			created, cErr := s.CreateQuestion(ctx, &AccountMonitorQuestion{
				Name:           strings.TrimSpace(lq.Name),
				Prompt:         strings.TrimSpace(lq.Prompt),
				ExpectedAnswer: strings.TrimSpace(lq.Expected),
				MatchMode:      mode,
				Role:           role,
				Enabled:        lq.Enabled,
			})
			if cErr != nil {
				res.Warnings = append(res.Warnings, fmt.Sprintf("跳过题目 %s: %v", lq.Name, cErr))
				continue
			}
			oldQIDToNew[lq.ID] = created.ID
			existingQs = append(existingQs, *created)
			res.QuestionsImported++
		}
	} else {
		for _, lq := range data.questions() {
			if eid, ok := findExistingQ(lq.Name, lq.Prompt); ok {
				oldQIDToNew[lq.ID] = eid
			}
		}
	}

	// 2. Import policies (deduplicated by name)
	oldPIDToNew := make(map[string]int64)
	existingPs, err := s.repo.ListPolicies(ctx)
	if err != nil {
		return nil, err
	}
	findExistingP := func(name string) (int64, bool) {
		n := strings.TrimSpace(name)
		for _, ep := range existingPs {
			if strings.EqualFold(strings.TrimSpace(ep.Name), n) {
				return ep.ID, true
			}
		}
		return 0, false
	}
	if optPolicies {
		for _, lp := range data.cfg.Policies {
			if strings.TrimSpace(lp.Name) == "" {
				continue
			}
			if eid, ok := findExistingP(lp.Name); ok {
				oldPIDToNew[lp.ID] = eid
				res.PoliciesMatched++
				continue
			}
			qIDs := make([]int64, 0, len(lp.QuestionIDs))
			for _, oldQ := range lp.QuestionIDs {
				if nid, ok := oldQIDToNew[oldQ]; ok {
					qIDs = append(qIDs, nid)
				}
			}
			jitterPct := 15
			if lp.IntervalMinutes > 0 && lp.JitterMinutes > 0 {
				jitterPct = int(math.Round(float64(lp.JitterMinutes) / float64(lp.IntervalMinutes) * 100))
				if jitterPct > 50 {
					jitterPct = 50
				}
			}
			created, cErr := s.CreatePolicy(ctx, &AccountMonitorPolicy{
				Name:            strings.TrimSpace(lp.Name),
				Model:           strings.TrimSpace(lp.Model),
				ReasoningEffort: strings.TrimSpace(lp.Reasoning),
				TimeoutSeconds:  lp.TimeoutSeconds,
				ScheduleEnabled: lp.Scheduled,
				IntervalMinutes: lp.IntervalMinutes,
				JitterPercent:   jitterPct,
				QuestionIDs:     qIDs,
			})
			if cErr != nil {
				res.Warnings = append(res.Warnings, fmt.Sprintf("跳过策略 %s: %v", lp.Name, cErr))
				continue
			}
			oldPIDToNew[lp.ID] = created.ID
			existingPs = append(existingPs, *created)
			res.PoliciesImported++
		}
	} else {
		for _, lp := range data.cfg.Policies {
			if eid, ok := findExistingP(lp.Name); ok {
				oldPIDToNew[lp.ID] = eid
			}
		}
	}

	// 3. Import global config (preserving current dispatch_mode — never auto-enable active)
	healthySlot, mildSlot, degradedSlot := data.detectedGroups()
	if optConfig {
		changed := false
		if mildSlot != nil && (len(validGroups) == 0 || validGroups[*mildSlot]) && cfg.MildDegradedGroupID == nil {
			v := *mildSlot
			cfg.MildDegradedGroupID = &v
			changed = true
		}
		if degradedSlot != nil && (len(validGroups) == 0 || validGroups[*degradedSlot]) && cfg.DegradedGroupID == nil {
			v := *degradedSlot
			cfg.DegradedGroupID = &v
			changed = true
		}
		if nid, ok := oldPIDToNew[data.cfg.DefaultPolicyID]; ok && nid > 0 {
			v := nid
			cfg.DefaultPolicyID = &v
			changed = true
		}
		if len(data.cfg.StatusPolicies) > 0 {
			if nid, ok := oldPIDToNew[data.cfg.StatusPolicies["0"]]; ok && nid > 0 {
				v := nid
				cfg.StatusPolicyNormalID = &v
				changed = true
			}
			if nid, ok := oldPIDToNew[data.cfg.StatusPolicies["1"]]; ok && nid > 0 {
				v := nid
				cfg.StatusPolicyMildID = &v
				changed = true
			}
			if nid, ok := oldPIDToNew[data.cfg.StatusPolicies["2"]]; ok && nid > 0 {
				v := nid
				cfg.StatusPolicyDegradedID = &v
				changed = true
			}
		}
		if tl := data.cfg.Timeline; tl != nil {
			if tl.DegradeRounds >= 1 && tl.DegradeRounds <= 20 {
				cfg.DegradeRounds = tl.DegradeRounds
				changed = true
			}
			if tl.RecoverRounds >= 1 && tl.RecoverRounds <= 20 {
				cfg.RecoverRounds = tl.RecoverRounds
				changed = true
			}
			if tl.StreakIgnoreHours != nil && *tl.StreakIgnoreHours >= 0 {
				cfg.StreakIgnoreHours = *tl.StreakIgnoreHours
				changed = true
			}
			if tl.UpgradeDays != nil && *tl.UpgradeDays >= 1 {
				cfg.UpgradeDays = *tl.UpgradeDays
				changed = true
			}
			if tl.ExpiryDays != nil && *tl.ExpiryDays >= 1 {
				cfg.ExpiryDays = *tl.ExpiryDays
				changed = true
			}
		}
		if d := data.cfg.Dispatch; d != nil {
			if len(d.StopCodes) > 0 && len(cfg.StopCodes) == 0 {
				cfg.StopCodes = append([]int{}, d.StopCodes...)
				changed = true
			}
			if d.MinNormal > 0 && cfg.MinNormalReserve == 0 {
				cfg.MinNormalReserve = d.MinNormal
				changed = true
			}
			if d.WindowSeconds >= 60 {
				cfg.Obs503WindowMinutes = d.WindowSeconds / 60
				changed = true
			}
			var defRule *legacyDispatchRule
			for i := range d.Rules {
				if d.Rules[i].ID == d.DefaultRule {
					defRule = &d.Rules[i]
					break
				}
			}
			if defRule == nil && len(d.Rules) > 0 {
				defRule = &d.Rules[0]
			}
			if defRule != nil {
				if defRule.Threshold503 > 0 {
					cfg.Obs503Threshold = defRule.Threshold503
					cfg.Obs503Enabled = true
					changed = true
				}
				if defRule.ReviewMinutes > 0 {
					cfg.MildReviewIntervalMinutes = defRule.ReviewMinutes
					changed = true
				}
				if defRule.CooldownDays > 0 {
					cfg.DegradedCooldownHours = defRule.CooldownDays * 24
					changed = true
				}
				cfg.Obs503CountRetry = defRule.Obs503Fail
			}
		}
		if data.cfg.ManualTest != nil && data.cfg.ManualTest.MaxConcurrency >= 1 && data.cfg.ManualTest.MaxConcurrency <= 20 {
			cfg.MaxConcurrentProbes = data.cfg.ManualTest.MaxConcurrency
			changed = true
		}
		if changed {
			if saved, sErr := s.SaveConfig(ctx, cfg); sErr == nil {
				cfg = saved
				res.ConfigUpdated = true
			} else {
				res.Warnings = append(res.Warnings, fmt.Sprintf("保存全局配置失败: %v", sErr))
			}
		}
	}

	// Build live accounts map for checking OAuth vs API Key and existing states.
	liveByID := make(map[int64]MonitorLiveAccount)
	if liveAccts, lErr := s.repo.ListMonitorableAccounts(ctx, MonitorPlatformOpenAI); lErr == nil {
		for _, a := range liveAccts {
			liveByID[a.ID] = a
		}
	}
	existingStates, err := s.repo.ListAccountStates(ctx)
	if err != nil {
		return nil, err
	}

	// Collect all account IDs mentioned anywhere in legacy plugin data.
	allAccountIDs := make(map[int64]bool)
	for k := range data.cfg.AccountRegions {
		if id, e := strconv.ParseInt(k, 10, 64); e == nil && id > 0 {
			allAccountIDs[id] = true
		}
	}
	for _, id := range data.cfg.RenewalOffIDs {
		if id > 0 {
			allAccountIDs[id] = true
		}
	}
	for k := range data.cfg.AccountPolicies {
		if id, e := strconv.ParseInt(k, 10, 64); e == nil && id > 0 {
			allAccountIDs[id] = true
		}
	}
	for k := range data.dispatchState.Entries {
		if id, e := strconv.ParseInt(k, 10, 64); e == nil && id > 0 {
			allAccountIDs[id] = true
		}
	}
	for k := range data.dispatchState.Status {
		if id, e := strconv.ParseInt(k, 10, 64); e == nil && id > 0 {
			allAccountIDs[id] = true
		}
	}
	for _, id := range data.dispatchState.Manual {
		if id > 0 {
			allAccountIDs[id] = true
		}
	}
	if data.cfg.Dispatch != nil {
		for _, id := range data.cfg.Dispatch.LockedAccountIDs {
			if id > 0 {
				allAccountIDs[id] = true
			}
		}
	}
	for id := range data.stops {
		allAccountIDs[id] = true
	}
	for id := range data.timelines {
		allAccountIDs[id] = true
	}
	for id := range data.rounds {
		allAccountIDs[id] = true
	}
	for id := range data.histories {
		allAccountIDs[id] = true
	}
	if optHealthy && len(healthySlot) > 0 {
		for id, a := range liveByID {
			if a.Type != AccountTypeAPIKey {
				allAccountIDs[id] = true
			}
		}
	}

	renewalOffSet := make(map[int64]bool, len(data.cfg.RenewalOffIDs))
	for _, id := range data.cfg.RenewalOffIDs {
		renewalOffSet[id] = true
	}
	manualSet := make(map[int64]bool, len(data.dispatchState.Manual))
	for _, id := range data.dispatchState.Manual {
		manualSet[id] = true
	}
	if data.cfg.Dispatch != nil {
		for _, id := range data.cfg.Dispatch.LockedAccountIDs {
			manualSet[id] = true
		}
	}

	// Filter detected healthy groups against validGroups and exclude mild/degraded slots.
	filteredHealthySlot := make([]int64, 0, len(healthySlot))
	for _, gid := range healthySlot {
		if len(validGroups) > 0 && !validGroups[gid] {
			continue
		}
		if cfg.MildDegradedGroupID != nil && gid == *cfg.MildDegradedGroupID {
			continue
		}
		if cfg.DegradedGroupID != nil && gid == *cfg.DegradedGroupID {
			continue
		}
		filteredHealthySlot = append(filteredHealthySlot, gid)
	}

	// 4. Import per-account state (regions, renewal_off, status, streak, cooldown, stops, policies, healthy groups)
	if optStates || optHealthy {
		sortedIDs := make([]int64, 0, len(allAccountIDs))
		for id := range allAccountIDs {
			sortedIDs = append(sortedIDs, id)
		}
		sort.Slice(sortedIDs, func(i, j int) bool { return sortedIDs[i] < sortedIDs[j] })

		for _, accountID := range sortedIDs {
			st := existingStates[accountID]
			if st.AccountID == 0 {
				st = AccountMonitorAccountState{
					AccountID:           accountID,
					HealthyGroupIDs:     []int64{},
					AutoDispatchEnabled: true,
					MonitorStatus:       AccountMonitorStatusUnknown,
				}
			}
			if live, ok := liveByID[accountID]; ok && live.Type == AccountTypeAPIKey {
				st.AutoDispatchEnabled = false
				st.HealthyGroupIDs = []int64{}
			}
			dirty := false
			key := strconv.FormatInt(accountID, 10)

			if optStates {
				if reg := strings.TrimSpace(data.cfg.AccountRegions[key]); reg != "" && st.Region == "" {
					st.Region = reg
					dirty = true
				}
				if renewalOffSet[accountID] && !st.RenewalOff {
					st.RenewalOff = true
					dirty = true
				}
				if manualSet[accountID] && st.AutoDispatchEnabled {
					st.AutoDispatchEnabled = false
					dirty = true
				}
				if oldP, ok := data.cfg.AccountPolicies[key]; ok {
					if oldP == "off" {
						st.PolicyDisabled = true
						dirty = true
					} else if nid, mapped := oldPIDToNew[oldP]; mapped && nid > 0 && st.PolicyID == nil {
						v := nid
						st.PolicyID = &v
						dirty = true
					}
				}
				// Status from dispatch/state
				if code, ok := data.dispatchState.Status[key]; ok {
					if mapped := mapLegacyChannelCode(code); mapped != "" && st.MonitorStatus == AccountMonitorStatusUnknown {
						st.MonitorStatus = mapped
						dirty = true
					}
				}
				if entry := data.dispatchState.Entries[key]; entry != nil {
					if mapped := mapLegacyPhaseOrChannel(entry.Phase, entry.Channel); mapped != "" && st.MonitorStatus == AccountMonitorStatusUnknown {
						st.MonitorStatus = mapped
						dirty = true
					}
					if entry.FailStreak > st.ConsecutiveFailRounds {
						st.ConsecutiveFailRounds = entry.FailStreak
						dirty = true
					}
					if entry.PassStreak > st.ConsecutivePassRounds {
						st.ConsecutivePassRounds = entry.PassStreak
						dirty = true
					}
					if !entry.Until.IsZero() && st.CooldownUntil == nil {
						u := entry.Until.UTC()
						st.CooldownUntil = &u
						dirty = true
					}
				}
				// Stop record
				if stop := data.stops[accountID]; stop != nil && stop.Code > 0 && st.StopCode == 0 {
					st.StopCode = stop.Code
					st.StopReason = fmt.Sprintf("旧插件导入停调 (%s)", strings.TrimSpace(stop.Source))
					if !stop.At.IsZero() {
						at := stop.At.UTC()
						st.StoppedAt = &at
					}
					dirty = true
				}
				// Timeline streak & inferred status
				if runs := data.timelines[accountID]; len(runs) > 0 {
					streakStart, _, inferredStatus := summarizeLegacyTimeline(runs, cfg.StreakIgnoreHours)
					if streakStart != nil && st.StreakSince == nil {
						st.StreakSince = streakStart
						dirty = true
					}
					if inferredStatus != "" && st.MonitorStatus == AccountMonitorStatusUnknown {
						st.MonitorStatus = inferredStatus
						dirty = true
					}
					// Backfill last probe timestamp if missing
					lastRun := runs[len(runs)-1]
					if !lastRun.Last.IsZero() && st.LastCheckedAt == nil {
						lp := lastRun.Last.UTC()
						st.LastCheckedAt = &lp
						if lastRun.State == "degraded" {
							st.LastRoundResult = MonitorRoundDegraded
						} else if lastRun.Wobble > 0 {
							st.LastRoundResult = MonitorRoundWobble
						} else {
							st.LastRoundResult = MonitorRoundNormal
						}
						dirty = true
					}
				}
			}

			if optHealthy && len(filteredHealthySlot) > 0 && len(st.HealthyGroupIDs) == 0 {
				if live, ok := liveByID[accountID]; ok && live.Type != AccountTypeAPIKey {
					st.HealthyGroupIDs = append([]int64{}, filteredHealthySlot...)
					res.HealthyGroupsBound++
					dirty = true
				}
			}

			if dirty {
				if uErr := s.repo.UpsertAccountState(ctx, &st); uErr != nil {
					res.Warnings = append(res.Warnings, fmt.Sprintf("写入账号 #%d 状态失败: %v", accountID, uErr))
				} else {
					res.AccountStatesImported++
				}
			}
		}
	}

	// 5. Import historical probe runs (deduplicated by timestamp within 2 seconds)
	if optHistory {
		histAcctIDs := make([]int64, 0, len(data.histories)+len(data.rounds))
		seenHistAcct := make(map[int64]bool)
		for id := range data.rounds {
			if !seenHistAcct[id] {
				seenHistAcct[id] = true
				histAcctIDs = append(histAcctIDs, id)
			}
		}
		for id := range data.histories {
			if !seenHistAcct[id] {
				seenHistAcct[id] = true
				histAcctIDs = append(histAcctIDs, id)
			}
		}
		sort.Slice(histAcctIDs, func(i, j int) bool { return histAcctIDs[i] < histAcctIDs[j] })

		for _, accountID := range histAcctIDs {
			existingRuns, _ := s.repo.ListRunsForAccount(ctx, accountID, 200)
			hasNearbyRun := func(ts time.Time) bool {
				for _, er := range existingRuns {
					diff := er.CreatedAt.Sub(ts)
					if diff < 0 {
						diff = -diff
					}
					if diff <= 2*time.Second {
						return true
					}
				}
				return false
			}

			runsToInsert := buildImportedRuns(accountID, data.rounds[accountID], data.histories[accountID])
			for _, run := range runsToInsert {
				if hasNearbyRun(run.CreatedAt) {
					res.RunsSkipped++
					continue
				}
				if iErr := s.repo.InsertRun(ctx, &run); iErr == nil {
					existingRuns = append(existingRuns, run)
					res.RunsImported++
				}
			}
		}
	}

	// 6. Import dispatch logs (deduplicated)
	if optLogs && len(data.events) > 0 {
		existingLogs, _ := s.repo.ListDispatchLogs(ctx, 0, 200)
		hasExistingLog := func(ev legacyDispatchEvent) bool {
			for _, el := range existingLogs {
				if el.AccountID == ev.AccountID && el.Reason == ev.Text {
					diff := el.CreatedAt.Sub(ev.At)
					if diff < 0 {
						diff = -diff
					}
					if diff <= 2*time.Second {
						return true
					}
				}
			}
			return false
		}
		for _, ev := range data.events {
			if ev.AccountID <= 0 {
				continue
			}
			if hasExistingLog(ev) {
				res.DispatchLogsSkipped++
				continue
			}
			entry := AccountMonitorDispatchLog{
				AccountID:    ev.AccountID,
				Action:       "legacy_" + strings.TrimSpace(ev.Kind),
				DryRun:       false,
				FromStatus:   mapLegacyChannelCode(ev.From),
				ToStatus:     mapLegacyChannelCode(ev.To),
				FromGroupIDs: []int64{},
				ToGroupIDs:   []int64{},
				Reason:       ev.Text,
				CreatedAt:    ev.At.UTC(),
			}
			if iErr := s.repo.InsertDispatchLog(ctx, &entry); iErr == nil {
				existingLogs = append(existingLogs, entry)
				res.DispatchLogsImported++
			}
		}
	}

	// 7. Backfill lifecycle degradation_changed events from imported timelines (idempotent)
	if optStates && s.lifecycleService != nil && len(data.timelines) > 0 {
		for accountID, runs := range data.timelines {
			// Check if we already imported timeline events for this account.
			existingEvs, _, _ := s.lifecycleService.ListEvents(ctx, accountID, LifecycleEventDegradationChanged, 1, 50)
			alreadyImported := false
			for _, ev := range existingEvs {
				if ev.Source == "monitor_import" {
					alreadyImported = true
					break
				}
			}
			if alreadyImported {
				continue
			}
			for _, tr := range runs {
				if tr.State != "degraded" {
					continue
				}
				at := tr.Start.UTC()
				if at.IsZero() {
					at = tr.Last.UTC()
				}
				s.lifecycleService.RecordEventAt(
					accountID,
					LifecycleEventDegradationChanged,
					LifecycleSeverityError,
					"monitor_import",
					fmt.Sprintf("历史降智段（旧插件导入，共 %d 轮）", tr.Rounds),
					fmt.Sprintf("起止：%s ~ %s；503 折算：%d 轮", tr.Start.Format("2006-01-02 15:04"), tr.Last.Format("2006-01-02 15:04"), tr.Failures503),
					map[string]any{
						"from_status":  AccountMonitorStatusNormal,
						"to_status":    AccountMonitorStatusDegraded,
						"rounds":       tr.Rounds,
						"failures_503": tr.Failures503,
						"imported":     true,
					},
					at,
				)
				res.LifecycleEventsAdded++
			}
		}
	}

	return res, nil
}

func normalizeLegacyMatchMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "number":
		return MonitorMatchNumber
	case "exact":
		return MonitorMatchExact
	case "regex":
		return MonitorMatchRegex
	default:
		return MonitorMatchContains
	}
}

func mapLegacyChannelCode(code string) string {
	switch strings.TrimSpace(code) {
	case "0", "normal":
		return AccountMonitorStatusNormal
	case "1", "mild", "review", "mild_degraded":
		return AccountMonitorStatusMildDegraded
	case "2", "degraded", "down", "cooldown":
		return AccountMonitorStatusDegraded
	default:
		return ""
	}
}

func mapLegacyPhaseOrChannel(phase, channel string) string {
	if mapped := mapLegacyChannelCode(channel); mapped != "" {
		return mapped
	}
	switch strings.ToLower(strings.TrimSpace(phase)) {
	case "review", "observe", "mild":
		return AccountMonitorStatusMildDegraded
	case "cooldown", "retest", "degraded":
		return AccountMonitorStatusDegraded
	case "normal":
		return AccountMonitorStatusNormal
	default:
		return ""
	}
}

func summarizeLegacyTimeline(runs []legacyTimelineRun, ignoreHours int) (streakStart *time.Time, lastDegraded *time.Time, currentStatus string) {
	if len(runs) == 0 {
		return nil, nil, ""
	}
	ignoreDur := time.Duration(ignoreHours) * time.Hour
	// Find latest degraded timestamp and current state.
	for i := len(runs) - 1; i >= 0; i-- {
		r := runs[i]
		if r.State == "degraded" && lastDegraded == nil {
			t := r.Last.UTC()
			if t.IsZero() {
				t = r.Start.UTC()
			}
			if !t.IsZero() {
				lastDegraded = &t
			}
		}
	}
	last := runs[len(runs)-1]
	if last.State == "degraded" {
		currentStatus = AccountMonitorStatusDegraded
	} else if last.State == "normal" {
		currentStatus = AccountMonitorStatusNormal
	}

	// Walk backwards to find unbroken normal streak ignoring short degraded blips.
	var earliest time.Time
	for i := len(runs) - 1; i >= 0; i-- {
		r := runs[i]
		if r.State == "degraded" {
			dur := r.Last.Sub(r.Start)
			if dur >= ignoreDur && ignoreDur > 0 {
				break
			}
			if ignoreDur == 0 {
				break
			}
		}
		if !r.Start.IsZero() {
			earliest = r.Start.UTC()
		}
	}
	if !earliest.IsZero() && currentStatus == AccountMonitorStatusNormal {
		streakStart = &earliest
	}
	return streakStart, lastDegraded, currentStatus
}

func buildImportedRuns(accountID int64, rounds []legacySyncRound, history []legacyProbeResult) []AccountMonitorRun {
	if len(rounds) == 0 {
		return clusterLegacyHistoryToRuns(accountID, history)
	}
	// Match history items within +/- 2 minutes to each round.
	usedHist := make([]bool, len(history))
	out := make([]AccountMonitorRun, 0, len(rounds))
	for _, rd := range rounds {
		resCode := MonitorRoundNormal
		switch strings.ToLower(strings.TrimSpace(rd.Result)) {
		case "degraded":
			resCode = MonitorRoundDegraded
		case "wobble":
			resCode = MonitorRoundWobble
		case "error":
			resCode = MonitorRoundError
		}
		run := AccountMonitorRun{
			AccountID:       accountID,
			TriggerSource:   "legacy_import",
			RoundResult:     resCode,
			QuestionResults: []AccountMonitorQuestionResult{},
			CreatedAt:       rd.At.UTC(),
		}
		var totalDur int64
		for i, h := range history {
			if usedHist[i] {
				continue
			}
			diff := h.At.Sub(rd.At)
			if diff < 0 {
				diff = -diff
			}
			if diff <= 2*time.Minute {
				usedHist[i] = true
				if run.Model == "" {
					run.Model = h.Model
				}
				if h.HTTPStatus > 0 {
					run.HTTPStatus = h.HTTPStatus
				}
				totalDur += h.DurationMS
				run.QuestionResults = append(run.QuestionResults, AccountMonitorQuestionResult{
					QuestionName:    "旧插件题目",
					Role:            MonitorRoleJudge,
					Passed:          h.Status == "pass",
					AnswerText:      h.Answer,
					HTTPStatus:      h.HTTPStatus,
					DurationMs:      int(h.DurationMS),
					Error:           h.Message,
					ResponsePreview: h.ResponsePreview,
				})
			}
		}
		run.DurationMs = int(totalDur)
		out = append(out, run)
	}
	return out
}

func clusterLegacyHistoryToRuns(accountID int64, history []legacyProbeResult) []AccountMonitorRun {
	if len(history) == 0 {
		return nil
	}
	sorted := append([]legacyProbeResult(nil), history...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].At.Before(sorted[j].At) })

	var out []AccountMonitorRun
	for _, h := range sorted {
		qr := AccountMonitorQuestionResult{
			QuestionName:    "旧插件题目",
			Role:            MonitorRoleJudge,
			Passed:          h.Status == "pass",
			AnswerText:      h.Answer,
			HTTPStatus:      h.HTTPStatus,
			DurationMs:      int(h.DurationMS),
			Error:           h.Message,
			ResponsePreview: h.ResponsePreview,
		}
		if len(out) > 0 && h.At.Sub(out[len(out)-1].CreatedAt) <= 90*time.Second {
			cur := &out[len(out)-1]
			cur.QuestionResults = append(cur.QuestionResults, qr)
			cur.DurationMs += int(h.DurationMS)
			if h.HTTPStatus > 0 {
				cur.HTTPStatus = h.HTTPStatus
			}
			if h.Status == "wrong" {
				cur.RoundResult = MonitorRoundDegraded
			} else if h.Status == "error" && cur.RoundResult != MonitorRoundDegraded {
				cur.RoundResult = MonitorRoundError
			}
			continue
		}
		rr := MonitorRoundNormal
		if h.Status == "wrong" {
			rr = MonitorRoundDegraded
		} else if h.Status == "error" {
			rr = MonitorRoundError
		}
		out = append(out, AccountMonitorRun{
			AccountID:       accountID,
			TriggerSource:   "legacy_import",
			Model:           h.Model,
			RoundResult:     rr,
			DurationMs:      int(h.DurationMS),
			HTTPStatus:      h.HTTPStatus,
			ErrorMessage:    h.Message,
			QuestionResults: []AccountMonitorQuestionResult{qr},
			CreatedAt:       h.At.UTC(),
		})
	}
	return out
}
