package service

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"
)

type stubCostYieldRepo struct {
	rate     float64
	discount float64
	entries  map[int64]CostLedgerEntry
	nextID   int64
	usage    map[string][]CostYieldDailyUsage // key: scope:id
	targets  map[string]CostYieldTarget       // key: type:id
}

func newStubCostYieldRepo() *stubCostYieldRepo {
	return &stubCostYieldRepo{
		rate:     7.25,
		discount: 3.0,
		entries:  make(map[int64]CostLedgerEntry),
		nextID:   1,
		usage:    make(map[string][]CostYieldDailyUsage),
		targets:  make(map[string]CostYieldTarget),
	}
}

func (r *stubCostYieldRepo) GetSettings(ctx context.Context) (*CostYieldSettings, error) {
	return &CostYieldSettings{DefaultUSDToCNY: r.rate, DefaultDiscountZhe: r.discount}, nil
}

func (r *stubCostYieldRepo) UpsertSettings(ctx context.Context, defaultUSDToCNY, defaultDiscountZhe float64) (*CostYieldSettings, error) {
	r.rate = defaultUSDToCNY
	r.discount = defaultDiscountZhe
	now := time.Now()
	return &CostYieldSettings{DefaultUSDToCNY: r.rate, DefaultDiscountZhe: r.discount, UpdatedAt: &now}, nil
}

func (r *stubCostYieldRepo) GetAllTimeLedgerTotals(ctx context.Context) (*CostYieldAllTimeLedgerTotals, error) {
	out := &CostYieldAllTimeLedgerTotals{}
	for _, e := range r.entries {
		out.EntriesCount++
		out.TotalCNY += e.AmountCNY
		out.TotalUSD += e.AmountUSD
	}
	return out, nil
}

func (r *stubCostYieldRepo) ListAllEntries(ctx context.Context) ([]CostLedgerEntry, error) {
	out := make([]CostLedgerEntry, 0, len(r.entries))
	for _, e := range r.entries {
		out = append(out, e)
	}
	return out, nil
}

func (r *stubCostYieldRepo) ListEntriesByMonth(ctx context.Context, billingMonth string) ([]CostLedgerEntry, error) {
	out := make([]CostLedgerEntry, 0)
	for _, e := range r.entries {
		if e.BillingMonth == billingMonth {
			out = append(out, e)
		}
	}
	return out, nil
}

func (r *stubCostYieldRepo) ListEntriesByDateRange(ctx context.Context, startDate, endDate string) ([]CostLedgerEntry, error) {
	out := make([]CostLedgerEntry, 0)
	for _, e := range r.entries {
		if e.EntryDate >= startDate && e.EntryDate <= endDate {
			out = append(out, e)
		}
	}
	return out, nil
}

func (r *stubCostYieldRepo) GetEntryByID(ctx context.Context, id int64) (*CostLedgerEntry, error) {
	e, ok := r.entries[id]
	if !ok {
		return nil, nil
	}
	cp := e
	return &cp, nil
}

func (r *stubCostYieldRepo) CreateEntry(ctx context.Context, entry *CostLedgerEntry) (*CostLedgerEntry, error) {
	id := r.nextID
	r.nextID++
	cp := *entry
	cp.ID = id
	cp.CreatedAt = time.Now()
	cp.UpdatedAt = cp.CreatedAt
	for i := range cp.Items {
		cp.Items[i].ID = int64(i + 1)
		cp.Items[i].EntryID = id
	}
	r.entries[id] = cp
	return &cp, nil
}

func (r *stubCostYieldRepo) UpdateEntry(ctx context.Context, entry *CostLedgerEntry) (*CostLedgerEntry, error) {
	if _, ok := r.entries[entry.ID]; !ok {
		return nil, ErrCostEntryNotFound
	}
	cp := *entry
	cp.UpdatedAt = time.Now()
	for i := range cp.Items {
		cp.Items[i].ID = int64(i + 1)
		cp.Items[i].EntryID = entry.ID
	}
	r.entries[entry.ID] = cp
	return &cp, nil
}

func (r *stubCostYieldRepo) DeleteEntry(ctx context.Context, id int64) error {
	if _, ok := r.entries[id]; !ok {
		return ErrCostEntryNotFound
	}
	delete(r.entries, id)
	return nil
}

func (r *stubCostYieldRepo) QueryDailyUsage(ctx context.Context, startTime, endTime time.Time, tzName, scope string, targetID int64) ([]CostYieldDailyUsage, error) {
	if scope == CostYieldScopeAll {
		return r.usage["all:0"], nil
	}
	return r.usage[scope+":"+int64Str(targetID)], nil
}

