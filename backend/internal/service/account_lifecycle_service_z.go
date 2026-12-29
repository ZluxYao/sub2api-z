package service

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
)

// sub2api-z: 账号生命周期管理与历史复盘服务（独立模块，最小侵入）。

const (
	LifecycleStagePaidActive  = "paid_active"
	LifecycleStageExpiredFree = "expired_free"
	LifecycleStageActive      = "active"
	LifecycleStageArchived    = "archived"
	LifecycleStageAll         = "all"

	ArchiveReasonBanned403   = "banned_403"
	ArchiveReasonAuthInvalid = "auth_invalid"
	ArchiveReasonDegraded    = "degraded"
	ArchiveReasonExpired     = "expired"
	ArchiveReasonManual      = "manual"
	ArchiveReasonOther       = "other"

	LifecycleRangeToday  = "today"
	LifecycleRange7d     = "7d"
	LifecycleRange30d    = "30d"
	LifecycleRangeAll    = "all"
	LifecycleRangeCustom = "custom"

	LifecycleEventCreated            = "created"
	LifecycleEventUpdated            = "updated"
	LifecycleEventProxyChanged       = "proxy_changed"
	LifecycleEventGroupsChanged      = "groups_changed"
	LifecycleEventStatusChanged      = "status_changed"
	LifecycleEventSchedulableChanged = "schedulable_changed"
	LifecycleEventReauthorized       = "reauthorized"
	LifecycleEventOAuth401Recovered  = "oauth_401_recovered"
	LifecycleEventOAuth401Failed     = "oauth_401_failed"
	LifecycleEventError403           = "error_403"
	LifecycleEventRateLimited429     = "rate_limited_429"
	LifecycleEventOverloaded503      = "overloaded_503"
	LifecycleEventTempUnschedulable  = "temp_unschedulable"
	LifecycleEventErrorCleared       = "error_cleared"
	LifecycleEventExpired            = "expired"
	LifecycleEventArchived           = "archived"
	LifecycleEventProfileUpdated     = "profile_updated"
	LifecycleEventPlanChanged        = "plan_changed"
	LifecycleEventDegradationChanged = "degradation_changed"

	LifecycleSeverityInfo    = "info"
	LifecycleSeveritySuccess = "success"
	LifecycleSeverityWarning = "warning"
	LifecycleSeverityError   = "error"

	LifecycleSourceSystem    = "system"
	LifecycleSourceAdmin     = "admin"
	LifecycleSourceRuntime   = "runtime"
	LifecycleSourceMonitor   = "monitor"
	LifecycleSourceAssetSync = "asset_sync"

	lifecycleEventQueueCapacity = 2048
	lifecycleRollupInterval     = 5 * time.Minute
	lifecycleStartupDelay       = 8 * time.Second
)

var lifecycleEmailRegexp = regexp.MustCompile(`(?i)[a-z0-9._%+\-]+@[a-z0-9.\-]+\.[a-z]{2,}`)
var lifecycleNamePrefixRegexp = regexp.MustCompile(`(?i)^(?:[0-9]+[-_])?(?:plus|pro|team|free|go|enterprise|business|edu|api)[-_]+`)

// AccountLifecycleGroupSnapshot records a group binding captured before soft-deletion.
type AccountLifecycleGroupSnapshot struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// AccountLifecyclePlanStage records one subscription plan phase in an account's journey (e.g. free -> plus -> pro200).
type AccountLifecyclePlanStage struct {
	Plan   string    `json:"plan"`
	At     time.Time `json:"at"`
	Note   string    `json:"note,omitempty"`
	Source string    `json:"source,omitempty"` // "auto" | "manual"
}

// AccountLifecycleDegradationSegment records one continuous normal or degraded segment in an account's IQ process.
type AccountLifecycleDegradationSegment struct {
	State           string     `json:"state"` // "normal" | "degraded"
	Start           time.Time  `json:"start"`
	End             *time.Time `json:"end,omitempty"`
	Last            time.Time  `json:"last"`
	Rounds          int        `json:"rounds"`
	Wobble          int        `json:"wobble,omitempty"`
	Failures503     int        `json:"failures_503,omitempty"`
	AbsorbedJitters int        `json:"absorbed_jitters,omitempty"`
}

// AccountLifecycleDailyHealth represents one calendar day in the Uptime-style dual-track health bar.
type AccountLifecycleDailyHealth struct {
	Date            string  `json:"date"`
	Label           string  `json:"label"`
	PlanType        string  `json:"plan_type"`
	Status          string  `json:"status"` // "normal" | "mixed" | "degraded" | "none"
	NormalSeconds   int64   `json:"normal_seconds"`
	DegradedSeconds int64   `json:"degraded_seconds"`
	StandardCost    float64 `json:"standard_cost"`
	SuccessRequests int64   `json:"success_requests"`
	TotalTokens     int64   `json:"total_tokens"`
}

// AccountLifecyclePlanStageMetric summarizes revenue, tokens, and IQ health within one plan phase.
type AccountLifecyclePlanStageMetric struct {
	Plan            string     `json:"plan"`
	At              time.Time  `json:"at"`
	End             *time.Time `json:"end,omitempty"`
	Note            string     `json:"note,omitempty"`
	Source          string     `json:"source,omitempty"`
	DurationSeconds int64      `json:"duration_seconds"`
	StandardCost    float64    `json:"standard_cost"`
	TotalTokens     int64      `json:"total_tokens"`
	SuccessRequests int64      `json:"success_requests"`
	NormalSeconds   int64      `json:"normal_seconds"`
	DegradedSeconds int64      `json:"degraded_seconds"`
}

// AccountLifecycleProfile holds durable metadata and pre-delete snapshot for an account.
type AccountLifecycleProfile struct {
	AccountID            int64                           `json:"account_id"`
	AccountName          string                          `json:"account_name"`
	Platform             string                          `json:"platform"`
	AccountType          string                          `json:"account_type"`
	AccountEmail         string                          `json:"account_email"`
	PlanType             string                          `json:"plan_type"`
	PlanHistory          []AccountLifecyclePlanStage     `json:"plan_history,omitempty"`
	LifecycleStage       string                          `json:"lifecycle_stage"`
	LiveStatus           string                          `json:"live_status"`
	LiveSchedulable      bool                            `json:"live_schedulable"`
	LiveErrorMessage     string                          `json:"live_error_message"`
	ArchiveReason        string                          `json:"archive_reason"`
	ArchiveReasonAuto    bool                            `json:"archive_reason_auto"`
	ReviewNotes          string                          `json:"review_notes"`
	RegisteredAt         *time.Time                      `json:"registered_at"`
	UpgradeStatus        string                          `json:"upgrade_status"`
	SourceBatch          string                          `json:"source_batch"`
	MonthlyCost          *float64                        `json:"monthly_cost"`
	MonthlyCostCurrency  string                          `json:"monthly_cost_currency"`
	CreatedAt            time.Time                       `json:"created_at"`
	FirstUsedAt          *time.Time                      `json:"first_used_at"`
	LastUsedAt           *time.Time                      `json:"last_used_at"`
	ExpiresAt            *time.Time                      `json:"expires_at"`
	ArchivedAt           *time.Time                      `json:"archived_at"`
	SurvivalDays         float64                         `json:"survival_days"`
	SnapshotStatus       string                          `json:"snapshot_status"`
	SnapshotErrorMessage string                          `json:"snapshot_error_message"`
	SnapshotProxyID      *int64                          `json:"snapshot_proxy_id"`
	SnapshotProxyName    string                          `json:"snapshot_proxy_name"`
	SnapshotGroups       []AccountLifecycleGroupSnapshot `json:"snapshot_groups"`
	ExternalMeta         map[string]any                  `json:"external_meta"`
}

// AccountLifecycleMetrics summarizes usage, cost, tokens, latency, and error rates.
type AccountLifecycleMetrics struct {
	SuccessRequests      int64    `json:"success_requests"`
	ErrorTotal           int64    `json:"error_total"`
	Error401             int64    `json:"error_401"`
	Error403             int64    `json:"error_403"`
	Error429             int64    `json:"error_429"`
	Error503             int64    `json:"error_503"`
	Error5xx             int64    `json:"error_5xx"`
	ErrorOther           int64    `json:"error_other"`
	Non429Errors         int64    `json:"non_429_errors"`
	TotalAttempts        int64    `json:"total_attempts"`
	EffectiveAttempts    int64    `json:"effective_attempts"`
	EffectiveSuccessRate *float64 `json:"effective_success_rate"`
	TotalSuccessRate     *float64 `json:"total_success_rate"`
	InputTokens          int64    `json:"input_tokens"`
	OutputTokens         int64    `json:"output_tokens"`
	CacheCreationTokens  int64    `json:"cache_creation_tokens"`
	CacheReadTokens      int64    `json:"cache_read_tokens"`
	TotalTokens          int64    `json:"total_tokens"`
	CacheHitRate         *float64 `json:"cache_hit_rate"`
	StandardCost         float64  `json:"standard_cost"`
	AccountCost          float64  `json:"account_cost"`
	UserCost             float64  `json:"user_cost"`
	AvgDurationMs        float64  `json:"avg_duration_ms"`
	AvgFirstTokenMs      float64  `json:"avg_first_token_ms"`
	ModelMismatchCount   int64    `json:"model_mismatch_count"`
	ActiveDays           int      `json:"active_days"`
	DailyAvgStandardCost float64  `json:"daily_avg_standard_cost"`
	ROIMultiple          *float64 `json:"roi_multiple"`
}

