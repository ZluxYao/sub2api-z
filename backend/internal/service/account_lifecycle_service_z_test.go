package service

import (
	"context"
	"sync"
	"testing"
	"time"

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
