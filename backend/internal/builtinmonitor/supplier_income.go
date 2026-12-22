package builtinmonitor

import (
	"context"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// Local revenue of one account. Wallet usage is paid per request (actual cost
// ÷ balance recharge multiplier). Subscription usage draws on a prepaid quota
// in USD (the request's actual cost); its value comes from the plans sold for
// that group: plan price ÷ the quota the plan can use over its validity.
type supplierSubPlan struct {
	GroupID      int64    `json:"group_id"`
	GroupName    string   `json:"group_name"`
	Price        float64  `json:"price"`
	Currency     string   `json:"currency"`
	ValidityDays int      `json:"validity_days"`
	ValidityUnit string   `json:"validity_unit"`
	Daily        *float64 `json:"daily_limit_usd"`
	Weekly       *float64 `json:"weekly_limit_usd"`
	Monthly      *float64 `json:"monthly_limit_usd"`
	ForSale      bool     `json:"for_sale"`
}

// CNY of plan price per USD of quota. Low assumes the most generous plan of
// the group is used up, which is the lowest income the usage can stand for.
type supplierSubRate struct {
	Low  float64 `json:"low"`
	High float64 `json:"high"`
	Name string  `json:"name,omitempty"`
}

func supplierPlanDays(days int, unit string) int {
	switch strings.ToLower(strings.TrimSpace(unit)) {
	case "week", "weeks":
		return days * 7
	case "month", "months":
		return days * 30
	}
	return days
}

// quota is the most a plan lets a user spend over its validity; 0 means no
// limit (its value per dollar cannot be known).
func (p supplierSubPlan) quota() float64 {
	days := float64(supplierPlanDays(p.ValidityDays, p.ValidityUnit))
	if days <= 0 {
		return 0
	}
	q := math.Inf(1)
	for _, l := range []struct {
		limit  *float64
		period float64
	}{{p.Daily, 1}, {p.Weekly, 7}, {p.Monthly, 30}} {
		if l.limit != nil && *l.limit > 0 {
			q = math.Min(q, *l.limit*math.Max(1, days/l.period))
		}
	}
	if math.IsInf(q, 1) {
		return 0
	}
	return q
}

func supplierSubRates(plans []supplierSubPlan) map[int64]supplierSubRate {
	sale := map[int64]bool{}
	for _, p := range plans {
		if p.ForSale {
			sale[p.GroupID] = true
		}
	}
	out := map[int64]supplierSubRate{}
	for _, p := range plans {
		cur := strings.ToUpper(strings.TrimSpace(p.Currency))
		q := p.quota()
		if p.Price <= 0 || q <= 0 || (cur != "" && cur != "CNY") || (sale[p.GroupID] && !p.ForSale) {
			continue
		}
		v := p.Price / q
		r, ok := out[p.GroupID]
		if !ok {
			r = supplierSubRate{Low: v, High: v, Name: clip(p.GroupName, 60)}
		}
		r.Low, r.High = math.Min(r.Low, v), math.Max(r.High, v)
		out[p.GroupID] = r
	}
	return out
}

func (s *Service) supplierSubPlans(ctx context.Context, admin string) (map[int64]supplierSubRate, bool) {
	var plans []supplierSubPlan
	if admin == "" || s.adminCall(ctx, admin, http.MethodGet, "/admin/payment/plans", nil, &plans) != nil {
		return nil, false
	}
	return supplierSubRates(plans), true
}

type supplierGroupUse struct {
	GroupID  int64   `json:"group_id"`
	Name     string  `json:"group_name"`
	Requests int64   `json:"requests"`
	Cost     float64 `json:"cost"`
	Actual   float64 `json:"actual_cost"`
}

// supplierSubUse lists the subscription groups an account served in a range,
// with the income each stands for. Groups without a plan price are returned
// as missing, by name.
func (s *Service) supplierSubUse(ctx context.Context, admin string, account int64, q url.Values, rates map[int64]supplierSubRate) (groups []supplierGroupUse, income float64, missing []string, err error) {
	q = cloneValues(q)
	if account > 0 {
		q.Set("account_id", strconv.FormatInt(account, 10))
	}
	q.Set("billing_type", "1")
	var out struct {
		Groups []supplierGroupUse `json:"groups"`
	}
	if err = s.adminCall(ctx, admin, http.MethodGet, "/admin/dashboard/groups?"+q.Encode(), nil, &out); err != nil {
		return nil, 0, nil, err
	}
	for _, g := range out.Groups {
		if g.Requests <= 0 && g.Actual <= 0 {
			continue
		}
		groups = append(groups, g)
		if r, ok := rates[g.GroupID]; ok {
			income += g.Actual * r.Low
		} else {
			name := clip(g.Name, 60)
			if name == "" {
				name = "#" + strconv.FormatInt(g.GroupID, 10)
			}
			missing = append(missing, name)
		}
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].Actual > groups[j].Actual })
	return groups, income, missing, nil
}

func cloneValues(q url.Values) url.Values {
	out := url.Values{}
	for k, v := range q {
		out[k] = append([]string(nil), v...)
	}
	return out
}

func supplierMissingNote(missing []string) string {
	if len(missing) == 0 {
		return ""
	}
	return "订阅分组「" + strings.Join(missing, "、") + "」没有可折算的套餐价格，订阅收入未计入"
}
