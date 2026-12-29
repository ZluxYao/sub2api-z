package builtinmonitor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
)

// sub2api-z: 独立 API / 自营号池供应商（如 CPR、New-API、纯 Key 上游）与融合调度档位控制。

const (
	supplierKindSub2API    = "sub2api"
	supplierKindStandalone = "standalone"

	supplierMixAuto   = "auto"
	supplierMixAhead  = "ahead"
	supplierMixOwn    = "own"
	supplierMixBehind = "behind"
	supplierMixManual = "manual"
)

func (p SupplierConfig) isStandalone() bool {
	return p.Kind == supplierKindStandalone
}

func (p SupplierConfig) isOwnPool() bool {
	return p.isStandalone() && p.OwnPool
}

func validSupplierMixMode(mode string) bool {
	switch mode {
	case "", supplierMixAuto, supplierMixAhead, supplierMixOwn, supplierMixBehind, supplierMixManual:
		return true
	default:
		return false
	}
}

func (ch SupplierChannel) effectiveMixMode(p SupplierConfig) string {
	if ch.MixMode != "" {
		return ch.MixMode
	}
	if p.isOwnPool() {
		return supplierMixOwn
	}
	return supplierMixAuto
}

func (ch SupplierChannel) standaloneCostRate(p SupplierConfig) *float64 {
	if p.isOwnPool() {
		return nil
	}
	if ch.CostRate > 0 {
		return supplierNum(ch.CostRate)
	}
	if p.CostRate > 0 {
		return supplierNum(p.CostRate)
	}
	return nil
}

func validateStandaloneSupplier(p SupplierConfig, seen map[string]bool, local map[int64]string, count *int) error {
	if len(p.ID) != 32 || strings.Trim(p.ID, "0123456789abcdef") != "" {
		return errors.New("独立供应商标识无效，请重新创建")
	}
	if seen[p.ID] {
		return errors.New("同一供应商已存在，请编辑已有配置")
	}
	seen[p.ID] = true
	if p.Session != "" {
		return errors.New("独立供应商无需登录会话")
	}
	origin := strings.TrimSpace(p.Origin)
	if utf8.RuneCountInString(origin) > 256 || strings.ContainsAny(origin, "\r\n\x00") {
		return errors.New("独立供应商地址或备注不能超过 256 字且不能包含换行")
	}
	if p.ErrorLimit < 1 || p.ErrorLimit > 100 || p.CacheFloor < 0 || p.CacheFloor > 100 || p.Recover < 1 || p.Recover > 20 {
		return errors.New("熔断设置无效：报错率 1–100%，缓存率 0–100%，恢复轮数 1–20")
	}
	if strings.TrimSpace(p.Name) == "" || utf8.RuneCountInString(p.Name) > 60 || p.Interval < 5 || p.Interval > 1440 {
		return errors.New("请填写供应商名称和 5–1440 分钟的同步间隔")
	}
	for _, rate := range []float64{p.UpRate, p.LocalRate, p.CostRate} {
		if math.IsNaN(rate) || math.IsInf(rate, 0) || rate < 0 || rate > 1e6 || (rate > 0 && rate < 0.000001) {
			return errors.New("倍率须为正数，留空表示不设置或自动读取")
		}
	}
	if len(p.Channels) == 0 {
		return errors.New("请至少绑定一个本地 OpenAI API Key 账号")
	}
	keys := map[int64]bool{}
	for _, ch := range p.Channels {
		*count++
		if *count > 100 {
			return errors.New("供应商监控最多支持 100 个通道")
		}
		if ch.Legacy {
			return errors.New("独立供应商通道不支持旧版占位模式")
		}
		if ch.Account <= 0 {
			return errors.New("独立供应商通道必须绑定有效的本地 OpenAI API Key 账号")
		}
		if ch.KeyID != ch.Account || keys[ch.KeyID] {
			return errors.New("独立供应商通道标识重复或与本地账号不一致")
		}
		keys[ch.KeyID] = true
		if strings.TrimSpace(ch.Name) == "" || utf8.RuneCountInString(ch.Name) > 100 {
			return errors.New("请填写 1–100 字的通道名称")
		}
		if !validSupplierMixMode(ch.MixMode) {
			return errors.New("通道融合调度档位无效")
		}
		if math.IsNaN(ch.CostRate) || math.IsInf(ch.CostRate, 0) || ch.CostRate < 0 || ch.CostRate > 1e6 || (ch.CostRate > 0 && ch.CostRate < 0.000001) {
			return errors.New("通道成本倍率须为正数或留空")
		}
		if prev := local[ch.Account]; prev != "" {
			return fmt.Errorf("本地账号 #%d 已绑定 %s，不能重复纳管", ch.Account, prev)
		}
		local[ch.Account] = p.Name + " / " + ch.Name
	}
	return nil
}

