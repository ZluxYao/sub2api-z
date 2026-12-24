package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// sub2api-z: Local interactive preview server for Cost & Yield (成本与产出).
// Uses the exact production CostYieldService + CostYieldHandler backed by a rich in-memory mock repository.

type previewCostYieldRepo struct {
	mu       sync.RWMutex
	settings service.CostYieldSettings
	entries  map[int64]service.CostLedgerEntry
	nextID   int64
	users    []service.CostYieldTarget
	accounts []service.CostYieldTarget
	apiKeys  []service.CostYieldTarget
	// usageKey = "user:<id>" | "account:<id>" | "api_key:<id>" -> map["YYYY-MM-DD"]CostYieldDailyUsage
	usage map[string]map[string]service.CostYieldDailyUsage
}

func newPreviewCostYieldRepo() *previewCostYieldRepo {
	now := timezone.Now()
	r := &previewCostYieldRepo{
		settings: service.CostYieldSettings{
			DefaultUSDToCNY:    7.25,
			DefaultDiscountZhe: 3.0,
			UpdatedAt:          &now,
		},
		entries: make(map[int64]service.CostLedgerEntry),
		nextID:  1,
		users: []service.CostYieldTarget{
			{Type: "user", ID: 1001, Name: "主站核心客户", Subtitle: "prod-client@example.com", Status: "active"},
			{Type: "user", ID: 1002, Name: "大客户-Alpha", Subtitle: "alpha@example.com", Status: "active"},
			{Type: "user", ID: 1003, Name: "Codex 研发团队", Subtitle: "team@example.com", Status: "active"},
			{Type: "user", ID: 1004, Name: "渠道合作方-Beta", Subtitle: "beta@example.com", Status: "active"},
			{Type: "user", ID: 1005, Name: "内部测试账号", Subtitle: "qa@example.com", PlanType: "Admin", Status: "active"},
		},
		accounts: []service.CostYieldTarget{
			{Type: "account", ID: 101, Name: "pro-us-01", Subtitle: "ops-pro-01@example.com", Platform: "openai", AccountType: "oauth", PlanType: "Pro 200", Status: "active"},
			{Type: "account", ID: 102, Name: "pro-jp-02", Subtitle: "ops-pro-02@example.com", Platform: "openai", AccountType: "oauth", PlanType: "Pro 200", Status: "active"},
			{Type: "account", ID: 103, Name: "team-sg-03", Subtitle: "ops-team-03@example.com", Platform: "openai", AccountType: "oauth", PlanType: "Team", Status: "active"},
			{Type: "account", ID: 104, Name: "plus-eu-04", Subtitle: "ops-plus-04@example.com", Platform: "openai", AccountType: "oauth", PlanType: "Plus", Status: "active"},
			{Type: "account", ID: 105, Name: "openai-apikey-05", Subtitle: "direct-api-05@example.com", Platform: "openai", AccountType: "apikey", PlanType: "API", Status: "active"},
			{Type: "account", ID: 106, Name: "pro-old-06", Subtitle: "legacy-pro-06@example.com", Platform: "openai", AccountType: "oauth", PlanType: "Pro 200", Status: "archived", Archived: true},
		},
		apiKeys: []service.CostYieldTarget{
			{Type: "api_key", ID: 201, Name: "生产主站 Key", Subtitle: "sk-pro...9f2a · Codex 生产组 · prod@example.com", Status: "active"},
			{Type: "api_key", ID: 202, Name: "Codex 团队主力", Subtitle: "sk-cdx...4c8e · Codex 生产组 · team@example.com", Status: "active"},
			{Type: "api_key", ID: 203, Name: "大客户-Alpha", Subtitle: "sk-alp...7b1d · VIP 独享组 · alpha@example.com", Status: "active"},
			{Type: "api_key", ID: 204, Name: "内部研发 Key", Subtitle: "sk-dev...3a5c · 研发测试组 · dev@example.com", Status: "active"},
			{Type: "api_key", ID: 205, Name: "压测备用 Key", Subtitle: "sk-tst...8e0b · 压测组 · qa@example.com", Status: "active"},
		},
		usage: make(map[string]map[string]service.CostYieldDailyUsage),
	}

	r.seedUsageData()
	r.seedCostEntries()
	return r
}

