package service

import (
	"context"
	"strings"
	"time"
)

// sub2api-z: 账号生命周期脱敏迁移导出（兼容 sentinel-migration-v1 格式，绝不导出凭据/Token）。

const (
	LifecycleMigrationFormat  = "sentinel-migration-v1"
	LifecycleMigrationVersion = 1
)

// LifecycleMigrationExportFilter controls which accounts are included in the migration bundle.
type LifecycleMigrationExportFilter struct {
	Scope    string // "all" | "active" | "paid_active" | "expired_free" | "archived"
	Platform string // "openai" (default) | "all" | specific platform
}

// LifecycleMigrationPlanStep matches sentinel-migration-v1 PlanStep (Unix ms timestamps).
type LifecycleMigrationPlanStep struct {
	Plan   string `json:"plan"`
	At     int64  `json:"at"`
	Source string `json:"source"`
	Note   string `json:"note,omitempty"`
}

// LifecycleMigrationSegment matches sentinel-migration-v1 TimelineSegment (Unix ms timestamps).
type LifecycleMigrationSegment struct {
	State  string `json:"state"`
	Start  int64  `json:"start"`
	End    *int64 `json:"end,omitempty"`
	Last   int64  `json:"last"`
	Rounds uint32 `json:"rounds"`
	Blips  uint32 `json:"blips"`
}

// LifecycleMigrationEvent matches sentinel-migration-v1 LifecycleEvent.
type LifecycleMigrationEvent struct {
	At     int64  `json:"at"`
	Kind   string `json:"kind"`
	Title  string `json:"title"`
	Detail string `json:"detail,omitempty"`
}

// LifecycleMigratedAccount matches sentinel-migration-v1 MigratedAccount (zero secrets/tokens).
type LifecycleMigratedAccount struct {
	LegacyID              string                       `json:"legacyId"`
	UpstreamAccountID     *string                      `json:"upstreamAccountId,omitempty"`
	Email                 *string                      `json:"email,omitempty"`
	AccountName           string                       `json:"accountName"`
	Platform              string                       `json:"platform,omitempty"`
	CurrentPlan           *string                      `json:"currentPlan,omitempty"`
	Stage                 string                       `json:"stage"`
	ArchiveReason         string                       `json:"archiveReason"`
	SourceBatch           string                       `json:"sourceBatch"`
	Notes                 string                       `json:"notes"`
	BillingRegion         *string                      `json:"billingRegion,omitempty"`
	MonthlyCost           *float64                     `json:"monthlyCost,omitempty"`
	MonthlyCostCurrency   string                       `json:"monthlyCostCurrency"`
	SubscriptionExpiresAt *string                      `json:"subscriptionExpiresAt,omitempty"`
	SubscriptionWillRenew *bool                        `json:"subscriptionWillRenew,omitempty"`
	FirstSeenAt           *int64                       `json:"firstSeenAt,omitempty"`
	ArchivedAt            *int64                       `json:"archivedAt,omitempty"`
	PlanHistory           []LifecycleMigrationPlanStep `json:"planHistory"`
	Segments              []LifecycleMigrationSegment  `json:"segments"`
	MigratedUSD           float64                      `json:"migratedUsd"`
	MigratedTokens        uint64                       `json:"migratedTokens"`
	MigratedRequests      uint64                       `json:"migratedRequests"`
	TimelineRuns          []any                        `json:"timelineRuns"`
	Bars                  map[string][]any             `json:"bars"`
	BarNames              map[string]string            `json:"barNames"`
	Events                []LifecycleMigrationEvent    `json:"events"`
}

// LifecycleMigrationBundle is the top-level sentinel-migration-v1 export document.
type LifecycleMigrationBundle struct {
	Format     string                     `json:"format"`
	Version    uint32                     `json:"version"`
	Source     string                     `json:"source"`
	Scope      string                     `json:"scope"`
	Platform   string                     `json:"platform"`
	ExportedAt int64                      `json:"exportedAt"`
	ProbeCases []any                      `json:"probeCases"`
	Accounts   []LifecycleMigratedAccount `json:"accounts"`
}

// NormalizeLifecycleMigrationFilter validates and normalizes scope/platform export parameters.
func NormalizeLifecycleMigrationFilter(filter LifecycleMigrationExportFilter) LifecycleMigrationExportFilter {
	scope := strings.ToLower(strings.TrimSpace(filter.Scope))
	switch scope {
	case LifecycleStageActive, LifecycleStagePaidActive, LifecycleStageExpiredFree, LifecycleStageArchived, LifecycleStageAll:
	default:
		scope = LifecycleStageAll
	}
	platform := strings.ToLower(strings.TrimSpace(filter.Platform))
	if platform == "" {
		platform = PlatformOpenAI
	}
	return LifecycleMigrationExportFilter{
		Scope:    scope,
		Platform: platform,
	}
}

// ExportMigrationBundle builds a credential-free sentinel-migration-v1 JSON bundle.
func (s *AccountLifecycleService) ExportMigrationBundle(ctx context.Context, filter LifecycleMigrationExportFilter) (*LifecycleMigrationBundle, error) {
	if s == nil || s.repo == nil {
		return nil, ErrServiceUnavailable
	}
	normalized := NormalizeLifecycleMigrationFilter(filter)
	accounts, err := s.repo.ExportMigrationAccounts(ctx, normalized)
	if err != nil {
		return nil, err
	}
	if accounts == nil {
		accounts = []LifecycleMigratedAccount{}
	}
	return &LifecycleMigrationBundle{
		Format:     LifecycleMigrationFormat,
		Version:    LifecycleMigrationVersion,
		Source:     "sub2api-z",
		Scope:      normalized.Scope,
		Platform:   normalized.Platform,
		ExportedAt: time.Now().UTC().UnixMilli(),
		ProbeCases: []any{},
		Accounts:   accounts,
	}, nil
}
