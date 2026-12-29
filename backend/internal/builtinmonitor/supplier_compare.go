package builtinmonitor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"time"

	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
)

// Per-model price check of one channel. The group multiplier is what a
// supplier shows; the model price behind it can change silently. Upstream
// usage (standard and actual cost per model, read with the user session) is
// compared with the official price of the same tokens (local price catalog)
// and with what local users paid for the same account.
type supplierModelUse struct {
	Model       string  `json:"model"`
	Requests    int64   `json:"requests"`
	Input       int64   `json:"input_tokens"`
	Output      int64   `json:"output_tokens"`
	CacheCreate int64   `json:"cache_creation_tokens"`
	CacheRead   int64   `json:"cache_read_tokens"`
	Total       int64   `json:"total_tokens"`
	Cost        float64 `json:"cost"`
	Actual      float64 `json:"actual_cost"`
}

type supplierUnitPrice struct {
	Found      bool    `json:"found"`
	Input      float64 `json:"input_price"`
	Output     float64 `json:"output_price"`
	CacheWrite float64 `json:"cache_write_price"`
	CacheRead  float64 `json:"cache_read_price"`
	PerRequest float64 `json:"per_request_price"`
}

// cost prices a token mix at base unit prices. Long context, service tiers
// and reasoning multipliers are not modelled, so this is an estimate.
func (p supplierUnitPrice) cost(u supplierModelUse) float64 {
	return float64(u.Input)*p.Input + float64(u.Output)*p.Output + float64(u.CacheCreate)*p.CacheWrite + float64(u.CacheRead)*p.CacheRead + float64(u.Requests)*p.PerRequest
}

type supplierCompareRow struct {
	Model  string            `json:"model"`
	Up     *supplierModelUse `json:"upstream,omitempty"`
	Local  *supplierModelUse `json:"local,omitempty"`        // wallet + subscription
	Wallet *supplierModelUse `json:"wallet,omitempty"`       // balance-paid requests
	Sub    *supplierModelUse `json:"subscription,omitempty"` // subscription quota requests
	// Official price of the upstream tokens and of the local tokens, USD.
	Official      *float64 `json:"official,omitempty"`
	LocalOfficial *float64 `json:"local_official,omitempty"`
	Listed        *float64 `json:"listed,omitempty"` // supplier's published price of the upstream tokens
	// Upstream standard ÷ official: above 1 means the model is priced higher than official.
	PriceRatio  *float64 `json:"price_ratio,omitempty"`
	ListedRatio *float64 `json:"listed_ratio,omitempty"`
	// Upstream actual ÷ standard: the multiplier really applied.
	BillRate *float64 `json:"bill_rate,omitempty"`
	// Upstream actual ÷ official: what is paid per official dollar.
	TrueRate *float64 `json:"true_rate,omitempty"`
	// Local standard ÷ official: our own model price relative to official.
	Markup *float64 `json:"markup,omitempty"`
	// CNY per official dollar: what the tokens cost us and what they brought in.
	CostRate     *float64 `json:"cost_rate,omitempty"`
	IncomeRate   *float64 `json:"income_rate,omitempty"`
	Cost         *float64 `json:"cost_cny,omitempty"`
	WalletIncome *float64 `json:"wallet_income_cny,omitempty"`
	SubIncome    *float64 `json:"sub_income_cny,omitempty"`
	Income       *float64 `json:"income_cny,omitempty"`
	Profit       *float64 `json:"profit_cny,omitempty"`
	Small        bool     `json:"small,omitempty"`
}

type supplierComparePlan struct {
	Group string  `json:"group"`
	Low   float64 `json:"low"`
	High  float64 `json:"high"`
}

type supplierCompare struct {
	Range     string    `json:"range"`
	Start     string    `json:"start"`
	End       string    `json:"end"`
	At        time.Time `json:"at"`
	Shown     *float64  `json:"shown,omitempty"`
	Group     string    `json:"group,omitempty"`
	UpRate    float64   `json:"up_rate"`
	LocalRate float64   `json:"local_rate"`
	// Income per local standard dollar, CNY: what each kind of user pays.
	WalletRate *float64              `json:"wallet_rate,omitempty"`
	SubRate    *float64              `json:"sub_rate,omitempty"`
	Plans      []supplierComparePlan `json:"plans,omitempty"`
	Rows       []supplierCompareRow  `json:"rows"`
	Total      supplierCompareRow    `json:"total"`
	Notes      []string              `json:"notes,omitempty"`
}

// Below this many tokens a ratio says little about a price.
const supplierCompareMinTokens = 20000

