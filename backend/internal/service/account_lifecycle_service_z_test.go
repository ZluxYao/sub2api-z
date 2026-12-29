package service

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/stretchr/testify/require"
)

type stubAccountLifecycleRepo struct {
	mu                 sync.Mutex
	syncState          map[string]string
	profilesSynced     int
	rollupCalls        int
	lastPreserveHigher bool
	snapshots          []struct {
		accountID int64
		archived  bool
		reason    string
	}
	events    []*AccountLifecycleEvent
	recent403 int64
	recent401 int64
	detail    *AccountLifecycleDetailResponse
	listResp  *AccountLifecycleListResponse
}

func newStubAccountLifecycleRepo() *stubAccountLifecycleRepo {
	return &stubAccountLifecycleRepo{
		syncState: map[string]string{},
	}
}

func (r *stubAccountLifecycleRepo) SyncProfilesFromAccounts(context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.profilesSynced++
	return nil
}

func (r *stubAccountLifecycleRepo) RollupDailyStats(_ context.Context, _ *time.Time, preserveHigher bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rollupCalls++
	r.lastPreserveHigher = preserveHigher
	return nil
}

func (r *stubAccountLifecycleRepo) GetSyncState(_ context.Context, key string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.syncState[key], nil
}

func (r *stubAccountLifecycleRepo) SetSyncState(_ context.Context, key, value string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.syncState[key] = value
	return nil
}

func (r *stubAccountLifecycleRepo) CaptureAccountSnapshot(_ context.Context, accountID int64, markArchived bool, inferredReason string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.snapshots = append(r.snapshots, struct {
		accountID int64
		archived  bool
		reason    string
	}{accountID: accountID, archived: markArchived, reason: inferredReason})
	return nil
}

func (r *stubAccountLifecycleRepo) InsertEvent(_ context.Context, event *AccountLifecycleEvent) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, event)
	return nil
}

func (r *stubAccountLifecycleRepo) ListAccounts(_ context.Context, _ AccountLifecycleListFilter) (*AccountLifecycleListResponse, error) {
	if r.listResp != nil {
		return r.listResp, nil
	}
	return &AccountLifecycleListResponse{Items: []AccountLifecycleListItem{}}, nil
}

func (r *stubAccountLifecycleRepo) GetDetail(_ context.Context, accountID int64, rangeKey string, _, _ *time.Time, _ int) (*AccountLifecycleDetailResponse, error) {
	if r.detail != nil {
		return r.detail, nil
	}
	return &AccountLifecycleDetailResponse{
		Profile: AccountLifecycleProfile{AccountID: accountID},
		Range:   rangeKey,
	}, nil
}

func (r *stubAccountLifecycleRepo) ListEvents(_ context.Context, accountID int64, eventType string, _, _ int) ([]AccountLifecycleEvent, int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]AccountLifecycleEvent, 0, len(r.events))
	for _, ev := range r.events {
		if accountID > 0 && ev.AccountID != accountID {
			continue
		}
		if eventType != "" && ev.EventType != eventType {
			continue
		}
		out = append(out, *ev)
	}
	return out, int64(len(out)), nil
}

func (r *stubAccountLifecycleRepo) UpdateProfile(_ context.Context, accountID int64, input *UpdateAccountLifecycleProfileInput) (*AccountLifecycleProfile, error) {
	p := &AccountLifecycleProfile{AccountID: accountID}
	if input.ArchiveReason != nil {
		p.ArchiveReason = *input.ArchiveReason
	}
	if input.ReviewNotes != nil {
		p.ReviewNotes = *input.ReviewNotes
	}
	if input.UpdatePlanHistory {
		p.PlanHistory = append([]AccountLifecyclePlanStage(nil), input.PlanHistory...)
	}
	return p, nil
}

func (r *stubAccountLifecycleRepo) SyncDegradationTimeline(_ context.Context, _ int64, _ []AccountLifecycleDegradationSegment) error {
	return nil
}

func (r *stubAccountLifecycleRepo) GetRecentAccountErrorCounts(_ context.Context, _ int64, _ time.Time) (int64, int64, error) {
	return r.recent403, r.recent401, nil
}