func (r *previewCostYieldRepo) seedUsageData() {
	loc := timezone.Location()
	today := timezone.Now().In(loc)
	// Seed current month and previous 2 months.
	months := []time.Time{
		time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, loc),
		time.Date(today.Year(), today.Month()-1, 1, 0, 0, 0, 0, loc),
		time.Date(today.Year(), today.Month()-2, 1, 0, 0, 0, 0, loc),
	}

	acctWeights := map[int64]float64{
		101: 1.45,
		102: 1.20,
		103: 0.72,
		104: 0.38,
		105: 0.65,
		106: 0.40,
	}
	keyWeights := map[int64]float64{
		201: 1.80,
		202: 1.25,
		203: 0.95,
		204: 0.45,
		205: 0.35,
	}

	for mIdx, monthStart := range months {
		nextMonth := monthStart.AddDate(0, 1, 0)
		days := nextMonth.AddDate(0, 0, -1).Day()
		maxDay := days
		if mIdx == 0 && today.Day() < days {
			maxDay = today.Day()
		}

		for day := 1; day <= maxDay; day++ {
			d := time.Date(monthStart.Year(), monthStart.Month(), day, 0, 0, 0, 0, loc)
			dateStr := d.Format("2006-01-02")
			weekendFactor := 1.0
			if d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
				weekendFactor = 0.68
			}
			wave := 0.85 + 0.35*math.Sin(float64(day+mIdx*5)*0.55)

			var allRow service.CostYieldDailyUsage
			allRow.Date = dateStr

			for id, w := range acctWeights {
				// Archived account only active in earlier months or first 10 days.
				if id == 106 && mIdx == 0 && day > 10 {
					continue
				}
				factor := w * weekendFactor * wave * (1.0 - float64(mIdx)*0.08)
				reqs := int64(math.Round(1850 * factor))
				inTok := int64(math.Round(18_500_000 * factor))
				outTok := int64(math.Round(4_800_000 * factor))
				ccTok := int64(math.Round(2_200_000 * factor))
				crTok := int64(math.Round(195_000_000 * factor))
				tot := inTok + outTok + ccTok + crTok
				stdUSD := math.Round((float64(inTok)*2.5+float64(outTok)*10.0+float64(ccTok)*3.1+float64(crTok)*0.25)/1_000_000.0*100) / 100
				row := service.CostYieldDailyUsage{
					Date:                dateStr,
					Requests:            reqs,
					InputTokens:         inTok,
					OutputTokens:        outTok,
					CacheCreationTokens: ccTok,
					CacheReadTokens:     crTok,
					TotalTokens:         tot,
					StandardCostUSD:     stdUSD,
					ActualCostUSD:       math.Round(stdUSD*0.85*100) / 100,
					AccountCostUSD:      stdUSD,
				}
				r.putUsage(fmt.Sprintf("account:%d", id), row)

				allRow.Requests += row.Requests
				allRow.InputTokens += row.InputTokens
				allRow.OutputTokens += row.OutputTokens
				allRow.CacheCreationTokens += row.CacheCreationTokens
				allRow.CacheReadTokens += row.CacheReadTokens
				allRow.TotalTokens += row.TotalTokens
				allRow.StandardCostUSD = math.Round((allRow.StandardCostUSD+row.StandardCostUSD)*100) / 100
				allRow.ActualCostUSD = math.Round((allRow.ActualCostUSD+row.ActualCostUSD)*100) / 100
				allRow.AccountCostUSD = math.Round((allRow.AccountCostUSD+row.AccountCostUSD)*100) / 100
			}
			r.putUsage("all:0", allRow)

			// Distribute total daily usage across API keys and users proportionally.
			var sumKW float64
			for _, w := range keyWeights {
				sumKW += w
			}
			for id, w := range keyWeights {
				share := w / sumKW
				row := service.CostYieldDailyUsage{
					Date:                dateStr,
					Requests:            int64(math.Round(float64(allRow.Requests) * share)),
					InputTokens:         int64(math.Round(float64(allRow.InputTokens) * share)),
					OutputTokens:        int64(math.Round(float64(allRow.OutputTokens) * share)),
					CacheCreationTokens: int64(math.Round(float64(allRow.CacheCreationTokens) * share)),
					CacheReadTokens:     int64(math.Round(float64(allRow.CacheReadTokens) * share)),
					StandardCostUSD:     math.Round(allRow.StandardCostUSD*share*100) / 100,
					ActualCostUSD:       math.Round(allRow.ActualCostUSD*share*100) / 100,
					AccountCostUSD:      math.Round(allRow.AccountCostUSD*share*100) / 100,
				}
				row.TotalTokens = row.InputTokens + row.OutputTokens + row.CacheCreationTokens + row.CacheReadTokens
				r.putUsage(fmt.Sprintf("api_key:%d", id), row)
			}

			userWeights := map[int64]float64{
				1001: 1.95,
				1002: 1.35,
				1003: 1.05,
				1004: 0.55,
				1005: 0.30,
			}
			var sumUW float64
			for _, w := range userWeights {
				sumUW += w
			}
			for id, w := range userWeights {
				share := w / sumUW
				row := service.CostYieldDailyUsage{
					Date:                dateStr,
					Requests:            int64(math.Round(float64(allRow.Requests) * share)),
					InputTokens:         int64(math.Round(float64(allRow.InputTokens) * share)),
					OutputTokens:        int64(math.Round(float64(allRow.OutputTokens) * share)),
					CacheCreationTokens: int64(math.Round(float64(allRow.CacheCreationTokens) * share)),
					CacheReadTokens:     int64(math.Round(float64(allRow.CacheReadTokens) * share)),
					StandardCostUSD:     math.Round(allRow.StandardCostUSD*share*100) / 100,
					ActualCostUSD:       math.Round(allRow.ActualCostUSD*share*100) / 100,
					AccountCostUSD:      math.Round(allRow.AccountCostUSD*share*100) / 100,
				}
				row.TotalTokens = row.InputTokens + row.OutputTokens + row.CacheCreationTokens + row.CacheReadTokens
				r.putUsage(fmt.Sprintf("user:%d", id), row)
			}
		}
	}
}