// collectStandaloneSupplier syncs local quality, speed, error window, revenue,
// and optional manual fixed-rate cost for standalone / own-pool suppliers
// without logging into an external sub2api site.
func (s *Service) collectStandaloneSupplier(ctx context.Context, h pluginv1.HostServiceClient, p SupplierConfig, admin string, r *supplierReport) (*supplierReport, error) {
	now := time.Now()
	r.At = now
	r.Balance = nil
	r.Recharge = 0
	r.Fee = nil
	r.Error = ""
	r.Notes = nil

	localRate := p.LocalRate
	if localRate <= 0 && admin != "" {
		var settings struct {
			Rate float64 `json:"payment_balance_recharge_multiplier"`
		}
		if s.adminCall(ctx, admin, http.MethodGet, "/admin/settings", nil, &settings) == nil && settings.Rate > 0 {
			localRate = settings.Rate
		}
	}
	var plans map[int64]supplierSubRate
	if admin != "" {
		plans, _ = s.supplierSubPlans(ctx, admin)
	}

	header := *r
	header.Channels = nil
	if err := writeSupplierKV(ctx, h, p.ID, header); err != nil {
		return r, err
	}

	today := supplierDay(now)
	yesterday := supplierDay(now.Add(-24 * time.Hour))

	for _, ch := range p.Channels {
		if ctx.Err() != nil {
			return r, errors.New("同步超时或已取消，部分通道未更新")
		}
		row := r.Channels[ch.KeyID]
		if row == nil {
			row = &supplierChannelReport{}
			r.Channels[ch.KeyID] = row
		}
		row.Error = ""
		if p.isOwnPool() {
			row.CostRate = nil
			row.Source = "自有号池（月费归入成本台账）"
		} else if cr := ch.standaloneCostRate(p); cr != nil {
			row.CostRate = cr
			row.Source = "手动固定成本倍率"
		} else {
			row.CostRate = nil
			row.Source = "未设固定成本倍率"
		}

		if len(row.Bills) > 0 && row.Bills[0].Day == yesterday && row.Bills[0].Account == ch.Account {
			prev := row.Bills[0]
			if d, err := s.standaloneSupplierBill(ctx, admin, p, ch, yesterday, prev.LocalRate, plans); err == nil {
				row.Bills[0] = d
			}
		}
		d, err := s.standaloneSupplierBill(ctx, admin, p, ch, today, localRate, plans)
		if err != nil {
			row.Error = joinSupplierNote(row.Error, "本地用量同步失败 · "+err.Error())
		} else {
			bills := []supplierDayBill{d}
			start := supplierDay(now.Add(-29 * 24 * time.Hour))
			for _, old := range row.Bills {
				if old.Day >= start && old.Day < today {
					bills = append(bills, old)
				}
			}
			row.Bills = bills
		}

		var b supplierBreaker
		row.LocalCache = nil
		if readSupplierKV(ctx, h, holdKey(p, ch), &b) == nil {
			row.Errors = s.supplierErrorWindow(ctx, admin, ch.Account, row, b.Changed, now)
		} else {
			row.Errors = nil
		}
		if speed, e := s.supplierSpeedSync(ctx, h, admin, p, ch, now); e != nil {
			row.Error = joinSupplierNote(row.Error, "本地首字与输出速度读取失败")
		} else {
			row.Speed = speed
		}

		if err := writeSupplierKV(ctx, h, supplierChannelKey(p.ID, ch.KeyID), row); err != nil {
			return r, err
		}
	}
	return r, nil
}