// AccountLifecycleDegradationSummary aggregates degradation status and full normal/degraded process for an account.
type AccountLifecycleDegradationSummary struct {
	MonitorStatus        string                               `json:"monitor_status"`
	LastRoundResult      string                               `json:"last_round_result"`
	LastProbeAt          *time.Time                           `json:"last_probe_at"`
	LastDegradedAt       *time.Time                           `json:"last_degraded_at"`
	NormalStreakDays     float64                              `json:"normal_streak_days"`
	DegradedEvents       int64                                `json:"degraded_events"`
	TotalProbeRuns       int64                                `json:"total_probe_runs"`
	DegradedProbeRuns    int64                                `json:"degraded_probe_runs"`
	WobbleProbeRuns      int64                                `json:"wobble_probe_runs"`
	ProbePassRate        *float64                             `json:"probe_pass_rate"`
	Region               string                               `json:"region"`
	StopCode             int                                  `json:"stop_code"`
	TimelineSegments       []AccountLifecycleDegradationSegment `json:"timeline_segments,omitempty"`
	MergedTimelineSegments []AccountLifecycleDegradationSegment `json:"merged_timeline_segments,omitempty"`
	TotalNormalSeconds     int64                                `json:"total_normal_seconds"`
	TotalDegradedSeconds   int64                                `json:"total_degraded_seconds"`
	NormalTimeRatio        *float64                             `json:"normal_time_ratio"`
	StateTransitions       int                                  `json:"state_transitions"`
	MergedTransitions      int                                  `json:"merged_transitions"`
	RecentRuns             []AccountMonitorRun                  `json:"recent_runs,omitempty"`
}

// AccountLifecycleListItem represents one row in the Account Lifecycle table.
type AccountLifecycleListItem struct {
	Profile     AccountLifecycleProfile             `json:"profile"`
	Metrics     AccountLifecycleMetrics             `json:"metrics"`
	Degradation *AccountLifecycleDegradationSummary `json:"degradation,omitempty"`
}

// AccountLifecycleOverview summarizes the filtered cohort.
type AccountLifecycleOverview struct {
	TotalAccounts          int64                   `json:"total_accounts"`
	ActiveAccounts         int64                   `json:"active_accounts"`
	PaidActiveAccounts     int64                   `json:"paid_active_accounts"`
	ExpiredFreeAccounts    int64                   `json:"expired_free_accounts"`
	ArchivedAccounts       int64                   `json:"archived_accounts"`
	AllAccounts            int64                   `json:"all_accounts"`
	NormalMonitorAccounts  int64                   `json:"normal_monitor_accounts"`
	MildDegradedAccounts   int64                   `json:"mild_degraded_accounts"`
	DegradedAccounts       int64                   `json:"degraded_accounts"`
	AvgSurvivalDays        float64                 `json:"avg_survival_days"`
	AvgStandardCostPerAcct float64                 `json:"avg_standard_cost_per_account"`
	Metrics                AccountLifecycleMetrics `json:"metrics"`
	ArchiveReasonCounts    map[string]int64        `json:"archive_reason_counts"`
}

// AccountLifecycleDailyPoint represents one calendar day in the trend chart.
type AccountLifecycleDailyPoint struct {
	Date                 string   `json:"date"`
	Label                string   `json:"label"`
	SuccessRequests      int64    `json:"success_requests"`
	ErrorTotal           int64    `json:"error_total"`
	Error401             int64    `json:"error_401"`
	Error403             int64    `json:"error_403"`
	Error429             int64    `json:"error_429"`
	Error503             int64    `json:"error_503"`
	Error5xx             int64    `json:"error_5xx"`
	ErrorOther           int64    `json:"error_other"`
	EffectiveSuccessRate *float64 `json:"effective_success_rate"`
	TotalSuccessRate     *float64 `json:"total_success_rate"`
	InputTokens          int64    `json:"input_tokens"`
	OutputTokens         int64    `json:"output_tokens"`
	CacheCreationTokens  int64    `json:"cache_creation_tokens"`
	CacheReadTokens      int64    `json:"cache_read_tokens"`
	TotalTokens          int64    `json:"total_tokens"`
	StandardCost         float64  `json:"standard_cost"`
	AccountCost          float64  `json:"account_cost"`
	UserCost             float64  `json:"user_cost"`
	AvgDurationMs        float64  `json:"avg_duration_ms"`
	AvgFirstTokenMs      float64  `json:"avg_first_token_ms"`
}

// AccountLifecycleEvent represents one timeline item for an account.
type AccountLifecycleEvent struct {
	ID         int64          `json:"id"`
	AccountID  int64          `json:"account_id"`
	EventType  string         `json:"event_type"`
	Severity   string         `json:"severity"`
	Source     string         `json:"source"`
	Title      string         `json:"title"`
	Detail     string         `json:"detail"`
	Metadata   map[string]any `json:"metadata"`
	OccurredAt time.Time      `json:"occurred_at"`
}

// AccountLifecycleRelatedAccount represents another account sharing the same email.
type AccountLifecycleRelatedAccount struct {
	AccountID      int64      `json:"account_id"`
	AccountName    string     `json:"account_name"`
	Platform       string     `json:"platform"`
	PlanType       string     `json:"plan_type"`
	LifecycleStage string     `json:"lifecycle_stage"`
	ArchiveReason  string     `json:"archive_reason"`
	CreatedAt      time.Time  `json:"created_at"`
	ArchivedAt     *time.Time `json:"archived_at"`
	SurvivalDays   float64    `json:"survival_days"`
	StandardCost   float64    `json:"standard_cost"`
	TotalTokens    int64      `json:"total_tokens"`
}

// AccountLifecycleListFilter filters and paginates the lifecycle list.
type AccountLifecycleListFilter struct {
	Stage         string
	Range         string
	StartDate     *time.Time
	EndDate       *time.Time // inclusive date boundary
	Platform      string
	AccountType   string
	Status        string
	MonitorStatus string
	ArchiveReason string
	SourceBatch   string
	Search        string
	SortBy        string
	SortOrder     string
	Page          int
	PageSize      int
}

// AccountLifecycleListResponse is the API response for listing lifecycle rows.
type AccountLifecycleListResponse struct {
	Items        []AccountLifecycleListItem `json:"items"`
	Total        int64                      `json:"total"`
	Page         int                        `json:"page"`
	PageSize     int                        `json:"page_size"`
	Range        string                     `json:"range"`
	StartDate    string                     `json:"start_date"`
	EndDate      string                     `json:"end_date"`
	Overview     AccountLifecycleOverview   `json:"overview"`
	LastSyncedAt *time.Time                 `json:"last_synced_at"`
}

// AccountLifecycleDetailResponse is the full profile + analytics + timeline response.
type AccountLifecycleDetailResponse struct {
	Profile           AccountLifecycleProfile             `json:"profile"`
	Degradation       *AccountLifecycleDegradationSummary `json:"degradation,omitempty"`
	Range             string                              `json:"range"`
	StartDate         string                              `json:"start_date"`
	EndDate           string                              `json:"end_date"`
	Summary           AccountLifecycleMetrics             `json:"summary"`
	Lifetime          AccountLifecycleMetrics             `json:"lifetime"`
	DailyTrend        []AccountLifecycleDailyPoint        `json:"daily_trend"`
	DailyHealth       []AccountLifecycleDailyHealth       `json:"daily_health,omitempty"`
	PlanStageMetrics  []AccountLifecyclePlanStageMetric   `json:"plan_stage_metrics,omitempty"`
	Models            []usagestats.ModelStat              `json:"models"`
	Endpoints         []usagestats.EndpointStat           `json:"endpoints"`
	UpstreamEndpoints []usagestats.EndpointStat           `json:"upstream_endpoints"`
	Events            []AccountLifecycleEvent             `json:"events"`
	EventsTotal       int64                               `json:"events_total"`
	RelatedAccounts   []AccountLifecycleRelatedAccount    `json:"related_accounts"`
	LastSyncedAt      *time.Time                          `json:"last_synced_at"`
}

// UpdateAccountLifecycleProfileInput holds admin-editable review & asset metadata.
type UpdateAccountLifecycleProfileInput struct {
	ArchiveReason       *string    `json:"archive_reason"`
	ReviewNotes         *string    `json:"review_notes"`
	RegisteredAt        *time.Time `json:"registered_at"`
	ClearRegisteredAt   bool       `json:"clear_registered_at"`
	UpgradeStatus       *string    `json:"upgrade_status"`
	SourceBatch         *string    `json:"source_batch"`
	MonthlyCost         *float64   `json:"monthly_cost"`
	ClearMonthlyCost    bool       `json:"clear_monthly_cost"`
	MonthlyCostCurrency *string                     `json:"monthly_cost_currency"`
	AccountEmail        *string                     `json:"account_email"`
	PlanHistory         []AccountLifecyclePlanStage `json:"plan_history,omitempty"`
	UpdatePlanHistory   bool                        `json:"update_plan_history,omitempty"`
}

