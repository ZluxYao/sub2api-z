package builtinmonitor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
)

// Mixed scheduling of own accounts and supplier channels. The original picks
// the lowest priority number first and only moves on when that tier is full,
// so a channel is placed ahead of, level with or behind the own accounts by
// rewriting the priority of its local account. Quality decides the tier;
// among channels that pass, the cheaper one goes first.
type SupplierMixConfig struct {
	Enabled  bool    `json:"enabled"`
	Own      int     `json:"own"`                // priority the own accounts use
	Ahead    int     `json:"ahead"`              // first priority of the tier ahead of them
	Behind   int     `json:"behind"`             // priority of the fallback tier
	CacheMin float64 `json:"cache_min"`          // %
	TTFTMax  float64 `json:"ttft_max"`           // seconds
	ErrorMax float64 `json:"error_max"`          // %
	CostMax  float64 `json:"cost_max,omitempty"` // CNY per official dollar; 0 = no ceiling
}

const (
	mixAhead, mixLevel, mixBehind = "ahead", "level", "behind"
	// A metric below its sample size is unknown, never a failure.
	mixMinRequests = 20
	mixMinTTFT     = 10
	// The same target on this many syncs in a row before anything is written.
	mixConfirm = 2
)

func defaultSupplierMix() SupplierMixConfig {
	return SupplierMixConfig{Own: 10, Ahead: 5, Behind: 20, CacheMin: 80, TTFTMax: 20, ErrorMax: 5}
}
func (c Config) mix() SupplierMixConfig {
	if c.SupplierMix != nil {
		return *c.SupplierMix
	}
	return defaultSupplierMix()
}
func validateSupplierMix(m *SupplierMixConfig) error {
	if m == nil {
		return nil
	}
	if m.Ahead < 1 || m.Ahead >= m.Own || m.Own >= m.Behind || m.Behind > 100000 {
		return errors.New("融合调度：优先级须满足 1 ≤ 优先档 < 自有账号 < 兜底档 ≤ 100000")
	}
	for _, v := range []float64{m.CacheMin, m.ErrorMax, m.TTFTMax, m.CostMax} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return errors.New("融合调度：阈值无效")
		}
	}
	if m.CacheMin < 0 || m.CacheMin > 100 || m.ErrorMax < 0 || m.ErrorMax > 100 || m.TTFTMax < 0.1 || m.TTFTMax > 600 || m.CostMax < 0 || m.CostMax > 1e6 {
		return errors.New("融合调度：缓存率和报错率 0–100%，首字 0.1–600 秒，价格线不能为负")
	}
	return nil
}

type supplierMixCheck struct {
	Name  string `json:"name"`
	State string `json:"state"` // pass, fail or unknown
	Text  string `json:"text"`
}

func mixNumber(v float64) string { return strings.TrimSuffix(fmt.Sprintf("%.1f", v), ".0") }
func mixCost(v float64) string   { return fmt.Sprintf("%g", math.Round(v*1e4)/1e4) }

// judge places one channel from its latest synced figures. A quality figure or
// the price over its line means behind; all four known and passing means
// ahead; with anything still unknown it stays level with the own accounts.
func (m SupplierMixConfig) judge(p SupplierConfig, ch SupplierChannel, row *supplierChannelReport, now time.Time) (string, []supplierMixCheck) {
	check := func(name string, known, pass bool, text string) supplierMixCheck {
		state := "unknown"
		if known && pass {
			state = "pass"
		} else if known {
			state = "fail"
		}
		return supplierMixCheck{name, state, text}
	}
	var checks []supplierMixCheck
	if c := row.LocalCache; c != nil && c.Day == supplierDay(now) && c.Account == ch.Account && c.Requests >= supplierMinCache && c.Rate != nil {
		checks = append(checks, check("缓存率", true, *c.Rate >= m.CacheMin, fmt.Sprintf("今日 %.1f%%，下限 %s%%", *c.Rate, mixNumber(m.CacheMin))))
	} else {
		n := int64(0)
		if c != nil && c.Day == supplierDay(now) && c.Account == ch.Account {
			n = c.Requests
		}
		checks = append(checks, check("缓存率", false, false, fmt.Sprintf("今日 %d 次请求，满 %d 次才判断", n, supplierMinCache)))
	}
	if sp := row.Speed; sp != nil && sp.TTFT1h != nil && sp.TTFT1hN >= mixMinTTFT {
		checks = append(checks, check("首字", true, *sp.TTFT1h <= m.TTFTMax*1000, fmt.Sprintf("近 1 小时 %.1f 秒，上限 %s 秒", *sp.TTFT1h/1000, mixNumber(m.TTFTMax))))
	} else {
		n := 0
		if sp != nil {
			n = sp.TTFT1hN
		}
		checks = append(checks, check("首字", false, false, fmt.Sprintf("近 1 小时 %d 个样本，满 %d 个才判断", n, mixMinTTFT)))
	}
	if e := row.Errors; e != nil && e.Rate != nil && e.Total >= mixMinRequests {
		checks = append(checks, check("报错率", true, *e.Rate <= m.ErrorMax, fmt.Sprintf("近 1 小时 %.1f%%，上限 %s%%", *e.Rate, mixNumber(m.ErrorMax))))
	} else {
		n := int64(0)
		if e != nil {
			n = e.Total
		}
		checks = append(checks, check("报错率", false, false, fmt.Sprintf("近 1 小时 %d 次请求，满 %d 次才判断", n, mixMinRequests)))
	}
	price := check("成本", false, false, "成本倍率未知，不排到自有账号前面")
	if p.isOwnPool() {
		price = check("成本", true, true, "自有号池（免价格线限制）")
	} else if row.CostRate != nil {
		text := "成本倍率 " + mixCost(*row.CostRate)
		if m.CostMax > 0 {
			text += "，价格线 " + mixCost(m.CostMax)
		} else {
			text += "，未设价格线"
		}
		price = check("成本", true, m.CostMax == 0 || *row.CostRate <= m.CostMax, text)
	}
	checks = append(checks, price)
	passed := 0
	for _, c := range checks {
		switch c.State {
		case "fail":
			return mixBehind, checks
		case "pass":
			passed++
		}
	}
	if passed == len(checks) {
		return mixAhead, checks
	}
	return mixLevel, checks
}