var supplierRanges = map[string]int{"today": 0, "7d": 6, "30d": 29}

func ratio(a, b float64) *float64 {
	if b <= 0 || a < 0 {
		return nil
	}
	return supplierNum(a / b)
}

func addUse(dst **supplierModelUse, u supplierModelUse) {
	if *dst == nil {
		*dst = &supplierModelUse{Model: u.Model}
	}
	d := *dst
	d.Requests += u.Requests
	d.Input += u.Input
	d.Output += u.Output
	d.CacheCreate += u.CacheCreate
	d.CacheRead += u.CacheRead
	d.Total += u.Total
	d.Cost += u.Cost
	d.Actual += u.Actual
}

func (s *Service) supplierCompare(ctx context.Context, h pluginv1.HostServiceClient, id string, key int64, span string) (supplierCompare, error) {
	back, ok := supplierRanges[span]
	if !ok {
		return supplierCompare{}, errors.New("时间范围无效")
	}
	s.mu.Lock()
	p, found := s.config.supplierByID(id)
	admin := s.config.supplierAdmin()
	s.mu.Unlock()
	var ch SupplierChannel
	for _, c := range p.Channels {
		if c.KeyID == key && !c.Legacy {
			ch = c
		}
	}
	if !found || ch.KeyID == 0 {
		return supplierCompare{}, errors.New("通道不存在或尚未接管")
	}
	if p.isStandalone() {
		return supplierCompare{}, errors.New("独立 API / 自营号池供应商无上游账单接口，不支持模型价格对比")
	}
	now := time.Now()
	out := supplierCompare{Range: span, Start: supplierDay(now.AddDate(0, 0, -back)), End: supplierDay(now), At: now, Rows: []supplierCompareRow{}}
	c, _, err := s.openSupplier(ctx, h, p)
	if err != nil {
		return out, err
	}
	query := func(extra ...string) string {
		q := url.Values{"timezone": {"Asia/Shanghai"}, "start_date": {out.Start}, "end_date": {out.End}}
		for i := 0; i+1 < len(extra); i += 2 {
			q.Set(extra[i], extra[i+1])
		}
		return q.Encode()
	}
	var upstream struct {
		Models []supplierModelUse `json:"models"`
	}
	if err = c.api(ctx, "/usage/dashboard/models?"+query("api_key_id", strconv.FormatInt(ch.KeyID, 10)), nil, &upstream); err != nil {
		return out, fmt.Errorf("读取上游模型用量失败：%w", err)
	}
	market := s.supplierMarket(ctx, c, p, admin)
	out.UpRate, out.LocalRate = market.Rate, market.Local
	if p.UpRate > 0 {
		out.UpRate = p.UpRate
	}
	var group int64
	if keys, e := c.keys(ctx); e == nil {
		for _, k := range keys {
			if k.ID != ch.KeyID {
				continue
			}
			group = k.GroupID
			if k.Group != nil {
				out.Group = clip(k.Group.Name, 60)
				out.Shown = k.Group.Rate
			}
			if v, ok := market.Custom[k.GroupID]; ok {
				out.Shown = &v
			}
		}
	}
	rows := map[string]*supplierCompareRow{}
	row := func(model string) *supplierCompareRow {
		if rows[model] == nil {
			rows[model] = &supplierCompareRow{Model: clip(model, 120)}
		}
		return rows[model]
	}
	for _, u := range upstream.Models {
		if u.Model != "" {
			addUse(&row(u.Model).Up, u)
		}
	}
	official := map[string]supplierUnitPrice{}
	subIncome := map[string]float64{}
	var subTotal, subStandard float64
	switch {
	case admin == "":
		out.Notes = append(out.Notes, "未设置本地管理员 Key，无法读取本地用量和官方价")
	case ch.Account == 0:
		out.Notes = append(out.Notes, "通道未绑定本地账号")
	default:
		// model_source=upstream: the model the account forwards, as the supplier
		// sees it. billing_type 0 is wallet, 1 is subscription quota.
		account := strconv.FormatInt(ch.Account, 10)
		var wallet struct {
			Models []supplierModelUse `json:"models"`
		}
		if e := s.adminCall(ctx, admin, http.MethodGet, "/admin/dashboard/models?"+query("account_id", account, "model_source", "upstream", "billing_type", "0"), nil, &wallet); e != nil {
			out.Notes = append(out.Notes, "本地余额用量读取失败，检查管理员权限")
		}
		for _, u := range wallet.Models {
			if u.Model != "" {
				addUse(&row(u.Model).Wallet, u)
				addUse(&row(u.Model).Local, u)
			}
		}
		base := url.Values{"timezone": {"Asia/Shanghai"}, "start_date": {out.Start}, "end_date": {out.End}}
		groups, income, missing, e := s.supplierSubUse(ctx, admin, ch.Account, base, market.Plans)
		if e != nil {
			out.Notes = append(out.Notes, "本地订阅用量读取失败，检查管理员权限")
		}
		subTotal = income
		const maxGroups = 8
		for i, g := range groups {
			plan, priced := market.Plans[g.GroupID]
			if priced {
				subStandard += g.Cost
				out.Plans = append(out.Plans, supplierComparePlan{Group: clip(g.Name, 60), Low: plan.Low, High: plan.High})
			}
			if i >= maxGroups {
				continue
			}
			var sub struct {
				Models []supplierModelUse `json:"models"`
			}
			if e := s.adminCall(ctx, admin, http.MethodGet, "/admin/dashboard/models?"+query("account_id", account, "model_source", "upstream", "billing_type", "1", "group_id", strconv.FormatInt(g.GroupID, 10)), nil, &sub); e != nil {
				out.Notes = append(out.Notes, "订阅分组「"+clip(g.Name, 60)+"」的模型用量读取失败")
				continue
			}
			for _, u := range sub.Models {
				if u.Model == "" {
					continue
				}
				addUse(&row(u.Model).Sub, u)
				addUse(&row(u.Model).Local, u)
				if priced {
					subIncome[u.Model] += u.Actual * plan.Low
				}
			}
		}
		if len(groups) > maxGroups {
			out.Notes = append(out.Notes, fmt.Sprintf("订阅分组超过 %d 个，按模型只展开用量最多的 %d 个，合计仍含全部分组", maxGroups, maxGroups))
		}
		if len(groups) > 0 && market.Plans == nil {
			out.Notes = append(out.Notes, "订阅套餐价格不可读，订阅收入未计入")
		} else if note := supplierMissingNote(missing); note != "" {
			out.Notes = append(out.Notes, note)
		}
	}
	if len(rows) > 40 {
		return out, errors.New("模型超过 40 个，请缩小时间范围")
	}
	for model := range rows {
		if admin == "" {
			break
		}
		var price supplierUnitPrice
		if s.adminCall(ctx, admin, http.MethodGet, "/admin/channels/model-pricing?model="+url.QueryEscape(model), nil, &price) == nil && price.Found {
			official[model] = price
		}
	}
	walletIncome := func(actual float64) *float64 {
		switch {
		case out.LocalRate > 0:
			return supplierNum(actual / out.LocalRate)
		case actual == 0:
			return supplierNum(0)
		}
		return nil
	}
	for _, r := range rows {
		price, hasPrice := official[r.Model]
		if u := r.Up; u != nil {
			r.Small = u.Total < supplierCompareMinTokens
			r.BillRate = ratio(u.Actual, u.Cost)
			if hasPrice {
				r.Official = supplierNum(price.cost(*u))
				r.PriceRatio = ratio(u.Cost, *r.Official)
				r.TrueRate = ratio(u.Actual, *r.Official)
			}
			if listed, ok := market.listedPrice(group, r.Model); ok {
				r.Listed = supplierNum(listed.cost(*u))
				r.ListedRatio = ratio(u.Cost, *r.Listed)
			}
			if out.UpRate > 0 {
				r.Cost = supplierNum(u.Actual / out.UpRate)
				if r.Official != nil {
					r.CostRate = ratio(*r.Cost, *r.Official)
				}
			}
		}
		if l := r.Local; l != nil {
			if hasPrice {
				r.LocalOfficial = supplierNum(price.cost(*l))
				r.Markup = ratio(l.Cost, *r.LocalOfficial)
			}
			wallet := 0.0
			if r.Wallet != nil {
				wallet = r.Wallet.Actual
			}
			r.WalletIncome = walletIncome(wallet)
			if r.Sub != nil {
				r.SubIncome = supplierNum(subIncome[r.Model])
			}
			if r.WalletIncome != nil {
				r.Income = supplierNum(*r.WalletIncome + subIncome[r.Model])
				if r.LocalOfficial != nil {
					r.IncomeRate = ratio(*r.Income, *r.LocalOfficial)
				}
			}
		}
		if r.Up != nil || r.Local != nil {
			cost, income := 0.0, 0.0
			if r.Cost != nil {
				cost = *r.Cost
			}
			if r.Income != nil {
				income = *r.Income
			}
			if (r.Cost != nil || r.Up == nil) && (r.Income != nil || r.Local == nil) {
				r.Profit = supplierNum(income - cost)
			}
		}
		out.Rows = append(out.Rows, *r)
	}
	sort.Slice(out.Rows, func(i, j int) bool {
		a, b := out.Rows[i], out.Rows[j]
		ac, bc := 0.0, 0.0
		if a.Up != nil {
			ac = a.Up.Actual
		}
		if b.Up != nil {
			bc = b.Up.Actual
		}
		if ac != bc {
			return ac > bc
		}
		return a.Model < b.Model
	})
	// Ratios in the total only use models with an official price, so they compare like with like.
	t := &out.Total
	t.Model = "合计"
	var upOfficial, upCost, upActual, upCNY, localOfficial, localStandard, localIncome, rateOfficial float64
	for _, r := range out.Rows {
		if r.Up != nil {
			addUse(&t.Up, *r.Up)
			if r.Official != nil {
				upOfficial += *r.Official
				upCost += r.Up.Cost
				upActual += r.Up.Actual
				if r.Cost != nil {
					upCNY += *r.Cost
				}
			}
		}
		for _, pair := range []struct {
			dst **supplierModelUse
			src *supplierModelUse
		}{{&t.Local, r.Local}, {&t.Wallet, r.Wallet}, {&t.Sub, r.Sub}} {
			if pair.src != nil {
				addUse(pair.dst, *pair.src)
			}
		}
		if r.LocalOfficial != nil {
			localOfficial += *r.LocalOfficial
			localStandard += r.Local.Cost
			if r.Income != nil {
				localIncome += *r.Income
				rateOfficial += *r.LocalOfficial
			}
		}
	}
	if t.Up != nil {
		t.BillRate = ratio(t.Up.Actual, t.Up.Cost)
		if upOfficial > 0 {
			t.Official = supplierNum(upOfficial)
			t.PriceRatio = ratio(upCost, upOfficial)
			t.TrueRate = ratio(upActual, upOfficial)
			if out.UpRate > 0 {
				t.CostRate = ratio(upCNY, upOfficial)
			}
		}
		if out.UpRate > 0 {
			t.Cost = supplierNum(t.Up.Actual / out.UpRate)
		}
	}
	if t.Local != nil {
		if localOfficial > 0 {
			t.LocalOfficial = supplierNum(localOfficial)
			t.Markup = ratio(localStandard, localOfficial)
		}
		wallet := 0.0
		if t.Wallet != nil {
			wallet = t.Wallet.Actual
			if w := walletIncome(wallet); w != nil {
				out.WalletRate = ratio(*w, t.Wallet.Cost)
			}
		}
		t.WalletIncome = walletIncome(wallet)
		if t.Sub != nil || subTotal > 0 {
			t.SubIncome = supplierNum(subTotal)
			out.SubRate = ratio(subTotal, subStandard)
		}
		if t.WalletIncome != nil {
			t.Income = supplierNum(*t.WalletIncome + subTotal)
			t.IncomeRate = ratio(localIncome, rateOfficial)
		}
	}
	if (t.Cost != nil || t.Up == nil) && (t.Income != nil || t.Local == nil) && (t.Up != nil || t.Local != nil) {
		cost, income := 0.0, 0.0
		if t.Cost != nil {
			cost = *t.Cost
		}
		if t.Income != nil {
			income = *t.Income
		}
		t.Profit = supplierNum(income - cost)
	}
	if out.UpRate <= 0 {
		out.Notes = append(out.Notes, "缺上游充值倍率，未折算人民币成本")
	}
	if t.Wallet != nil && t.Wallet.Actual > 0 && out.LocalRate <= 0 {
		out.Notes = append(out.Notes, "缺本地充值倍率，未折算本地收入")
	}
	if len(market.Offers) == 0 {
		out.Notes = append(out.Notes, "上游未公开模型价目表，只与官方价比较")
	}
	return out, nil
}

// listedPrice: the supplier's published unit price of a model for a group.
func (m supplierMarket) listedPrice(group int64, model string) (supplierUnitPrice, bool) {
	for _, offer := range m.Offers {
		for _, platform := range offer.Platforms {
			match := false
			for _, g := range platform.Groups {
				match = match || g.ID == group
			}
			if !match {
				continue
			}
			for _, item := range platform.Models {
				if item.Name != model {
					continue
				}
				var p supplierUnitPrice
				if json.Unmarshal(item.Pricing, &p) == nil && (p.Input > 0 || p.Output > 0 || p.PerRequest > 0) {
					return p, true
				}
			}
		}
	}
	return supplierUnitPrice{}, false
}