// AccountLifecycleSyncResult describes a sync/backfill run.
type AccountLifecycleSyncResult struct {
	FullBackfill bool       `json:"full_backfill"`
	SyncedAt     *time.Time `json:"synced_at"`
	DurationMs   int64      `json:"duration_ms"`
}

// AccountLifecycleRepository persists and queries lifecycle data.
type AccountLifecycleRepository interface {
	SyncProfilesFromAccounts(ctx context.Context) error
	RollupDailyStats(ctx context.Context, since *time.Time, preserveHigherExisting bool) error
	GetSyncState(ctx context.Context, key string) (string, error)
	SetSyncState(ctx context.Context, key, value string) error
	CaptureAccountSnapshot(ctx context.Context, accountID int64, markArchived bool, inferredReason string) error
	InsertEvent(ctx context.Context, event *AccountLifecycleEvent) error
	ListAccounts(ctx context.Context, filter AccountLifecycleListFilter) (*AccountLifecycleListResponse, error)
	GetDetail(ctx context.Context, accountID int64, rangeKey string, startDate, endDate *time.Time, eventLimit int) (*AccountLifecycleDetailResponse, error)
	ListEvents(ctx context.Context, accountID int64, eventType string, page, pageSize int) ([]AccountLifecycleEvent, int64, error)
	UpdateProfile(ctx context.Context, accountID int64, input *UpdateAccountLifecycleProfileInput) (*AccountLifecycleProfile, error)
	SyncDegradationTimeline(ctx context.Context, accountID int64, segments []AccountLifecycleDegradationSegment) error
	GetRecentAccountErrorCounts(ctx context.Context, accountID int64, since time.Time) (count403 int64, count401 int64, err error)
	GetWeComDailyReportData(ctx context.Context, reportDate time.Time, expiringDays, upgradeStreakDays int) (*WeComDailyReportData, error)
	GetPanoramaData(ctx context.Context, days int) (*AccountLifecyclePanoramaData, error)
	ExportMigrationAccounts(ctx context.Context, filter LifecycleMigrationExportFilter) ([]LifecycleMigratedAccount, error)
}

// AccountLifecycleService coordinates lifecycle rollups, event recording, and queries.
type AccountLifecycleService struct {
	repo                 AccountLifecycleRepository
	usageLogRepo         UsageLogRepository
	quotaSummaryProvider func(context.Context) *WeComPoolQuotaSummary

	eventQueue chan *AccountLifecycleEvent
	ctx        context.Context
	cancel     context.CancelFunc
	wg         sync.WaitGroup
	startOnce  sync.Once
	stopOnce   sync.Once
	syncMu     sync.Mutex
}

// SetQuotaSummaryProvider attaches an optional provider (from BuiltinAccountMonitorService)
// returning the live normal-channel 7-day quota summary matching the /account-monitor/ header bar.
func (s *AccountLifecycleService) SetQuotaSummaryProvider(fn func(context.Context) *WeComPoolQuotaSummary) {
	if s == nil {
		return
	}
	s.quotaSummaryProvider = fn
}

// NewAccountLifecycleService constructs an AccountLifecycleService.
func NewAccountLifecycleService(repo AccountLifecycleRepository, usageLogRepo UsageLogRepository) *AccountLifecycleService {
	ctx, cancel := context.WithCancel(context.Background())
	return &AccountLifecycleService{
		repo:         repo,
		usageLogRepo: usageLogRepo,
		eventQueue:   make(chan *AccountLifecycleEvent, lifecycleEventQueueCapacity),
		ctx:          ctx,
		cancel:       cancel,
	}
}

// Start launches the async event writer and periodic rollup/backfill worker.
func (s *AccountLifecycleService) Start() {
	if s == nil || s.repo == nil {
		return
	}
	s.startOnce.Do(func() {
		s.wg.Add(3)
		go s.runEventWriter()
		go s.runRollupLoop()
		go s.runWeComReportLoop()
	})
}

// Stop gracefully drains queued lifecycle events and halts background rollups.
func (s *AccountLifecycleService) Stop() {
	if s == nil {
		return
	}
	s.stopOnce.Do(func() {
		s.cancel()
		s.wg.Wait()
	})
}

func (s *AccountLifecycleService) runEventWriter() {
	defer s.wg.Done()
	for {
		select {
		case <-s.ctx.Done():
			for {
				select {
				case ev := <-s.eventQueue:
					s.persistEvent(ev)
				default:
					return
				}
			}
		case ev := <-s.eventQueue:
			s.persistEvent(ev)
		}
	}
}

func (s *AccountLifecycleService) persistEvent(ev *AccountLifecycleEvent) {
	if ev == nil || ev.AccountID <= 0 || s.repo == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.repo.InsertEvent(ctx, ev); err != nil {
		slog.Warn("account_lifecycle_insert_event_failed", "account_id", ev.AccountID, "event_type", ev.EventType, "error", err)
	}
}

func (s *AccountLifecycleService) runRollupLoop() {
	defer s.wg.Done()

	timer := time.NewTimer(lifecycleStartupDelay)
	defer timer.Stop()

	select {
	case <-s.ctx.Done():
		return
	case <-timer.C:
		s.runInitialOrIncrementalSync()
	}

	ticker := time.NewTicker(lifecycleRollupInterval)
	defer ticker.Stop()

	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(s.ctx, 2*time.Minute)
			if _, err := s.Sync(ctx, false); err != nil && s.ctx.Err() == nil {
				slog.Warn("account_lifecycle_periodic_sync_failed", "error", err)
			}
			cancel()
		}
	}
}

func (s *AccountLifecycleService) runInitialOrIncrementalSync() {
	ctx, cancel := context.WithTimeout(s.ctx, 5*time.Minute)
	defer cancel()
	doneFlag, err := s.repo.GetSyncState(ctx, "backfill_v1_done")
	full := err != nil || strings.TrimSpace(doneFlag) == ""
	if _, syncErr := s.Sync(ctx, full); syncErr != nil && s.ctx.Err() == nil {
		slog.Warn("account_lifecycle_startup_sync_failed", "full_backfill", full, "error", syncErr)
	}
}

// Sync refreshes account profiles and aggregates daily stats (full backfill or rolling 2-day window).
func (s *AccountLifecycleService) Sync(ctx context.Context, fullBackfill bool) (*AccountLifecycleSyncResult, error) {
	if s == nil || s.repo == nil {
		return &AccountLifecycleSyncResult{}, nil
	}
	s.syncMu.Lock()
	defer s.syncMu.Unlock()

	started := time.Now()
	if err := s.repo.SyncProfilesFromAccounts(ctx); err != nil {
		return nil, fmt.Errorf("sync lifecycle profiles: %w", err)
	}

	var since *time.Time
	preserveHigher := false
	if fullBackfill {
		preserveHigher = true
	} else {
		// Re-aggregate the last 2 calendar days so recent late-written logs are always exact.
		t := timezone.StartOfDay(timezone.Now().AddDate(0, 0, -2))
		since = &t
	}

	if err := s.repo.RollupDailyStats(ctx, since, preserveHigher); err != nil {
		return nil, fmt.Errorf("rollup lifecycle daily stats: %w", err)
	}

	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339)
	_ = s.repo.SetSyncState(ctx, "last_synced_at", nowStr)
	if fullBackfill {
		_ = s.repo.SetSyncState(ctx, "backfill_v1_done", nowStr)
	}

	return &AccountLifecycleSyncResult{
		FullBackfill: fullBackfill,
		SyncedAt:     &now,
		DurationMs:   time.Since(started).Milliseconds(),
	}, nil
}

// RecordEvent enqueues a lifecycle event without blocking the request path.
func (s *AccountLifecycleService) RecordEvent(accountID int64, eventType, severity, source, title, detail string, metadata map[string]any) {
	s.RecordEventAt(accountID, eventType, severity, source, title, detail, metadata, time.Now().UTC())
}

// RecordEventAt records a lifecycle event with an explicit timestamp (used for historical imports).
func (s *AccountLifecycleService) RecordEventAt(accountID int64, eventType, severity, source, title, detail string, metadata map[string]any, occurredAt time.Time) {
	if s == nil || s.repo == nil || accountID <= 0 || strings.TrimSpace(eventType) == "" {
		return
	}
	if severity == "" {
		severity = LifecycleSeverityInfo
	}
	if source == "" {
		source = LifecycleSourceSystem
	}
	if occurredAt.IsZero() {
		occurredAt = time.Now().UTC()
	}
	ev := &AccountLifecycleEvent{
		AccountID:  accountID,
		EventType:  strings.TrimSpace(eventType),
		Severity:   severity,
		Source:     source,
		Title:      truncateLifecycleText(title, 200),
		Detail:     truncateLifecycleText(detail, 1000),
		Metadata:   metadata,
		OccurredAt: occurredAt,
	}
	select {
	case <-s.ctx.Done():
		return
	default:
	}
	select {
	case s.eventQueue <- ev:
	default:
		slog.Warn("account_lifecycle_event_queue_full", "account_id", accountID, "event_type", eventType)
	}
}

