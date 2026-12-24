package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type fakeCostYieldRepo struct {
	rate     float64
	discount float64
	entries  map[int64]service.CostLedgerEntry
	nextID   int64
}

func newFakeCostYieldRepo() *fakeCostYieldRepo {
	return &fakeCostYieldRepo{
		rate:     7.25,
		discount: 3.0,
		entries:  make(map[int64]service.CostLedgerEntry),
		nextID:   1,
	}
}

func (r *fakeCostYieldRepo) GetSettings(ctx context.Context) (*service.CostYieldSettings, error) {
	return &service.CostYieldSettings{DefaultUSDToCNY: r.rate, DefaultDiscountZhe: r.discount}, nil
}
func (r *fakeCostYieldRepo) UpsertSettings(ctx context.Context, rate, discount float64) (*service.CostYieldSettings, error) {
	r.rate = rate
	r.discount = discount
	now := time.Now()
	return &service.CostYieldSettings{DefaultUSDToCNY: r.rate, DefaultDiscountZhe: r.discount, UpdatedAt: &now}, nil
}
func (r *fakeCostYieldRepo) GetAllTimeLedgerTotals(ctx context.Context) (*service.CostYieldAllTimeLedgerTotals, error) {
	out := &service.CostYieldAllTimeLedgerTotals{}
	for _, e := range r.entries {
		out.EntriesCount++
		out.TotalCNY += e.AmountCNY
		out.TotalUSD += e.AmountUSD
	}
	return out, nil
}
func (r *fakeCostYieldRepo) ListAllEntries(ctx context.Context) ([]service.CostLedgerEntry, error) {
	out := make([]service.CostLedgerEntry, 0, len(r.entries))
	for _, e := range r.entries {
		out = append(out, e)
	}
	return out, nil
}
func (r *fakeCostYieldRepo) ListEntriesByMonth(ctx context.Context, month string) ([]service.CostLedgerEntry, error) {
	out := make([]service.CostLedgerEntry, 0)
	for _, e := range r.entries {
		if e.BillingMonth == month {
			out = append(out, e)
		}
	}
	return out, nil
}
func (r *fakeCostYieldRepo) ListEntriesByDateRange(ctx context.Context, startDate, endDate string) ([]service.CostLedgerEntry, error) {
	out := make([]service.CostLedgerEntry, 0)
	for _, e := range r.entries {
		if e.EntryDate >= startDate && e.EntryDate <= endDate {
			out = append(out, e)
		}
	}
	return out, nil
}
func (r *fakeCostYieldRepo) GetEntryByID(ctx context.Context, id int64) (*service.CostLedgerEntry, error) {
	e, ok := r.entries[id]
	if !ok {
		return nil, nil
	}
	return &e, nil
}
func (r *fakeCostYieldRepo) CreateEntry(ctx context.Context, entry *service.CostLedgerEntry) (*service.CostLedgerEntry, error) {
	id := r.nextID
	r.nextID++
	cp := *entry
	cp.ID = id
	r.entries[id] = cp
	return &cp, nil
}
func (r *fakeCostYieldRepo) UpdateEntry(ctx context.Context, entry *service.CostLedgerEntry) (*service.CostLedgerEntry, error) {
	cp := *entry
	r.entries[entry.ID] = cp
	return &cp, nil
}
func (r *fakeCostYieldRepo) DeleteEntry(ctx context.Context, id int64) error {
	delete(r.entries, id)
	return nil
}
func (r *fakeCostYieldRepo) QueryDailyUsage(ctx context.Context, startTime, endTime time.Time, tzName, scope string, targetID int64) ([]service.CostYieldDailyUsage, error) {
	return []service.CostYieldDailyUsage{
		{Date: "2026-12-03", Requests: 50, InputTokens: 400000, OutputTokens: 100000, TotalTokens: 500000, StandardCostUSD: 120.5},
	}, nil
}
func (r *fakeCostYieldRepo) QueryAllTimeDailyUsage(ctx context.Context, tzName, scope string, targetID int64) ([]service.CostYieldDailyUsage, error) {
	return r.QueryDailyUsage(ctx, time.Time{}, time.Time{}, tzName, scope, targetID)
}
func (r *fakeCostYieldRepo) SearchTargets(ctx context.Context, targetType, query string, limit int) ([]service.CostYieldTarget, error) {
	return []service.CostYieldTarget{{Type: targetType, ID: 1, Name: "demo-target"}}, nil
}
func (r *fakeCostYieldRepo) ResolveTarget(ctx context.Context, targetType string, targetID int64) (*service.CostYieldTarget, error) {
	return &service.CostYieldTarget{Type: targetType, ID: targetID, Name: "demo-target"}, nil
}

func TestCostYieldHandler_CRUDAndOverview(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc := service.NewCostYieldService(newFakeCostYieldRepo())
	h := NewCostYieldHandler(svc)

	router := gin.New()
	g := router.Group("/api/v1/admin/cost-yield")
	g.GET("/overview", h.GetOverview)
	g.GET("/targets", h.SearchTargets)
	g.PUT("/settings", h.UpdateSettings)
	g.POST("/entries", h.CreateEntry)
	g.PUT("/entries/:id", h.UpdateEntry)
	g.DELETE("/entries/:id", h.DeleteEntry)

	// 1. Update FX settings
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/cost-yield/settings", bytes.NewBufferString(`{"default_usd_to_cny":7.3}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT settings status=%d body=%s", w.Code, w.Body.String())
	}

	// 2. Create entry
	body := `{"billing_month":"2026-12","entry_date":"2026-12-03","title":"12月拨款","input_currency":"CNY","amount_cny":730,"items":[{"category":"proxy_ip","label":"IP费","input_currency":"CNY","amount_cny":130}]}`
	req = httptest.NewRequest(http.MethodPost, "/api/v1/admin/cost-yield/entries", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("POST entries status=%d body=%s", w.Code, w.Body.String())
	}

	// 3. Get overview
	req = httptest.NewRequest(http.MethodGet, "/api/v1/admin/cost-yield/overview?month=2026-12&scope=all", nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("GET overview status=%d body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		Code int                       `json:"code"`
		Data service.CostYieldOverview `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal overview: %v", err)
	}
	if resp.Data.DaysInMonth != 31 || len(resp.Data.Daily) != 31 || len(resp.Data.Entries) != 1 {
		t.Fatalf("unexpected overview payload: days=%d daily=%d entries=%d", resp.Data.DaysInMonth, len(resp.Data.Daily), len(resp.Data.Entries))
	}
	if resp.Data.Entries[0].UnallocatedCNY != 600 {
		t.Fatalf("expected unallocated 600 CNY, got %v", resp.Data.Entries[0].UnallocatedCNY)
	}
}