func (r *stubAccountLifecycleRepo) GetWeComDailyReportData(_ context.Context, reportDate time.Time, expiringDays, upgradeStreakDays int) (*WeComDailyReportData, error) {
	eff := 99.35
	tot := 99.16
	cache := 93.4
	return &WeComDailyReportData{
		ReportDate:             reportDate.Format("2006-01-02"),
		TodayDate:              reportDate.AddDate(0, 0, 1).Format("2006-01-02"),
		StandardCost:           1842.5,
		UserCost:               1842.5,
		TodayStandardCost:      965.25,
		TodayUserCost:          965.25,
		TotalTokens:            2_650_000_000,
		CacheHitRate:           &cache,
		SuccessRequests:        28210,
		ErrorTotal:             240,
		Error503:               120,
		Error5xx:               60,
		Error429:               55,
		Error403:               2,
		Error401:               3,
		Non429Errors:           185,
		TotalAttempts:          28450,
		EffectiveSuccessRate:   &eff,
		TotalSuccessRate:       &tot,
		PaidActiveTotal:        83,
		PlanCounts:             map[string]int64{"pro500": 12, "pro200": 28, "plus": 43},
		NormalCount:            29,
		MildCount:              2,
		DegradedCount:          52,
		ProTotalCount:          40,
		ProNormalCount:         18,
		ProDegradedCount:       22,
		PlusTotalCount:         43,
		PlusNormalCount:        11,
		PlusDegradedCount:      32,
		YesterdayNewDegraded:   3,
		YesterdayRecovered:     5,
		YesterdayExpiredToFree: 1,
		ExpiringDays:           expiringDays,
		ExpiringCount:          2,
		ExpiringPlanCounts:     map[string]int64{"pro200": 1, "plus": 1},
		ExpiringTop:            []WeComDailyReportAccountBrief{{AccountID: 1, AccountName: "04 plus exp@example.com", Detail: "12-24"}},
		UpgradeStreakDays:      upgradeStreakDays,
		UpgradeCount:           3,
		UpgradeTop:             []WeComDailyReportAccountBrief{{AccountID: 2, AccountName: "04 plus up@example.com", Detail: "12天"}},
		TopErrorReasons: []WeComDailyReportErrorReason{
			{StatusCode: 502, Summary: "上游网关异常（Bad Gateway）", Count: 120, SharePct: 50.0},
			{StatusCode: 503, Summary: "上游服务过载 / 暂不可用", Count: 60, SharePct: 25.0},
			{StatusCode: 429, Summary: "触发限流 / 额度受限", Count: 55, SharePct: 22.9},
		},
	}, nil
}

func (r *stubAccountLifecycleRepo) GetPanoramaData(_ context.Context, days int) (*AccountLifecyclePanoramaData, error) {
	now := time.Now().UTC()
	return BuildPanoramaData([]AccountLifecyclePanoramaAccount{
		{
			AccountID:     1,
			AccountName:   "01 pro500 a@example.com",
			PlanType:      "pro500",
			Region:        "美区",
			MonitorStatus: AccountMonitorStatusNormal,
			Segments: []AccountLifecycleDegradationSegment{
				{State: "normal", Start: now.AddDate(0, 0, -25), Last: now, Rounds: 40},
			},
		},
		{
			AccountID:     2,
			AccountName:   "04 plus b@example.com",
			PlanType:      "plus",
			Region:        "智利",
			MonitorStatus: AccountMonitorStatusDegraded,
			Segments: []AccountLifecycleDegradationSegment{
				{State: "normal", Start: now.AddDate(0, 0, -20), Last: now.AddDate(0, 0, -4), Rounds: 30},
				{State: "degraded", Start: now.AddDate(0, 0, -4), Last: now, Rounds: 12},
			},
		},
		{
			AccountID:     3,
			AccountName:   "54 free c@example.com",
			PlanType:      "free",
			Region:        "菲区",
			MonitorStatus: AccountMonitorStatusDegraded,
			Segments: []AccountLifecycleDegradationSegment{
				{State: "degraded", Start: now.AddDate(0, 0, -10), Last: now, Rounds: 8},
			},
		},
	}, nil, days, now), nil
}

func (r *stubAccountLifecycleRepo) ExportMigrationAccounts(_ context.Context, filter LifecycleMigrationExportFilter) ([]LifecycleMigratedAccount, error) {
	email1 := "active@example.com"
	email2 := "archived@example.com"
	plan1 := "pro200"
	plan2 := "plus"
	all := []LifecycleMigratedAccount{
		{
			LegacyID:            "10",
			Email:               &email1,
			AccountName:         "0-2-pro200-active",
			Platform:            PlatformOpenAI,
			CurrentPlan:         &plan1,
			Stage:               LifecycleStageActive,
			MonthlyCostCurrency: "CNY",
			PlanHistory:         []LifecycleMigrationPlanStep{},
			Segments:            []LifecycleMigrationSegment{},
			MigratedUSD:         120.5,
			MigratedTokens:      1500000,
			MigratedRequests:    42,
			TimelineRuns:        []any{},
			Bars:                map[string][]any{},
			BarNames:            map[string]string{},
			Events:              []LifecycleMigrationEvent{},
		},
		{
			LegacyID:            "11",
			Email:               &email2,
			AccountName:         "2-4-plus-archived",
			Platform:            PlatformOpenAI,
			CurrentPlan:         &plan2,
			Stage:               LifecycleStageArchived,
			ArchiveReason:       ArchiveReasonManual,
			MonthlyCostCurrency: "CNY",
			PlanHistory:         []LifecycleMigrationPlanStep{},
			Segments:            []LifecycleMigrationSegment{},
			MigratedUSD:         48.25,
			MigratedTokens:      620000,
			MigratedRequests:    18,
			TimelineRuns:        []any{},
			Bars:                map[string][]any{},
			BarNames:            map[string]string{},
			Events:              []LifecycleMigrationEvent{},
		},
	}
	out := make([]LifecycleMigratedAccount, 0, len(all))
	for _, a := range all {
		if filter.Scope == LifecycleStageActive && a.Stage != LifecycleStageActive {
			continue
		}
		if filter.Scope == LifecycleStageArchived && a.Stage != LifecycleStageArchived {
			continue
		}
		out = append(out, a)
	}
	return out, nil
}

