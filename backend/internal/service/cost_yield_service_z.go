package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
)

// sub2api-z: 成本与产出（月度每日 Token / 标准金额 USD + 一级总账与二级拆分成本台账）核心业务服务。

const (
	CostYieldScopeAll     = "all"
	CostYieldScopeUser    = "user"
	CostYieldScopeAccount = "account"
	CostYieldScopeAPIKey  = "api_key"

	CostScopeGlobal  = "global"
	CostScopeUser    = "user"
	CostScopeAccount = "account"
	CostScopeAPIKey  = "api_key"

	CostCategoryAccount = "account"
	CostCategoryProxyIP = "proxy_ip"
	CostCategoryServer  = "server"
	CostCategoryChannel = "channel"
	CostCategoryOther   = "other"

	CostCurrencyCNY = "CNY"
	CostCurrencyUSD = "USD"

	DefaultUSDToCNYRate = 7.25
	DefaultDiscountZhe  = 3.0
)

var (
	ErrCostYieldInvalidInput = errors.New("invalid cost yield input")
	ErrCostEntryNotFound     = errors.New("cost ledger entry not found")
)

var validCostCategories = map[string]bool{
	CostCategoryAccount: true,
	CostCategoryProxyIP: true,
	CostCategoryServer:  true,
	CostCategoryChannel: true,
	CostCategoryOther:   true,
}

var costCategoryOrder = []string{
	CostCategoryAccount,
	CostCategoryProxyIP,
	CostCategoryServer,
	CostCategoryChannel,
	CostCategoryOther,
}

// CostYieldSettings stores global cost-yield preferences.
type CostYieldSettings struct {
	DefaultUSDToCNY    float64    `json:"default_usd_to_cny"`
	DefaultDiscountZhe float64    `json:"default_discount_zhe"`
	UpdatedAt          *time.Time `json:"updated_at,omitempty"`
}

// CostYieldAllTimeLedgerTotals holds cumulative cost ledger totals across all history.
type CostYieldAllTimeLedgerTotals struct {
	EntriesCount int     `json:"entries_count"`
	TotalCNY     float64 `json:"total_cny"`
	TotalUSD     float64 `json:"total_usd"`
}

// CostYieldTarget represents a selectable account or API key.
type CostYieldTarget struct {
	Type        string `json:"type"` // "account" | "api_key"
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Subtitle    string `json:"subtitle,omitempty"`
	Platform    string `json:"platform,omitempty"`
	AccountType string `json:"account_type,omitempty"`
	PlanType    string `json:"plan_type,omitempty"`
	Status      string `json:"status,omitempty"`
	Archived    bool   `json:"archived,omitempty"`
}

// CostYieldDailyUsage is the raw per-day usage row queried from usage_logs / archival stats.
type CostYieldDailyUsage struct {
	Date                string  `json:"date"`
	Requests            int64   `json:"requests"`
	InputTokens         int64   `json:"input_tokens"`
	OutputTokens        int64   `json:"output_tokens"`
	CacheCreationTokens int64   `json:"cache_creation_tokens"`
	CacheReadTokens     int64   `json:"cache_read_tokens"`
	TotalTokens         int64   `json:"total_tokens"`
	StandardCostUSD     float64 `json:"standard_cost_usd"`
	ActualCostUSD       float64 `json:"actual_cost_usd"`
	AccountCostUSD      float64 `json:"account_cost_usd"`
}

// CostYieldDailyPoint is a single calendar day point in the monthly overview.
type CostYieldDailyPoint struct {
	Date                string  `json:"date"`
	Day                 int     `json:"day"`
	Weekday             int     `json:"weekday"` // 0=Sun .. 6=Sat
	Requests            int64   `json:"requests"`
	InputTokens         int64   `json:"input_tokens"`
	OutputTokens        int64   `json:"output_tokens"`
	CacheCreationTokens int64   `json:"cache_creation_tokens"`
	CacheReadTokens     int64   `json:"cache_read_tokens"`
	TotalTokens         int64   `json:"total_tokens"`
	StandardCostUSD     float64 `json:"standard_cost_usd"`
	ActualCostUSD       float64 `json:"actual_cost_usd"`
	AccountCostUSD      float64 `json:"account_cost_usd"`
	CacheHitRate        float64 `json:"cache_hit_rate"`
	CostCNY             float64 `json:"cost_cny"`
	CostUSD             float64 `json:"cost_usd"`
}

