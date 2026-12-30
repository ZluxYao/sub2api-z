package service

import (
	"context"
	"errors"
	"time"

	reauthruntimez "github.com/Wei-Shaw/sub2api/internal/reauthruntime_z"
)

// sub2api-z: 凭据管理与候补号池核心类型与仓储接口。

var ErrCredentialPoolInvalidInput = errors.New("invalid credential pool input")

const (
	CredentialSourcePassword2FA  = "password_2fa"
	CredentialSourceOAuthAccount = "oauth_account"

	CredentialItemCandidate = "candidate"
	CredentialItemLoggingIn = "logging_in"
	CredentialItemVerifying = "verifying"
	CredentialItemActive    = "active"
	CredentialItemKicked    = "kicked"
	CredentialItemFailed    = "failed"
	CredentialItemDisabled  = "disabled"

	CredentialKickActionPause     = "pause"
	CredentialKickActionMoveGroup = "move_group"
	CredentialKickActionDelete    = "delete"

	CredentialEngineLocalWorker   = "local_worker"
	CredentialEngineSessionStudio = "session_studio"

	CredentialProxyModeAutoPool = "auto_pool"
	CredentialProxyModeFixed    = "fixed"
	CredentialProxyModeNone     = "none"

	CredentialJobQueued    = "queued"
	CredentialJobRunning   = "running"
	CredentialJobSucceeded = "succeeded"
	CredentialJobFailed    = "failed"
	CredentialJobCancelled = "cancelled"
)

type CredentialPoolSettings struct {
	Enabled                 bool       `json:"enabled"`
	TargetGroupIDs          []int64    `json:"target_group_ids"`
	MinOnlineCount          int        `json:"min_online_count"`
	KickOnDead              bool       `json:"kick_on_dead"`
	KickOnDegraded          bool       `json:"kick_on_degraded"`
	KickOnQuotaExhausted    bool       `json:"kick_on_quota_exhausted"`
	KickAction              string     `json:"kick_action"`
	KickTargetGroupID       int64      `json:"kick_target_group_id"`
	VerifyBeforeOnline      bool       `json:"verify_before_online"`
	LoginEngine             string     `json:"login_engine"`
	SessionStudioURL        string     `json:"session_studio_url"`
	SessionStudioHeadersEnc string     `json:"-"`
	HasSessionStudioHeaders bool       `json:"has_session_studio_headers"`
	ProxyMode               string     `json:"proxy_mode"`
	FixedProxyID            int64      `json:"fixed_proxy_id"`
	RequireProxy            bool       `json:"require_proxy"`
	MaxReplenishPerHour     int        `json:"max_replenish_per_hour"`
	MaxConsecutiveFailures  int        `json:"max_consecutive_failures"`
	DefaultConcurrency      int        `json:"default_concurrency"`
	DefaultPriority         int        `json:"default_priority"`
	CheckIntervalSeconds    int        `json:"check_interval_seconds"`
	WorkerConcurrency       int        `json:"worker_concurrency"`
	ConsecutiveFailures     int        `json:"consecutive_failures"`
	AutoPausedReason        string     `json:"auto_paused_reason"`
	UpdatedAt               *time.Time `json:"updated_at,omitempty"`
}

func DefaultCredentialPoolSettings() *CredentialPoolSettings {
	return &CredentialPoolSettings{
		Enabled:                false,
		TargetGroupIDs:         []int64{},
		MinOnlineCount:         5,
		KickOnDead:             true,
		KickOnDegraded:         true,
		KickOnQuotaExhausted:   false,
		KickAction:             CredentialKickActionPause,
		KickTargetGroupID:      0,
		VerifyBeforeOnline:     true,
		LoginEngine:            CredentialEngineLocalWorker,
		ProxyMode:              CredentialProxyModeAutoPool,
		MaxReplenishPerHour:    5,
		MaxConsecutiveFailures: 3,
		DefaultConcurrency:     5,
		DefaultPriority:        10,
		CheckIntervalSeconds:   60,
		WorkerConcurrency:      2,
	}
}