// OnAccountCreated snapshots a newly created account and logs a created event.
func (s *AccountLifecycleService) OnAccountCreated(ctx context.Context, account *Account) {
	if s == nil || s.repo == nil || account == nil || account.ID <= 0 {
		return
	}
	snapCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = s.repo.CaptureAccountSnapshot(snapCtx, account.ID, false, "")
	s.RecordEvent(
		account.ID,
		LifecycleEventCreated,
		LifecycleSeveritySuccess,
		LifecycleSourceAdmin,
		"账号接入",
		fmt.Sprintf("平台 %s · 类型 %s", account.Platform, account.Type),
		map[string]any{
			"platform": account.Platform,
			"type":     account.Type,
			"plan":     ExtractAccountLifecyclePlan(account),
		},
	)
}

// OnAccountUpdated records meaningful lifecycle transitions (status, proxy, groups, schedulable, reauth).
func (s *AccountLifecycleService) OnAccountUpdated(before, after *Account, groupsChanged bool, newGroupIDs []int64) {
	if s == nil || s.repo == nil || after == nil || after.ID <= 0 {
		return
	}
	go func() {
		snapCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.repo.CaptureAccountSnapshot(snapCtx, after.ID, false, "")
	}()

	if before == nil {
		return
	}
	if before.Status != after.Status {
		sev := LifecycleSeverityInfo
		if after.Status == StatusError {
			sev = LifecycleSeverityError
		} else if after.Status == StatusActive {
			sev = LifecycleSeveritySuccess
		} else if after.Status == StatusDisabled {
			sev = LifecycleSeverityWarning
		}
		s.RecordEvent(
			after.ID,
			LifecycleEventStatusChanged,
			sev,
			LifecycleSourceAdmin,
			fmt.Sprintf("状态变更：%s → %s", before.Status, after.Status),
			after.ErrorMessage,
			map[string]any{"from": before.Status, "to": after.Status},
		)
	}
	if before.Schedulable != after.Schedulable {
		title := "关闭调度"
		sev := LifecycleSeverityWarning
		if after.Schedulable {
			title = "开启调度"
			sev = LifecycleSeveritySuccess
		}
		s.RecordEvent(after.ID, LifecycleEventSchedulableChanged, sev, LifecycleSourceAdmin, title, "", map[string]any{
			"from": before.Schedulable,
			"to":   after.Schedulable,
		})
	}
	if !equalInt64Ptr(before.ProxyID, after.ProxyID) {
		s.RecordEvent(
			after.ID,
			LifecycleEventProxyChanged,
			LifecycleSeverityInfo,
			LifecycleSourceAdmin,
			"代理配置变更",
			fmt.Sprintf("代理 ID：%s → %s", formatInt64Ptr(before.ProxyID), formatInt64Ptr(after.ProxyID)),
			map[string]any{"from_proxy_id": before.ProxyID, "to_proxy_id": after.ProxyID},
		)
	}
	if groupsChanged {
		s.RecordEvent(
			after.ID,
			LifecycleEventGroupsChanged,
			LifecycleSeverityInfo,
			LifecycleSourceAdmin,
			"分组绑定变更",
			fmt.Sprintf("当前绑定 %d 个分组", len(newGroupIDs)),
			map[string]any{"group_ids": newGroupIDs},
		)
	}
	beforePlan := ExtractAccountLifecyclePlan(before)
	afterPlan := ExtractAccountLifecyclePlan(after)
	if beforePlan != "" && afterPlan != "" && beforePlan != afterPlan {
		sev := LifecycleSeverityInfo
		if LifecyclePlanRank(afterPlan) > LifecyclePlanRank(beforePlan) {
			sev = LifecycleSeveritySuccess
		}
		s.RecordEvent(
			after.ID,
			LifecycleEventPlanChanged,
			sev,
			LifecycleSourceAdmin,
			fmt.Sprintf("套餐变更：%s → %s", FormatLifecyclePlanLabel(beforePlan), FormatLifecyclePlanLabel(afterPlan)),
			"",
			map[string]any{"from_plan": beforePlan, "to_plan": afterPlan},
		)
	}
}

// OnBeforeAccountDelete captures groups/proxy/status snapshot and infers archive reason before account_groups is deleted.
func (s *AccountLifecycleService) OnBeforeAccountDelete(ctx context.Context, account *Account) {
	if s == nil || s.repo == nil || account == nil || account.ID <= 0 {
		return
	}
	recent403, recent401, _ := s.repo.GetRecentAccountErrorCounts(ctx, account.ID, time.Now().UTC().Add(-72*time.Hour))
	reason := InferAccountArchiveReason(account, recent403, recent401, time.Now().UTC())
	if err := s.repo.CaptureAccountSnapshot(ctx, account.ID, true, reason); err != nil {
		slog.Warn("account_lifecycle_predelete_snapshot_failed", "account_id", account.ID, "error", err)
	}
	s.RecordEvent(
		account.ID,
		LifecycleEventArchived,
		LifecycleSeverityWarning,
		LifecycleSourceAdmin,
		"账号归档删除",
		fmt.Sprintf("自动推断归档原因：%s%s", reason, formatOptionalSuffix(account.ErrorMessage)),
		map[string]any{
			"archive_reason": reason,
			"last_status":    account.Status,
			"recent_403":     recent403,
			"recent_401":     recent401,
		},
	)
}

// OnSchedulingBlocked records runtime rate-limit/403/529/temp-unschedulable blocks.
func (s *AccountLifecycleService) OnSchedulingBlocked(account *Account, until time.Time, reason string) {
	if s == nil || s.repo == nil || account == nil || account.ID <= 0 {
		return
	}
	r := strings.ToLower(strings.TrimSpace(reason))
	eventType := LifecycleEventTempUnschedulable
	severity := LifecycleSeverityWarning
	title := "临时不可调度"
	switch {
	case strings.Contains(r, "403"):
		eventType = LifecycleEventError403
		severity = LifecycleSeverityError
		title = "触发 403 临时冷却"
	case r == "auth_error":
		// Auth errors are recorded with full message in handleAuthError to avoid duplicates.
		return
	case r == "429" || strings.Contains(r, "rate_limit"):
		eventType = LifecycleEventRateLimited429
		severity = LifecycleSeverityWarning
		title = "触发 429 限流"
	case strings.Contains(r, "529") || strings.Contains(r, "503") || strings.Contains(r, "overload"):
		eventType = LifecycleEventOverloaded503
		severity = LifecycleSeverityWarning
		title = "触发上游过载冷却"
	}
	detail := reason
	if !until.IsZero() {
		detail = fmt.Sprintf("原因：%s · 预计解除：%s", reason, until.In(timezone.Location()).Format("2006-01-02 15:04:05"))
	}
	s.RecordEvent(account.ID, eventType, severity, LifecycleSourceRuntime, title, detail, map[string]any{
		"reason": reason,
		"until":  until,
	})
}

// OnAuthErrorDisabled records permanent auth/403 error disablement from runtime.
func (s *AccountLifecycleService) OnAuthErrorDisabled(account *Account, errorMsg string) {
	if s == nil || s.repo == nil || account == nil || account.ID <= 0 {
		return
	}
	lower := strings.ToLower(errorMsg)
	eventType := LifecycleEventOAuth401Failed
	title := "认证异常停用"
	if strings.Contains(lower, "403") || strings.Contains(lower, "forbidden") || strings.Contains(lower, "suspended") {
		eventType = LifecycleEventError403
		title = "403 异常停用"
	}
	s.RecordEvent(account.ID, eventType, LifecycleSeverityError, LifecycleSourceRuntime, title, errorMsg, nil)
}

func (s *AccountLifecycleService) ensureInitialSync(ctx context.Context) {
	if s == nil || s.repo == nil {
		return
	}
	if val, err := s.repo.GetSyncState(ctx, "last_synced_at"); err == nil && strings.TrimSpace(val) != "" {
		return
	}
	syncCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if _, err := s.Sync(syncCtx, true); err != nil {
		slog.Warn("account_lifecycle_lazy_initial_sync_failed", "error", err)
	}
}

// ListAccounts returns overview + paginated lifecycle items for the requested filter.
func (s *AccountLifecycleService) ListAccounts(ctx context.Context, filter AccountLifecycleListFilter) (*AccountLifecycleListResponse, error) {
	if s == nil || s.repo == nil {
		return nil, fmt.Errorf("account lifecycle service unavailable")
	}
	s.ensureInitialSync(ctx)
	filter = normalizeLifecycleListFilter(filter)
	return s.repo.ListAccounts(ctx, filter)
}