func (r *previewCostYieldRepo) putUsage(key string, row service.CostYieldDailyUsage) {
	if r.usage[key] == nil {
		r.usage[key] = make(map[string]service.CostYieldDailyUsage)
	}
	r.usage[key][row.Date] = row
}

func (r *previewCostYieldRepo) seedCostEntries() {
	now := timezone.Now()
	curMonth := now.Format("2006-01")
	prevMonth := time.Date(now.Year(), now.Month()-1, 1, 0, 0, 0, 0, now.Location()).Format("2006-01")

	seed := []service.CostLedgerEntry{
		{
			BillingMonth:    curMonth,
			EntryDate:       curMonth + "-01",
			Title:           "本月运营总拨款（第一批）",
			DefaultCategory: service.CostCategoryAccount,
			InputCurrency:   service.CostCurrencyCNY,
			AmountCNY:       12000,
			AmountUSD:       1655.1724,
			ExchangeRate:    7.25,
			ScopeType:       service.CostScopeGlobal,
			Note:            "上面一次性转款，未拆分余量自动算作账号采购成本",
			Items: []service.CostLedgerItem{
				{
					ID: 1, Category: service.CostCategoryProxyIP, Label: "美国/日本住宅代理 IP 续费",
					InputCurrency: service.CostCurrencyCNY, AmountCNY: 1350, AmountUSD: 186.2069, ExchangeRate: 7.25,
					ScopeType: service.CostScopeGlobal, Note: "50 条独享静态住宅", SortOrder: 0,
				},
				{
					ID: 2, Category: service.CostCategoryServer, Label: "新加坡入口 + 备份服务器",
					InputCurrency: service.CostCurrencyCNY, AmountCNY: 450, AmountUSD: 62.069, ExchangeRate: 7.25,
					ScopeType: service.CostScopeGlobal, Note: "按月续费", SortOrder: 1,
				},
				{
					ID: 3, Category: service.CostCategoryAccount, Label: "Pro 200 专项号首批",
					InputCurrency: service.CostCurrencyUSD, AmountCNY: 1450, AmountUSD: 200, ExchangeRate: 7.25,
					ScopeType: service.CostScopeGlobal, Note: "单独记美刀采购", SortOrder: 2,
				},
			},
		},
		{
			BillingMonth:    curMonth,
			EntryDate:       curMonth + "-12",
			Title:           "外部 API 兜底渠道充值",
			DefaultCategory: service.CostCategoryChannel,
			InputCurrency:   service.CostCurrencyUSD,
			AmountCNY:       2175,
			AmountUSD:       300,
			ExchangeRate:    7.25,
			ScopeType:       service.CostScopeGlobal,
			Note:            "按美刀直充 $300，高峰期兜底用",
			Items:           []service.CostLedgerItem{},
		},
		{
			BillingMonth:    curMonth,
			EntryDate:       curMonth + "-05",
			Title:           "中转带宽与杂项运维",
			DefaultCategory: service.CostCategoryOther,
			InputCurrency:   service.CostCurrencyCNY,
			AmountCNY:       1800,
			AmountUSD:       248.2759,
			ExchangeRate:    7.25,
			ScopeType:       service.CostScopeGlobal,
			Note:            "线路优化与杂项支出",
			Items:           []service.CostLedgerItem{},
		},
		{
			BillingMonth:    prevMonth,
			EntryDate:       prevMonth + "-01",
			Title:           "上月运营总拨款",
			DefaultCategory: service.CostCategoryAccount,
			InputCurrency:   service.CostCurrencyCNY,
			AmountCNY:       10500,
			AmountUSD:       1448.2759,
			ExchangeRate:    7.25,
			ScopeType:       service.CostScopeGlobal,
			Note:            "历史月份示例数据",
			Items: []service.CostLedgerItem{
				{
					ID: 1, Category: service.CostCategoryProxyIP, Label: "住宅代理 IP",
					InputCurrency: service.CostCurrencyCNY, AmountCNY: 1200, AmountUSD: 165.5172, ExchangeRate: 7.25,
					ScopeType: service.CostScopeGlobal, SortOrder: 0,
				},
			},
		},
	}

	for _, e := range seed {
		id := r.nextID
		r.nextID++
		e.ID = id
		e.CreatedAt = now
		e.UpdatedAt = now
		for i := range e.Items {
			e.Items[i].EntryID = id
			e.Items[i].CreatedAt = now
			e.Items[i].UpdatedAt = now
		}
		r.entries[id] = e
	}
}

