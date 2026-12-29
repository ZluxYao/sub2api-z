package builtinmonitor

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Real profit of the site over a period, in CNY:
//
//	paid orders (balance top-ups + subscription purchases − refunds)
//	− own OAuth account subscriptions (monthly fee, prorated per day)
//	− supplier channel costs (upstream debit ÷ upstream recharge multiplier)
//
// Manual balance changes, redeem codes and gifts carry no money and are not
// income. Usage figures (what the quota consumed stands for at official
// prices) are reported next to it, never mixed into the cash figures.

// ProfitConfig: monthly fee of own accounts, CNY. Keys are a plan tier
// ("plus") or a tier in one 充值地区 ("plus@土耳其"); the region key wins.
type ProfitConfig struct {
	Fees map[string]float64 `json:"fees,omitempty"`
}

const profitMaxFee = 1e6

func (p *ProfitConfig) validate() error {
	if p == nil {
		return nil
	}
	if len(p.Fees) > 500 {
		return errors.New("账号月费：最多 500 项")
	}
	for key, v := range p.Fees {
		tier, region, scoped := strings.Cut(key, "@")
		if !profitTier(tier) || (scoped && !validRegionName(region)) {
			return errors.New("账号月费：套餐或地区无效")
		}
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > profitMaxFee {
			return errors.New("账号月费：金额须在 0–1000000 元之间")
		}
	}
	return nil
}

func profitTier(t string) bool {
	if t == "free" {
		return false
	}
	for _, k := range planTiers {
		if k == t {
			return true
		}
	}
	return false
}

// fee is the monthly fee of one account and where it came from.
func (p *ProfitConfig) fee(tier, region string) (float64, string, bool) {
	if p == nil {
		return 0, "", false
	}
	if region != "" {
		if v, ok := p.Fees[tier+"@"+region]; ok {
			return v, "region", true
		}
	}
	v, ok := p.Fees[tier]
	return v, "tier", ok
}

var profitRanges = map[string]bool{"today": true, "7d": true, "30d": true, "month": true}

func profitPeriod(span string, now time.Time) (start, end time.Time, err error) {
	now = now.In(supplierZone)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, supplierZone)
	switch span {
	case "today":
		start = today
	case "7d":
		start = today.AddDate(0, 0, -6)
	case "30d":
		start = today.AddDate(0, 0, -29)
	case "month":
		start = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, supplierZone)
	default:
		return start, end, errors.New("时间范围无效")
	}
	return start, today.AddDate(0, 0, 1), nil
}

type profitOrder struct {
	ID          int64      `json:"id"`
	Amount      float64    `json:"amount"`
	PayAmount   float64    `json:"pay_amount"`
	Currency    string     `json:"currency"`
	OrderType   string     `json:"order_type"`
	Status      string     `json:"status"`
	Refund      float64    `json:"refund_amount"`
	RefundAt    *time.Time `json:"refund_at"`
	PaidAt      *time.Time `json:"paid_at"`
	CompletedAt *time.Time `json:"completed_at"`
	CreatedAt   time.Time  `json:"created_at"`
}

// Statuses of orders whose money was received. Refund states keep the payment
// until the refund amount is settled (PARTIALLY_REFUNDED / REFUNDED).
var profitPaid = map[string]bool{"PAID": true, "RECHARGING": true, "COMPLETED": true, "REFUND_REQUESTED": true,
	"REFUNDING": true, "REFUND_PENDING": true, "PARTIALLY_REFUNDED": true, "REFUNDED": true, "REFUND_FAILED": true}

func (o profitOrder) paidAt() time.Time {
	for _, t := range []*time.Time{o.PaidAt, o.CompletedAt} {
		if t != nil && !t.IsZero() {
			return *t
		}
	}
	return o.CreatedAt
}

// refundCNY converts the refunded order amount to the money paid back.
func (o profitOrder) refundCNY() float64 {
	if (o.Status != "PARTIALLY_REFUNDED" && o.Status != "REFUNDED") || o.Refund <= 0 {
		return 0
	}
	if o.Amount <= 0 || math.Abs(o.Refund-o.Amount) < 0.005 {
		return o.PayAmount
	}
	return math.Min(o.PayAmount, o.PayAmount*o.Refund/o.Amount)
}