// GetDetail returns full lifecycle dossier for a single account (active or archived).
func (s *AccountLifecycleService) GetDetail(ctx context.Context, accountID int64, rangeKey string, startDate, endDate *time.Time, eventLimit int) (*AccountLifecycleDetailResponse, error) {
	if s == nil || s.repo == nil {
		return nil, fmt.Errorf("account lifecycle service unavailable")
	}
	if accountID <= 0 {
		return nil, fmt.Errorf("invalid account id")
	}
	s.ensureInitialSync(ctx)
	rk, start, end := ResolveLifecycleDateRange(rangeKey, startDate, endDate)
	if eventLimit <= 0 || eventLimit > 200 {
		eventLimit = 50
	}
	detail, err := s.repo.GetDetail(ctx, accountID, rk, start, end, eventLimit)
	if err != nil {
		return nil, err
	}
	if s.usageLogRepo != nil && detail != nil {
		qStart := time.Date(2020, 1, 1, 0, 0, 0, 0, timezone.Location())
		qEnd := timezone.StartOfDay(timezone.Now().AddDate(0, 0, 1))
		if start != nil {
			qStart = timezone.StartOfDay(*start)
		}
		if end != nil {
			qEnd = timezone.StartOfDay(end.AddDate(0, 0, 1))
		}
		if models, mErr := s.usageLogRepo.GetModelStatsWithFilters(ctx, qStart, qEnd, 0, 0, accountID, 0, nil, nil, nil); mErr == nil {
			detail.Models = models
		}
		if endpoints, eErr := s.usageLogRepo.GetEndpointStatsWithFilters(ctx, qStart, qEnd, 0, 0, accountID, 0, "", nil, nil, nil); eErr == nil {
			detail.Endpoints = endpoints
		}
		if upEndpoints, uErr := s.usageLogRepo.GetUpstreamEndpointStatsWithFilters(ctx, qStart, qEnd, 0, 0, accountID, 0, "", nil, nil, nil); uErr == nil {
			detail.UpstreamEndpoints = upEndpoints
		}
	}
	if detail.Models == nil {
		detail.Models = []usagestats.ModelStat{}
	}
	if detail.Endpoints == nil {
		detail.Endpoints = []usagestats.EndpointStat{}
	}
	if detail.UpstreamEndpoints == nil {
		detail.UpstreamEndpoints = []usagestats.EndpointStat{}
	}
	return detail, nil
}

// ListEvents returns paginated events for an account.
func (s *AccountLifecycleService) ListEvents(ctx context.Context, accountID int64, eventType string, page, pageSize int) ([]AccountLifecycleEvent, int64, error) {
	if s == nil || s.repo == nil {
		return nil, 0, fmt.Errorf("account lifecycle service unavailable")
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 30
	}
	return s.repo.ListEvents(ctx, accountID, strings.TrimSpace(eventType), page, pageSize)
}

// UpdateProfile updates editable review notes, archive reason, and asset metadata.
func (s *AccountLifecycleService) UpdateProfile(ctx context.Context, accountID int64, input *UpdateAccountLifecycleProfileInput) (*AccountLifecycleProfile, error) {
	if s == nil || s.repo == nil {
		return nil, fmt.Errorf("account lifecycle service unavailable")
	}
	if accountID <= 0 || input == nil {
		return nil, fmt.Errorf("invalid profile update input")
	}
	if input.ArchiveReason != nil {
		r := strings.TrimSpace(*input.ArchiveReason)
		if !IsValidArchiveReason(r) {
			return nil, fmt.Errorf("invalid archive_reason: %s", r)
		}
		input.ArchiveReason = &r
	}
	if input.MonthlyCost != nil && *input.MonthlyCost < 0 {
		return nil, fmt.Errorf("monthly_cost must be non-negative")
	}
	if input.MonthlyCostCurrency != nil {
		cur := strings.ToUpper(strings.TrimSpace(*input.MonthlyCostCurrency))
		if cur == "" {
			cur = "USD"
		}
		if len(cur) > 16 {
			return nil, fmt.Errorf("monthly_cost_currency too long")
		}
		input.MonthlyCostCurrency = &cur
	}
	if input.AccountEmail != nil {
		em := strings.ToLower(strings.TrimSpace(*input.AccountEmail))
		input.AccountEmail = &em
	}
	if input.UpdatePlanHistory {
		cleaned, err := NormalizeLifecyclePlanHistory(input.PlanHistory)
		if err != nil {
			return nil, err
		}
		input.PlanHistory = cleaned
	}

	profile, err := s.repo.UpdateProfile(ctx, accountID, input)
	if err != nil {
		return nil, err
	}
	s.RecordEvent(
		accountID,
		LifecycleEventProfileUpdated,
		LifecycleSeverityInfo,
		LifecycleSourceAdmin,
		"更新复盘档案",
		buildProfileUpdateSummary(input),
		nil,
	)
	return profile, nil
}

// SyncDegradationTimeline persists the full alternating normal/degraded timeline segments for an account.
func (s *AccountLifecycleService) SyncDegradationTimeline(ctx context.Context, accountID int64, segments []AccountLifecycleDegradationSegment) error {
	if s == nil || s.repo == nil || accountID <= 0 {
		return nil
	}
	return s.repo.SyncDegradationTimeline(ctx, accountID, segments)
}

// IsValidArchiveReason validates canonical archive reason codes.
func IsValidArchiveReason(reason string) bool {
	switch strings.TrimSpace(reason) {
	case "", ArchiveReasonBanned403, ArchiveReasonAuthInvalid, ArchiveReasonDegraded, ArchiveReasonExpired, ArchiveReasonManual, ArchiveReasonOther:
		return true
	default:
		return false
	}
}

// ResolveLifecycleDateRange resolves range preset or custom date bounds (inclusive dates in server timezone).
func ResolveLifecycleDateRange(rangeKey string, customStart, customEnd *time.Time) (string, *time.Time, *time.Time) {
	now := timezone.Now()
	today := timezone.StartOfDay(now)

	switch strings.ToLower(strings.TrimSpace(rangeKey)) {
	case LifecycleRangeToday:
		s := today
		e := today
		return LifecycleRangeToday, &s, &e
	case LifecycleRange7d:
		s := today.AddDate(0, 0, -6)
		e := today
		return LifecycleRange7d, &s, &e
	case LifecycleRange30d:
		s := today.AddDate(0, 0, -29)
		e := today
		return LifecycleRange30d, &s, &e
	case LifecycleRangeCustom:
		if customStart != nil && customEnd != nil {
			s := timezone.StartOfDay(*customStart)
			e := timezone.StartOfDay(*customEnd)
			if e.Before(s) {
				s, e = e, s
			}
			return LifecycleRangeCustom, &s, &e
		}
		return LifecycleRangeAll, nil, nil
	case LifecycleRangeAll, "":
		return LifecycleRangeAll, nil, nil
	default:
		return LifecycleRangeAll, nil, nil
	}
}

// ComputeLifecycleDerivedMetrics fills derived percentages, averages, and ROI on a raw metrics aggregate.
func ComputeLifecycleDerivedMetrics(m *AccountLifecycleMetrics, durationSum, durationSamples, ttftSum, ttftSamples int64, monthlyCost *float64) {
	if m == nil {
		return
	}
	if m.TotalTokens == 0 {
		m.TotalTokens = m.InputTokens + m.OutputTokens + m.CacheCreationTokens + m.CacheReadTokens
	}
	non429 := m.ErrorTotal - m.Error429
	if non429 < 0 {
		non429 = 0
	}
	m.Non429Errors = non429
	m.TotalAttempts = m.SuccessRequests + m.ErrorTotal
	m.EffectiveAttempts = m.SuccessRequests + non429

	if m.TotalAttempts > 0 {
		v := roundTo2(float64(m.SuccessRequests) * 100 / float64(m.TotalAttempts))
		m.TotalSuccessRate = &v
	}
	if m.EffectiveAttempts > 0 {
		v := roundTo2(float64(m.SuccessRequests) * 100 / float64(m.EffectiveAttempts))
		m.EffectiveSuccessRate = &v
	}

	cacheDenom := m.InputTokens + m.CacheReadTokens + m.CacheCreationTokens
	if cacheDenom > 0 {
		v := roundTo2(float64(m.CacheReadTokens) * 100 / float64(cacheDenom))
		m.CacheHitRate = &v
	}

	if durationSamples > 0 {
		m.AvgDurationMs = roundTo2(float64(durationSum) / float64(durationSamples))
	}
	if ttftSamples > 0 {
		m.AvgFirstTokenMs = roundTo2(float64(ttftSum) / float64(ttftSamples))
	}
	denomDays := m.ActiveDays
	if denomDays <= 0 {
		denomDays = 1
	}
	m.DailyAvgStandardCost = m.StandardCost / float64(denomDays)

	if monthlyCost != nil && *monthlyCost > 0 {
		roi := roundTo2(m.StandardCost / *monthlyCost)
		m.ROIMultiple = &roi
	}
}