func TestAccountLifecycleExportMigrationBundle(t *testing.T) {
	svc := NewAccountLifecycleService(&stubAccountLifecycleRepo{}, nil)

	// Default / invalid scope falls back to all + openai
	allBundle, err := svc.ExportMigrationBundle(context.Background(), LifecycleMigrationExportFilter{Scope: "unknown"})
	require.NoError(t, err)
	require.Equal(t, LifecycleMigrationFormat, allBundle.Format)
	require.Equal(t, uint32(LifecycleMigrationVersion), allBundle.Version)
	require.Equal(t, LifecycleStageAll, allBundle.Scope)
	require.Equal(t, PlatformOpenAI, allBundle.Platform)
	require.Len(t, allBundle.Accounts, 2)

	// Active-only scope separates live accounts in sub2api from deleted/ended ones
	activeBundle, err := svc.ExportMigrationBundle(context.Background(), LifecycleMigrationExportFilter{Scope: LifecycleStageActive})
	require.NoError(t, err)
	require.Len(t, activeBundle.Accounts, 1)
	require.Equal(t, LifecycleStageActive, activeBundle.Accounts[0].Stage)

	// Archived-only scope returns deleted/ended accounts only
	archivedBundle, err := svc.ExportMigrationBundle(context.Background(), LifecycleMigrationExportFilter{Scope: LifecycleStageArchived})
	require.NoError(t, err)
	require.Len(t, archivedBundle.Accounts, 1)
	require.Equal(t, LifecycleStageArchived, archivedBundle.Accounts[0].Stage)
}

func TestComputeLifecycleDerivedMetrics(t *testing.T) {
	monthly := 20.0
	m := &AccountLifecycleMetrics{
		SuccessRequests:     90,
		ErrorTotal:          20,
		Error403:            2,
		Error429:            10,
		Error503:            8,
		InputTokens:         1000,
		OutputTokens:        500,
		CacheCreationTokens: 500,
		CacheReadTokens:     3500,
		StandardCost:        120,
		ActiveDays:          4,
	}
	ComputeLifecycleDerivedMetrics(m, 90000, 90, 27000, 90, &monthly)

	require.Equal(t, int64(5500), m.TotalTokens)
	require.Equal(t, int64(10), m.Non429Errors)
	require.Equal(t, int64(110), m.TotalAttempts)
	require.Equal(t, int64(100), m.EffectiveAttempts)
	require.NotNil(t, m.EffectiveSuccessRate)
	require.InDelta(t, 90.0, *m.EffectiveSuccessRate, 0.01)
	require.NotNil(t, m.TotalSuccessRate)
	require.InDelta(t, 81.82, *m.TotalSuccessRate, 0.01)
	require.NotNil(t, m.CacheHitRate)
	require.InDelta(t, 70.0, *m.CacheHitRate, 0.01)
	require.InDelta(t, 1000.0, m.AvgDurationMs, 0.01)
	require.InDelta(t, 300.0, m.AvgFirstTokenMs, 0.01)
	require.InDelta(t, 30.0, m.DailyAvgStandardCost, 0.01)
	require.NotNil(t, m.ROIMultiple)
	require.InDelta(t, 6.0, *m.ROIMultiple, 0.01)
}

func TestInferAccountArchiveReasonAndEmailPlanExtraction(t *testing.T) {
	now := time.Now().UTC()
	expired := now.Add(-time.Hour)

	require.Equal(t, ArchiveReasonExpired, InferAccountArchiveReason(&Account{ExpiresAt: &expired}, 0, 0, now))
	require.Equal(t, ArchiveReasonBanned403, InferAccountArchiveReason(&Account{ErrorMessage: "Access forbidden (403): account suspended"}, 0, 0, now))
	require.Equal(t, ArchiveReasonAuthInvalid, InferAccountArchiveReason(&Account{ErrorMessage: "invalid_grant refresh_token revoked"}, 0, 0, now))
	require.Equal(t, ArchiveReasonBanned403, InferAccountArchiveReason(&Account{}, 3, 0, now))
	require.Equal(t, ArchiveReasonAuthInvalid, InferAccountArchiveReason(&Account{}, 0, 2, now))
	require.Equal(t, ArchiveReasonManual, InferAccountArchiveReason(&Account{}, 0, 0, now))

	acc := &Account{
		Name:  "0-plus-Alice.Test@Example.com",
		Type:  AccountTypeOAuth,
		Extra: map[string]any{"chatgpt_plan_type": "Plus"},
	}
	require.Equal(t, "alice.test@example.com", ExtractAccountLifecycleEmail(acc))
	require.Equal(t, "plus", ExtractAccountLifecyclePlan(acc))

	hyphenAcc := &Account{Name: "alice-smith@example.com"}
	require.Equal(t, "alice-smith@example.com", ExtractAccountLifecycleEmail(hyphenAcc))
}

func TestAccountLifecycleServiceSyncAndPreDeleteSnapshot(t *testing.T) {
	repo := newStubAccountLifecycleRepo()
	repo.recent403 = 2
	svc := NewAccountLifecycleService(repo, nil)
	svc.Start()
	defer svc.Stop()

	res, err := svc.Sync(context.Background(), true)
	require.NoError(t, err)
	require.True(t, res.FullBackfill)
	require.True(t, repo.lastPreserveHigher)
	require.Equal(t, 1, repo.profilesSynced)
	require.NotEmpty(t, repo.syncState["backfill_v1_done"])

	svc.OnBeforeAccountDelete(context.Background(), &Account{
		ID:     42,
		Status: StatusError,
	})
	svc.Stop() // flushes queued events

	repo.mu.Lock()
	defer repo.mu.Unlock()
	require.Len(t, repo.snapshots, 1)
	require.Equal(t, int64(42), repo.snapshots[0].accountID)
	require.True(t, repo.snapshots[0].archived)
	require.Equal(t, ArchiveReasonBanned403, repo.snapshots[0].reason)
	require.NotEmpty(t, repo.events)
	require.Equal(t, LifecycleEventArchived, repo.events[0].EventType)
}