func (r *previewCostYieldRepo) GetSettings(ctx context.Context) (*service.CostYieldSettings, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	cp := r.settings
	return &cp, nil
}

func (r *previewCostYieldRepo) UpsertSettings(ctx context.Context, defaultUSDToCNY, defaultDiscountZhe float64) (*service.CostYieldSettings, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := timezone.Now()
	r.settings.DefaultUSDToCNY = defaultUSDToCNY
	r.settings.DefaultDiscountZhe = defaultDiscountZhe
	r.settings.UpdatedAt = &now
	cp := r.settings
	return &cp, nil
}

func (r *previewCostYieldRepo) GetAllTimeLedgerTotals(ctx context.Context) (*service.CostYieldAllTimeLedgerTotals, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := &service.CostYieldAllTimeLedgerTotals{}
	for _, e := range r.entries {
		out.EntriesCount++
		out.TotalCNY += e.AmountCNY
		out.TotalUSD += e.AmountUSD
	}
	return out, nil
}

func (r *previewCostYieldRepo) ListAllEntries(ctx context.Context) ([]service.CostLedgerEntry, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]service.CostLedgerEntry, 0, len(r.entries))
	for _, e := range r.entries {
		out = append(out, cloneEntry(e))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].EntryDate != out[j].EntryDate {
			return out[i].EntryDate > out[j].EntryDate
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}