type standaloneLocalStats struct {
	Requests    *int64   `json:"total_requests"`
	Input       *int64   `json:"total_input_tokens"`
	Created     *int64   `json:"total_cache_creation_tokens"`
	Read        *int64   `json:"total_cache_read_tokens"`
	Cost        *float64 `json:"total_cost"`
	Actual      *float64 `json:"total_actual_cost"`
	AccountCost *float64 `json:"total_account_cost"`
	Duration    *float64 `json:"average_duration_ms"`
}

func (st standaloneLocalStats) cacheRate() *float64 {
	return (supplierStats{Input: st.Input, Created: st.Created, Read: st.Read}).cacheRate()
}

func (s *Service) standaloneSupplierBill(ctx context.Context, admin string, p SupplierConfig, ch SupplierChannel, day string, localRate float64, plans map[int64]supplierSubRate) (supplierDayBill, error) {
	d := supplierDayBill{Account: ch.Account, Day: day, At: time.Now(), LocalRate: localRate}
	if admin == "" {
		return d, errors.New("未就绪本地管理员通道")
	}
	baseQ := url.Values{
		"timezone":   {"Asia/Shanghai"},
		"start_date": {day},
		"end_date":   {day},
		"account_id": {strconv.FormatInt(ch.Account, 10)},
	}
	var total standaloneLocalStats
	if err := s.adminCall(ctx, admin, http.MethodGet, "/admin/usage/stats?"+baseQ.Encode(), nil, &total); err != nil || total.Requests == nil || *total.Requests < 0 {
		if err != nil {
			return d, err
		}
		return d, errors.New("本地账号用量读取失败")
	}
	d.Requests = *total.Requests
	if d.Requests > 0 {
		d.Duration = total.Duration
	}
	d.Cache = total.cacheRate()

	var notes []string
	// Official USD baseline for optional manual fixed cost multiplier (external standalone only).
	if cr := ch.standaloneCostRate(p); cr != nil {
		official := 0.0
		if total.AccountCost != nil && *total.AccountCost >= 0 {
			official = *total.AccountCost
		} else if total.Cost != nil && *total.Cost >= 0 {
			official = *total.Cost
		}
		d.Debit = official
		d.Cost = supplierNum(official * *cr)
	}

	walletQ := cloneValues(baseQ)
	walletQ.Set("billing_type", "0")
	var wallet supplierStats
	if err := s.adminCall(ctx, admin, http.MethodGet, "/admin/usage/stats?"+walletQ.Encode(), nil, &wallet); err != nil || wallet.Requests == nil || wallet.Actual == nil {
		notes = append(notes, fmt.Sprintf("本地账号 #%d 余额用量读取失败", ch.Account))
	} else {
		d.Sales = wallet.Actual
		d.LocalRequests = wallet.Requests
		if localRate <= 0 && *wallet.Actual > 0 {
			notes = append(notes, "缺本地充值倍率")
		}
	}

	subQ := url.Values{"timezone": {"Asia/Shanghai"}, "start_date": {day}, "end_date": {day}}
	if groups, income, missing, err := s.supplierSubUse(ctx, admin, ch.Account, subQ, plans); err != nil {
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

	d.Warning = strings.Join(notes, " · ")
	// Calculate local income & (for external standalone with CostRate) profit/margin.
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
	return d, nil
}

func (s *Service) detachStandaloneChannel(ctx context.Context, h pluginv1.HostServiceClient, key string, p SupplierConfig, ch SupplierChannel, action string) (supplierEditResult, error) {
	out := supplierEditResult{Account: ch.Account}
	if action == "keep" {
		// Unlink only: keep the local OpenAI API Key account and its current scheduling untouched.
		_ = writeSupplierKV(ctx, h, holdKey(p, ch), supplierBreaker{Changed: time.Now()})
		out.Action = "已解除绑定（保留原账号）"
		return out, nil
	}
	var current supplyAccount
	path := accountPath(ch.Account)
	err := s.adminCall(ctx, key, http.MethodGet, path, nil, &current)
	if accountMissing(err) {
		out.Action = "账号已移除"
		return out, nil
	}
	if action == "unlink" {
		return out, errors.New("无法确认原账号已删除，未解绑，请重新核对")
	}
	if err != nil || !current.matches(p, ch) {
		return out, errors.New("原版账号已变化，未解绑")
	}
	if action == "stop" {
		if *current.Schedulable {
			if err = s.supplierSwitch(ctx, key, ch.Account, false); err != nil {
				return out, err
			}
		}
		out.Action = "已停调保留"
		if err = writeSupplierKV(ctx, h, holdKey(p, ch), supplierBreaker{Changed: time.Now()}); err != nil {
			return out, err
		}
		return out, nil
	}
	if action == "delete" {
		if *current.Schedulable {
			if err = s.supplierSwitch(ctx, key, ch.Account, false); err != nil {
				return out, err
			}
		}
		if err = writeSupplierKV(ctx, h, holdKey(p, ch), supplierBreaker{Changed: time.Now()}); err != nil {
			return out, err
		}
		if s.adminCall(ctx, key, http.MethodDelete, path, nil, nil) != nil {
			return out, errors.New("删除未确认，请核对原版账号")
		}
		out.Action = "已删除"
		return out, nil
	}
	return out, errors.New("不支持的解绑方式")
}

func mixModeLabel(mode string) string {
	switch mode {
	case supplierMixAhead:
		return "先用档"
	case supplierMixOwn:
		return "自有基准档"
	case supplierMixBehind:
		return "兜底档"
	case supplierMixManual:
		return "手动固定"
	default:
		return "按规则自动"
	}
}

func mixModeTarget(mix SupplierMixConfig, mode string) (tier string, target int, fixed bool) {
	switch mode {
	case supplierMixAhead:
		return mixAhead, mix.Ahead, true
	case supplierMixOwn:
		return mixLevel, mix.Own, true
	case supplierMixBehind:
		return mixBehind, mix.Behind, true
	default:
		return "", 0, false
	}
}

type mixModeResult struct {
	Mode     string `json:"mode"`
	Priority int    `json:"priority"`
	Tier     string `json:"tier,omitempty"`
	Held     bool   `json:"held,omitempty"`
}

// setChannelMixMode persists the channel's mix_mode and immediately applies
// fixed-tier priority (ahead / own / behind) or toggles auto / manual mode.
func (s *Service) setChannelMixMode(ctx context.Context, h pluginv1.HostServiceClient, id string, keyID int64, mode string) (mixModeResult, error) {
	mode = strings.TrimSpace(mode)
	if !validSupplierMixMode(mode) || mode == "" {
		return mixModeResult{}, errors.New("无效的融合调度档位")
	}
	s.suppliers.writes.Lock()
	defer s.suppliers.writes.Unlock()

	s.mu.Lock()
	cfgSuppliers := make([]SupplierConfig, len(s.config.Suppliers))
	copy(cfgSuppliers, s.config.Suppliers)
	mix := s.config.mix()
	admin := s.config.supplierAdmin()
	pIdx, chIdx := -1, -1
	for i := range cfgSuppliers {
		if cfgSuppliers[i].ID == id {
			pIdx = i
			chs := make([]SupplierChannel, len(cfgSuppliers[i].Channels))
			copy(chs, cfgSuppliers[i].Channels)
			cfgSuppliers[i].Channels = chs
			for j := range chs {
				if chs[j].KeyID == keyID {
					chIdx = j
					break
				}
			}
			break
		}
	}
	s.mu.Unlock()

	if pIdx < 0 || chIdx < 0 {
		return mixModeResult{}, errors.New("通道不存在或配置已变化，请刷新重试")
	}
	p := cfgSuppliers[pIdx]
	ch := p.Channels[chIdx]
	if ch.Legacy || ch.Account <= 0 {
		return mixModeResult{}, errors.New("通道未绑定本地账号")
	}

	var local supplyAccount
	if admin != "" {
		if err := s.adminCall(ctx, admin, http.MethodGet, accountPath(ch.Account), nil, &local); err != nil || !local.matches(p, ch) {
			return mixModeResult{}, errors.New("读取原版账号失败，请确认账号仍存在")
		}
	}

	tier, target, fixed := mixModeTarget(mix, mode)
	priority := local.Priority
	if fixed && admin != "" && local.Priority != target {
		if err := s.supplierPriority(ctx, admin, ch.Account, target); err != nil {
			return mixModeResult{}, err
		}
		priority = target
	}

	// Update KV mix state.
	var st supplierMixState
	if err := readSupplierKV(ctx, h, mixKey(p, ch), &st); err != nil {
		return mixModeResult{}, err
	}
	now := time.Now()
	st.Touched = now
	switch mode {
	case supplierMixManual:
		st.Held = true
		st.Written = 0
		st.log(now, ch, "切换档位", "已切换为手动固定，保持当前优先级")
	case supplierMixAuto:
		st.Held = false
		st.Written = priority
		st.Target, st.Seen = 0, 0
		st.log(now, ch, "切换档位", "已切换为按规则自动排位")
	default:
		st.Held = false
		st.Tier = tier
		st.Target = target
		st.Seen = mixConfirm
		st.Written = priority
		st.log(now, ch, "切换档位", fmt.Sprintf("已切换为%s（优先级 %d）", mixModeLabel(mode), priority))
	}
	if err := writeSupplierKV(ctx, h, mixKey(p, ch), st); err != nil {
		return mixModeResult{}, err
	}

	// Persist mix_mode into builtin config raw JSON + in-memory config.
	cfgSuppliers[pIdx].Channels[chIdx].MixMode = mode
	if err := s.persistSuppliersConfig(ctx, cfgSuppliers); err != nil {
		return mixModeResult{}, err
	}

	// Reflect immediately in published routes & pool.
	s.mu.Lock()
	if s.suppliers.pool != nil {
		if pooled, ok := s.suppliers.pool[ch.Account]; ok {
			pooled.Priority = priority
			s.suppliers.pool[ch.Account] = pooled
		}
	}
	if route, ok := s.suppliers.routes[ch.Account]; ok {
		next := maps.Clone(s.suppliers.routes)
		view := supplierMixView{Need: mixConfirm}
		if route.Mix != nil {
			view = *route.Mix
		}
		view.Mode = mode
		view.Fixed = fixed
		view.Held = st.Held
		view.Priority = priority
		if fixed {
			view.Tier = tier
			view.Target = target
			view.Seen = mixConfirm
		} else if mode == supplierMixManual {
			view.Target = 0
		}
		view.Events = st.Events
		route.Mix = &view
		next[ch.Account] = route
		s.suppliers.routes = next
	}
	s.mu.Unlock()

	return mixModeResult{Mode: mode, Priority: priority, Tier: tier, Held: st.Held}, nil
}

func (s *Service) persistSuppliersConfig(ctx context.Context, nextSuppliers []SupplierConfig) error {
	s.mu.Lock()
	raw := append([]byte(nil), s.builtinConfigRaw...)
	if len(raw) == 0 || !json.Valid(raw) {
		raw, _ = json.Marshal(s.config)
	}
	s.mu.Unlock()

	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil || doc == nil {
		doc = map[string]any{}
	}
	doc["suppliers"] = nextSuppliers
	updatedRaw, err := json.Marshal(doc)
	if err != nil {
		return errors.New("序列化供应商配置失败")
	}
	vResp, err := s.ValidateConfig(ctx, &pluginv1.ValidateConfigRequest{ConfigJson: updatedRaw})
	if err != nil {
		return err
	}
	if vResp != nil && !vResp.Valid {
		return errors.New(vResp.Message)
	}
	if s.builtinMode && s.builtinOpts.SaveConfig != nil {
		if err := s.builtinOpts.SaveConfig(ctx, updatedRaw); err != nil {
			return fmt.Errorf("保存供应商配置失败: %w", err)
		}
	}
	s.mu.Lock()
	s.config.Suppliers = nextSuppliers
	if s.builtinMode {
		s.builtinConfigRaw = updatedRaw
	}
	s.mu.Unlock()
	return nil
}