func (r *stubCostYieldRepo) QueryAllTimeDailyUsage(ctx context.Context, tzName, scope string, targetID int64) ([]CostYieldDailyUsage, error) {
	return r.QueryDailyUsage(ctx, time.Time{}, time.Time{}, tzName, scope, targetID)
}

func (r *stubCostYieldRepo) SearchTargets(ctx context.Context, targetType, query string, limit int) ([]CostYieldTarget, error) {
	out := make([]CostYieldTarget, 0)
	for _, t := range r.targets {
		if t.Type == targetType {
			out = append(out, t)
		}
	}
	return out, nil
}

func (r *stubCostYieldRepo) ResolveTarget(ctx context.Context, targetType string, targetID int64) (*CostYieldTarget, error) {
	t, ok := r.targets[targetType+":"+int64Str(targetID)]
	if !ok {
		return nil, nil
	}
	cp := t
	return &cp, nil
}

func int64Str(v int64) string {
	return time.Unix(v, 0).UTC().Format("") + string(rune('0'+v%10))
}

func fptr(v float64) *float64 { return &v }
func i64ptr(v int64) *int64   { return &v }

func TestCostYieldService_TwoLevelSplitAndDefaultAccountAttribution(t *testing.T) {
	repo := newStubCostYieldRepo()
	repo.targets["account:7"] = CostYieldTarget{Type: "account", ID: 7, Name: "pro-alpha-07", PlanType: "Pro 200"}
	repo.usage["all:0"] = []CostYieldDailyUsage{
		{
			Date:                "2026-12-01",
			Requests:            120,
			InputTokens:         1_000_000,
			OutputTokens:        200_000,
			CacheCreationTokens: 100_000,
			CacheReadTokens:     3_700_000,
			TotalTokens:         5_000_000,
			StandardCostUSD:     1000.0,
		},
		{
			Date:                "2026-12-15",
			Requests:            200,
			InputTokens:         2_000_000,
			OutputTokens:        500_000,
			CacheCreationTokens: 500_000,
			CacheReadTokens:     7_000_000,
			TotalTokens:         10_000_000,
			StandardCostUSD:     1500.0,
		},
	}
	repo.usage["account:7"] = []CostYieldDailyUsage{
		{
			Date:            "2026-12-15",
			Requests:        80,
			InputTokens:     500_000,
			OutputTokens:    100_000,
			TotalTokens:     600_000,
			StandardCostUSD: 500.0,
		},
	}

	svc := NewCostYieldService(repo)
	ctx := context.Background()

	// Update default FX rate to 7.20 and discount to 2.50 折.
	cfg, err := svc.UpdateSettings(ctx, fptr(7.20), fptr(2.50))
	if err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	if cfg.DefaultUSDToCNY != 7.20 || cfg.DefaultDiscountZhe != 2.50 {
		t.Fatalf("expected rate 7.20 & discount 2.50, got %+v", cfg)
	}

	// Create level-1 batch: 10,000 CNY, split out 1,200 CNY proxy_ip and 1,440 CNY bound to account #7.
	// Remaining 7,360 CNY must automatically attribute to default category "account".
	entry, err := svc.CreateEntry(ctx, SaveCostLedgerEntryInput{
		BillingMonth:  "2026-12",
		EntryDate:     "2026-12-01",
		Title:         "12月运营总拨款",
		InputCurrency: "CNY",
		AmountCNY:     fptr(10000),
		Note:          "一次性拨款",
		Items: []SaveCostLedgerItemInput{
			{
				Category:      "proxy_ip",
				Label:         "住宅代理 IP",
				InputCurrency: "CNY",
				AmountCNY:     fptr(1200),
			},
			{
				Category:      "account",
				Label:         "Pro 200 专项号",
				InputCurrency: "USD",
				AmountUSD:     fptr(200),
				ScopeType:     "account",
				ScopeID:       i64ptr(7),
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateEntry: %v", err)
	}
	if math.Abs(entry.AmountUSD-1388.8889) > 0.01 {
		t.Fatalf("expected USD ~1388.8889, got %v", entry.AmountUSD)
	}
	if math.Abs(entry.AllocatedCNY-2640) > 0.01 {
		t.Fatalf("expected allocated 2640 CNY, got %v", entry.AllocatedCNY)
	}
	if math.Abs(entry.UnallocatedCNY-7360) > 0.01 {
		t.Fatalf("expected unallocated 7360 CNY, got %v", entry.UnallocatedCNY)
	}

	// Verify All-scope overview fills all 31 days and computes unit cost properly.
	allOv, err := svc.GetOverview(ctx, "2026-12", "", "", false, "all", 0)
	if err != nil {
		t.Fatalf("GetOverview(all): %v", err)
	}
	if len(allOv.Daily) != 31 {
		t.Fatalf("expected 31 daily points for Dec 2026, got %d", len(allOv.Daily))
	}
	// Verify custom date range (Dec 10..Dec 16 = 7 days) returns exact 7 days.
	customOv, err := svc.GetOverview(ctx, "", "2026-12-10", "2026-12-16", false, "all", 0)
	if err != nil {
		t.Fatalf("GetOverview(custom): %v", err)
	}
	if !customOv.IsCustom || len(customOv.Daily) != 7 || customOv.StartDate != "2026-12-10" || customOv.EndDate != "2026-12-16" {
		t.Fatalf("unexpected custom range overview: custom=%v days=%d range=%s..%s", customOv.IsCustom, len(customOv.Daily), customOv.StartDate, customOv.EndDate)
	}
	// Verify all-time cumulative overview aggregates across all entries and usage dates.
	allTimeOv, err := svc.GetOverview(ctx, "", "", "", true, "all", 0)
	if err != nil {
		t.Fatalf("GetOverview(allTime): %v", err)
	}
	if !allTimeOv.AllTime || allTimeOv.Summary.AllTimeEntriesCount != 1 || allTimeOv.Summary.CostPerMillionUSD == nil {
		t.Fatalf("unexpected allTime overview: %+v", allTimeOv.Summary)
	}
	if allOv.Summary.TotalTokens != 15_000_000 {
		t.Fatalf("expected 15,000,000 total tokens, got %d", allOv.Summary.TotalTokens)
	}
	if math.Abs(allOv.Summary.StandardCostUSD-2500.0) > 0.001 {
		t.Fatalf("expected $2500 standard cost, got %v", allOv.Summary.StandardCostUSD)
	}
	if allOv.Summary.CNYPerStandardUSD == nil || math.Abs(*allOv.Summary.CNYPerStandardUSD-4.0) > 0.001 {
		t.Fatalf("expected 4.0 CNY per standard USD (10000/2500), got %v", allOv.Summary.CNYPerStandardUSD)
	}
	// Breakdown: account = 7360 + 1440 = 8800 CNY, proxy_ip = 1200 CNY.
	catMap := make(map[string]float64)
	for _, b := range allOv.Summary.CostBreakdown {
		catMap[b.Category] = b.AmountCNY
	}
	if math.Abs(catMap["account"]-8800) > 0.01 || math.Abs(catMap["proxy_ip"]-1200) > 0.01 {
		t.Fatalf("unexpected category breakdown: %+v", allOv.Summary.CostBreakdown)
	}

	// Verify Account #7 scope picks up only the linked 1440 CNY / $200 split item.
	acctOv, err := svc.GetOverview(ctx, "2026-12", "", "", false, "account", 7)
	if err != nil {
		t.Fatalf("GetOverview(account 7): %v", err)
	}
	if math.Abs(acctOv.Summary.RecordedCostCNY-1440) > 0.01 || math.Abs(acctOv.Summary.RecordedCostUSD-200) > 0.01 {
		t.Fatalf("expected scoped cost 1440 CNY / 200 USD, got %.2f CNY / %.2f USD", acctOv.Summary.RecordedCostCNY, acctOv.Summary.RecordedCostUSD)
	}
	if acctOv.Summary.USDPerStandardUSD == nil || math.Abs(*acctOv.Summary.USDPerStandardUSD-0.4) > 0.001 {
		t.Fatalf("expected 0.4x (200/500), got %v", acctOv.Summary.USDPerStandardUSD)
	}
}

func TestCostYieldService_RejectsSplitsExceedingEntryTotal(t *testing.T) {
	repo := newStubCostYieldRepo()
	svc := NewCostYieldService(repo)
	_, err := svc.CreateEntry(context.Background(), SaveCostLedgerEntryInput{
		BillingMonth:  "2026-12",
		EntryDate:     "2026-12-05",
		Title:         "超额拆分测试",
		InputCurrency: "CNY",
		AmountCNY:     fptr(1000),
		Items: []SaveCostLedgerItemInput{
			{Category: "proxy_ip", Label: "IP", InputCurrency: "CNY", AmountCNY: fptr(700)},
			{Category: "server", Label: "VPS", InputCurrency: "CNY", AmountCNY: fptr(400)},
		},
	})
	if !errors.Is(err, ErrCostYieldInvalidInput) {
		t.Fatalf("expected ErrCostYieldInvalidInput when splits exceed total, got %v", err)
	}
}