type profitDay struct {
	Day      string   `json:"day"`
	Wallet   float64  `json:"wallet"`
	Sub      float64  `json:"subscription"`
	Refund   float64  `json:"refund"`
	Income   float64  `json:"income"`
	Fees     float64  `json:"fees"`
	Supplier *float64 `json:"supplier"`
	Missing  int      `json:"supplier_missing,omitempty"`
	Profit   *float64 `json:"profit"`
}

type profitFeeGroup struct {
	Tier    string  `json:"tier"`
	Region  string  `json:"region"`
	Count   int     `json:"count"`
	Monthly float64 `json:"monthly"`
	Source  string  `json:"source"` // region, tier or "" (not set)
	Cost    float64 `json:"cost"`   // prorated over the period
}

type profitUsage struct {
	Requests int64    `json:"requests"`
	Standard float64  `json:"standard"`       // local price, USD
	Actual   float64  `json:"actual"`         // after group multiplier, USD
	Official *float64 `json:"official"`       // account cost (official price × account multiplier), USD
	Income   *float64 `json:"income_cny"`     // value of the usage, CNY
	Rate     *float64 `json:"rate,omitempty"` // CNY per official dollar
}

type profitUsageReport struct {
	Wallet     profitUsage `json:"wallet"`
	Sub        profitUsage `json:"subscription"`
	Own        profitUsage `json:"own"`         // requests served by own accounts
	OwnRate    *float64    `json:"own_rate"`    // account fees ÷ own official cost, CNY per $
	LocalRate  float64     `json:"local_rate"`  // balance recharge multiplier
	SubUnspent *float64    `json:"sub_unspent"` // subscription paid − value of the quota used
	Missing    []string    `json:"missing,omitempty"`
}

type profitReport struct {
	Range  string    `json:"range"`
	Start  string    `json:"start"`
	End    string    `json:"end"`
	Days   int       `json:"days"`
	At     time.Time `json:"at"`
	Orders struct {
		Wallet      float64 `json:"wallet"`
		WalletCount int     `json:"wallet_count"`
		Sub         float64 `json:"subscription"`
		SubCount    int     `json:"subscription_count"`
		Refund      float64 `json:"refund"`
		RefundCount int     `json:"refund_count"`
		Income      float64 `json:"income"`
		Truncated   bool    `json:"truncated,omitempty"`
		Skipped     int     `json:"skipped,omitempty"` // non-CNY orders
	} `json:"orders"`
	Fees struct {
		Total    float64          `json:"total"`
		Accounts int              `json:"accounts"`
		Unset    int              `json:"unset"`
		Groups   []profitFeeGroup `json:"groups"`
		Error    string           `json:"error,omitempty"`
	} `json:"fees"`
	Supplier struct {
		Cost     *float64 `json:"cost"`
		Channels int      `json:"channels"`
		Missing  int      `json:"missing"` // channel-days without a cost
	} `json:"supplier"`
	Profit *float64           `json:"profit"`
	Margin *float64           `json:"margin,omitempty"`
	Daily  []profitDay        `json:"daily"`
	Usage  *profitUsageReport `json:"usage,omitempty"`
	Notes  []string           `json:"notes"`
}

type profitAccount struct {
	ID          int64     `json:"id"`
	Status      string    `json:"status"`
	Platform    string    `json:"platform"`
	Type        string    `json:"type"`
	CreatedAt   time.Time `json:"created_at"`
	ParentID    int64     `json:"parent_account_id"`
	ParentPlan  string    `json:"parent_plan_type"`
	ParentEmail string    `json:"parent_email"`
	Dimension   string    `json:"quota_dimension"`
	Credentials struct {
		PlanType string `json:"plan_type"`
	} `json:"credentials"`
}