func TestAccountLifecycleServiceUpdateProfileValidation(t *testing.T) {
	repo := newStubAccountLifecycleRepo()
	svc := NewAccountLifecycleService(repo, nil)

	badReason := "invalid_reason"
	_, err := svc.UpdateProfile(context.Background(), 10, &UpdateAccountLifecycleProfileInput{
		ArchiveReason: &badReason,
	})
	require.Error(t, err)

	negCost := -5.0
	_, err = svc.UpdateProfile(context.Background(), 10, &UpdateAccountLifecycleProfileInput{
		MonthlyCost: &negCost,
	})
	require.Error(t, err)

	goodReason := ArchiveReasonDegraded
	notes := "repeated 503 degradation"
	profile, err := svc.UpdateProfile(context.Background(), 10, &UpdateAccountLifecycleProfileInput{
		ArchiveReason: &goodReason,
		ReviewNotes:   &notes,
	})
	require.NoError(t, err)
	require.Equal(t, ArchiveReasonDegraded, profile.ArchiveReason)
	require.Equal(t, notes, profile.ReviewNotes)
}

func TestExtractAccountLifecyclePlanAndTimelineStats(t *testing.T) {
	acc1 := &Account{
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Name:        "21 pro500 test@example.com",
		Credentials: map[string]any{"plan_type": "promax"},
	}
	require.Equal(t, "pro500", ExtractAccountLifecyclePlan(acc1))

	acc2 := &Account{
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Name:        "02 pro200 test@example.com",
		Credentials: map[string]any{"plan_type": "chatgpt_pro"},
	}
	require.Equal(t, "pro200", ExtractAccountLifecyclePlan(acc2))

	acc3 := &Account{
		Platform: PlatformOpenAI,
		Type:     AccountTypeOAuth,
		Name:     "04 plus test@example.com",
	}
	require.Equal(t, "plus", ExtractAccountLifecyclePlan(acc3))

	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	t1 := t0.Add(72 * time.Hour)
	t2 := t1.Add(24 * time.Hour)
	now := t2.Add(24 * time.Hour)
	summary := &AccountLifecycleDegradationSummary{MonitorStatus: AccountMonitorStatusNormal}
	HydrateDegradationTimelineStats(summary, []AccountLifecycleDegradationSegment{
		{State: "normal", Start: t0, End: &t1, Last: t1, Rounds: 20},
		{State: "degraded", Start: t1, End: &t2, Last: t2, Rounds: 8},
		{State: "normal", Start: t2, Last: now, Rounds: 10},
	}, nil, now)
	require.Equal(t, int64(96*3600), summary.TotalNormalSeconds)
	require.Equal(t, int64(24*3600), summary.TotalDegradedSeconds)
	require.Equal(t, 2, summary.StateTransitions)
	require.NotNil(t, summary.NormalTimeRatio)
	require.Equal(t, 80.0, *summary.NormalTimeRatio)

	stages, err := NormalizeLifecyclePlanHistory([]AccountLifecyclePlanStage{
		{Plan: "chatgpt_pro", At: t2},
		{Plan: "Free", At: t0},
		{Plan: "Plus", At: t1},
	})
	require.NoError(t, err)
	require.Len(t, stages, 3)
	require.Equal(t, "free", stages[0].Plan)
	require.Equal(t, "plus", stages[1].Plan)
	require.Equal(t, "pro200", stages[2].Plan)
}