type UpdateCredentialPoolSettingsInput struct {
	Enabled              *bool             `json:"enabled"`
	TargetGroupIDs       []int64           `json:"target_group_ids"`
	MinOnlineCount       *int              `json:"min_online_count"`
	KickOnDead           *bool             `json:"kick_on_dead"`
	KickOnDegraded       *bool             `json:"kick_on_degraded"`
	KickOnQuotaExhausted *bool             `json:"kick_on_quota_exhausted"`
	KickAction           *string           `json:"kick_action"`
	KickTargetGroupID    *int64            `json:"kick_target_group_id"`
	VerifyBeforeOnline   *bool             `json:"verify_before_online"`
	LoginEngine          *string           `json:"login_engine"`
	SessionStudioURL     *string           `json:"session_studio_url"`
	SessionStudioHeaders map[string]string `json:"session_studio_headers,omitempty"`
	ClearStudioHeaders   bool              `json:"clear_studio_headers,omitempty"`
	ProxyMode            *string           `json:"proxy_mode"`
	FixedProxyID         *int64            `json:"fixed_proxy_id"`
	RequireProxy         *bool             `json:"require_proxy"`
	MaxReplenishPerHour  *int              `json:"max_replenish_per_hour"`
	MaxConsecutiveFail   *int              `json:"max_consecutive_failures"`
	DefaultConcurrency   *int              `json:"default_concurrency"`
	DefaultPriority      *int              `json:"default_priority"`
	CheckIntervalSeconds *int              `json:"check_interval_seconds"`
	WorkerConcurrency    *int              `json:"worker_concurrency"`
}

type CredentialPoolItem struct {
	ID             int64      `json:"id"`
	Email          string     `json:"email"`
	Label          string     `json:"label"`
	PlanHint       string     `json:"plan_hint"`
	SourceKind     string     `json:"source_kind"`
	PasswordEnc    string     `json:"-"`
	TOTPSecretEnc  string     `json:"-"`
	HasPassword    bool       `json:"has_password"`
	HasTOTP        bool       `json:"has_totp"`
	BoundAccountID int64      `json:"bound_account_id"`
	ProxyID        int64      `json:"proxy_id"`
	Status         string     `json:"status"`
	SortOrder      int        `json:"sort_order"`
	FailCount      int        `json:"fail_count"`
	LastError      string     `json:"last_error"`
	KickedReason   string     `json:"kicked_reason"`
	PromotedAt     *time.Time `json:"promoted_at,omitempty"`
	KickedAt       *time.Time `json:"kicked_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`

	// Live account enrichment (populated at read time).
	AccountName        string `json:"account_name,omitempty"`
	AccountStatus      string `json:"account_status,omitempty"`
	AccountSchedulable *bool  `json:"account_schedulable,omitempty"`
	MonitorStatus      string `json:"monitor_status,omitempty"`
}