// ComputeSurvivalDays computes survival duration in days (rounded to 1 decimal).
func ComputeSurvivalDays(createdAt time.Time, archivedAt *time.Time, now time.Time) float64 {
	if createdAt.IsZero() {
		return 0
	}
	end := now
	if archivedAt != nil && !archivedAt.IsZero() {
		end = *archivedAt
	}
	if end.Before(createdAt) {
		return 0
	}
	days := end.Sub(createdAt).Hours() / 24
	return math.Round(days*10) / 10
}

// InferAccountArchiveReason infers an initial archive reason from status, errors, and expiration.
func InferAccountArchiveReason(acc *Account, recent403, recent401 int64, now time.Time) string {
	if acc == nil {
		return ArchiveReasonManual
	}
	if acc.ExpiresAt != nil && !acc.ExpiresAt.After(now) {
		return ArchiveReasonExpired
	}
	combinedErr := strings.ToLower(strings.TrimSpace(acc.ErrorMessage + " " + acc.TempUnschedulableReason))
	switch {
	case strings.Contains(combinedErr, "403") ||
		strings.Contains(combinedErr, "forbidden") ||
		strings.Contains(combinedErr, "suspended") ||
		strings.Contains(combinedErr, "banned") ||
		strings.Contains(combinedErr, "deactivated"):
		return ArchiveReasonBanned403
	case strings.Contains(combinedErr, "401") ||
		strings.Contains(combinedErr, "unauthorized") ||
		strings.Contains(combinedErr, "invalid_grant") ||
		strings.Contains(combinedErr, "refresh_token") ||
		strings.Contains(combinedErr, "token expired"):
		return ArchiveReasonAuthInvalid
	case strings.Contains(combinedErr, "expired") ||
		strings.Contains(combinedErr, "subscription"):
		return ArchiveReasonExpired
	}
	if recent403 > 0 {
		return ArchiveReasonBanned403
	}
	if recent401 > 0 {
		return ArchiveReasonAuthInvalid
	}
	return ArchiveReasonManual
}

// ExtractAccountLifecycleEmail extracts a normalized non-sensitive email address for correlation.
func ExtractAccountLifecycleEmail(acc *Account) string {
	if acc == nil {
		return ""
	}
	for _, key := range []string{"email", "account_email", "openai_email", "chatgpt_email", "user_email"} {
		if raw := strings.TrimSpace(acc.GetExtraString(key)); raw != "" {
			if match := lifecycleEmailRegexp.FindString(raw); match != "" {
				return strings.ToLower(match)
			}
		}
	}
	if raw := strings.TrimSpace(acc.GetCredential("email")); raw != "" {
		if match := lifecycleEmailRegexp.FindString(raw); match != "" {
			return strings.ToLower(match)
		}
	}
	if match := lifecycleEmailRegexp.FindString(acc.Name); match != "" {
		cleaned := lifecycleNamePrefixRegexp.ReplaceAllString(match, "")
		if cleaned != "" && strings.Contains(cleaned, "@") {
			return strings.ToLower(cleaned)
		}
		return strings.ToLower(match)
	}
	return ""
}

// ExtractAccountLifecyclePlan extracts a concise plan label from account metadata.
var lifecyclePlanNameTokenRegexp = regexp.MustCompile(`(?i)(?:^|[\s\-_./])(pro500|promax|pro200|pro100|prolite|plus|team|chatgptgo|go|free|pro)(?:$|[\s\-_./])`)

// NormalizeLifecyclePlan canonicalizes raw subscription plan strings (from credentials, extra, or name).
func NormalizeLifecyclePlan(raw string) string {
	cleaned := strings.ToLower(strings.TrimSpace(raw))
	if cleaned == "" {
		return ""
	}
	compact := strings.NewReplacer(" ", "", "-", "", "_", "").Replace(cleaned)
	switch compact {
	case "free", "basic", "xbasic":
		return "free"
	case "go", "chatgptgo":
		return "go"
	case "plus":
		return "plus"
	case "team", "selfservebusinessusagebased", "selfservebusinessprolite":
		return "team"
	case "prolite", "pro100":
		return "pro100"
	case "pro", "chatgptpro", "pro200":
		return "pro200"
	case "promax", "pro500":
		return "pro500"
	case "business", "enterprise", "ent26", "enterprisecbpusagebased", "enterprisecbpautomation":
		return "enterprise"
	case "edu", "eduplus", "edupro":
		return "edu"
	case "api", "apikey":
		return "api"
	default:
		if len(cleaned) > 32 {
			return cleaned[:32]
		}
		return cleaned
	}
}

// FormatLifecyclePlanLabel formats a canonical plan key into a crisp display label.
func FormatLifecyclePlanLabel(plan string) string {
	switch NormalizeLifecyclePlan(plan) {
	case "free":
		return "Free"
	case "go":
		return "Go"
	case "plus":
		return "Plus"
	case "team":
		return "Team"
	case "pro100":
		return "Pro 100"
	case "pro200":
		return "Pro 200"
	case "pro500":
		return "Pro 500"
	case "enterprise":
		return "Enterprise"
	case "edu":
		return "Edu"
	case "api":
		return "API"
	default:
		return strings.TrimSpace(plan)
	}
}

// LifecyclePlanRank orders common plans so upgrades vs downgrades can be distinguished.
func LifecyclePlanRank(plan string) int {
	switch NormalizeLifecyclePlan(plan) {
	case "free":
		return 1
	case "go":
		return 2
	case "plus":
		return 3
	case "team":
		return 4
	case "pro100":
		return 5
	case "pro200":
		return 6
	case "pro500":
		return 7
	case "enterprise":
		return 8
	default:
		return 0
	}
}

// NormalizeLifecyclePlanHistory validates, normalizes, and chronologically sorts plan stages.
func NormalizeLifecyclePlanHistory(stages []AccountLifecyclePlanStage) ([]AccountLifecyclePlanStage, error) {
	if len(stages) > 30 {
		return nil, fmt.Errorf("plan_history cannot exceed 30 entries")
	}
	out := make([]AccountLifecyclePlanStage, 0, len(stages))
	for _, st := range stages {
		plan := NormalizeLifecyclePlan(st.Plan)
		if plan == "" {
			return nil, fmt.Errorf("plan stage requires a valid plan name")
		}
		if st.At.IsZero() {
			return nil, fmt.Errorf("plan stage %q requires a timestamp", plan)
		}
		src := strings.TrimSpace(st.Source)
		if src == "" {
			src = "manual"
		}
		out = append(out, AccountLifecyclePlanStage{
			Plan:   plan,
			At:     st.At.UTC(),
			Note:   truncateLifecycleText(st.Note, 120),
			Source: src,
		})
	}
	// Stable chronological order by At ascending.
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].At.Before(out[j-1].At); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out, nil
}

// HydrateDegradationTimelineStats computes cumulative normal/degraded seconds, ratio, and transition count from segments.
func HydrateDegradationTimelineStats(summary *AccountLifecycleDegradationSummary, segments []AccountLifecycleDegradationSegment, endCap *time.Time, now time.Time) {
	if summary == nil || len(segments) == 0 {
		return
	}
	summary.TimelineSegments = segments
	summary.MergedTimelineSegments = MergeShortDegradationSegments(segments, time.Hour, endCap, now)
	if len(summary.MergedTimelineSegments) > 1 {
		summary.MergedTransitions = len(summary.MergedTimelineSegments) - 1
	} else {
		summary.MergedTransitions = 0
	}
	var normalSec, degradedSec int64
	for i, seg := range segments {
		if seg.Start.IsZero() {
			continue
		}
		end := resolveLifecycleSegmentEnd(segments, i, endCap, now)
		dur := int64(end.Sub(seg.Start).Seconds())
		if dur < 0 {
			dur = 0
		}
		if seg.State == "degraded" {
			degradedSec += dur
		} else {
			normalSec += dur
		}
	}
	summary.TotalNormalSeconds = normalSec
	summary.TotalDegradedSeconds = degradedSec
	if len(segments) > 1 {
		summary.StateTransitions = len(segments) - 1
	}
	total := normalSec + degradedSec
	if total > 0 {
		ratio := float64(normalSec) * 100.0 / float64(total)
		ratio = float64(int64(ratio*10+0.5)) / 10
		summary.NormalTimeRatio = &ratio
	}
}

func resolveLifecycleSegmentEnd(segments []AccountLifecycleDegradationSegment, idx int, endCap *time.Time, now time.Time) time.Time {
	seg := segments[idx]
	end := now
	if seg.End != nil && !seg.End.IsZero() {
		end = *seg.End
	} else if idx+1 < len(segments) && !segments[idx+1].Start.IsZero() {
		end = segments[idx+1].Start
	} else if endCap != nil && !endCap.IsZero() && endCap.Before(end) {
		end = *endCap
	}
	if end.Before(seg.Start) {
		return seg.Start
	}
	return end
}

