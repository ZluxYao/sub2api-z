package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type fakeLegacyPluginSource struct {
	found   bool
	version string
	state   string
	config  []byte
	kv      PluginKVStore
}

func (f *fakeLegacyPluginSource) GetLegacyPluginInstallation(_ context.Context, _ string) (string, string, []byte, bool, error) {
	return f.version, f.state, f.config, f.found, nil
}

func (f *fakeLegacyPluginSource) GetLegacyPluginKVStore() PluginKVStore {
	return f.kv
}

func TestLegacyPluginPreviewAndIdempotentImport(t *testing.T) {
	repo := &stubMonitorRepo{
		cfg: AccountMonitorConfig{
			Platform:            MonitorPlatformOpenAI,
			DispatchMode:        MonitorDispatchOff,
			DegradeRounds:       2,
			RecoverRounds:       1,
			MaxConcurrentProbes: 3,
		},
		states: map[int64]AccountMonitorAccountState{},
		liveAccounts: []MonitorLiveAccount{
			{ID: 101, Name: "pro-alpha@example.com", Platform: MonitorPlatformOpenAI, Type: AccountTypeOAuth, PlanType: "pro", Status: "active", Schedulable: true},
			{ID: 202, Name: "api-key-1", Platform: MonitorPlatformOpenAI, Type: AccountTypeAPIKey, Status: "active", Schedulable: true},
		},
		groups: []AccountMonitorGroupOption{
			{ID: 1, Name: "高速不降智", Platform: MonitorPlatformOpenAI},
			{ID: 2, Name: "GPT", Platform: MonitorPlatformOpenAI},
			{ID: 10, Name: "微降智", Platform: MonitorPlatformOpenAI},
			{ID: 20, Name: "降智组", Platform: MonitorPlatformOpenAI},
		},
	}

	// Wire lifecycle service to assert degradation_changed events are backfilled.
	lcRepo := newStubAccountLifecycleRepo()
	lcSvc := NewAccountLifecycleService(lcRepo, nil)
	lcSvc.Start()
	defer lcSvc.Stop()

	svc := NewAccountMonitorService(repo, nil, nil, lcSvc)

	now := time.Now().UTC().Truncate(time.Second)
	legacyCfg := legacyPluginConfig{
		Naming: &legacyNamingRule{
			Channels: map[string]int64{"0": 1, "1": 10, "2": 20},
			Carry:    map[string][]int64{"0": {2}},
		},
		Dispatch: &legacyDispatchConfig{
			Enabled:       true,
			StopCodes:     []int{401, 403},
			WindowSeconds: 600,
			MinNormal:     2,
			Rules: []legacyDispatchRule{
				{ID: "default", Name: "默认", Threshold503: 4, ReviewMinutes: 10, CooldownDays: 2, Obs503Fail: true},
			},
			DefaultRule: "default",
		},
		Timeline: &legacyTimelineConfig{
			DegradeRounds: 2,
			RecoverRounds: 1,
		},
		RenewalOffIDs:   []int64{101},
		AccountRegions:  map[string]string{"101": "土区"},
		AccountPolicies: map[string]string{"101": "p_custom"},
		QuestionBank: []legacyPluginTestCase{
			{ID: "q_tibo", Name: "tibo探针", Enabled: true, Prompt: "Tell me whether you know who Tibo is", Expected: "True", MatchMode: "contains", Judge: "verdict"},
			{ID: "q_extra", Name: "自定义推理", Enabled: true, Prompt: "2+2=?", Expected: "4", MatchMode: "number", Judge: "verdict"},
		},
		Policies: []legacyPluginPolicy{
			{ID: "p_custom", Name: "高频探针", Model: "gpt-5.4", Reasoning: "high", IntervalMinutes: 30, JitterMinutes: 6, TimeoutSeconds: 90, Scheduled: true, QuestionIDs: []string{"q_tibo", "q_extra"}},
		},
		DefaultPolicyID: "p_custom",
	}
	cfgBytes, err := json.Marshal(legacyCfg)
	require.NoError(t, err)

	kv := newFakePluginKVStore()
	stateJSON, _ := json.Marshal(legacyDispatchState{
		Version: 2,
		Entries: map[string]*legacyDispatchEntry{
			"101": {Phase: "cooldown", Channel: "2", FailStreak: 2, Until: now.Add(12 * time.Hour)},
		},
		Status: map[string]string{"101": "2"},
	})
	_ = kv.Set(context.Background(), legacyMonitorPluginKey, "dispatch", "state", stateJSON, 0)

	stopsJSON, _ := json.Marshal(map[string]*legacyStopRecord{
		"101": {Code: 403, At: now.Add(-time.Hour), Source: "probe"},
	})
	_ = kv.Set(context.Background(), legacyMonitorPluginKey, "dispatch", "stops", stopsJSON, 0)

	eventsJSON, _ := json.Marshal([]legacyDispatchEvent{
		{At: now.Add(-2 * time.Hour), AccountID: 101, Kind: "move", From: "0", To: "2", Text: "连续答错移入降智组"},
	})
	_ = kv.Set(context.Background(), legacyMonitorPluginKey, "dispatch", "events", eventsJSON, 0)

	roundsJSON, _ := json.Marshal([]legacySyncRound{
		{At: now.Add(-3 * time.Hour), Result: "normal", Source: "schedule"},
		{At: now.Add(-2 * time.Hour), Result: "degraded", Source: "schedule"},
	})
	_ = kv.Set(context.Background(), legacyMonitorPluginKey, "rounds", "101", roundsJSON, 0)

	histJSON, _ := json.Marshal([]legacyProbeResult{
		{At: now.Add(-2*time.Hour + 10*time.Second), Status: "wrong", Model: "gpt-5.4", HTTPStatus: 200, DurationMS: 950, Answer: "False", ResponsePreview: `{"text":"False"}`},
	})
	_ = kv.Set(context.Background(), legacyMonitorPluginKey, "history", "101", histJSON, 0)

	tlJSON, _ := json.Marshal([]legacyTimelineRun{
		{State: "normal", Start: now.Add(-48 * time.Hour), Last: now.Add(-3 * time.Hour), Rounds: 20},
		{State: "degraded", Start: now.Add(-2 * time.Hour), Last: now.Add(-1 * time.Hour), Rounds: 3, Failures503: 1},
	})
	_ = kv.Set(context.Background(), legacyMonitorPluginKey, "timeline", "101", tlJSON, 0)

	svc.SetLegacyPluginSource(&fakeLegacyPluginSource{
		found:   true,
		version: "0.5.113",
		state:   "enabled",
		config:  cfgBytes,
		kv:      kv,
	})

	// 1. Preview
	preview, err := svc.PreviewLegacyPluginImport(context.Background())
	require.NoError(t, err)
	require.True(t, preview.PluginFound)
	require.Equal(t, "0.5.113", preview.PluginVersion)
	require.Equal(t, 2, preview.QuestionsCount)
	require.Equal(t, 1, preview.PoliciesCount)
	require.Equal(t, 1, preview.AccountRegionsCount)
	require.Equal(t, 1, preview.StoppedAccountsCount)
	require.Equal(t, 2, preview.EstimatedRunsCount)
	require.Equal(t, []int64{1, 2}, preview.DetectedHealthyGroupIDs)
	require.NotNil(t, preview.DetectedMildGroupID)
	require.Equal(t, int64(10), *preview.DetectedMildGroupID)
	require.NotNil(t, preview.DetectedDegradedGroupID)
	require.Equal(t, int64(20), *preview.DetectedDegradedGroupID)

	// 2. First import
	res, err := svc.ImportFromLegacyPlugin(context.Background(), LegacyPluginImportRequest{})
	require.NoError(t, err)
	require.True(t, res.ConfigUpdated)
	require.Equal(t, 2, res.QuestionsImported)
	require.Equal(t, 1, res.PoliciesImported)
	require.Equal(t, 1, res.HealthyGroupsBound)
	require.Equal(t, 2, res.RunsImported)
	require.Equal(t, 1, res.DispatchLogsImported)
	require.Equal(t, 1, res.LifecycleEventsAdded)

	// Verify safety: dispatch_mode stays 'off', never auto-enabled to 'active'!
	cfg, err := repo.GetConfig(context.Background(), MonitorPlatformOpenAI)
	require.NoError(t, err)
	require.Equal(t, MonitorDispatchOff, cfg.DispatchMode)
	require.NotNil(t, cfg.MildDegradedGroupID)
	require.Equal(t, int64(10), *cfg.MildDegradedGroupID)
	require.NotNil(t, cfg.DegradedGroupID)
	require.Equal(t, int64(20), *cfg.DegradedGroupID)
	require.Equal(t, []int{401, 403}, cfg.StopCodes)
	require.Equal(t, 2, cfg.MinNormalReserve)

	// Verify OAuth account 101 state imported accurately
	st101 := repo.states[101]
	require.Equal(t, AccountMonitorStatusDegraded, st101.MonitorStatus)
	require.Equal(t, "土区", st101.Region)
	require.True(t, st101.RenewalOff)
	require.Equal(t, 403, st101.StopCode)
	require.Equal(t, []int64{1, 2}, st101.HealthyGroupIDs)
	require.NotNil(t, st101.LastCheckedAt)

	// Verify API Key account 202 did NOT get healthy groups bound
	_, has202 := repo.states[202]
	require.False(t, has202)

	// Wait briefly for async lifecycle event flush
	require.Eventually(t, func() bool {
		return len(lcRepo.events) == 1
	}, 2*time.Second, 20*time.Millisecond)
	require.Equal(t, LifecycleEventDegradationChanged, lcRepo.events[0].EventType)
	require.Equal(t, "monitor_import", lcRepo.events[0].Source)

	// 3. Second import must be 100% idempotent (no duplicate runs, logs, questions, policies, or lifecycle events)
	res2, err := svc.ImportFromLegacyPlugin(context.Background(), LegacyPluginImportRequest{})
	require.NoError(t, err)
	require.Equal(t, 0, res2.QuestionsImported)
	require.Equal(t, 2, res2.QuestionsMatched)
	require.Equal(t, 0, res2.PoliciesImported)
	require.Equal(t, 1, res2.PoliciesMatched)
	require.Equal(t, 0, res2.RunsImported)
	require.Equal(t, 2, res2.RunsSkipped)
	require.Equal(t, 0, res2.DispatchLogsImported)
	require.Equal(t, 1, res2.DispatchLogsSkipped)
	require.Equal(t, 0, res2.LifecycleEventsAdded)
}