// CostLedgerItem is a level-2 split line item under a level-1 cost entry.
type CostLedgerItem struct {
	ID            int64     `json:"id"`
	EntryID       int64     `json:"entry_id"`
	Category      string    `json:"category"`
	Label         string    `json:"label"`
	InputCurrency string    `json:"input_currency"`
	AmountCNY     float64   `json:"amount_cny"`
	AmountUSD     float64   `json:"amount_usd"`
	ExchangeRate  float64   `json:"exchange_rate"`
	ScopeType     string    `json:"scope_type"` // "global" | "account" | "api_key"
	ScopeID       *int64    `json:"scope_id,omitempty"`
	ScopeName     string    `json:"scope_name,omitempty"`
	Note          string    `json:"note"`
	SortOrder     int       `json:"sort_order"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// CostLedgerEntry is a level-1 cost batch / budget record with optional level-2 splits.
type CostLedgerEntry struct {
	ID              int64            `json:"id"`
	BillingMonth    string           `json:"billing_month"` // YYYY-MM
	EntryDate       string           `json:"entry_date"`    // YYYY-MM-DD
	Title           string           `json:"title"`
	DefaultCategory string           `json:"default_category"` // category for unsplit remainder, default "account"
	InputCurrency   string           `json:"input_currency"`   // "CNY" | "USD"
	AmountCNY       float64          `json:"amount_cny"`
	AmountUSD       float64          `json:"amount_usd"`
	ExchangeRate    float64          `json:"exchange_rate"`
	ScopeType       string           `json:"scope_type"` // "global" | "account" | "api_key"
	ScopeID         *int64           `json:"scope_id,omitempty"`
	ScopeName       string           `json:"scope_name,omitempty"`
	Note            string           `json:"note"`
	Items           []CostLedgerItem `json:"items"`
	AllocatedCNY    float64          `json:"allocated_cny"`
	AllocatedUSD    float64          `json:"allocated_usd"`
	UnallocatedCNY  float64          `json:"unallocated_cny"`
	UnallocatedUSD  float64          `json:"unallocated_usd"`
	CreatedAt       time.Time        `json:"created_at"`
	UpdatedAt       time.Time        `json:"updated_at"`
}

// CostCategoryBreakdown summarizes cost by category (including unsplit remainder attributed to entry.DefaultCategory).
type CostCategoryBreakdown struct {
	Category     string  `json:"category"`
	AmountCNY    float64 `json:"amount_cny"`
	AmountUSD    float64 `json:"amount_usd"`
	SharePercent float64 `json:"share_percent"`
}

// CostYieldPeakDay records the highest standard-USD (or token) day in the month.
type CostYieldPeakDay struct {
	Date            string  `json:"date"`
	TotalTokens     int64   `json:"total_tokens"`
	StandardCostUSD float64 `json:"standard_cost_usd"`
}

// CostYieldSummary holds aggregated monthly KPIs and unit-cost linkage metrics.
type CostYieldSummary struct {
	TotalRequests       int64                   `json:"total_requests"`
	ActiveDays          int                     `json:"active_days"`
	InputTokens         int64                   `json:"input_tokens"`
	OutputTokens        int64                   `json:"output_tokens"`
	CacheCreationTokens int64                   `json:"cache_creation_tokens"`
	CacheReadTokens     int64                   `json:"cache_read_tokens"`
	TotalTokens         int64                   `json:"total_tokens"`
	CacheHitRate        float64                 `json:"cache_hit_rate"`
	StandardCostUSD     float64                 `json:"standard_cost_usd"`
	ActualCostUSD       float64                 `json:"actual_cost_usd"`
	AccountCostUSD      float64                 `json:"account_cost_usd"`
	AvgDailyTokens      float64                 `json:"avg_daily_tokens"`
	AvgDailyStandardUSD float64                 `json:"avg_daily_standard_usd"`
	PeakDay             *CostYieldPeakDay       `json:"peak_day,omitempty"`
	RecordedCostCNY     float64                 `json:"recorded_cost_cny"`
	RecordedCostUSD     float64                 `json:"recorded_cost_usd"`
	GlobalCostCNY       float64                 `json:"global_cost_cny"`
	GlobalCostUSD       float64                 `json:"global_cost_usd"`
	AllTimeCostCNY      float64                 `json:"all_time_cost_cny"`
	AllTimeCostUSD      float64                 `json:"all_time_cost_usd"`
	AllTimeEntriesCount int                     `json:"all_time_entries_count"`
	ScopedEntriesCount  int                     `json:"scoped_entries_count"`
	CNYPerStandardUSD   *float64                `json:"cny_per_standard_usd"`
	USDPerStandardUSD   *float64                `json:"usd_per_standard_usd"`
	CostPerMillionCNY   *float64                `json:"cost_per_million_cny"`
	CostPerMillionUSD   *float64                `json:"cost_per_million_usd"`
	CostBreakdown       []CostCategoryBreakdown `json:"cost_breakdown"`
}

// CostYieldOverview is the top-level payload for the Cost & Yield page.
type CostYieldOverview struct {
	Month        string                `json:"month"`
	StartDate    string                `json:"start_date"`
	EndDate      string                `json:"end_date"`
	IsCustom     bool                  `json:"is_custom"`
	AllTime      bool                  `json:"all_time"`
	DaysInMonth  int                   `json:"days_in_month"`
	Timezone     string                `json:"timezone"`
	QueriedAt    string                `json:"queried_at"`
	LatestDataAt string                `json:"latest_data_at"`
	Scope        string                `json:"scope"`
	Target       *CostYieldTarget      `json:"target,omitempty"`
	Settings     CostYieldSettings     `json:"settings"`
	Summary      CostYieldSummary      `json:"summary"`
	Daily        []CostYieldDailyPoint `json:"daily"`
	Entries      []CostLedgerEntry     `json:"entries"`
}

// SaveCostLedgerItemInput is the payload for creating/updating a level-2 split item.
type SaveCostLedgerItemInput struct {
	Category      string   `json:"category"`
	Label         string   `json:"label"`
	InputCurrency string   `json:"input_currency"`
	AmountCNY     *float64 `json:"amount_cny"`
	AmountUSD     *float64 `json:"amount_usd"`
	ExchangeRate  *float64 `json:"exchange_rate"`
	ScopeType     string   `json:"scope_type"`
	ScopeID       *int64   `json:"scope_id"`
	ScopeName     string   `json:"scope_name"`
	Note          string   `json:"note"`
}

// SaveCostLedgerEntryInput is the payload for creating/updating a level-1 cost entry and its splits.
type SaveCostLedgerEntryInput struct {
	BillingMonth    string                    `json:"billing_month"`
	EntryDate       string                    `json:"entry_date"`
	Title           string                    `json:"title"`
	DefaultCategory string                    `json:"default_category"`
	InputCurrency   string                    `json:"input_currency"`
	AmountCNY       *float64                  `json:"amount_cny"`
	AmountUSD       *float64                  `json:"amount_usd"`
	ExchangeRate    *float64                  `json:"exchange_rate"`
	ScopeType       string                    `json:"scope_type"`
	ScopeID         *int64                    `json:"scope_id"`
	ScopeName       string                    `json:"scope_name"`
	Note            string                    `json:"note"`
	Items           []SaveCostLedgerItemInput `json:"items"`
}

// CostYieldRepository defines persistence and analytics queries for Cost & Yield.
type CostYieldRepository interface {
	GetSettings(ctx context.Context) (*CostYieldSettings, error)
	UpsertSettings(ctx context.Context, defaultUSDToCNY, defaultDiscountZhe float64) (*CostYieldSettings, error)
	GetAllTimeLedgerTotals(ctx context.Context) (*CostYieldAllTimeLedgerTotals, error)
	ListEntriesByMonth(ctx context.Context, billingMonth string) ([]CostLedgerEntry, error)
	ListEntriesByDateRange(ctx context.Context, startDate, endDate string) ([]CostLedgerEntry, error)
	ListAllEntries(ctx context.Context) ([]CostLedgerEntry, error)
	GetEntryByID(ctx context.Context, id int64) (*CostLedgerEntry, error)
	CreateEntry(ctx context.Context, entry *CostLedgerEntry) (*CostLedgerEntry, error)
	UpdateEntry(ctx context.Context, entry *CostLedgerEntry) (*CostLedgerEntry, error)
	DeleteEntry(ctx context.Context, id int64) error
	QueryDailyUsage(ctx context.Context, startTime, endTime time.Time, tzName, scope string, targetID int64) ([]CostYieldDailyUsage, error)
	QueryAllTimeDailyUsage(ctx context.Context, tzName, scope string, targetID int64) ([]CostYieldDailyUsage, error)
	SearchTargets(ctx context.Context, targetType, query string, limit int) ([]CostYieldTarget, error)
	ResolveTarget(ctx context.Context, targetType string, targetID int64) (*CostYieldTarget, error)
}

// CostYieldService coordinates monthly yield queries and two-level cost ledger operations.
type CostYieldService struct {
	repo CostYieldRepository
}

// NewCostYieldService constructs a CostYieldService.
func NewCostYieldService(repo CostYieldRepository) *CostYieldService {
	return &CostYieldService{repo: repo}
}

// GetSettings returns the persisted default FX and discount settings.
func (s *CostYieldService) GetSettings(ctx context.Context) (*CostYieldSettings, error) {
	if s == nil || s.repo == nil {
		return &CostYieldSettings{
			DefaultUSDToCNY:    DefaultUSDToCNYRate,
			DefaultDiscountZhe: DefaultDiscountZhe,
		}, nil
	}
	cfg, err := s.repo.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	if cfg == nil {
		return &CostYieldSettings{
			DefaultUSDToCNY:    DefaultUSDToCNYRate,
			DefaultDiscountZhe: DefaultDiscountZhe,
		}, nil
	}
	if cfg.DefaultUSDToCNY <= 0 {
		cfg.DefaultUSDToCNY = DefaultUSDToCNYRate
	}
	if cfg.DefaultDiscountZhe <= 0 {
		cfg.DefaultDiscountZhe = DefaultDiscountZhe
	}
	return cfg, nil
}

// UpdateSettings updates the default USD->CNY exchange rate and/or default discount (折).
func (s *CostYieldService) UpdateSettings(ctx context.Context, defaultUSDToCNY, defaultDiscountZhe *float64) (*CostYieldSettings, error) {
	cur, err := s.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	rate := cur.DefaultUSDToCNY
	discount := cur.DefaultDiscountZhe

	if defaultUSDToCNY != nil {
		v := *defaultUSDToCNY
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0.01 || v > 1000 {
			return nil, fmt.Errorf("%w: default_usd_to_cny must be between 0.01 and 1000", ErrCostYieldInvalidInput)
		}
		rate = costYieldRound(v, 4)
	}
	if defaultDiscountZhe != nil {
		v := *defaultDiscountZhe
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0.01 || v > 100 {
			return nil, fmt.Errorf("%w: default_discount_zhe must be between 0.01 and 100", ErrCostYieldInvalidInput)
		}
		discount = costYieldRound(v, 4)
	}
	return s.repo.UpsertSettings(ctx, rate, discount)
}

// SearchTargets searches users, accounts, or API keys for the target selector.
func (s *CostYieldService) SearchTargets(ctx context.Context, targetType, query string, limit int) ([]CostYieldTarget, error) {
	targetType = strings.ToLower(strings.TrimSpace(targetType))
	if targetType != CostYieldScopeUser && targetType != CostYieldScopeAccount && targetType != CostYieldScopeAPIKey {
		return nil, fmt.Errorf("%w: type must be user, account, or api_key", ErrCostYieldInvalidInput)
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	return s.repo.SearchTargets(ctx, targetType, strings.TrimSpace(query), limit)
}

// GetOverview returns the complete daily token/USD series (for a natural month, custom date range, or all time),
// cost ledger entries, and linked cost metrics.
func (s *CostYieldService) GetOverview(ctx context.Context, monthStr, startDateStr, endDateStr string, allTime bool, scope string, targetID int64) (*CostYieldOverview, error) {
	loc := effectiveCostYieldLocation()
	tzName := effectiveCostYieldTimezoneName()
	now := timezone.Now().In(loc)

	var (
		rangeStart      time.Time
		rangeEndExcl    time.Time
		startDateNorm   string
		endDateNorm     string
		normalizedMonth string
		totalDays       int
		isCustom        bool
	)

	startDateStr = strings.TrimSpace(startDateStr)
	endDateStr = strings.TrimSpace(endDateStr)
	if allTime {
		normalizedMonth = now.Format("2006-01")
	} else if startDateStr != "" || endDateStr != "" {
		if startDateStr == "" || endDateStr == "" {
			return nil, fmt.Errorf("%w: both start_date and end_date are required for custom range", ErrCostYieldInvalidInput)
		}
		st, err := time.ParseInLocation("2006-01-02", startDateStr, loc)
		if err != nil {
			return nil, fmt.Errorf("%w: start_date must be YYYY-MM-DD", ErrCostYieldInvalidInput)
		}
		et, err := time.ParseInLocation("2006-01-02", endDateStr, loc)
		if err != nil {
			return nil, fmt.Errorf("%w: end_date must be YYYY-MM-DD", ErrCostYieldInvalidInput)
		}
		if et.Before(st) {
			return nil, fmt.Errorf("%w: end_date must not be before start_date", ErrCostYieldInvalidInput)
		}
		totalDays = int(et.Sub(st).Hours()/24) + 1
		if totalDays > 366 {
			return nil, fmt.Errorf("%w: date range cannot exceed 366 days", ErrCostYieldInvalidInput)
		}
		rangeStart = st
		rangeEndExcl = et.AddDate(0, 0, 1)
		startDateNorm = st.Format("2006-01-02")
		endDateNorm = et.Format("2006-01-02")
		normalizedMonth = st.Format("2006-01")
		isCustom = true
	} else {
		year, month, normMonth, err := parseBillingMonth(monthStr, loc)
		if err != nil {
			return nil, err
		}
		rangeStart = time.Date(year, month, 1, 0, 0, 0, 0, loc)
		rangeEndExcl = rangeStart.AddDate(0, 1, 0)
		lastDay := rangeEndExcl.AddDate(0, 0, -1)
		totalDays = lastDay.Day()
		startDateNorm = rangeStart.Format("2006-01-02")
		endDateNorm = lastDay.Format("2006-01-02")
		normalizedMonth = normMonth
	}

	scope = normalizeOverviewScope(scope)
	if scope != CostYieldScopeAll && targetID <= 0 {
		return nil, fmt.Errorf("%w: target_id is required when scope is %s", ErrCostYieldInvalidInput, scope)
	}

	settings, err := s.GetSettings(ctx)
	if err != nil {
		return nil, err
	}

	allTimeTotals, _ := s.repo.GetAllTimeLedgerTotals(ctx)

	var target *CostYieldTarget
	if scope != CostYieldScopeAll {
		target, err = s.repo.ResolveTarget(ctx, scope, targetID)
		if err != nil {
			return nil, err
		}
		if target == nil {
			target = &CostYieldTarget{
				Type: scope,
				ID:   targetID,
				Name: fmt.Sprintf("#%d", targetID),
			}
		}
	}

	var usageRows []CostYieldDailyUsage
	if allTime {
		usageRows, err = s.repo.QueryAllTimeDailyUsage(ctx, tzName, scope, targetID)
	} else {
		usageRows, err = s.repo.QueryDailyUsage(ctx, rangeStart, rangeEndExcl, tzName, scope, targetID)
	}
	if err != nil {
		return nil, err
	}

	var rawEntries []CostLedgerEntry
	switch {
	case allTime:
		rawEntries, err = s.repo.ListAllEntries(ctx)
	case isCustom:
		rawEntries, err = s.repo.ListEntriesByDateRange(ctx, startDateNorm, endDateNorm)
	default:
		rawEntries, err = s.repo.ListEntriesByMonth(ctx, normalizedMonth)
	}
	if err != nil {
		return nil, err
	}

	// Enrich entries with allocated/unallocated figures.
	entries := make([]CostLedgerEntry, 0, len(rawEntries))
	for _, entry := range rawEntries {
		entries = append(entries, enrichCostLedgerEntry(entry))
	}

	usageByDate := make(map[string]CostYieldDailyUsage, len(usageRows))
	for _, row := range usageRows {
		usageByDate[row.Date] = row
	}

	// Compute cost aggregations for both global month total and active scope.
	dailyCostCNY := make(map[string]float64)
	dailyCostUSD := make(map[string]float64)
	categoryCNY := make(map[string]float64)
	categoryUSD := make(map[string]float64)

	var globalCostCNY, globalCostUSD float64
	var scopedCostCNY, scopedCostUSD float64
	scopedEntryIDs := make(map[int64]struct{})

	for _, entry := range entries {
		globalCostCNY += entry.AmountCNY
		globalCostUSD += entry.AmountUSD

		if scope == CostYieldScopeAll {
			scopedEntryIDs[entry.ID] = struct{}{}
			scopedCostCNY += entry.AmountCNY
			scopedCostUSD += entry.AmountUSD
			dailyCostCNY[entry.EntryDate] += entry.AmountCNY
			dailyCostUSD[entry.EntryDate] += entry.AmountUSD

			for _, item := range entry.Items {
				cat := normalizeCostCategory(item.Category)
				categoryCNY[cat] += item.AmountCNY
				categoryUSD[cat] += item.AmountUSD
			}
			if entry.UnallocatedCNY > 0 || entry.UnallocatedUSD > 0 {
				defCat := normalizeCostCategory(entry.DefaultCategory)
				categoryCNY[defCat] += entry.UnallocatedCNY
				categoryUSD[defCat] += entry.UnallocatedUSD
			}
			continue
		}

		// Account or API Key scope: link any level-2 item explicitly bound to this target,
		// plus the unallocated remainder (or full entry) when the level-1 entry itself is bound to this target.
		entryMatches := matchesTargetScope(entry.ScopeType, entry.ScopeID, scope, targetID)
		matchedAny := false

		for _, item := range entry.Items {
			itemMatches := matchesTargetScope(item.ScopeType, item.ScopeID, scope, targetID)
			if !itemMatches && entryMatches && item.ScopeType == CostScopeGlobal {
				// Level-1 entry is scoped to this target and item did not override scope -> belongs to this target.
				itemMatches = true
			}
			if !itemMatches {
				continue
			}
			matchedAny = true
			cat := normalizeCostCategory(item.Category)
			categoryCNY[cat] += item.AmountCNY
			categoryUSD[cat] += item.AmountUSD
			scopedCostCNY += item.AmountCNY
			scopedCostUSD += item.AmountUSD
			dailyCostCNY[entry.EntryDate] += item.AmountCNY
			dailyCostUSD[entry.EntryDate] += item.AmountUSD
		}

		if entryMatches && (entry.UnallocatedCNY > 0 || entry.UnallocatedUSD > 0) {
			matchedAny = true
			defCat := normalizeCostCategory(entry.DefaultCategory)
			categoryCNY[defCat] += entry.UnallocatedCNY
			categoryUSD[defCat] += entry.UnallocatedUSD
			scopedCostCNY += entry.UnallocatedCNY
			scopedCostUSD += entry.UnallocatedUSD
			dailyCostCNY[entry.EntryDate] += entry.UnallocatedCNY
			dailyCostUSD[entry.EntryDate] += entry.UnallocatedUSD
		}

		if matchedAny {
			scopedEntryIDs[entry.ID] = struct{}{}
		}
	}

	// Build daily array: for allTime, collect sorted active dates; otherwise fill complete rangeStart..rangeEndExcl.
	var daily []CostYieldDailyPoint
	var summary CostYieldSummary
	var peakDay *CostYieldPeakDay
	var latestDataAt string

	if allTime {
		dateSet := make(map[string]struct{}, len(usageByDate)+len(dailyCostCNY))
		for d := range usageByDate {
			dateSet[d] = struct{}{}
		}
		for d := range dailyCostCNY {
			dateSet[d] = struct{}{}
		}
		dates := make([]string, 0, len(dateSet))
		for d := range dateSet {
			dates = append(dates, d)
		}
		sort.Strings(dates)
		if len(dates) > 0 {
			startDateNorm = dates[0]
			endDateNorm = dates[len(dates)-1]
			totalDays = len(dates)
		} else {
			startDateNorm = now.Format("2006-01-02")
			endDateNorm = startDateNorm
			totalDays = 0
		}
		daily = make([]CostYieldDailyPoint, 0, len(dates))
		for _, dateStr := range dates {
			d, parseErr := time.ParseInLocation("2006-01-02", dateStr, loc)
			if parseErr != nil {
				continue
			}
			u := usageByDate[dateStr]
			totalTokens := u.TotalTokens
			if totalTokens == 0 {
				totalTokens = u.InputTokens + u.OutputTokens + u.CacheCreationTokens + u.CacheReadTokens
			}
			var cacheHitRate float64
			denom := u.InputTokens + u.CacheCreationTokens + u.CacheReadTokens
			if denom > 0 {
				cacheHitRate = costYieldRound(float64(u.CacheReadTokens)*100/float64(denom), 2)
			}
			pt := CostYieldDailyPoint{
				Date:                dateStr,
				Day:                 d.Day(),
				Weekday:             int(d.Weekday()),
				Requests:            u.Requests,
				InputTokens:         u.InputTokens,
				OutputTokens:        u.OutputTokens,
				CacheCreationTokens: u.CacheCreationTokens,
				CacheReadTokens:     u.CacheReadTokens,
				TotalTokens:         totalTokens,
				StandardCostUSD:     costYieldRound(u.StandardCostUSD, 6),
				ActualCostUSD:       costYieldRound(u.ActualCostUSD, 6),
				AccountCostUSD:      costYieldRound(u.AccountCostUSD, 6),
				CacheHitRate:        cacheHitRate,
				CostCNY:             costYieldRound(dailyCostCNY[dateStr], 4),
				CostUSD:             costYieldRound(dailyCostUSD[dateStr], 4),
			}
			daily = append(daily, pt)
			accumulateDailySummary(&summary, &peakDay, &latestDataAt, pt, u)
		}
	} else {
		daily = make([]CostYieldDailyPoint, 0, totalDays)
		for idx := 0; idx < totalDays; idx++ {
			d := rangeStart.AddDate(0, 0, idx)
			dateStr := d.Format("2006-01-02")
			u := usageByDate[dateStr]

			totalTokens := u.TotalTokens
			if totalTokens == 0 {
				totalTokens = u.InputTokens + u.OutputTokens + u.CacheCreationTokens + u.CacheReadTokens
			}
			var cacheHitRate float64
			denom := u.InputTokens + u.CacheCreationTokens + u.CacheReadTokens
			if denom > 0 {
				cacheHitRate = costYieldRound(float64(u.CacheReadTokens)*100/float64(denom), 2)
			}

			pt := CostYieldDailyPoint{
				Date:                dateStr,
				Day:                 d.Day(),
				Weekday:             int(d.Weekday()),
				Requests:            u.Requests,
				InputTokens:         u.InputTokens,
				OutputTokens:        u.OutputTokens,
				CacheCreationTokens: u.CacheCreationTokens,
				CacheReadTokens:     u.CacheReadTokens,
				TotalTokens:         totalTokens,
				StandardCostUSD:     costYieldRound(u.StandardCostUSD, 6),
				ActualCostUSD:       costYieldRound(u.ActualCostUSD, 6),
				AccountCostUSD:      costYieldRound(u.AccountCostUSD, 6),
				CacheHitRate:        cacheHitRate,
				CostCNY:             costYieldRound(dailyCostCNY[dateStr], 4),
				CostUSD:             costYieldRound(dailyCostUSD[dateStr], 4),
			}
			daily = append(daily, pt)
			accumulateDailySummary(&summary, &peakDay, &latestDataAt, pt, u)
		}
	}

	summary.StandardCostUSD = costYieldRound(summary.StandardCostUSD, 6)
	summary.ActualCostUSD = costYieldRound(summary.ActualCostUSD, 6)
	summary.AccountCostUSD = costYieldRound(summary.AccountCostUSD, 6)
	summary.RecordedCostCNY = costYieldRound(scopedCostCNY, 4)
	summary.RecordedCostUSD = costYieldRound(scopedCostUSD, 4)
	summary.GlobalCostCNY = costYieldRound(globalCostCNY, 4)
	summary.GlobalCostUSD = costYieldRound(globalCostUSD, 4)
	if allTimeTotals != nil {
		summary.AllTimeCostCNY = costYieldRound(allTimeTotals.TotalCNY, 4)
		summary.AllTimeCostUSD = costYieldRound(allTimeTotals.TotalUSD, 4)
		summary.AllTimeEntriesCount = allTimeTotals.EntriesCount
	}
	summary.ScopedEntriesCount = len(scopedEntryIDs)
	summary.PeakDay = peakDay

	totalCacheDenom := summary.InputTokens + summary.CacheCreationTokens + summary.CacheReadTokens
	if totalCacheDenom > 0 {
		summary.CacheHitRate = costYieldRound(float64(summary.CacheReadTokens)*100/float64(totalCacheDenom), 2)
	}

	elapsedDays := totalDays
	if !allTime {
		elapsedDays = elapsedDaysInRange(rangeStart, rangeEndExcl, totalDays, loc)
	}
	if summary.ActiveDays > 0 {
		summary.AvgDailyTokens = costYieldRound(float64(summary.TotalTokens)/float64(summary.ActiveDays), 2)
		summary.AvgDailyStandardUSD = costYieldRound(summary.StandardCostUSD/float64(summary.ActiveDays), 4)
	} else if elapsedDays > 0 {
		summary.AvgDailyTokens = costYieldRound(float64(summary.TotalTokens)/float64(elapsedDays), 2)
		summary.AvgDailyStandardUSD = costYieldRound(summary.StandardCostUSD/float64(elapsedDays), 4)
	}

	if summary.StandardCostUSD > 0 && summary.RecordedCostCNY > 0 {
		cnyPerUSD := costYieldRound(summary.RecordedCostCNY/summary.StandardCostUSD, 4)
		usdPerUSD := costYieldRound(summary.RecordedCostUSD/summary.StandardCostUSD, 4)
		summary.CNYPerStandardUSD = &cnyPerUSD
		summary.USDPerStandardUSD = &usdPerUSD
	}
	if summary.TotalTokens > 0 && summary.RecordedCostCNY > 0 {
		costPerMCNY := costYieldRound(summary.RecordedCostCNY/(float64(summary.TotalTokens)/1_000_000.0), 4)
		costPerMUSD := costYieldRound(summary.RecordedCostUSD/(float64(summary.TotalTokens)/1_000_000.0), 4)
		summary.CostPerMillionCNY = &costPerMCNY
		summary.CostPerMillionUSD = &costPerMUSD
	}

	breakdown := make([]CostCategoryBreakdown, 0, len(costCategoryOrder))
	for _, cat := range costCategoryOrder {
		cny := costYieldRound(categoryCNY[cat], 4)
		usd := costYieldRound(categoryUSD[cat], 4)
		if cny <= 0 && usd <= 0 {
			continue
		}
		var share float64
		if summary.RecordedCostCNY > 0 {
			share = costYieldRound(cny*100/summary.RecordedCostCNY, 2)
		}
		breakdown = append(breakdown, CostCategoryBreakdown{
			Category:     cat,
			AmountCNY:    cny,
			AmountUSD:    usd,
			SharePercent: share,
		})
	}
	summary.CostBreakdown = breakdown

	// Filter displayed entries when scoped to a specific account or API key,
	// while keeping full entries when viewing "all".
	visibleEntries := entries
	if scope != CostYieldScopeAll {
		visibleEntries = make([]CostLedgerEntry, 0, len(scopedEntryIDs))
		for _, entry := range entries {
			if _, ok := scopedEntryIDs[entry.ID]; ok {
				visibleEntries = append(visibleEntries, entry)
			}
		}
	}

	return &CostYieldOverview{
		Month:        normalizedMonth,
		StartDate:    startDateNorm,
		EndDate:      endDateNorm,
		IsCustom:     isCustom,
		AllTime:      allTime,
		DaysInMonth:  totalDays,
		Timezone:     tzName,
		QueriedAt:    now.Format("2006-01-02 15:04"),
		LatestDataAt: latestDataAt,
		Scope:        scope,
		Target:       target,
		Settings:     *settings,
		Summary:      summary,
		Daily:        daily,
		Entries:      visibleEntries,
	}, nil
}

func accumulateDailySummary(
	summary *CostYieldSummary,
	peakDay **CostYieldPeakDay,
	latestDataAt *string,
	pt CostYieldDailyPoint,
	u CostYieldDailyUsage,
) {
	summary.TotalRequests += pt.Requests
	summary.InputTokens += pt.InputTokens
	summary.OutputTokens += pt.OutputTokens
	summary.CacheCreationTokens += pt.CacheCreationTokens
	summary.CacheReadTokens += pt.CacheReadTokens
	summary.TotalTokens += pt.TotalTokens
	summary.StandardCostUSD += u.StandardCostUSD
	summary.ActualCostUSD += u.ActualCostUSD
	summary.AccountCostUSD += u.AccountCostUSD

	if pt.Requests > 0 || pt.TotalTokens > 0 || pt.StandardCostUSD > 0 {
		summary.ActiveDays++
		if pt.Date > *latestDataAt {
			*latestDataAt = pt.Date
		}
	}
	if pt.StandardCostUSD > 0 || pt.TotalTokens > 0 {
		if *peakDay == nil ||
			pt.StandardCostUSD > (*peakDay).StandardCostUSD ||
			(pt.StandardCostUSD == (*peakDay).StandardCostUSD && pt.TotalTokens > (*peakDay).TotalTokens) {
			*peakDay = &CostYieldPeakDay{
				Date:            pt.Date,
				TotalTokens:     pt.TotalTokens,
				StandardCostUSD: pt.StandardCostUSD,
			}
		}
	}
}

// CreateEntry validates and creates a level-1 cost entry with optional level-2 splits.
func (s *CostYieldService) CreateEntry(ctx context.Context, input SaveCostLedgerEntryInput) (*CostLedgerEntry, error) {
	settings, err := s.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	entry, err := s.buildAndValidateEntry(ctx, input, settings.DefaultUSDToCNY)
	if err != nil {
		return nil, err
	}
	created, err := s.repo.CreateEntry(ctx, entry)
	if err != nil {
		return nil, err
	}
	enriched := enrichCostLedgerEntry(*created)
	return &enriched, nil
}

// UpdateEntry validates and updates a level-1 cost entry and atomically replaces its level-2 splits.
func (s *CostYieldService) UpdateEntry(ctx context.Context, id int64, input SaveCostLedgerEntryInput) (*CostLedgerEntry, error) {
	if id <= 0 {
		return nil, fmt.Errorf("%w: invalid entry id", ErrCostYieldInvalidInput)
	}
	existing, err := s.repo.GetEntryByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, ErrCostEntryNotFound
	}
	settings, err := s.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	entry, err := s.buildAndValidateEntry(ctx, input, settings.DefaultUSDToCNY)
	if err != nil {
		return nil, err
	}
	entry.ID = id
	updated, err := s.repo.UpdateEntry(ctx, entry)
	if err != nil {
		return nil, err
	}
	enriched := enrichCostLedgerEntry(*updated)
	return &enriched, nil
}

// DeleteEntry deletes a level-1 cost entry and its cascaded splits.
func (s *CostYieldService) DeleteEntry(ctx context.Context, id int64) error {
	if id <= 0 {
		return fmt.Errorf("%w: invalid entry id", ErrCostYieldInvalidInput)
	}
	existing, err := s.repo.GetEntryByID(ctx, id)
	if err != nil {
		return err
	}
	if existing == nil {
		return ErrCostEntryNotFound
	}
	return s.repo.DeleteEntry(ctx, id)
}

func (s *CostYieldService) buildAndValidateEntry(ctx context.Context, input SaveCostLedgerEntryInput, defaultRate float64) (*CostLedgerEntry, error) {
	loc := effectiveCostYieldLocation()
	if defaultRate <= 0 {
		defaultRate = DefaultUSDToCNYRate
	}

	title := strings.TrimSpace(input.Title)
	if title == "" {
		return nil, fmt.Errorf("%w: title is required", ErrCostYieldInvalidInput)
	}
	if len([]rune(title)) > 160 {
		return nil, fmt.Errorf("%w: title is too long", ErrCostYieldInvalidInput)
	}

	entryDate, billingMonth, err := normalizeEntryDateAndMonth(input.EntryDate, input.BillingMonth, loc)
	if err != nil {
		return nil, err
	}

	defaultCategory := normalizeCostCategory(input.DefaultCategory)
	entryRate := defaultRate
	if input.ExchangeRate != nil && *input.ExchangeRate > 0 {
		if math.IsNaN(*input.ExchangeRate) || math.IsInf(*input.ExchangeRate, 0) || *input.ExchangeRate < 0.01 || *input.ExchangeRate > 1000 {
			return nil, fmt.Errorf("%w: exchange_rate must be between 0.01 and 1000", ErrCostYieldInvalidInput)
		}
		entryRate = costYieldRound(*input.ExchangeRate, 4)
	}

	inCurr, amountCNY, amountUSD, err := normalizeCurrencyPair(input.InputCurrency, input.AmountCNY, input.AmountUSD, entryRate)
	if err != nil {
		return nil, err
	}
	if amountCNY <= 0 && amountUSD <= 0 {
		return nil, fmt.Errorf("%w: amount must be greater than 0", ErrCostYieldInvalidInput)
	}

	scopeType, scopeID, scopeName, err := s.resolveScope(ctx, input.ScopeType, input.ScopeID, input.ScopeName)
	if err != nil {
		return nil, err
	}

	items := make([]CostLedgerItem, 0, len(input.Items))
	var allocatedCNY, allocatedUSD float64
	for idx, rawItem := range input.Items {
		cat := normalizeCostCategory(rawItem.Category)
		itemRate := entryRate
		if rawItem.ExchangeRate != nil && *rawItem.ExchangeRate > 0 {
			if math.IsNaN(*rawItem.ExchangeRate) || math.IsInf(*rawItem.ExchangeRate, 0) || *rawItem.ExchangeRate < 0.01 || *rawItem.ExchangeRate > 1000 {
				return nil, fmt.Errorf("%w: item %d exchange_rate is invalid", ErrCostYieldInvalidInput, idx+1)
			}
			itemRate = costYieldRound(*rawItem.ExchangeRate, 4)
		}
		itemCurr, itemCNY, itemUSD, itemErr := normalizeCurrencyPair(rawItem.InputCurrency, rawItem.AmountCNY, rawItem.AmountUSD, itemRate)
		if itemErr != nil {
			return nil, fmt.Errorf("%w: item %d: %v", ErrCostYieldInvalidInput, idx+1, itemErr)
		}
		if itemCNY <= 0 && itemUSD <= 0 {
			return nil, fmt.Errorf("%w: item %d amount must be greater than 0", ErrCostYieldInvalidInput, idx+1)
		}
		itemScopeType, itemScopeID, itemScopeName, scopeErr := s.resolveScope(ctx, rawItem.ScopeType, rawItem.ScopeID, rawItem.ScopeName)
		if scopeErr != nil {
			return nil, fmt.Errorf("%w: item %d: %v", ErrCostYieldInvalidInput, idx+1, scopeErr)
		}
		label := strings.TrimSpace(rawItem.Label)
		if len([]rune(label)) > 160 {
			return nil, fmt.Errorf("%w: item %d label is too long", ErrCostYieldInvalidInput, idx+1)
		}

		allocatedCNY += itemCNY
		allocatedUSD += itemUSD
		items = append(items, CostLedgerItem{
			Category:      cat,
			Label:         label,
			InputCurrency: itemCurr,
			AmountCNY:     itemCNY,
			AmountUSD:     itemUSD,
			ExchangeRate:  itemRate,
			ScopeType:     itemScopeType,
			ScopeID:       itemScopeID,
			ScopeName:     itemScopeName,
			Note:          strings.TrimSpace(rawItem.Note),
			SortOrder:     idx,
		})
	}

	// Prevent level-2 splits from exceeding level-1 total (allow tiny rounding tolerance of 0.02 CNY).
	if allocatedCNY > amountCNY+0.02 {
		return nil, fmt.Errorf(
			"%w: split items total (%.2f CNY) exceeds entry total (%.2f CNY)",
			ErrCostYieldInvalidInput,
			allocatedCNY,
			amountCNY,
		)
	}

	return &CostLedgerEntry{
		BillingMonth:    billingMonth,
		EntryDate:       entryDate,
		Title:           title,
		DefaultCategory: defaultCategory,
		InputCurrency:   inCurr,
		AmountCNY:       amountCNY,
		AmountUSD:       amountUSD,
		ExchangeRate:    entryRate,
		ScopeType:       scopeType,
		ScopeID:         scopeID,
		ScopeName:       scopeName,
		Note:            strings.TrimSpace(input.Note),
		Items:           items,
	}, nil
}

func (s *CostYieldService) resolveScope(ctx context.Context, scopeType string, scopeID *int64, scopeName string) (string, *int64, string, error) {
	st := strings.ToLower(strings.TrimSpace(scopeType))
	if st == "" || st == CostScopeGlobal || st == CostYieldScopeAll {
		return CostScopeGlobal, nil, "", nil
	}
	if st != CostScopeUser && st != CostScopeAccount && st != CostScopeAPIKey {
		return "", nil, "", fmt.Errorf("%w: invalid scope_type %q", ErrCostYieldInvalidInput, scopeType)
	}
	if scopeID == nil || *scopeID <= 0 {
		return "", nil, "", fmt.Errorf("%w: scope_id is required for scope_type %s", ErrCostYieldInvalidInput, st)
	}
	id := *scopeID
	name := strings.TrimSpace(scopeName)
	if name == "" && s.repo != nil {
		if target, err := s.repo.ResolveTarget(ctx, st, id); err == nil && target != nil {
			name = target.Name
		}
	}
	if name == "" {
		name = fmt.Sprintf("#%d", id)
	}
	return st, &id, name, nil
}

func enrichCostLedgerEntry(entry CostLedgerEntry) CostLedgerEntry {
	if entry.Items == nil {
		entry.Items = []CostLedgerItem{}
	}
	sort.SliceStable(entry.Items, func(i, j int) bool {
		if entry.Items[i].SortOrder != entry.Items[j].SortOrder {
			return entry.Items[i].SortOrder < entry.Items[j].SortOrder
		}
		return entry.Items[i].ID < entry.Items[j].ID
	})

	var allocCNY, allocUSD float64
	for _, item := range entry.Items {
		allocCNY += item.AmountCNY
		allocUSD += item.AmountUSD
	}
	entry.AllocatedCNY = costYieldRound(allocCNY, 4)
	entry.AllocatedUSD = costYieldRound(allocUSD, 4)
	unallocCNY := entry.AmountCNY - allocCNY
	if unallocCNY < 0.0001 {
		unallocCNY = 0
	}
	unallocUSD := entry.AmountUSD - allocUSD
	if unallocUSD < 0.0001 {
		unallocUSD = 0
	}
	entry.UnallocatedCNY = costYieldRound(unallocCNY, 4)
	entry.UnallocatedUSD = costYieldRound(unallocUSD, 4)
	entry.DefaultCategory = normalizeCostCategory(entry.DefaultCategory)
	return entry
}

func normalizeCurrencyPair(inputCurrency string, amountCNYPtr, amountUSDPtr *float64, rate float64) (string, float64, float64, error) {
	curr := strings.ToUpper(strings.TrimSpace(inputCurrency))
	if curr != CostCurrencyUSD {
		curr = CostCurrencyCNY
	}
	var cny, usd float64
	hasCNY := amountCNYPtr != nil && *amountCNYPtr > 0
	hasUSD := amountUSDPtr != nil && *amountUSDPtr > 0

	if amountCNYPtr != nil && (*amountCNYPtr < 0 || math.IsNaN(*amountCNYPtr) || math.IsInf(*amountCNYPtr, 0)) {
		return "", 0, 0, errors.New("amount_cny must be non-negative")
	}
	if amountUSDPtr != nil && (*amountUSDPtr < 0 || math.IsNaN(*amountUSDPtr) || math.IsInf(*amountUSDPtr, 0)) {
		return "", 0, 0, errors.New("amount_usd must be non-negative")
	}

	if hasCNY && hasUSD {
		cny = costYieldRound(*amountCNYPtr, 4)
		usd = costYieldRound(*amountUSDPtr, 4)
	} else if curr == CostCurrencyUSD && hasUSD {
		usd = costYieldRound(*amountUSDPtr, 4)
		cny = costYieldRound(usd*rate, 4)
	} else if hasCNY {
		cny = costYieldRound(*amountCNYPtr, 4)
		usd = costYieldRound(cny/rate, 4)
	} else if hasUSD {
		curr = CostCurrencyUSD
		usd = costYieldRound(*amountUSDPtr, 4)
		cny = costYieldRound(usd*rate, 4)
	}
	return curr, cny, usd, nil
}

func normalizeEntryDateAndMonth(entryDateRaw, billingMonthRaw string, loc *time.Location) (string, string, error) {
	dateStr := strings.TrimSpace(entryDateRaw)
	monthStr := strings.TrimSpace(billingMonthRaw)

	if dateStr != "" {
		t, err := time.ParseInLocation("2006-01-02", dateStr, loc)
		if err != nil {
			return "", "", fmt.Errorf("%w: entry_date must be YYYY-MM-DD", ErrCostYieldInvalidInput)
		}
		if monthStr == "" {
			monthStr = t.Format("2006-01")
		} else {
			if _, _, norm, mErr := parseBillingMonth(monthStr, loc); mErr != nil {
				return "", "", mErr
			} else {
				monthStr = norm
			}
		}
		return t.Format("2006-01-02"), monthStr, nil
	}

	year, month, normMonth, err := parseBillingMonth(monthStr, loc)
	if err != nil {
		return "", "", err
	}
	now := timezone.Now().In(loc)
	day := 1
	if now.Year() == year && now.Month() == month {
		day = now.Day()
	}
	d := time.Date(year, month, day, 0, 0, 0, 0, loc)
	return d.Format("2006-01-02"), normMonth, nil
}

func parseBillingMonth(raw string, loc *time.Location) (int, time.Month, string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		now := timezone.Now().In(loc)
		return now.Year(), now.Month(), now.Format("2006-01"), nil
	}
	t, err := time.ParseInLocation("2006-01", trimmed, loc)
	if err != nil {
		return 0, 0, "", fmt.Errorf("%w: month must be YYYY-MM", ErrCostYieldInvalidInput)
	}
	return t.Year(), t.Month(), t.Format("2006-01"), nil
}

func normalizeOverviewScope(scope string) string {
	switch strings.ToLower(strings.TrimSpace(scope)) {
	case CostYieldScopeUser:
		return CostYieldScopeUser
	case CostYieldScopeAccount:
		return CostYieldScopeAccount
	case CostYieldScopeAPIKey:
		return CostYieldScopeAPIKey
	default:
		return CostYieldScopeAll
	}
}

func normalizeCostCategory(category string) string {
	c := strings.ToLower(strings.TrimSpace(category))
	if validCostCategories[c] {
		return c
	}
	return CostCategoryAccount
}

func matchesTargetScope(scopeType string, scopeID *int64, targetScope string, targetID int64) bool {
	return scopeType == targetScope && scopeID != nil && *scopeID == targetID
}

func effectiveCostYieldLocation() *time.Location {
	loc := timezone.Location()
	if loc != nil {
		return loc
	}
	sh, err := time.LoadLocation("Asia/Shanghai")
	if err == nil {
		return sh
	}
	return time.Local
}

func effectiveCostYieldTimezoneName() string {
	tzName := strings.TrimSpace(timezone.Name())
	if tzName == "" || strings.EqualFold(tzName, "Local") {
		return "Asia/Shanghai"
	}
	return tzName
}

func elapsedDaysInRange(rangeStart, rangeEndExcl time.Time, totalDays int, loc *time.Location) int {
	now := timezone.Now().In(loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	if !today.Before(rangeStart) && today.Before(rangeEndExcl) {
		days := int(today.Sub(rangeStart).Hours()/24) + 1
		if days > 0 && days <= totalDays {
			return days
		}
	}
	return totalDays
}

func costYieldRound(val float64, decimals int) float64 {
	if math.IsNaN(val) || math.IsInf(val, 0) {
		return 0
	}
	pow := math.Pow10(decimals)
	return math.Round(val*pow) / pow
}
