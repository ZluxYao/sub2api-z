package builtinmonitor

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var supplierZone = time.FixedZone("Asia/Shanghai", 8*3600)

func supplierDay(t time.Time) string { return t.In(supplierZone).Format(time.DateOnly) }

type supplierStats struct {
	Requests *int64   `json:"total_requests"`
	Input    *int64   `json:"total_input_tokens"`
	Created  *int64   `json:"total_cache_creation_tokens"`
	Read     *int64   `json:"total_cache_read_tokens"`
	Actual   *float64 `json:"total_actual_cost"`
	Duration *float64 `json:"average_duration_ms"`
}

func (s supplierStats) cacheRate() *float64 {
	if s.Read == nil || s.Input == nil || s.Created == nil || *s.Read < 0 || *s.Input < 0 || *s.Created < 0 {
		return nil
	}
	sum := float64(*s.Input) + float64(*s.Read) + float64(*s.Created)
	if sum == 0 {
		return nil
	}
	return supplierNum(float64(*s.Read) * 100 / sum)
}

type supplierDayBill struct {
	Account       int64     `json:"account_id"`
	Day           string    `json:"day"`
	At            time.Time `json:"at"`
	Requests      int64     `json:"requests"`
	LocalRequests *int64    `json:"local_requests,omitempty"`
	Cache         *float64  `json:"cache,omitempty"`
	Duration      *float64  `json:"duration,omitempty"`
	Debit         float64   `json:"debit"`
	Sales         *float64  `json:"sales,omitempty"`
	SubSales      *float64  `json:"sub_sales,omitempty"`    // subscription quota used, USD
	SubRequests   *int64    `json:"sub_requests,omitempty"` // local subscription requests
	SubIncome     *float64  `json:"sub_income,omitempty"`   // quota used × plan price per quota dollar, CNY
	UpRate        float64   `json:"up_rate"`
	LocalRate     float64   `json:"local_rate"`
	Cost          *float64  `json:"cost,omitempty"`
	Income        *float64  `json:"income,omitempty"`
	Profit        *float64  `json:"profit,omitempty"`
	Margin        *float64  `json:"margin,omitempty"`
	Warning       string    `json:"warning,omitempty"`
}

func supplierNum(n float64) *float64 { return &n }
func (d *supplierDayBill) calculate() {
	if d.UpRate > 0 {
		d.Cost = supplierNum(d.Debit / d.UpRate)
	}
	if d.Sales != nil && (d.LocalRate > 0 || *d.Sales == 0) {
		income := 0.0
		if d.LocalRate > 0 {
			income = *d.Sales / d.LocalRate
		}
		if d.SubIncome != nil {
			income += *d.SubIncome
		}
		d.Income = supplierNum(income)
	}
	if d.Cost != nil && d.Income != nil {
		d.Profit = supplierNum(*d.Income - *d.Cost)
		if *d.Income > 0 {
			d.Margin = supplierNum(*d.Profit / *d.Income * 100)
		}
	}
}

func (s *Service) supplierBill(ctx context.Context, c *supplierClient, admin string, ch SupplierChannel, day string, upRate, localRate float64, subscription bool, plans map[int64]supplierSubRate) (supplierDayBill, error) {
	d := supplierDayBill{Account: ch.Account, Day: day, At: time.Now(), UpRate: upRate, LocalRate: localRate}
	q := url.Values{"timezone": {"Asia/Shanghai"}, "start_date": {day}, "end_date": {day}, "api_key_id": {strconv.FormatInt(ch.KeyID, 10)}}
	var up supplierStats
	if err := c.api(ctx, "/usage/stats?"+q.Encode(), nil, &up); err != nil {
		return d, err
	}
	if up.Requests == nil || up.Actual == nil || *up.Requests < 0 || *up.Actual < 0 {
		return d, errors.New("上游用量缺少请求数或实际扣费")
	}
	d.Requests = *up.Requests
	if d.Requests > 0 {
		d.Duration = up.Duration
	}
	d.Debit = *up.Actual
	d.Cache = up.cacheRate() // upstream bill, including direct tests, for comparison only
	var notes []string
	if subscription {
		d.UpRate = 0
		notes = append(notes, "上游为订阅分组，无法按余额核算成本")
	} else if upRate <= 0 {
		notes = append(notes, "缺上游充值倍率")
	}
	q.Del("api_key_id")
	q.Set("billing_type", "0") // only wallet charges represent local revenue
	switch {
	case ch.Account == 0:
		notes = append(notes, "未绑定本地账号")
	case admin == "":
		notes = append(notes, "未设置本地管理员 Key")
	default:
		q.Set("account_id", strconv.FormatInt(ch.Account, 10))
		var row supplierStats
		if err := s.adminCall(ctx, admin, http.MethodGet, "/admin/usage/stats?"+q.Encode(), nil, &row); err != nil || row.Requests == nil || row.Actual == nil || *row.Requests < 0 || *row.Actual < 0 {
			notes = append(notes, fmt.Sprintf("本地账号 #%d 用量读取失败，检查管理员权限", ch.Account))
		} else {
			d.Sales = row.Actual
			d.LocalRequests = row.Requests
			if localRate <= 0 && *row.Actual > 0 {
				notes = append(notes, "缺本地充值倍率")
			}
			// Subscription usage of the same account, valued at plan price per quota dollar.
			sq := url.Values{"timezone": {"Asia/Shanghai"}, "start_date": {day}, "end_date": {day}}
			if groups, income, missing, err := s.supplierSubUse(ctx, admin, ch.Account, sq, plans); err != nil {
				notes = append(notes, "本地订阅用量读取失败")
			} else if len(groups) > 0 {
				var used float64
				var n int64
				for _, g := range groups {
					used += g.Actual
					n += g.Requests
				}
				d.SubSales, d.SubRequests, d.SubIncome = supplierNum(used), &n, supplierNum(income)
				if plans == nil {
					notes = append(notes, "订阅套餐价格不可读，订阅收入未计入")
				} else if note := supplierMissingNote(missing); note != "" {
					notes = append(notes, note)
				}
			}
		}
	}
	d.Warning = strings.Join(notes, " · ")
	d.calculate()
	return d, nil
}