func (s *Service) profitOrders(ctx context.Context, admin string, start, end time.Time, r *profitReport, daily map[string]*profitDay) error {
	for page := 1; ; page++ {
		if page > 50 {
			r.Orders.Truncated = true
			return nil
		}
		var data struct {
			Items []profitOrder `json:"items"`
			Pages int           `json:"pages"`
		}
		q := url.Values{"page": {strconv.Itoa(page)}, "page_size": {"100"}}
		if err := s.adminCall(ctx, admin, http.MethodGet, "/admin/payment/orders?"+q.Encode(), nil, &data); err != nil {
			return err
		}
		older := false
		for _, o := range data.Items {
			// Newest first by creation; an order is paid shortly after it is created.
			if o.CreatedAt.Before(start.Add(-48 * time.Hour)) {
				older = true
			}
			at := o.paidAt()
			if !profitPaid[o.Status] || at.Before(start) || !at.Before(end) {
				continue
			}
			if cur := strings.ToUpper(strings.TrimSpace(o.Currency)); cur != "" && cur != "CNY" {
				r.Orders.Skipped++
				continue
			}
			d := daily[supplierDay(at)]
			if o.OrderType == "subscription" {
				r.Orders.Sub += o.PayAmount
				r.Orders.SubCount++
				d.Sub += o.PayAmount
			} else {
				r.Orders.Wallet += o.PayAmount
				r.Orders.WalletCount++
				d.Wallet += o.PayAmount
			}
			if back := o.refundCNY(); back > 0 {
				r.Orders.Refund += back
				r.Orders.RefundCount++
				d.Refund += back
			}
		}
		if older || len(data.Items) == 0 || page >= data.Pages {
			return nil
		}
	}
}

// profitFees prorates the monthly fee of every paid own OAuth account over
// the days it existed in the period (30 days a month).
func (s *Service) profitFees(ctx context.Context, admin string, cfg *ProfitConfig, regions map[string]string, days []time.Time, r *profitReport, daily map[string]*profitDay) error {
	groups := map[string]*profitFeeGroup{}
	for page := 1; page <= 50; page++ {
		var data struct {
			Items []profitAccount `json:"items"`
			Pages int             `json:"pages"`
		}
		q := url.Values{"platform": {"openai"}, "type": {"oauth"}, "lite": {"1"}, "sort_by": {"id"}, "sort_order": {"asc"}, "page_size": {"100"}, "page": {strconv.Itoa(page)}}
		if err := s.adminCall(ctx, admin, http.MethodGet, "/admin/accounts?"+q.Encode(), nil, &data); err != nil {
			return err
		}
		for _, a := range data.Items {
			// Spark children share the parent's subscription.
			if a.ParentID != 0 || a.ParentPlan != "" || a.ParentEmail != "" || a.Dimension == "spark" {
				continue
			}
			tier := planTier(a.Credentials.PlanType)
			if !profitTier(tier) {
				continue
			}
			region := regions[strconv.FormatInt(a.ID, 10)]
			monthly, source, set := cfg.fee(tier, region)
			key := tier + "@" + region
			g := groups[key]
			if g == nil {
				g = &profitFeeGroup{Tier: tier, Region: region, Monthly: monthly}
				if set {
					g.Source = source
				}
				groups[key] = g
			}
			g.Count++
			r.Fees.Accounts++
			if !set {
				r.Fees.Unset++
				continue
			}
			for _, day := range days {
				if !a.CreatedAt.IsZero() && !a.CreatedAt.Before(day.AddDate(0, 0, 1)) {
					continue
				}
				share := monthly / 30
				g.Cost += share
				r.Fees.Total += share
				daily[supplierDay(day)].Fees += share
			}
		}
		if len(data.Items) == 0 || page >= data.Pages {
			break
		}
	}
	for _, g := range groups {
		r.Fees.Groups = append(r.Fees.Groups, *g)
	}
	order := map[string]int{}
	for i, t := range planTiers {
		order[t] = i
	}
	sort.Slice(r.Fees.Groups, func(i, j int) bool {
		a, b := r.Fees.Groups[i], r.Fees.Groups[j]
		if a.Tier != b.Tier {
			return order[a.Tier] < order[b.Tier]
		}
		return a.Region < b.Region
	})
	return nil
}