func (r *previewCostYieldRepo) ListEntriesByMonth(ctx context.Context, billingMonth string) ([]service.CostLedgerEntry, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]service.CostLedgerEntry, 0)
	for _, e := range r.entries {
		if e.BillingMonth == billingMonth {
			out = append(out, cloneEntry(e))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].EntryDate != out[j].EntryDate {
			return out[i].EntryDate > out[j].EntryDate
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}

func (r *previewCostYieldRepo) ListEntriesByDateRange(ctx context.Context, startDate, endDate string) ([]service.CostLedgerEntry, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]service.CostLedgerEntry, 0)
	for _, e := range r.entries {
		if e.EntryDate >= startDate && e.EntryDate <= endDate {
			out = append(out, cloneEntry(e))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].EntryDate != out[j].EntryDate {
			return out[i].EntryDate > out[j].EntryDate
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}

func (r *previewCostYieldRepo) GetEntryByID(ctx context.Context, id int64) (*service.CostLedgerEntry, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.entries[id]
	if !ok {
		return nil, nil
	}
	cp := cloneEntry(e)
	return &cp, nil
}

func (r *previewCostYieldRepo) CreateEntry(ctx context.Context, entry *service.CostLedgerEntry) (*service.CostLedgerEntry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	id := r.nextID
	r.nextID++
	now := timezone.Now()
	cp := cloneEntry(*entry)
	cp.ID = id
	cp.CreatedAt = now
	cp.UpdatedAt = now
	for i := range cp.Items {
		cp.Items[i].ID = int64(i + 1)
		cp.Items[i].EntryID = id
		cp.Items[i].CreatedAt = now
		cp.Items[i].UpdatedAt = now
	}
	r.entries[id] = cp
	ret := cloneEntry(cp)
	return &ret, nil
}

func (r *previewCostYieldRepo) UpdateEntry(ctx context.Context, entry *service.CostLedgerEntry) (*service.CostLedgerEntry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	old, ok := r.entries[entry.ID]
	if !ok {
		return nil, service.ErrCostEntryNotFound
	}
	now := timezone.Now()
	cp := cloneEntry(*entry)
	cp.CreatedAt = old.CreatedAt
	cp.UpdatedAt = now
	for i := range cp.Items {
		cp.Items[i].ID = int64(i + 1)
		cp.Items[i].EntryID = entry.ID
		cp.Items[i].CreatedAt = now
		cp.Items[i].UpdatedAt = now
	}
	r.entries[entry.ID] = cp
	ret := cloneEntry(cp)
	return &ret, nil
}

func (r *previewCostYieldRepo) DeleteEntry(ctx context.Context, id int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.entries[id]; !ok {
		return service.ErrCostEntryNotFound
	}
	delete(r.entries, id)
	return nil
}

func (r *previewCostYieldRepo) QueryDailyUsage(ctx context.Context, startTime, endTime time.Time, tzName, scope string, targetID int64) ([]service.CostYieldDailyUsage, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	key := "all:0"
	if scope != service.CostYieldScopeAll {
		key = fmt.Sprintf("%s:%d", scope, targetID)
	}
	byDate := r.usage[key]
	startStr := startTime.Format("2006-01-02")
	endStr := endTime.Format("2006-01-02")
	out := make([]service.CostYieldDailyUsage, 0, 31)
	for dateStr, row := range byDate {
		if dateStr >= startStr && dateStr < endStr {
			out = append(out, row)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out, nil
}

func (r *previewCostYieldRepo) QueryAllTimeDailyUsage(ctx context.Context, tzName, scope string, targetID int64) ([]service.CostYieldDailyUsage, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	key := "all:0"
	if scope != service.CostYieldScopeAll {
		key = fmt.Sprintf("%s:%d", scope, targetID)
	}
	byDate := r.usage[key]
	out := make([]service.CostYieldDailyUsage, 0, len(byDate))
	for _, row := range byDate {
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out, nil
}

func (r *previewCostYieldRepo) SearchTargets(ctx context.Context, targetType, query string, limit int) ([]service.CostYieldTarget, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	src := r.accounts
	switch targetType {
	case service.CostYieldScopeUser:
		src = r.users
	case service.CostYieldScopeAPIKey:
		src = r.apiKeys
	}
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]service.CostYieldTarget, 0, len(src))
	for _, t := range src {
		if q == "" ||
			strings.Contains(strings.ToLower(t.Name), q) ||
			strings.Contains(strings.ToLower(t.Subtitle), q) ||
			strings.Contains(strings.ToLower(t.PlanType), q) ||
			strconv.FormatInt(t.ID, 10) == q {
			out = append(out, t)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (r *previewCostYieldRepo) ResolveTarget(ctx context.Context, targetType string, targetID int64) (*service.CostYieldTarget, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	src := r.accounts
	switch targetType {
	case service.CostYieldScopeUser:
		src = r.users
	case service.CostYieldScopeAPIKey:
		src = r.apiKeys
	}
	for _, t := range src {
		if t.ID == targetID {
			cp := t
			return &cp, nil
		}
	}
	return nil, nil
}

func cloneEntry(e service.CostLedgerEntry) service.CostLedgerEntry {
	cp := e
	cp.Items = append([]service.CostLedgerItem(nil), e.Items...)
	return cp
}

func main() {
	addr := flag.String("addr", "127.0.0.1:18080", "listen address")
	webDir := flag.String("web-dir", "", "optional built frontend dist directory to serve SPA directly")
	flag.Parse()

	_ = timezone.Init("Asia/Shanghai")
	gin.SetMode(gin.ReleaseMode)

	repo := newPreviewCostYieldRepo()
	svc := service.NewCostYieldService(repo)
	cyHandler := admin.NewCostYieldHandler(svc)

	router := gin.New()
	router.Use(gin.Recovery())

	mockAdminUser := gin.H{
		"id":           1,
		"email":        "admin@local.preview",
		"username":     "Local Admin",
		"role":         "admin",
		"balance":      9999.0,
		"concurrency":  100,
		"status":       "active",
		"created_at":   "2026-01-01T00:00:00Z",
		"updated_at":   "2026-12-24T00:00:00Z",
		"totp_enabled": false,
	}

	// One-click local preview entry: sets mock admin localStorage on same origin and redirects to /admin/cost-yield.
	enterPreview := func(c *gin.Context) {
		html := `<!doctype html><html><head><meta charset="utf-8"><title>Entering Cost & Yield Preview...</title></head><body><script>
localStorage.setItem('auth_token', 'local-preview-admin-token');
localStorage.setItem('auth_user', JSON.stringify({id:1,email:'admin@local.preview',username:'Local Admin',role:'admin',balance:9999,concurrency:100,status:'active'}));
localStorage.setItem('token_expires_at', String(Date.now() + 86400 * 1000 * 30));
window.location.replace('/admin/cost-yield');
</script></body></html>`
		c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(html))
	}
	router.GET("/preview", enterPreview)
	router.GET("/api/v1/preview/enter", enterPreview)
	router.GET("/setup/status", func(c *gin.Context) {
		response.Success(c, gin.H{"needs_setup": false})
	})

	v1 := router.Group("/api/v1")
	{
		v1.GET("/settings/public", func(c *gin.Context) {
			response.Success(c, gin.H{
				"site_name":               "sub2api-z (本地预览)",
				"site_subtitle":           "Cost & Yield Local Preview",
				"version":                 "0.2.32-z.preview",
				"registration_enabled":    false,
				"email_verify_enabled":    false,
				"turnstile_enabled":       false,
				"backend_mode_enabled":    false,
				"payment_enabled":         false,
				"purchase_subscription_enabled": false,
				"model_plaza_enabled":     false,
				"custom_menu_items":       []any{},
			})
		})
		v1.GET("/setup/status", func(c *gin.Context) {
			response.Success(c, gin.H{"needs_setup": false})
		})
		v1.GET("/auth/me", func(c *gin.Context) {
			response.Success(c, mockAdminUser)
		})
		v1.POST("/auth/login", func(c *gin.Context) {
			response.Success(c, gin.H{
				"access_token":  "local-preview-admin-token",
				"refresh_token": "local-preview-refresh-token",
				"token_type":    "Bearer",
				"expires_in":    86400,
				"user":          mockAdminUser,
			})
		})
		v1.POST("/auth/refresh", func(c *gin.Context) {
			response.Success(c, gin.H{
				"access_token":  "local-preview-admin-token",
				"refresh_token": "local-preview-refresh-token",
				"token_type":    "Bearer",
				"expires_in":    86400,
			})
		})
		v1.GET("/user/profile", func(c *gin.Context) {
			response.Success(c, mockAdminUser)
		})
		v1.GET("/subscriptions/active", func(c *gin.Context) {
			response.Success(c, []any{})
		})
		v1.GET("/keys", func(c *gin.Context) {
			response.Success(c, gin.H{"items": []any{}, "total": 0, "page": 1, "page_size": 100})
		})
		v1.GET("/announcements", func(c *gin.Context) {
			response.Success(c, gin.H{"items": []any{}, "total": 0})
		})
		v1.GET("/announcements/unread-count", func(c *gin.Context) {
			response.Success(c, gin.H{"unread_count": 0})
		})

		adminGroup := v1.Group("/admin")
		{
			adminGroup.GET("/settings", func(c *gin.Context) {
				response.Success(c, gin.H{
					"site_name":              "sub2api-z (本地预览)",
					"ops_monitoring_enabled": true,
					"payment_enabled":        false,
					"custom_menu_items":      []any{},
				})
			})
			adminGroup.GET("/compliance", func(c *gin.Context) {
				response.Success(c, gin.H{"accepted": true, "required": false})
			})
			adminGroup.GET("/system/version", func(c *gin.Context) {
				response.Success(c, gin.H{"current_version": "0.2.32-z.preview", "has_update": false})
			})
			adminGroup.GET("/system/check-updates", func(c *gin.Context) {
				response.Success(c, gin.H{"current_version": "0.2.32-z.preview", "latest_version": "0.2.32-z.preview", "has_update": false})
			})
			adminGroup.GET("/payment/config", func(c *gin.Context) {
				response.Success(c, gin.H{"enabled": false})
			})
			adminGroup.GET("/ops/realtime-traffic", func(c *gin.Context) {
				response.Success(c, gin.H{"qps": 0, "tps": 0})
			})

			// Real production Cost & Yield routes!
			cy := adminGroup.Group("/cost-yield")
			{
				cy.GET("/overview", cyHandler.GetOverview)
				cy.GET("/targets", cyHandler.SearchTargets)
				cy.PUT("/settings", cyHandler.UpdateSettings)
				cy.POST("/entries", cyHandler.CreateEntry)
				cy.PUT("/entries/:id", cyHandler.UpdateEntry)
				cy.DELETE("/entries/:id", cyHandler.DeleteEntry)
			}
		}
	}

	if dir := strings.TrimSpace(*webDir); dir != "" {
		absDir, err := filepath.Abs(dir)
		if err != nil {
			log.Fatalf("invalid web-dir: %v", err)
		}
		router.NoRoute(func(c *gin.Context) {
			reqPath := c.Request.URL.Path
			if strings.HasPrefix(reqPath, "/api/") || strings.HasPrefix(reqPath, "/v1/") {
				c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "not found"})
				return
			}
			clean := filepath.Clean(strings.TrimPrefix(reqPath, "/"))
			candidate := filepath.Join(absDir, clean)
			if clean != "." && !strings.HasPrefix(clean, "..") {
				if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
					c.File(candidate)
					return
				}
			}
			c.File(filepath.Join(absDir, "index.html"))
		})
		log.Printf("[cost-yield-preview] serving frontend SPA from %s", absDir)
	}

	log.Printf("[cost-yield-preview] listening on http://%s (open http://%s/preview)", *addr, *addr)
	if err := http.ListenAndServe(*addr, router); err != nil {
		log.Fatalf("server failed: %v", err)
	}
}