type supplierChange struct {
	At     time.Time `json:"at"`
	Field  string    `json:"field"`
	Before string    `json:"before"`
	After  string    `json:"after"`
}
type supplierPrices struct {
	Values  map[string]string `json:"values"`
	Changes []supplierChange  `json:"changes,omitempty"`
}

func (p *supplierPrices) record(at time.Time, field, value string) {
	if p.Values == nil {
		p.Values = map[string]string{}
	}
	old, found := p.Values[field]
	if value == "" || old == value {
		return
	}
	if !found && len(p.Values) >= 200 {
		return
	}
	if found {
		p.Changes = append([]supplierChange{{at, field, old, value}}, p.Changes...)
		if len(p.Changes) > 60 {
			p.Changes = p.Changes[:60]
		}
	}
	p.Values[field] = value
}
func priceString(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

type supplierOffer struct {
	Platforms []struct {
		Groups []supplierGroup `json:"groups"`
		Models []struct {
			Name    string          `json:"name"`
			Pricing json.RawMessage `json:"pricing"`
		} `json:"supported_models"`
	} `json:"platforms"`
}
type supplierMarket struct {
	Rate    float64
	Local   float64
	Fee     *float64
	Custom  map[int64]float64
	RatesOK bool
	Offers  []supplierOffer
	Notes   []string
	Plans   map[int64]supplierSubRate // nil when the local plans cannot be read
}

func (s *Service) supplierMarket(ctx context.Context, c *supplierClient, p SupplierConfig, admin string) supplierMarket {
	var m supplierMarket
	var payment struct {
		Multiplier float64  `json:"balance_recharge_multiplier"`
		Fee        *float64 `json:"recharge_fee_rate"`
	}
	if c.api(ctx, "/payment/config", nil, &payment) == nil && payment.Multiplier > 0 {
		m.Rate = payment.Multiplier
		m.Fee = payment.Fee
	} else {
		m.Notes = append(m.Notes, "上游充值倍率不可读")
	}
	m.RatesOK = c.api(ctx, "/groups/rates", nil, &m.Custom) == nil
	if !m.RatesOK {
		m.Notes = append(m.Notes, "个人分组倍率不可读")
	}
	if c.api(ctx, "/channels/available", nil, &m.Offers) != nil || len(m.Offers) == 0 {
		m.Notes = append(m.Notes, "未开放模型价目表，仅核对倍率与实扣样本")
	}
	if admin != "" {
		m.Plans, _ = s.supplierSubPlans(ctx, admin)
	}
	if p.LocalRate > 0 {
		m.Local = p.LocalRate
	} else if admin != "" {
		for _, ch := range p.Channels {
			if ch.Account == 0 {
				continue
			}
			var settings struct {
				Rate float64 `json:"payment_balance_recharge_multiplier"`
			}
			if s.adminCall(ctx, admin, http.MethodGet, "/admin/settings", nil, &settings) == nil && settings.Rate > 0 {
				m.Local = settings.Rate
			}
			break
		}
	}
	return m
}

func (m *supplierMarket) prices(at time.Time, k supplierKey, model string, r *supplierChannelReport) {
	r.Quote = false
	r.Rate = nil
	r.Override = nil
	r.Prices.record(at, "Key 绑定分组", strconv.FormatInt(k.GroupID, 10))
	if g := k.Group; g != nil {
		r.Group = clip(g.Name, 60)
		if g.Rate != nil {
			r.Rate = g.Rate
			r.Prices.record(at, "分组倍率", priceString(*g.Rate))
		}
		peak := "关闭"
		if g.Peak {
			peak = clip(g.Start, 10) + "–" + clip(g.End, 10) + " ×" + priceString(g.PeakRate)
		}
		r.Prices.record(at, "高峰倍率", peak)
	}
	if m.RatesOK {
		custom := "跟随分组"
		if v, ok := m.Custom[k.GroupID]; ok {
			r.Override = &v
			custom = priceString(v)
		}
		r.Prices.record(at, "个人倍率", custom)
	}
	if model == "" {
		return
	}
	for _, offer := range m.Offers {
		for _, platform := range offer.Platforms {
			match := false
			for _, g := range platform.Groups {
				if g.ID == k.GroupID {
					match = true
					break
				}
			}
			if !match {
				continue
			}
			for _, item := range platform.Models {
				if item.Name != model || len(item.Pricing) == 0 || string(item.Pricing) == "null" {
					continue
				}
				var prices map[string]any
				if json.Unmarshal(item.Pricing, &prices) != nil {
					continue
				}
				r.Quote = true
				for _, f := range []struct{ key, label string }{{"input_price", "输入"}, {"output_price", "输出"}, {"cache_read_price", "缓存读"}, {"cache_write_price", "缓存写"}, {"per_request_price", "每次请求"}} {
					if v, ok := prices[f.key].(float64); ok {
						unit := "/百万"
						if f.key == "per_request_price" {
							unit = "/次"
						} else {
							v *= 1e6
						}
						r.Prices.record(at, "标价 "+model+" "+f.label, fmt.Sprintf("%.8g", v)+unit)
					}
					delete(prices, f.key)
				}
				b, _ := json.Marshal(prices)
				r.Prices.record(at, "其他定价规则 "+model, fmt.Sprintf("%x", sha256.Sum256(b))[:10])
				return
			}
		}
	}
}

// Compare like-for-like samples. Model mix, cache share and volume are never
// themselves a price signal. Service tiers and long-context pricing are separate.
func (c *supplierClient) samples(ctx context.Context, key int64, r *supplierChannelReport, at time.Time) error {
	type row struct {
		ID       int64    `json:"id"`
		KeyID    int64    `json:"api_key_id"`
		Model    string   `json:"model"`
		Tier     string   `json:"service_tier"`
		Long     bool     `json:"long_context_billing_applied"`
		Billing  string   `json:"billing_mode"`
		First    *int64   `json:"first_token_ms"`
		Rate     *float64 `json:"rate_multiplier"`
		Input    int64    `json:"input_tokens"`
		Output   int64    `json:"output_tokens"`
		Read     int64    `json:"cache_read_tokens"`
		InCost   *float64 `json:"input_cost"`
		OutCost  *float64 `json:"output_cost"`
		ReadCost *float64 `json:"cache_read_cost"`
	}
	var data struct {
		Items []row `json:"items"`
	}
	q := url.Values{"api_key_id": {strconv.FormatInt(key, 10)}, "page_size": {"30"}, "sort_by": {"created_at"}, "sort_order": {"desc"}}
	if err := c.api(ctx, "/usage?"+q.Encode(), nil, &data); err != nil {
		return err
	}
	first := int64(0)
	n := 0
	latest := r.LastSample
	// Process the newest sample per field once. A small, rounded token bill is
	// insufficient evidence of a price change.
	found := map[string]bool{}
	for _, v := range data.Items {
		if v.KeyID != key {
			return errors.New("上游未按 Key 返回账单样本")
		}
		if v.First != nil && *v.First > 0 {
			first += *v.First
			n++
		}
		if v.ID <= r.LastSample || v.Model == "" || (v.Billing != "" && v.Billing != "token") {
			continue
		}
		if v.ID > latest {
			latest = v.ID
		}
		prefix := "账单 " + clip(v.Model, 64)
		if v.Tier != "" {
			prefix += " " + clip(v.Tier, 18)
		}
		if v.Long {
			prefix += " 长上下文"
		}
		observe := func(label, value string) {
			field := prefix + " " + label
			if !found[field] {
				found[field] = true
				r.Prices.record(at, field, value)
			}
		}
		if v.Rate != nil {
			observe("实扣倍率", priceString(*v.Rate))
		}
		for _, part := range []struct {
			label string
			count int64
			cost  *float64
		}{{"输入", v.Input, v.InCost}, {"输出", v.Output, v.OutCost}, {"缓存读", v.Read, v.ReadCost}} {
			if part.count < 100 || part.cost == nil || *part.cost < 0 {
				continue
			}
			unit := *part.cost * 1e6 / float64(part.count)
			if math.IsNaN(unit) || math.IsInf(unit, 0) {
				continue
			}
			field := prefix + " " + part.label
			if old, err := strconv.ParseFloat(r.Prices.Values[field], 64); err == nil && math.Abs(unit-old) <= math.Max(0.0001, old*0.01) {
				found[field] = true
				continue
			}
			observe(part.label, strconv.FormatFloat(unit, 'g', 5, 64))
		}
	}
	r.LastSample = latest
	r.First = nil
	r.FirstCount = n
	if n > 0 {
		r.First = supplierNum(float64(first) / float64(n))
	}
	return nil
}