// MergeShortDegradationSegments collapses completed interior segments shorter than minDuration (default 1h)
// into neighboring dominant phases so 30-day timelines remain clean and scannable while preserving jitter counts.
func MergeShortDegradationSegments(segments []AccountLifecycleDegradationSegment, minDuration time.Duration, endCap *time.Time, now time.Time) []AccountLifecycleDegradationSegment {
	if len(segments) == 0 {
		return nil
	}
	if minDuration <= 0 {
		minDuration = time.Hour
	}
	// Clone and materialize explicit endpoints for interior segments.
	work := make([]AccountLifecycleDegradationSegment, 0, len(segments))
	for i, seg := range segments {
		if seg.Start.IsZero() {
			continue
		}
		cp := seg
		if i < len(segments)-1 {
			end := resolveLifecycleSegmentEnd(segments, i, endCap, now)
			cp.End = &end
		}
		work = append(work, cp)
	}
	if len(work) <= 1 {
		return work
	}

	merged := make([]AccountLifecycleDegradationSegment, 0, len(work))
	for i, seg := range work {
		isLast := i == len(work)-1
		end := resolveLifecycleSegmentEnd(work, i, endCap, now)
		dur := end.Sub(seg.Start)
		// Absorb completed interior short jitters (< minDuration) into the previous dominant phase.
		if !isLast && len(merged) > 0 && dur < minDuration {
			prev := &merged[len(merged)-1]
			prev.End = seg.End
			if seg.Last.After(prev.Last) {
				prev.Last = seg.Last
			}
			prev.Rounds += seg.Rounds
			prev.Wobble += seg.Wobble
			prev.Failures503 += seg.Failures503
			prev.AbsorbedJitters += 1 + seg.AbsorbedJitters
			continue
		}
		// Merge adjacent same-state phases (e.g. after absorbing a 5m jitter between two normal phases).
		if len(merged) > 0 && merged[len(merged)-1].State == seg.State {
			prev := &merged[len(merged)-1]
			prev.End = seg.End
			if seg.Last.After(prev.Last) {
				prev.Last = seg.Last
			}
			prev.Rounds += seg.Rounds
			prev.Wobble += seg.Wobble
			prev.Failures503 += seg.Failures503
			prev.AbsorbedJitters += seg.AbsorbedJitters
			continue
		}
		merged = append(merged, seg)
	}
	// If the very first segment was a brief leading flicker (< minDuration) before a longer opposite phase, absorb it forward.
	if len(merged) >= 2 {
		firstEnd := resolveLifecycleSegmentEnd(merged, 0, endCap, now)
		if firstEnd.Sub(merged[0].Start) < minDuration {
			merged[1].Start = merged[0].Start
			merged[1].Rounds += merged[0].Rounds
			merged[1].Wobble += merged[0].Wobble
			merged[1].Failures503 += merged[0].Failures503
			merged[1].AbsorbedJitters += 1 + merged[0].AbsorbedJitters
			merged = merged[1:]
		}
	}
	return merged
}

// IsLifecyclePaidPlan reports whether a normalized plan represents an active paid subscription tier.
func IsLifecyclePaidPlan(plan string) bool {
	switch NormalizeLifecyclePlan(plan) {
	case "go", "plus", "team", "pro100", "pro200", "pro500", "enterprise", "edu":
		return true
	default:
		return false
	}
}

var lifecycleLeadingChannelDigitRegexp = regexp.MustCompile(`^([012])([0-9]{1,3})(\s+.*)$`)

// RenameExpiredAccountLeadingFive replaces the leading channel digit (0/1/2) with 5 for expired accounts
// using the standard numeric prefix naming convention (e.g. "04 plus a@b.com" -> "54 plus a@b.com").
func RenameExpiredAccountLeadingFive(name string) (string, bool) {
	trimmed := strings.TrimSpace(name)
	m := lifecycleLeadingChannelDigitRegexp.FindStringSubmatch(trimmed)
	if len(m) != 4 {
		return name, false
	}
	updated := "5" + m[2] + m[3]
	if updated == trimmed {
		return name, false
	}
	return updated, true
}

func parseLifecycleFlexibleTime(raw any) *time.Time {
	switch v := raw.(type) {
	case string:
		s := strings.TrimSpace(v)
		if s == "" {
			return nil
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"} {
			if t, err := time.Parse(layout, s); err == nil {
				utc := t.UTC()
				return &utc
			}
		}
	case float64:
		if v > 1_000_000_000 {
			t := time.Unix(int64(v), 0).UTC()
			return &t
		}
	case int64:
		if v > 1_000_000_000 {
			t := time.Unix(v, 0).UTC()
			return &t
		}
	}
	return nil
}

// ExtractAccountLifecycleExpiresAt resolves subscription expiry from accounts.expires_at, credentials, or extra.
func ExtractAccountLifecycleExpiresAt(acc *Account) *time.Time {
	if acc == nil {
		return nil
	}
	if acc.ExpiresAt != nil && !acc.ExpiresAt.IsZero() {
		t := acc.ExpiresAt.UTC()
		return &t
	}
	if acc.Credentials != nil {
		for _, key := range []string{"subscription_expires_at", "chatgpt_subscription_active_until"} {
			if t := parseLifecycleFlexibleTime(acc.Credentials[key]); t != nil {
				return t
			}
		}
	}
	if acc.Extra != nil {
		for _, key := range []string{"subscription_expires_at", "chatgpt_subscription_active_until"} {
			if t := parseLifecycleFlexibleTime(acc.Extra[key]); t != nil {
				return t
			}
		}
	}
	return nil
}

// IsAccountSubscriptionExpired reports whether an OpenAI OAuth account's paid subscription has expired.
func IsAccountSubscriptionExpired(acc *Account, now time.Time) bool {
	if acc == nil || acc.Platform != PlatformOpenAI || acc.Type != AccountTypeOAuth {
		return false
	}
	exp := ExtractAccountLifecycleExpiresAt(acc)
	return exp != nil && !exp.After(now)
}

// EffectiveAccountLifecyclePlan returns the effective plan at `now`: expired OpenAI OAuth subscriptions resolve to "free".
func EffectiveAccountLifecyclePlan(acc *Account, now time.Time) string {
	if IsAccountSubscriptionExpired(acc, now) {
		return "free"
	}
	return ExtractAccountLifecyclePlan(acc)
}

func planAtTimestamp(stages []AccountLifecyclePlanStage, fallbackPlan string, at time.Time) string {
	if len(stages) == 0 {
		return NormalizeLifecyclePlan(fallbackPlan)
	}
	plan := NormalizeLifecyclePlan(stages[0].Plan)
	for _, st := range stages {
		if !st.At.After(at) {
			plan = NormalizeLifecyclePlan(st.Plan)
		} else {
			break
		}
	}
	return plan
}

// BuildLifecycleDailyHealth produces up to 60 calendar days of aligned plan + IQ health + revenue cells.
func BuildLifecycleDailyHealth(profile *AccountLifecycleProfile, deg *AccountLifecycleDegradationSummary, trend []AccountLifecycleDailyPoint, now time.Time) []AccountLifecycleDailyHealth {
	if profile == nil {
		return nil
	}
	loc := timezone.Location()
	endTime := now.In(loc)
	if profile.ArchivedAt != nil && !profile.ArchivedAt.IsZero() && profile.ArchivedAt.Before(now) {
		endTime = profile.ArchivedAt.In(loc)
	}
	endDay := time.Date(endTime.Year(), endTime.Month(), endTime.Day(), 0, 0, 0, 0, loc)

	// Determine earliest meaningful start day: align strictly with timeline_segments[0].Start when present
	// so the daily grid and continuous proportional bar share the exact same horizontal time axis.
	earliest := endDay
	consider := func(t time.Time) {
		if t.IsZero() {
			return
		}
		lt := t.In(loc)
		d := time.Date(lt.Year(), lt.Month(), lt.Day(), 0, 0, 0, 0, loc)
		if d.Before(earliest) {
			earliest = d
		}
	}
	if deg != nil && len(deg.TimelineSegments) > 0 && !deg.TimelineSegments[0].Start.IsZero() {
		consider(deg.TimelineSegments[0].Start)
	} else {
		for _, st := range profile.PlanHistory {
			consider(st.At)
		}
		if !profile.CreatedAt.IsZero() {
			consider(profile.CreatedAt)
		}
		if profile.FirstUsedAt != nil {
			consider(*profile.FirstUsedAt)
		}
	}
	trendMap := make(map[string]AccountLifecycleDailyPoint, len(trend))
	for _, pt := range trend {
		trendMap[pt.Date] = pt
		if deg == nil || len(deg.TimelineSegments) == 0 {
			if parsed, err := time.ParseInLocation("2006-01-02", pt.Date, loc); err == nil {
				consider(parsed)
			}
		}
	}
	// Cap daily grid to 90 days so cells remain crisp and readable while covering full 1-3 month lifecycles.
	minStart := endDay.AddDate(0, 0, -89)
	if earliest.Before(minStart) {
		earliest = minStart
	}

	var segs []AccountLifecycleDegradationSegment
	if deg != nil {
		segs = deg.TimelineSegments
	}
	out := make([]AccountLifecycleDailyHealth, 0, 60)
	for day := earliest; !day.After(endDay); day = day.AddDate(0, 0, 1) {
		dayEnd := day.AddDate(0, 0, 1)
		clipEnd := dayEnd
		if endTime.Before(clipEnd) {
			clipEnd = endTime
		}
		dateKey := day.Format("2006-01-02")
		var normSec, degSec int64
		for i, seg := range segs {
			if seg.Start.IsZero() {
				continue
			}
			sStart := seg.Start.In(loc)
			sEnd := resolveLifecycleSegmentEnd(segs, i, profile.ArchivedAt, now).In(loc)
			overlapStart := sStart
			if day.After(overlapStart) {
				overlapStart = day
			}
			overlapEnd := sEnd
			if clipEnd.Before(overlapEnd) {
				overlapEnd = clipEnd
			}
			if overlapEnd.After(overlapStart) {
				sec := int64(overlapEnd.Sub(overlapStart).Seconds())
				if seg.State == "degraded" {
					degSec += sec
				} else {
					normSec += sec
				}
			}
		}
		status := "none"
		totalSec := normSec + degSec
		if totalSec > 0 {
			if degSec == 0 || (degSec < 3600 && normSec >= degSec*3) {
				status = "normal"
			} else if normSec == 0 || float64(degSec)/float64(totalSec) >= 0.6 {
				status = "degraded"
			} else {
				status = "mixed"
			}
		}
		pt := trendMap[dateKey]
		planSampleAt := clipEnd
		if planSampleAt.Before(day) {
			planSampleAt = day
		}
		out = append(out, AccountLifecycleDailyHealth{
			Date:            dateKey,
			Label:           day.Format("01-02"),
			PlanType:        planAtTimestamp(profile.PlanHistory, profile.PlanType, planSampleAt.UTC()),
			Status:          status,
			NormalSeconds:   normSec,
			DegradedSeconds: degSec,
			StandardCost:    roundTo2(pt.StandardCost),
			SuccessRequests: pt.SuccessRequests,
			TotalTokens:     pt.TotalTokens,
		})
	}
	return out
}