func TestMergeShortDegradationSegmentsAndExpiredRename(t *testing.T) {
	// 1. 1-hour jitter merging collapses short interior flickers into neighboring dominant phases.
	base := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	mk := func(state string, startOff, endOff time.Duration, rounds int) AccountLifecycleDegradationSegment {
		s := base.Add(startOff)
		var ePtr *time.Time
		last := base.Add(endOff)
		if endOff > startOff {
			e := base.Add(endOff)
			ePtr = &e
		}
		return AccountLifecycleDegradationSegment{State: state, Start: s, End: ePtr, Last: last, Rounds: rounds}
	}
	now := base.Add(14 * 24 * time.Hour)
	raw := []AccountLifecycleDegradationSegment{
		mk("normal", 0, 19*time.Hour, 26),
		mk("degraded", 19*time.Hour, 136*time.Hour, 3),
		mk("normal", 136*time.Hour, 136*time.Hour+6*time.Minute, 1), // 6m flicker -> absorbed into degraded
		mk("degraded", 136*time.Hour+6*time.Minute, 217*time.Hour, 23),
		mk("normal", 217*time.Hour, 250*time.Hour, 51),
		mk("degraded", 250*time.Hour, 250*time.Hour+5*time.Minute, 1), // 5m flicker -> absorbed into normal
		mk("normal", 250*time.Hour+5*time.Minute, 300*time.Hour, 30),
		{State: "degraded", Start: base.Add(300 * time.Hour), Last: now, Rounds: 40},
	}
	merged := MergeShortDegradationSegments(raw, time.Hour, nil, now)
	require.Len(t, merged, 4)
	require.Equal(t, "normal", merged[0].State)
	require.Equal(t, "degraded", merged[1].State)
	require.Equal(t, 1, merged[1].AbsorbedJitters)
	require.Equal(t, "normal", merged[2].State)
	require.Equal(t, 1, merged[2].AbsorbedJitters)
	require.Equal(t, "degraded", merged[3].State)

	// 2. Expired leading digit -> 5 rename rule.
	r1, ok1 := RenameExpiredAccountLeadingFive("04 plus user@example.com")
	require.True(t, ok1)
	require.Equal(t, "54 plus user@example.com", r1)

	r2, ok2 := RenameExpiredAccountLeadingFive("22 pro200 user@example.com")
	require.True(t, ok2)
	require.Equal(t, "52 pro200 user@example.com", r2)

	r3, ok3 := RenameExpiredAccountLeadingFive("54 plus user@example.com")
	require.False(t, ok3)
	require.Equal(t, "54 plus user@example.com", r3)

	_, ok4 := RenameExpiredAccountLeadingFive("custom-account")
	require.False(t, ok4)

	// 3. Expired OpenAI OAuth effective plan resolves to "free".
	past := now.Add(-2 * time.Hour)
	future := now.Add(48 * time.Hour)
	expiredAcc := &Account{
		Platform: PlatformOpenAI,
		Type:     AccountTypeOAuth,
		Name:     "04 plus user@example.com",
		Credentials: map[string]any{
			"plan_type":               "plus",
			"subscription_expires_at": past.Format(time.RFC3339),
		},
	}
	require.True(t, IsAccountSubscriptionExpired(expiredAcc, now))
	require.Equal(t, "free", EffectiveAccountLifecyclePlan(expiredAcc, now))

	activeAcc := &Account{
		Platform: PlatformOpenAI,
		Type:     AccountTypeOAuth,
		Name:     "02 pro200 user@example.com",
		Credentials: map[string]any{
			"plan_type":               "pro",
			"subscription_expires_at": future.Format(time.RFC3339),
		},
	}
	require.False(t, IsAccountSubscriptionExpired(activeAcc, now))
	require.Equal(t, "pro200", EffectiveAccountLifecyclePlan(activeAcc, now))

	// 4. Daily health & per-plan stage metrics.
	profile := &AccountLifecycleProfile{
		AccountID: 77,
		PlanType:  "pro200",
		CreatedAt: base,
		PlanHistory: []AccountLifecyclePlanStage{
			{Plan: "plus", At: base, Source: "manual"},
			{Plan: "pro200", At: base.Add(7 * 24 * time.Hour), Source: "auto"},
		},
	}
	deg := &AccountLifecycleDegradationSummary{}
	HydrateDegradationTimelineStats(deg, raw, nil, now)
	trend := []AccountLifecycleDailyPoint{
		{Date: base.Add(24 * time.Hour).Format("2006-01-02"), StandardCost: 35.5, TotalTokens: 1000, SuccessRequests: 10},
		{Date: base.Add(9 * 24 * time.Hour).Format("2006-01-02"), StandardCost: 210.0, TotalTokens: 5000, SuccessRequests: 50},
	}
	daily := BuildLifecycleDailyHealth(profile, deg, trend, now)
	require.NotEmpty(t, daily)
	stageMetrics := BuildLifecyclePlanStageMetrics(profile, deg, trend, now)
	require.Len(t, stageMetrics, 2)
	require.Equal(t, "plus", stageMetrics[0].Plan)
	require.Equal(t, 35.5, stageMetrics[0].StandardCost)
	require.Equal(t, "pro200", stageMetrics[1].Plan)
	require.Equal(t, 210.0, stageMetrics[1].StandardCost)
}