type CredentialPoolJob struct {
	ID           int64      `json:"id"`
	ItemID       int64      `json:"item_id"`
	ItemEmail    string     `json:"item_email,omitempty"`
	TriggerType  string     `json:"trigger_type"`
	Engine       string     `json:"engine"`
	Status       string     `json:"status"`
	Stage        string     `json:"stage"`
	WorkerID     string     `json:"worker_id"`
	ProxyID      int64      `json:"proxy_id"`
	ErrorCode    string     `json:"error_code"`
	ErrorMessage string     `json:"error_message"`
	CreatedAt    time.Time  `json:"created_at"`
	StartedAt    *time.Time `json:"started_at,omitempty"`
	FinishedAt   *time.Time `json:"finished_at,omitempty"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

type CredentialPoolEvent struct {
	ID        int64          `json:"id"`
	EventType string         `json:"event_type"`
	ItemID    int64          `json:"item_id"`
	AccountID int64          `json:"account_id"`
	Summary   string         `json:"summary"`
	Detail    map[string]any `json:"detail,omitempty"`
	CreatedAt time.Time      `json:"created_at"`
}

type CredentialPoolOverview struct {
	Settings              *CredentialPoolSettings `json:"settings"`
	Vault                 CredentialVaultStatus   `json:"vault"`
	Runtime               reauthruntimez.Status   `json:"runtime"`
	WorkerOnline          bool                    `json:"worker_online"`
	WorkerLastHeartbeatAt *time.Time              `json:"worker_last_heartbeat_at,omitempty"`
	OnlineHealthyCount    int                     `json:"online_healthy_count"`
	OnlineDeadCount       int                     `json:"online_dead_count"`
	OnlineDegradedCount   int                     `json:"online_degraded_count"`
	OnlineTotalInTargets  int                     `json:"online_total_in_targets"`
	InFlightCount         int                     `json:"in_flight_count"`
	CandidateCount        int                     `json:"candidate_count"`
	Candidate2FACount     int                     `json:"candidate_2fa_count"`
	CandidateOAuthCount   int                     `json:"candidate_oauth_count"`
	ActiveItemCount       int                     `json:"active_item_count"`
	FailedItemCount       int                     `json:"failed_item_count"`
	KickedItemCount       int                     `json:"kicked_item_count"`
	ReplenishedLastHour   int                     `json:"replenished_last_hour"`
	ReplenishedToday      int                     `json:"replenished_today"`
	KickedToday           int                     `json:"kicked_today"`
}

type BatchImportCredentialsInput struct {
	Lines        string `json:"lines"`
	Label        string `json:"label"`
	PlanHint     string `json:"plan_hint"`
	ProxyID      int64  `json:"proxy_id"`
	AutoLoginNow bool   `json:"auto_login_now"`
}

type BatchImportCredentialsResult struct {
	Imported int      `json:"imported"`
	Updated  int      `json:"updated"`
	Skipped  int      `json:"skipped"`
	Queued   int      `json:"queued"`
	Errors   []string `json:"errors,omitempty"`
}

type BindStandbyAccountsInput struct {
	AccountIDs []int64 `json:"account_ids"`
	Label      string  `json:"label"`
	PlanHint   string  `json:"plan_hint"`
}

type UpdateCredentialItemInput struct {
	Label      *string `json:"label"`
	PlanHint   *string `json:"plan_hint"`
	SortOrder  *int    `json:"sort_order"`
	ProxyID    *int64  `json:"proxy_id"`
	Status     *string `json:"status"`
	Password   *string `json:"password"`
	TOTPSecret *string `json:"totp_secret"`
}

type CredentialPoolCycleSummary struct {
	OnlineHealthyBefore int  `json:"online_healthy_before"`
	KickedCount         int  `json:"kicked_count"`
	PromotedCount       int  `json:"promoted_count"`
	QueuedLoginCount    int  `json:"queued_login_count"`
	AutoPaused          bool `json:"auto_paused"`
	AutoPausedReason    string `json:"auto_paused_reason,omitempty"`
}

// WorkerClaimedJob is returned to the authenticated local browserless worker.
type WorkerClaimedJob struct {
	JobID      int64  `json:"job_id"`
	ItemID     int64  `json:"item_id"`
	Email      string `json:"email"`
	Password   string `json:"password"`
	TOTPSecret string `json:"totp_secret,omitempty"`
	ProxyURL   string `json:"proxy_url,omitempty"`
	PlanHint   string `json:"plan_hint,omitempty"`
}

type WorkerCompleteJobInput struct {
	WorkerID         string `json:"worker_id"`
	AccessToken      string `json:"access_token"`
	RefreshToken     string `json:"refresh_token"`
	IDToken          string `json:"id_token"`
	ExpiresIn        int64  `json:"expires_in"`
	Email            string `json:"email"`
	PlanType         string `json:"plan_type"`
	ChatGPTAccountID string `json:"chatgpt_account_id"`
	ChatGPTUserID    string `json:"chatgpt_user_id"`
	OrganizationID   string `json:"organization_id"`
}

type WorkerFailJobInput struct {
	WorkerID     string `json:"worker_id"`
	Stage        string `json:"stage"`
	ErrorCode    string `json:"error_code"`
	ErrorMessage string `json:"error_message"`
}

type WorkerProgressInput struct {
	WorkerID string `json:"worker_id"`
	Stage    string `json:"stage"`
}

type CredentialPoolRepository interface {
	GetSettings(ctx context.Context) (*CredentialPoolSettings, error)
	SaveSettings(ctx context.Context, s *CredentialPoolSettings) (*CredentialPoolSettings, error)
	UpdateRuntimeGuardState(ctx context.Context, consecutiveFailures int, autoPausedReason string) error

	ListItems(ctx context.Context, status, search string, limit int) ([]CredentialPoolItem, error)
	GetItemByID(ctx context.Context, id int64) (*CredentialPoolItem, error)
	GetItemByEmail(ctx context.Context, email string) (*CredentialPoolItem, error)
	GetItemByBoundAccountID(ctx context.Context, accountID int64) (*CredentialPoolItem, error)
	CreateItem(ctx context.Context, item *CredentialPoolItem) (*CredentialPoolItem, error)
	UpdateItem(ctx context.Context, item *CredentialPoolItem) (*CredentialPoolItem, error)
	DeleteItem(ctx context.Context, id int64) error
	NextCandidates(ctx context.Context, limit int) ([]CredentialPoolItem, error)

	CreateJob(ctx context.Context, job *CredentialPoolJob) (*CredentialPoolJob, error)
	GetJobByID(ctx context.Context, id int64) (*CredentialPoolJob, error)
	ListJobs(ctx context.Context, limit int) ([]CredentialPoolJob, error)
	ClaimNextQueuedJob(ctx context.Context, workerID string) (*CredentialPoolJob, error)
	UpdateJobStage(ctx context.Context, jobID int64, stage string) error
	FinishJob(ctx context.Context, jobID int64, status, stage, errCode, errMsg string) error
	HasActiveJobForItem(ctx context.Context, itemID int64) (bool, error)
	FailStaleRunningJobs(ctx context.Context, olderThan time.Time) (int64, error)

	AppendEvent(ctx context.Context, ev *CredentialPoolEvent) error
	ListEvents(ctx context.Context, limit int) ([]CredentialPoolEvent, error)
	CountEventsSince(ctx context.Context, eventType string, since time.Time) (int, error)

	GetMonitorStatuses(ctx context.Context, accountIDs []int64) (map[int64]string, error)
}