// BuildLifecyclePlanStageMetrics aggregates duration, revenue, tokens, and normal/degraded seconds per plan stage.
func BuildLifecyclePlanStageMetrics(profile *AccountLifecycleProfile, deg *AccountLifecycleDegradationSummary, trend []AccountLifecycleDailyPoint, now time.Time) []AccountLifecyclePlanStageMetric {
	if profile == nil || len(profile.PlanHistory) == 0 {
		return nil
	}
	loc := timezone.Location()
	capEnd := now
	if profile.ArchivedAt != nil && !profile.ArchivedAt.IsZero() && profile.ArchivedAt.Before(capEnd) {
		capEnd = *profile.ArchivedAt
	}
	var segs []AccountLifecycleDegradationSegment
	if deg != nil {
		segs = deg.TimelineSegments
	}
	out := make([]AccountLifecyclePlanStageMetric, 0, len(profile.PlanHistory))
	for i, st := range profile.PlanHistory {
		stageStart := st.At.UTC()
		var stageEndPtr *time.Time
		stageEnd := capEnd
		if i+1 < len(profile.PlanHistory) {
			e := profile.PlanHistory[i+1].At.UTC()
			stageEndPtr = &e
			stageEnd = e
		}
		if stageEnd.Before(stageStart) {
			stageEnd = stageStart
		}
		durSec := int64(stageEnd.Sub(stageStart).Seconds())

		// Aggregate daily trend points falling within this plan stage's date range.
		startDay := stageStart.In(loc).Format("2006-01-02")
		endDay := stageEnd.In(loc).Format("2006-01-02")
		var stdCost float64
		var tokens, reqs int64
		for _, pt := range trend {
			if pt.Date >= startDay && (i == len(profile.PlanHistory)-1 && pt.Date <= endDay || i < len(profile.PlanHistory)-1 && pt.Date < endDay) {
				stdCost += pt.StandardCost
				tokens += pt.TotalTokens
				reqs += pt.SuccessRequests
			}
		}

		// Aggregate normal / degraded duration within [stageStart, stageEnd].
		var normSec, degSec int64
		for j, seg := range segs {
			if seg.Start.IsZero() {
				continue
			}
			sEnd := resolveLifecycleSegmentEnd(segs, j, profile.ArchivedAt, now)
			oStart := seg.Start
			if stageStart.After(oStart) {
				oStart = stageStart
			}
			oEnd := sEnd
			if stageEnd.Before(oEnd) {
				oEnd = stageEnd
			}
			if oEnd.After(oStart) {
				sec := int64(oEnd.Sub(oStart).Seconds())
				if seg.State == "degraded" {
					degSec += sec
				} else {
					normSec += sec
				}
			}
		}

		out = append(out, AccountLifecyclePlanStageMetric{
			Plan:            NormalizeLifecyclePlan(st.Plan),
			At:              stageStart,
			End:             stageEndPtr,
			Note:            st.Note,
			Source:          st.Source,
			DurationSeconds: durSec,
			StandardCost:    roundTo2(stdCost),
			TotalTokens:     tokens,
			SuccessRequests: reqs,
			NormalSeconds:   normSec,
			DegradedSeconds: degSec,
		})
	}
	return out
}

func ExtractAccountLifecyclePlan(acc *Account) string {
	if acc == nil {
		return ""
	}
	for _, key := range []string{"plan_type", "chatgpt_plan_type"} {
		if raw := strings.TrimSpace(acc.GetCredential(key)); raw != "" {
			if norm := NormalizeLifecyclePlan(raw); norm != "" {
				return norm
			}
		}
	}
	for _, key := range []string{"chatgpt_plan_type", "plan_type", "subscription_tier", "subscription_plan", "tier"} {
		if raw := strings.TrimSpace(acc.GetExtraString(key)); raw != "" {
			if norm := NormalizeLifecyclePlan(raw); norm != "" {
				return norm
			}
		}
	}
	if acc.Type == AccountTypeAPIKey {
		return "api"
	}
	if m := lifecyclePlanNameTokenRegexp.FindStringSubmatch(acc.Name); len(m) >= 2 {
		if norm := NormalizeLifecyclePlan(m[1]); norm != "" {
			return norm
		}
	}
	return ""
}

func normalizeLifecycleListFilter(filter AccountLifecycleListFilter) AccountLifecycleListFilter {
	switch strings.ToLower(strings.TrimSpace(filter.Stage)) {
	case LifecycleStagePaidActive, LifecycleStageExpiredFree, LifecycleStageActive, LifecycleStageArchived, LifecycleStageAll:
		filter.Stage = strings.ToLower(strings.TrimSpace(filter.Stage))
	default:
		filter.Stage = LifecycleStagePaidActive
	}
	filter.Range, filter.StartDate, filter.EndDate = ResolveLifecycleDateRange(filter.Range, filter.StartDate, filter.EndDate)
	filter.Platform = strings.TrimSpace(filter.Platform)
	filter.AccountType = strings.TrimSpace(filter.AccountType)
	filter.Status = strings.TrimSpace(filter.Status)
	filter.ArchiveReason = strings.TrimSpace(filter.ArchiveReason)
	filter.SourceBatch = strings.TrimSpace(filter.SourceBatch)
	filter.Search = strings.TrimSpace(filter.Search)
	filter.SortBy = strings.ToLower(strings.TrimSpace(filter.SortBy))
	if filter.SortBy == "" {
		filter.SortBy = "account_name"
	}
	if filter.Page <= 0 {
		filter.Page = 1
	}
	if filter.PageSize <= 0 || filter.PageSize > 200 {
		filter.PageSize = 20
	}
	if filter.SortOrder != "asc" && filter.SortOrder != "desc" {
		if filter.SortBy == "account_name" || filter.SortBy == "email" {
			filter.SortOrder = "asc"
		} else {
			filter.SortOrder = "desc"
		}
	}
	return filter
}

func roundTo2(v float64) float64 {
	return math.Round(v*100) / 100
}

func truncateLifecycleText(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes])
}

func equalInt64Ptr(a, b *int64) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func formatInt64Ptr(p *int64) string {
	if p == nil {
		return "直连"
	}
	return fmt.Sprintf("#%d", *p)
}

func formatOptionalSuffix(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	return " · " + truncateLifecycleText(s, 180)
}

func buildProfileUpdateSummary(in *UpdateAccountLifecycleProfileInput) string {
	parts := make([]string, 0, 5)
	if in.ArchiveReason != nil {
		parts = append(parts, "归档原因="+*in.ArchiveReason)
	}
	if in.UpgradeStatus != nil {
		parts = append(parts, "升级状态="+strings.TrimSpace(*in.UpgradeStatus))
	}
	if in.SourceBatch != nil {
		parts = append(parts, "批次="+strings.TrimSpace(*in.SourceBatch))
	}
	if in.MonthlyCost != nil {
		parts = append(parts, fmt.Sprintf("月费=%.2f", *in.MonthlyCost))
	} else if in.ClearMonthlyCost {
		parts = append(parts, "清空月费")
	}
	if in.ReviewNotes != nil {
		parts = append(parts, "更新复盘备注")
	}
	if len(parts) == 0 {
		return "更新档案信息"
	}
	return strings.Join(parts, " · ")
}