// profitSupplier sums the daily supplier bills kept for the last 30 days.
// Channel-days without a cost (sync failed, no upstream rate) are counted as missing.
func (s *Service) profitSupplier(days []time.Time, r *profitReport, daily map[string]*profitDay) []int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	var accounts []int64
	total, known := 0.0, false
	for _, p := range s.config.Suppliers {
		if p.isOwnPool() {
			// sub2api-z: 自营号池（如 CPR）归入自有产出，不计入外部供应商采购成本。
			continue
		}
		report := s.suppliers.last[p.ID]
		if j := s.suppliers.jobs[p.ID]; j != nil && j.report != nil {
			report = j.report
		}
		for _, ch := range p.Channels {
			if ch.Legacy || ch.Account == 0 {
				continue
			}
			accounts = append(accounts, ch.Account)
			r.Supplier.Channels++
			var bills []supplierDayBill
			if report != nil && report.Channels[ch.KeyID] != nil {
				bills = report.Channels[ch.KeyID].Bills
			}
			for _, day := range days {
				key := supplierDay(day)
				d := daily[key]
				found := false
				for _, b := range bills {
					if b.Day == key && b.Account == ch.Account && b.Cost != nil {
						found, known = true, true
						total += *b.Cost
						d.Supplier = supplierNum(valueOr(d.Supplier) + *b.Cost)
					}
				}
				if !found {
					r.Supplier.Missing++
					d.Missing++
				}
			}
		}
	}
	if known || r.Supplier.Channels == 0 {
		r.Supplier.Cost = supplierNum(total)
	}
	return accounts
}

func valueOr(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}

type profitStats struct {
	Requests int64    `json:"total_requests"`
	Cost     float64  `json:"total_cost"`
	Actual   float64  `json:"total_actual_cost"`
	Account  *float64 `json:"total_account_cost"`
}

func (s *Service) profitStats(ctx context.Context, admin string, base url.Values, extra ...string) (profitStats, error) {
	q := cloneValues(base)
	for i := 0; i+1 < len(extra); i += 2 {
		q.Set(extra[i], extra[i+1])
	}
	var out profitStats
	err := s.adminCall(ctx, admin, http.MethodGet, "/admin/usage/stats?"+q.Encode(), nil, &out)
	return out, err
}

func (s *Service) profitUsage(ctx context.Context, admin string, start, end time.Time, suppliers []int64, r *profitReport) {
	u := &profitUsageReport{}
	base := url.Values{"timezone": {"Asia/Shanghai"}, "start_date": {supplierDay(start)}, "end_date": {supplierDay(end.Add(-time.Hour))}}
	var settings struct {
		Rate float64 `json:"payment_balance_recharge_multiplier"`
	}
	if s.adminCall(ctx, admin, http.MethodGet, "/admin/settings", nil, &settings) == nil && settings.Rate > 0 {
		u.LocalRate = settings.Rate
	}
	use := func(v profitStats) profitUsage {
		return profitUsage{Requests: v.Requests, Standard: v.Cost, Actual: v.Actual, Official: v.Account}
	}
	all, err := s.profitStats(ctx, admin, base)
	if err != nil {
		r.Notes = append(r.Notes, "本地用量读取失败："+err.Error())
		return
	}
	wallet, e1 := s.profitStats(ctx, admin, base, "billing_type", "0")
	sub, e2 := s.profitStats(ctx, admin, base, "billing_type", "1")
	if e1 != nil || e2 != nil {
		r.Notes = append(r.Notes, "余额 / 订阅用量读取失败")
		return
	}
	u.Wallet, u.Sub = use(wallet), use(sub)
	if u.LocalRate > 0 {
		u.Wallet.Income = supplierNum(wallet.Actual / u.LocalRate)
	}
	rates, ok := s.supplierSubPlans(ctx, admin)
	if ok {
		if _, income, missing, e := s.supplierSubUse(ctx, admin, 0, base, rates); e == nil {
			u.Sub.Income = supplierNum(income)
			u.Missing = missing
			if len(missing) == 0 {
				u.SubUnspent = supplierNum(r.Orders.Sub - income)
			}
		}
	}
	// Own accounts: everything not served by a supplier channel.
	own := use(all)
	for _, id := range suppliers {
		v, e := s.profitStats(ctx, admin, base, "account_id", strconv.FormatInt(id, 10))
		if e != nil {
			r.Notes = append(r.Notes, "外部通道用量读取失败，自有账号用量未拆分")
			own.Official = nil
			break
		}
		own.Requests -= v.Requests
		own.Standard -= v.Cost
		own.Actual -= v.Actual
		if own.Official != nil && v.Account != nil {
			own.Official = supplierNum(math.Max(0, *own.Official-*v.Account))
		}
	}
	u.Own = own
	if own.Official != nil && *own.Official > 0 && r.Fees.Unset == 0 && r.Fees.Error == "" {
		u.OwnRate = supplierNum(r.Fees.Total / *own.Official)
	}
	for _, p := range []*profitUsage{&u.Wallet, &u.Sub} {
		if p.Income != nil && p.Official != nil && *p.Official > 0 {
			p.Rate = supplierNum(*p.Income / *p.Official)
		}
	}
	r.Usage = u
}