func TestWeComDailyReportConfigAndMarkdown(t *testing.T) {
	require.NoError(t, ValidateWeComWebhookURL("https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=12345678-abcd-efgh"))
	require.Error(t, ValidateWeComWebhookURL("http://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=abc"))
	require.Error(t, ValidateWeComWebhookURL("https://127.0.0.1/webhook"))
	require.Equal(t, "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=1234****efgh", MaskWeComWebhookURL("https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=12345678-abcd-efgh"))

	repo := newStubAccountLifecycleRepo()
	svc := NewAccountLifecycleService(repo, nil)

	// Enabling without webhook fails validation
	enabled := true
	_, err := svc.UpdateWeComDailyReportConfig(context.Background(), &UpdateWeComDailyReportInput{Enabled: &enabled})
	require.Error(t, err)

	// Saving valid config succeeds and returns masked URL + preview markdown + 7d quota + template presets
	svc.SetQuotaSummaryProvider(func(context.Context) *WeComPoolQuotaSummary {
		return &WeComPoolQuotaSummary{
			UseLimit:           true,
			MaxUnlimited:       6040,
			MaxLimited:         4734,
			RemainingUnlimited: 2026,
			RemainingLimited:   426,
			PricedCount:        28,
			NormalChannelTotal: 29,
		}
	})
	url := "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=12345678-abcd-efgh"
	sendTime := "09:30"
	view, err := svc.UpdateWeComDailyReportConfig(context.Background(), &UpdateWeComDailyReportInput{
		Enabled:    &enabled,
		WebhookURL: &url,
		SendTime:   &sendTime,
	})
	require.NoError(t, err)
	require.True(t, view.Enabled)
	require.True(t, view.HasWebhook)
	require.Equal(t, "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=1234****efgh", view.MaskedWebhookURL)
	require.Equal(t, "09:30", view.SendTime)
	require.Equal(t, wecomReportModeExecutive, view.ReportMode)
	require.NotEmpty(t, view.TemplateVars)
	require.NotEmpty(t, view.TemplatePresets)
	require.NotEmpty(t, view.AvailableVars)
	require.Contains(t, view.PreviewMarkdown, "Sub2API 昨日运营日报")
	require.Contains(t, view.PreviewMarkdown, "$1,842.50")
	require.Contains(t, view.PreviewMarkdown, "2.65B")
	require.Contains(t, view.PreviewMarkdown, "93.40%")
	require.Contains(t, view.PreviewMarkdown, "99.35%")
	require.Contains(t, view.PreviewMarkdown, "Pro 500: **12**")
	require.Contains(t, view.PreviewMarkdown, "$6,040")
	require.Contains(t, view.PreviewMarkdown, "$4,734")
	require.Contains(t, view.PreviewMarkdown, "$2,026")
	require.Contains(t, view.PreviewMarkdown, "$426")
	require.Contains(t, view.PreviewMarkdown, "3天内到期")
	require.Contains(t, view.PreviewMarkdown, "Pro 200: 1 · Plus: 1")
	require.Contains(t, view.PreviewMarkdown, "可升级 Plus（≥7天正常）")
	require.Contains(t, view.PreviewMarkdown, "主要报错（昨日 Top 3）")
	require.Contains(t, view.PreviewMarkdown, "`502` 上游网关异常（Bad Gateway）：**120** 次（50.0%）")
	// Leadership report MUST NOT leak raw account emails or account names
	require.NotContains(t, view.PreviewMarkdown, "@example.com")
	require.NotContains(t, view.PreviewMarkdown, "exp@example.com")
	require.NotContains(t, view.PreviewMarkdown, "err@example.com")

	// Standard brief preset renders concise Pro/Plus normal+degraded + today's output (no Free accounts)
	briefMode := wecomReportModeStandardBrief
	briefView, err := svc.UpdateWeComDailyReportConfig(context.Background(), &UpdateWeComDailyReportInput{
		ReportMode: &briefMode,
	})
	require.NoError(t, err)
	require.Equal(t, wecomReportModeStandardBrief, briefView.ReportMode)
	require.Contains(t, briefView.PreviewMarkdown, "Sub2API 规范日报")
	require.Contains(t, briefView.PreviewMarkdown, "Pro号：**40**（降智Pro号：<font color=\"warning\">22</font>）")
	require.Contains(t, briefView.PreviewMarkdown, "Plus号：**43**（降智Plus号：<font color=\"warning\">32</font>）")
	require.Contains(t, briefView.PreviewMarkdown, "今日产出：<font color=\"info\">**$965.25**</font>")
	require.NotContains(t, briefView.PreviewMarkdown, "Free")
	require.Equal(t, "40", briefView.TemplateVars["pro_total_count"])
	require.Equal(t, "43", briefView.TemplateVars["plus_total_count"])

	// Custom template mode renders user-defined template with live variables
	customMode := wecomReportModeCustom
	customTpl := "【自定义日报 {{today_date}}】Pro {{pro_normal_count}}({{pro_degraded_count}}) · Plus {{plus_normal_count}}({{plus_degraded_count}}) · 今日 {{today_standard_cost}} · 昨日 {{standard_cost}} · 剩余额度(按限) {{quota_remaining_limited}}"
	customView, err := svc.UpdateWeComDailyReportConfig(context.Background(), &UpdateWeComDailyReportInput{
		ReportMode:     &customMode,
		CustomTemplate: &customTpl,
	})
	require.NoError(t, err)
	require.Equal(t, wecomReportModeCustom, customView.ReportMode)
	require.Contains(t, customView.PreviewMarkdown, "Pro 18(22) · Plus 11(32) · 今日 $965.25 · 昨日 $1,842.50 · 剩余额度(按限) $426")

	// Sanitizer strips emails, JSON wrappers, and secret tokens cleanly
	require.Equal(t, "上游网关异常（Bad Gateway）", SanitizeWeComErrorReason(502, `<html>502 Bad Gateway</html>`, "", ""))
	require.NotContains(t, SanitizeWeComErrorReason(500, `{"error":{"message":"account user@secret.com failed req_1234567890"}}`, "", ""), "@secret.com")

	// Scheduler guard: saving after today's SendTime MUST NOT auto-send immediately!
	loc := timezone.Location()
	armedLate := time.Date(2026, 12, 22, 23, 55, 0, 0, loc).UTC()
	cfgLate := WeComDailyReportConfig{Enabled: true, WebhookURL: url, SendTime: "09:00", ArmedAt: &armedLate}
	require.False(t, shouldFireScheduledWeComReport(cfgLate, WeComDailyReportStatus{}, armedLate.Add(time.Minute)))
	// Even if armed at 09:00:30 for a 09:00 job, must NOT fire today
	armedJustAfter := time.Date(2026, 12, 22, 9, 0, 30, 0, loc).UTC()
	cfgJustAfter := WeComDailyReportConfig{Enabled: true, WebhookURL: url, SendTime: "09:00", ArmedAt: &armedJustAfter}
	require.False(t, shouldFireScheduledWeComReport(cfgJustAfter, WeComDailyReportStatus{}, armedJustAfter.Add(time.Minute)))
	// Tomorrow at 09:01 fires cleanly once, then deduped
	tomorrow0901 := time.Date(2026, 12, 23, 9, 1, 0, 0, loc).UTC()
	require.True(t, shouldFireScheduledWeComReport(cfgLate, WeComDailyReportStatus{}, tomorrow0901))
	require.False(t, shouldFireScheduledWeComReport(cfgLate, WeComDailyReportStatus{LastSentDate: "2026-12-23"}, tomorrow0901.Add(time.Minute)))
	// Hours after SendTime (>15m window) must NOT blast
	tomorrow1400 := time.Date(2026, 12, 23, 14, 0, 0, 0, loc).UTC()
	require.False(t, shouldFireScheduledWeComReport(cfgLate, WeComDailyReportStatus{}, tomorrow1400))

	// Embedded SIL OFL Noto Sans SC subset MUST load & render crisp Chinese PNG without any system font
	embFont, err := loadEmbeddedPanoramaCJKFont()
	require.NoError(t, err)
	require.NotNil(t, embFont)
	embPNG, err := renderPanoramaPNGWithFont(BuildPanoramaData([]AccountLifecyclePanoramaAccount{
		{
			AccountID: 1, AccountName: "01 pro500 a@example.com", PlanType: "pro500", Region: "美区", MonitorStatus: AccountMonitorStatusNormal,
			Segments: []AccountLifecycleDegradationSegment{{State: "normal", Start: armedLate.AddDate(0, 0, -20), Last: armedLate, Rounds: 20}},
		},
	}, []AccountLifecyclePanoramaDailyCost{{Date: "2026-12-21", Label: "12-21", StandardCost: 1200}}, 30, armedLate), embFont, true)
	require.NoError(t, err)
	require.Greater(t, len(embPNG), 4000)
	require.Equal(t, []byte{0x89, 0x50, 0x4e, 0x47}, embPNG[:4])
	if outDir := os.Getenv("PANORAMA_EMBEDDED_FONT_OUT"); outDir != "" {
		_ = os.WriteFile(filepath.Join(outDir, "panorama_embedded_cjk.png"), embPNG, 0o644)
	}
}