// What the plugin remembers about one channel's priority. Written is the last
// priority the plugin set or found; any other value means an administrator
// changed it by hand, and the plugin keeps away until it is handed back.
type supplierMixState struct {
	Settings string          `json:"settings"`
	Stamp    time.Time       `json:"stamp"`
	Tier     string          `json:"tier"`
	Target   int             `json:"target"`
	Seen     int             `json:"seen"`
	Written  int             `json:"written"`
	Held     bool            `json:"held"`
	Touched  time.Time       `json:"touched"`
	Events   []supplierEvent `json:"events"`
}

func mixKey(p SupplierConfig, ch SupplierChannel) string {
	return fmt.Sprintf("mix.%s.%d.%d", p.ID, ch.KeyID, ch.Account)
}
func (st *supplierMixState) log(now time.Time, ch SupplierChannel, what, why string) {
	st.Events = append([]supplierEvent{{now, ch.Name, what, why}}, st.Events...)
	if len(st.Events) > 30 {
		st.Events = st.Events[:30]
	}
}

type supplierMixView struct {
	Mode     string             `json:"mode,omitempty"`
	Fixed    bool               `json:"fixed,omitempty"`
	Tier     string             `json:"tier,omitempty"`
	Target   int                `json:"target,omitempty"`
	Priority int                `json:"priority"`
	Seen     int                `json:"seen"`
	Need     int                `json:"need"`
	Held     bool               `json:"held,omitempty"`
	Note     string             `json:"note,omitempty"`
	Warning  string             `json:"warning,omitempty"`
	Checks   []supplierMixCheck `json:"checks,omitempty"`
	Events   []supplierEvent    `json:"events,omitempty"`
}

// Own accounts that share a group with a managed channel. The tiers are laid
// out around one priority; accounts elsewhere are not ordered as described.
type supplierMixSummary struct {
	Enabled      bool  `json:"enabled"`
	Own          int   `json:"own"`
	Total        int   `json:"own_total"`
	Off          int   `json:"own_off"`
	Other        []int `json:"own_other,omitempty"`
	OwnPoolTotal int   `json:"own_pool_total,omitempty"`
	OwnPoolAtOwn int   `json:"own_pool_at_own,omitempty"`
}