func (s *Service) profit(ctx context.Context, span string) (profitReport, error) {
	now := time.Now()
	start, end, err := profitPeriod(span, now)
	r := profitReport{Range: span, At: now, Daily: []profitDay{}, Notes: []string{}}
	if err != nil {
		return r, err
	}
	s.mu.Lock()
	admin := s.config.supplierAdmin()
	cfg := s.config.Profit
	regions := map[string]string{}
	for k, v := range s.config.AccountRegions {
		regions[k] = v
	}
	s.mu.Unlock()
	if admin == "" {
		return r, errors.New("请先在「自动调度」设置里填写本地管理员 Key，才能读取订单和用量")
	}
	var days []time.Time
	daily := map[string]*profitDay{}
	for d := start; d.Before(end); d = d.AddDate(0, 0, 1) {
		days = append(days, d)
		daily[supplierDay(d)] = &profitDay{Day: supplierDay(d)}
	}
	r.Start, r.End, r.Days = supplierDay(start), supplierDay(end.Add(-time.Hour)), len(days)
	if err := s.profitOrders(ctx, admin, start, end, &r, daily); err != nil {
		return r, fmt.Errorf("读取支付订单失败：%w", err)
	}
	r.Orders.Income = r.Orders.Wallet + r.Orders.Sub - r.Orders.Refund
	if err := s.profitFees(ctx, admin, cfg, regions, days, &r, daily); err != nil {
		r.Fees.Error = "读取自有账号失败：" + err.Error()
	}
	suppliers := s.profitSupplier(days, &r, daily)
	if r.Fees.Error == "" && r.Supplier.Cost != nil {
		r.Profit = supplierNum(r.Orders.Income - r.Fees.Total - *r.Supplier.Cost)
		if r.Orders.Income > 0 {
			r.Margin = supplierNum(*r.Profit / r.Orders.Income * 100)
		}
	}
	for i := len(days) - 1; i >= 0; i-- {
		d := daily[supplierDay(days[i])]
		d.Income = d.Wallet + d.Sub - d.Refund
		if r.Fees.Error == "" {
			d.Profit = supplierNum(d.Income - d.Fees - valueOr(d.Supplier))
		}
		r.Daily = append(r.Daily, *d)
	}
	s.profitUsage(ctx, admin, start, end, suppliers, &r)
	if r.Orders.Truncated {
		r.Notes = append(r.Notes, "订单超过 5000 笔，只统计了最近的 5000 笔，请缩小时间范围")
	}
	if r.Orders.Skipped > 0 {
		r.Notes = append(r.Notes, fmt.Sprintf("%d 笔非人民币订单未计入", r.Orders.Skipped))
	}
	if r.Fees.Unset > 0 {
		r.Notes = append(r.Notes, fmt.Sprintf("%d 个付费账号的套餐没有填写月费，账号成本未计入，利润偏高", r.Fees.Unset))
	}
	if r.Supplier.Missing > 0 {
		r.Notes = append(r.Notes, fmt.Sprintf("外部通道有 %d 个通道·天没有成本数据（未同步或缺上游充值倍率），按 0 计入", r.Supplier.Missing))
	}
	if r.Usage != nil && len(r.Usage.Missing) > 0 {
		r.Notes = append(r.Notes, supplierMissingNote(r.Usage.Missing))
	}
	return r, nil
}