func TestBuildAndRenderPanoramaPNG(t *testing.T) {
	now := time.Date(2026, 12, 22, 14, 0, 0, 0, time.UTC)
	endT := func(d float64) *time.Time {
		x := now.Add(-time.Duration(d * float64(24*time.Hour)))
		return &x
	}
	tAgo := func(d float64) time.Time {
		return now.Add(-time.Duration(d * float64(24*time.Hour)))
	}
	accounts := []AccountLifecyclePanoramaAccount{
		{
			AccountID: 1, AccountName: "01 pro500 us1@example.com", PlanType: "pro500", Region: "美区", MonitorStatus: AccountMonitorStatusNormal,
			Segments: []AccountLifecycleDegradationSegment{{State: "normal", Start: tAgo(28), Last: now, Rounds: 80}},
		},
		{
			AccountID: 2, AccountName: "21 pro500 cl1@example.com", PlanType: "pro500", Region: "智利", MonitorStatus: AccountMonitorStatusDegraded,
			Segments: []AccountLifecycleDegradationSegment{
				{State: "normal", Start: tAgo(26), End: endT(3), Last: tAgo(3), Rounds: 60},
				{State: "degraded", Start: tAgo(3), Last: now, Rounds: 15},
			},
		},
		{
			AccountID: 3, AccountName: "02 pro200 ph1@example.com", PlanType: "pro200", Region: "菲区", MonitorStatus: AccountMonitorStatusNormal,
			Segments: []AccountLifecycleDegradationSegment{
				{State: "normal", Start: tAgo(24), End: endT(14), Last: tAgo(14), Rounds: 30},
				{State: "degraded", Start: tAgo(14), End: endT(13.97), Last: tAgo(13.97), Rounds: 1}, // <1h amber flicker
				{State: "normal", Start: tAgo(13.97), Last: now, Rounds: 45},
			},
		},
		{
			AccountID: 4, AccountName: "24 plus cl2@example.com", PlanType: "plus", Region: "智利", MonitorStatus: AccountMonitorStatusDegraded,
			Segments: []AccountLifecycleDegradationSegment{
				{State: "normal", Start: tAgo(20), End: endT(5), Last: tAgo(5), Rounds: 40},
				{State: "degraded", Start: tAgo(5), Last: now, Rounds: 22},
			},
		},
		{
			// Free account MUST be excluded from panorama!
			AccountID: 5, AccountName: "54 free ignored@example.com", PlanType: "free", Region: "美区", MonitorStatus: AccountMonitorStatusDegraded,
			Segments: []AccountLifecycleDegradationSegment{{State: "degraded", Start: tAgo(15), Last: now, Rounds: 10}},
		},
	}
	dailyCosts := []AccountLifecyclePanoramaDailyCost{
		{Date: "2026-12-10", Label: "12-10", StandardCost: 1850},
		{Date: "2026-12-18", Label: "12-18", StandardCost: 1120},
		{Date: "2026-12-21", Label: "12-21", StandardCost: 960},
	}
	data := BuildPanoramaData(accounts, dailyCosts, 30, now)
	require.Equal(t, 4, data.TotalAccounts) // Free excluded!
	require.Len(t, data.Groups, 4)          // (pro500,美区), (pro500,智利), (pro200,菲区), (plus,智利)
	require.Equal(t, "pro500", data.Groups[0].PlanType)
	require.NotEmpty(t, data.RateSeries)

	pngBytes, err := RenderPanoramaPNG(data)
	require.NoError(t, err)
	require.Greater(t, len(pngBytes), 4000)
	require.Less(t, len(pngBytes), wecomImageMaxBytes)
	// Verify valid PNG magic header
	require.Equal(t, []byte{0x89, 0x50, 0x4e, 0x47}, pngBytes[:4])

	// Optional local preview artifact export when PANORAMA_PREVIEW_OUT is set.
	if outDir := os.Getenv("PANORAMA_PREVIEW_OUT"); outDir != "" {
		specs := []struct {
			plan, region string
			count, norm  int
			startBase    float64
		}{
			{"pro500", "美区", 3, 2, 29},
			{"pro500", "智利", 2, 1, 27},
			{"pro200", "美区", 5, 3, 26},
			{"pro200", "智利", 4, 1, 24},
			{"plus", "智利", 16, 4, 22},
			{"plus", "菲区", 24, 5, 27},
			{"plus", "加拿大", 14, 2, 9},
			{"plus", "其他", 2, 1, 19},
			{"go", "菲区", 2, 0, 12},
		}
		demoNow := time.Now().UTC()
		dAgo := func(d float64) time.Time { return demoNow.Add(-time.Duration(d * float64(24*time.Hour))) }
		dEnd := func(d float64) *time.Time { x := dAgo(d); return &x }
		demoAccts := make([]AccountLifecyclePanoramaAccount, 0, 80)
		aid := int64(101)
		for _, sp := range specs {
			for i := 0; i < sp.count; i++ {
				isNorm := i < sp.norm
				startD := sp.startBase - float64(i%7)*1.4
				if startD < 4 {
					startD = 4
				}
				var segs []AccountLifecycleDegradationSegment
				if isNorm {
					if startD > 16 {
						segs = []AccountLifecycleDegradationSegment{
							{State: "normal", Start: dAgo(startD), End: dEnd(15.2), Last: dAgo(15.2), Rounds: 24},
							{State: "degraded", Start: dAgo(15.2), End: dEnd(15.17), Last: dAgo(15.17), Rounds: 1},
							{State: "normal", Start: dAgo(15.17), End: dEnd(9.0), Last: dAgo(9.0), Rounds: 20},
							{State: "degraded", Start: dAgo(9.0), End: dEnd(7.5), Last: dAgo(7.5), Rounds: 6},
							{State: "normal", Start: dAgo(7.5), Last: demoNow, Rounds: 32},
						}
					} else {
						segs = []AccountLifecycleDegradationSegment{{State: "normal", Start: dAgo(startD), Last: demoNow, Rounds: 30}}
					}
				} else {
					waveD := 2.0 + float64((aid+int64(i))%4)*1.1
					if waveD >= startD-1 {
						waveD = startD * 0.6
					}
					midD := startD * 0.55
					if midD > waveD+2 {
						segs = []AccountLifecycleDegradationSegment{
							{State: "degraded", Start: dAgo(startD), End: dEnd(midD + 2.5), Last: dAgo(midD + 2.5), Rounds: 12},
							{State: "normal", Start: dAgo(midD + 2.5), End: dEnd(waveD), Last: dAgo(waveD), Rounds: 28},
							{State: "degraded", Start: dAgo(waveD), Last: demoNow, Rounds: 18},
						}
					} else {
						segs = []AccountLifecycleDegradationSegment{
							{State: "normal", Start: dAgo(startD), End: dEnd(waveD), Last: dAgo(waveD), Rounds: 14},
							{State: "degraded", Start: dAgo(waveD), Last: demoNow, Rounds: 16},
						}
					}
				}
				prefix := "04"
				if sp.plan == "pro500" {
					prefix = "01"
				} else if sp.plan == "pro200" {
					prefix = "02"
				}
				st := AccountMonitorStatusNormal
				if !isNorm {
					prefix = "2" + prefix[1:]
					st = AccountMonitorStatusDegraded
				}
				demoAccts = append(demoAccts, AccountLifecyclePanoramaAccount{
					AccountID: aid, AccountName: fmt.Sprintf("%s %s acct-%d@example.com", prefix, sp.plan, aid),
					PlanType: sp.plan, Region: sp.region, MonitorStatus: st,
					StandardCost: math.Round((120+float64(aid%17)*140)*100) / 100, Segments: segs,
				})
				aid++
			}
		}
		demoCosts := make([]AccountLifecyclePanoramaDailyCost, 0, 30)
		for i := 29; i >= 0; i-- {
			d := demoNow.AddDate(0, 0, -i)
			ds := d.Format("2006-01-02")
			cost := 1350 + float64(30-i)*28 + math.Sin(float64(i))*180
			if i < 5 {
				cost *= 0.58
			}
			demoCosts = append(demoCosts, AccountLifecyclePanoramaDailyCost{Date: ds, Label: ds[5:], StandardCost: math.Round(cost*100) / 100})
		}
		demoData := BuildPanoramaData(demoAccts, demoCosts, 30, demoNow)
		demoPNG, renderErr := RenderPanoramaPNG(demoData)
		require.NoError(t, renderErr)
		require.NoError(t, os.WriteFile(outDir+"/panorama_preview.png", demoPNG, 0o644))
		rawJSON, _ := json.Marshal(demoData)
		require.NoError(t, os.WriteFile(outDir+"/panorama_preview.json", rawJSON, 0o644))
	}
}