func (s *Service) mixCurrent(p SupplierConfig, key string, mix SupplierMixConfig) bool {
	if !s.routingCurrent(p, key) {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.config.mix() == mix
}

func (s *Service) supplierPriority(ctx context.Context, key string, id int64, priority int) error {
	var a supplyAccount
	if s.adminCall(ctx, key, "PUT", accountPath(id), map[string]int{"priority": priority}, &a) != nil || a.ID != id || a.Priority != priority {
		return errors.New("原版未确认优先级，请核对账号")
	}
	return nil
}

// mixChannels runs after the breaker pass. It judges every channel that is
// being scheduled, ranks the ones ahead by price, and writes a priority only
// when mixing is on, the target held for two syncs and nobody set it by hand.
func (s *Service) mixChannels(ctx context.Context, h pluginv1.HostServiceClient, key string, mix SupplierMixConfig, providers []SupplierConfig, pool map[int64]supplyAccount, rows map[int64]*supplierChannelReport, stamps map[string]time.Time, out map[int64]supplierRoute, now time.Time) *supplierMixSummary {
	type item struct {
		p      SupplierConfig
		ch     SupplierChannel
		view   supplierMixView
		cost   float64
		stamp  time.Time
		reason string
		ok     bool
	}
	var items []*item
	groups := map[int64]bool{}
	for _, p := range providers {
		for _, ch := range p.Channels {
			if ch.Legacy || ch.Account == 0 {
				continue
			}
			for _, g := range ch.Groups {
				groups[g] = true
			}
			local, found := pool[ch.Account]
			if found {
				for _, g := range local.Groups {
					groups[g] = true
				}
			}
			mode := ch.effectiveMixMode(p)
			fixedTier, fixedTarget, isFixed := mixModeTarget(mix, mode)
			it := &item{p: p, ch: ch, stamp: stamps[p.ID]}
			it.view.Mode = mode
			it.view.Fixed = isFixed
			it.view.Need = mixConfirm
			items = append(items, it)
			r, row := out[ch.Account], rows[ch.Account]
			it.view.Priority = local.Priority
			switch {
			case !found || r.Warning != "":
				it.view.Note = "账号待核对，暂不评估"
			case r.Open && r.Kind == supplierKindFunds:
				it.view.Note = "上游余额不足，充值恢复后再评估"
			case r.Open:
				it.view.Note = "熔断中，恢复调度后再评估"
			case r.State != "调度中":
				it.view.Note = "未参与调度，暂不评估"
			case mode == supplierMixManual:
				it.view.Held = true
				it.view.Note = "手动固定优先级，插件不自动调整"
			case isFixed:
				// sub2api-z: 显式选择固定档位（先用 / 自有基准 / 兜底）直接锁定目标优先级，同时保留质量检查明细。
				it.ok = true
				it.view.Tier = fixedTier
				it.view.Target = fixedTarget
				it.reason = "指定档位：" + mixModeLabel(mode)
				if row != nil {
					_, it.view.Checks = mix.judge(p, ch, row, now)
				}
			case row == nil || it.stamp.IsZero():
				it.view.Note = "等待首次同步"
			case now.Sub(it.stamp) > time.Duration(max(3*p.Interval, 60))*time.Minute:
				it.view.Note = "同步数据已过期，保持现有优先级"
			default:
				it.ok = true
				it.view.Tier, it.view.Checks = mix.judge(p, ch, row, now)
				if row.CostRate != nil {
					it.cost = math.Round(*row.CostRate*1e6) / 1e6
				}
				var why []string
				for _, c := range it.view.Checks {
					if c.State != "unknown" {
						why = append(why, c.Name+" "+c.Text)
					}
				}
				it.reason = strings.Join(why, " · ")
			}
		}
	}
	// Cheapest first among the channels ahead; equal prices share a priority.
	var costs []float64
	for _, it := range items {
		if !it.view.Fixed && it.view.Tier == mixAhead && !slices.Contains(costs, it.cost) {
			costs = append(costs, it.cost)
		}
	}
	slices.Sort(costs)
	for _, it := range items {
		if it.view.Fixed {
			continue
		}
		switch it.view.Tier {
		case mixAhead:
			it.view.Target = min(mix.Ahead+slices.Index(costs, it.cost), mix.Own-1)
		case mixLevel:
			it.view.Target = mix.Own
		case mixBehind:
			it.view.Target = mix.Behind
		}
	}
	sig := fmt.Sprint(mix.Own, mix.Ahead, mix.Behind, mix.CacheMin, mix.TTFTMax, mix.ErrorMax, mix.CostMax)
	for _, it := range items {
		v := &it.view
		var st supplierMixState
		if err := readSupplierKV(ctx, h, mixKey(it.p, it.ch), &st); err != nil {
			v.Warning = err.Error()
			v.Tier, v.Target = "", 0
			r := out[it.ch.Account]
			r.Mix = v
			out[it.ch.Account] = r
			continue
		}
		before, _ := json.Marshal(st)
		local := pool[it.ch.Account]
		if it.ok {
			if st.Settings != sig {
				st.Settings, st.Target, st.Seen, st.Stamp = sig, 0, 0, time.Time{}
			}
			if it.view.Fixed {
				st.Target, st.Tier, st.Seen = v.Target, v.Tier, mixConfirm
			} else if st.Target != v.Target {
				st.Target, st.Tier, st.Seen, st.Stamp = v.Target, v.Tier, 1, it.stamp
			} else if it.stamp.After(st.Stamp) {
				st.Stamp = it.stamp
				st.Seen = min(st.Seen+1, mixConfirm)
			}
		}
		if v.Mode == supplierMixManual {
			st.Held = true
		}
		switch {
		case local.ID != it.ch.Account || st.Held:
			// A locked channel stays locked, also while mixing is off.
		case !mix.Enabled:
			st.Written = 0
		default:
			// Also adopts a write whose record was lost: the target is ours.
			if st.Written == 0 || local.Priority == st.Target {
				st.Written = local.Priority
			}
			if local.Priority != st.Written {
				st.Held = true
				st.log(now, it.ch, "人工改动", fmt.Sprintf("优先级被手动改为 %d，已关闭自动排位；打开开关交回插件", local.Priority))
			} else if it.ok && st.Seen >= mixConfirm && local.Priority != v.Target {
				s.suppliers.writes.Lock()
				var fresh supplyAccount
				if s.adminCall(ctx, key, "GET", accountPath(it.ch.Account), nil, &fresh) != nil || !fresh.matches(it.p, it.ch) || fresh.Priority != local.Priority || !s.mixCurrent(it.p, key, mix) {
					v.Warning = "写入前账号或设置已变化，等待下次核对"
				} else if err := s.supplierPriority(ctx, key, it.ch.Account, v.Target); err != nil {
					v.Warning = err.Error()
				} else {
					st.log(now, it.ch, "调整优先级", fmt.Sprintf("%d → %d（%s）· %s", local.Priority, v.Target, mixTierName(v.Tier), it.reason))
					local.Priority, st.Written = v.Target, v.Target
					pool[it.ch.Account] = local
				}
				s.suppliers.writes.Unlock()
			}
		}
		v.Priority, v.Seen, v.Held, v.Events = local.Priority, st.Seen, st.Held, st.Events
		after, _ := json.Marshal(st)
		// Records expire after 90 days; a held channel must not be forgotten.
		if !bytes.Equal(before, after) || (mix.Enabled || st.Held) && now.Sub(st.Touched) > 30*24*time.Hour {
			st.Touched = now
			if writeSupplierKV(ctx, h, mixKey(it.p, it.ch), st) != nil && v.Warning == "" {
				v.Warning = "调度记录写入失败"
			}
		}
		r := out[it.ch.Account]
		r.Mix = v
		out[it.ch.Account] = r
	}
	sum := &supplierMixSummary{Enabled: mix.Enabled, Own: mix.Own}
	for _, p := range providers {
		if !p.isOwnPool() {
			continue
		}
		for _, ch := range p.Channels {
			if ch.Legacy || ch.Account <= 0 {
				continue
			}
			if a, ok := pool[ch.Account]; ok && a.usable(now) {
				sum.OwnPoolTotal++
				if a.Priority == mix.Own {
					sum.OwnPoolAtOwn++
				}
			}
		}
	}
	for _, a := range pool {
		if a.Type != "oauth" || a.Platform != "openai" || !a.usable(now) || !slices.ContainsFunc(a.Groups, func(g int64) bool { return groups[g] }) {
			continue
		}
		sum.Total++
		if a.Priority != mix.Own {
			sum.Off++
			if !slices.Contains(sum.Other, a.Priority) && len(sum.Other) < 5 {
				sum.Other = append(sum.Other, a.Priority)
			}
		}
	}
	slices.Sort(sum.Other)
	return sum
}

func mixTierName(tier string) string {
	switch tier {
	case mixAhead:
		return "优先"
	case mixBehind:
		return "兜底"
	}
	return "并列"
}

// holdMix locks a channel's priority against the plugin, or hands it back.
// After a release the next pass takes the current priority as its start.
func (s *Service) holdMix(ctx context.Context, h pluginv1.HostServiceClient, p SupplierConfig, keyID int64, held bool) error {
	s.suppliers.writes.Lock()
	defer s.suppliers.writes.Unlock()
	var ch SupplierChannel
	for _, c := range p.Channels {
		if c.KeyID == keyID {
			ch = c
		}
	}
	if ch.Account == 0 || ch.Legacy {
		return errors.New("通道未托管本地账号")
	}
	var st supplierMixState
	if err := readSupplierKV(ctx, h, mixKey(p, ch), &st); err != nil {
		return err
	}
	if st.Held == held {
		if held {
			return errors.New("通道已关闭自动排位")
		}
		return errors.New("通道已在自动排位")
	}
	now := time.Now()
	st.Held, st.Written, st.Touched = held, 0, now
	if held {
		st.log(now, ch, "关闭自动排位", "管理员关闭，保持当前优先级")
	} else {
		st.log(now, ch, "打开自动排位", "管理员交回插件调整")
	}
	return writeSupplierKV(ctx, h, mixKey(p, ch), st)
}
