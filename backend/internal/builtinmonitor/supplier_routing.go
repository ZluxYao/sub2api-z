package builtinmonitor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"time"

	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
)

// The host owns selection and forwarding. No customer request passes through the plugin.
type supplyAccount struct {
	Name        string         `json:"name"`
	Notes       string         `json:"notes"`
	ID          int64          `json:"id"`
	Platform    string         `json:"platform"`
	Type        string         `json:"type"`
	Status      string         `json:"status"`
	Groups      []int64        `json:"group_ids"`
	Schedulable *bool          `json:"schedulable"`
	Concurrency int            `json:"concurrency"`
	LoadFactor  *int           `json:"load_factor"`
	Current     int            `json:"current_concurrency"`
	Priority    int            `json:"priority"`
	Limit       *time.Time     `json:"rate_limit_reset_at"`
	Overload    *time.Time     `json:"overload_until"`
	Pause       *time.Time     `json:"temp_unschedulable_until"`
	AutoExpire  bool           `json:"auto_pause_on_expired"`
	Expires     *int64         `json:"expires_at"`
	Rate        float64        `json:"rate_multiplier"`
	Extra       map[string]any `json:"extra"`
	Credentials struct {
		URL    string         `json:"base_url"`
		Plan   string         `json:"plan_type"`
		Models map[string]any `json:"model_mapping"`
		Pool   bool           `json:"pool_mode"`
	} `json:"credentials"`
}

func (a supplyAccount) usable(now time.Time) bool {
	if a.Status != "active" || a.Schedulable == nil || !*a.Schedulable || a.AutoExpire && a.Expires != nil && *a.Expires <= now.Unix() {
		return false
	}
	for _, t := range []*time.Time{a.Limit, a.Overload, a.Pause} {
		if t != nil && t.After(now) {
			return false
		}
	}
	return true
}
func (a supplyAccount) matches(p SupplierConfig, ch SupplierChannel) bool {
	if p.isStandalone() {
		// sub2api-z: 独立/自营供应商通道直接绑定已有本地 OpenAI API Key 账号，允许内网/本机/HTTP/HTTPS 地址。
		return a.ID == ch.Account && a.Type == "apikey" && a.Platform == "openai" && a.Schedulable != nil
	}
	base, err := supplierBase(a.Credentials.URL)
	return a.ID == ch.Account && a.Type == "apikey" && a.Platform == "openai" && a.Schedulable != nil &&
		err == nil && supplierResponsesURL(base) == supplierResponsesURL(ch.apiBase(p))
}

type supplierRoute struct {
	At        time.Time       `json:"at"`
	Account   int64           `json:"account_id"`
	State     string          `json:"state"`
	Reason    string          `json:"reason,omitempty"`
	Open      bool            `json:"open"`
	Since     time.Time       `json:"since,omitzero"`
	Strikes   int             `json:"strikes"`
	Normal    int             `json:"normal"`
	Recover   int             `json:"recover"`
	Current   int             `json:"current"`
	Max       int             `json:"max"`
	Available bool            `json:"available"`
	Warning   string          `json:"warning,omitempty"`
	Kind      string          `json:"kind,omitempty"`
	Events    []supplierEvent `json:"events,omitempty"`
	// What the original account holds now: models, options and rates.
	Settings *supplierAccountView `json:"settings,omitempty"`
	// Mixed scheduling: tier, target priority and the checks behind them.
	Mix *supplierMixView `json:"mix,omitempty"`
}

func (s *Service) routingCurrent(p SupplierConfig, key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	saved, ok := s.config.supplierByID(p.ID)
	return ok && reflect.DeepEqual(saved, p) && s.config.supplierAdmin() == key
}

// routeChannel applies the breaker to one local account. The host keeps full
// control of selection and forwarding; the plugin only toggles scheduling.
func (s *Service) routeChannel(ctx context.Context, h pluginv1.HostServiceClient, key string, p SupplierConfig, ch SupplierChannel, all map[int64]supplyAccount, row *supplierChannelReport, rounds []SyncRound, now time.Time) (r supplierRoute) {
	r = supplierRoute{At: now, Account: ch.Account, State: "待核对", Recover: p.Recover}
	if ch.Legacy || p.Paused || ch.Account == 0 {
		return
	}
	s.suppliers.writes.Lock()
	defer s.suppliers.writes.Unlock()
	local := all[ch.Account]
	if local.ID == ch.Account {
		view := readSupplierView(local)
		r.Settings = &view
	}
	if local.ID == 0 {
		r.Warning = "未找到本地账号，请在通道设置中核对或重建"
		return
	}
	if !local.matches(p, ch) || (!p.isStandalone() && !sameSupplierGroups(local.Groups, ch.Groups)) {
		r.Warning = "本地账号地址或分组变化，请核对设置"
		return
	}
	r.Current = local.Current
	r.Max = local.Concurrency
	id := holdKey(p, ch)
	var b supplierBreaker
	if err := readSupplierKV(ctx, h, id, &b); err != nil {
		r.Warning = err.Error()
		return
	}
	before, _ := json.Marshal(b)
	if b.open() && *local.Schedulable {
		b.Since = time.Time{}
		b.Reason = "原版调度开关已被手动开启"
		b.Kind, b.Funds = "", nil
		b.reset(now)
		b.log(now, ch, "人工恢复", b.Reason)
	}
	var errs *supplierErrors
	if row != nil {
		errs = row.Errors
	}
	mark, balance, balanceAt := s.supplierFundsState(ch.Account, p.ID)
	fundsTrip, fundsBack := b.fundsVerdict(mark, errs, balance, balanceAt, rounds)
	if p.isOwnPool() {
		// sub2api-z: 自营号池（如 CPR）无外部余额钱包，不触发“余额不足停调”。
		fundsTrip = ""
	}
	trip, recovered := b.observe(p, ch, rounds, row, now)
	if fundsTrip != "" {
		trip = fundsTrip
	}
	if b.open() && b.Kind == supplierKindFunds {
		// A topped-up channel runs again at once; quality rounds do not apply.
		recovered = fundsBack != ""
	}
	manual := !*local.Schedulable && !b.open()
	if trip != "" && !manual || recovered {
		var fresh supplyAccount
		if s.adminCall(ctx, key, "GET", accountPath(ch.Account), nil, &fresh) != nil || !fresh.matches(p, ch) || *fresh.Schedulable != *local.Schedulable || !s.routingCurrent(p, key) {
			r.Warning = "写入前账号或设置已变化，等待下次采样"
			return
		}
		if err := s.supplierSwitch(ctx, key, ch.Account, recovered); err != nil {
			r.Warning = err.Error()
			return
		}
		local.Schedulable = &recovered
		if recovered {
			b.Since = time.Time{}
			b.Reason = fmt.Sprintf("熔断后连续 %d 轮检测正常", b.Normal)
			if b.Kind == supplierKindFunds {
				b.Reason = "已充值：" + fundsBack
			}
			b.Kind, b.Funds = "", nil
			b.log(now, ch, "恢复调度", b.Reason)
		} else {
			b.Since = now
			b.Reason = trip
			b.Kind, b.Funds = "", nil
			if fundsTrip != "" {
				b.Kind, b.Funds = supplierKindFunds, balance
				b.log(now, ch, "余额不足停调", trip)
			} else {
				b.log(now, ch, "熔断停调", trip)
			}
		}
		b.reset(now)
	}
	r.Events = b.Events
	r.Open = b.open()
	if r.Open {
		r.Kind = b.Kind
	}
	r.Since = b.Since
	r.Strikes = b.Strikes
	r.Normal = b.Normal
	r.Available = local.usable(now)
	switch {
	case r.Open && b.Kind == supplierKindFunds:
		r.State = "余额不足"
		r.Reason = b.Reason + " · 充值后自动恢复"
	case r.Open:
		r.State = "熔断中"
		r.Reason = b.Reason
	case manual:
		r.State = "人工停调"
		r.Reason = "原版调度开关已关闭，插件不会自动开启"
	case !r.Available:
		r.State = "原版暂停"
		r.Reason = "限流、过载、临时停调或已到期"
	default:
		r.State = "调度中"
		if b.Strikes > 0 {
			r.Reason = fmt.Sprintf("降智 %d/%d，等待复测", b.Strikes, supplierStrikes)
		}
	}
	after, _ := json.Marshal(b)
	if !bytes.Equal(before, after) && writeSupplierKV(ctx, h, id, b) != nil {
		r.Warning = "熔断记录写入失败，请核对原版账号"
	}
	return
}

// recoverChannel closes an open breaker on request and reopens scheduling.
func (s *Service) recoverChannel(ctx context.Context, h pluginv1.HostServiceClient, p SupplierConfig, keyID int64) (supplierRoute, error) {
	s.suppliers.writes.Lock()
	defer s.suppliers.writes.Unlock()
	s.mu.Lock()
	key := s.config.supplierAdmin()
	s.mu.Unlock()
	var ch SupplierChannel
	for _, c := range p.Channels {
		if c.KeyID == keyID {
			ch = c
		}
	}
	if ch.Account == 0 || ch.Legacy {
		return supplierRoute{}, errors.New("通道未托管本地账号")
	}
	var b supplierBreaker
	if err := readSupplierKV(ctx, h, holdKey(p, ch), &b); err != nil {
		return supplierRoute{}, err
	}
	if !b.open() {
		return supplierRoute{}, errors.New("通道未处于熔断，无需恢复")
	}
	var a supplyAccount
	if s.adminCall(ctx, key, "GET", accountPath(ch.Account), nil, &a) != nil || !a.matches(p, ch) || !s.routingCurrent(p, key) {
		return supplierRoute{}, errors.New("原版账号或设置已变化，请刷新后重试")
	}
	if !*a.Schedulable {
		if err := s.supplierSwitch(ctx, key, ch.Account, true); err != nil {
			return supplierRoute{}, err
		}
	}
	now := time.Now()
	b.Since = time.Time{}
	b.Kind, b.Funds = "", nil
	b.Reason = "管理员手动恢复"
	b.reset(now)
	b.log(now, ch, "恢复调度", b.Reason)
	if err := writeSupplierKV(ctx, h, holdKey(p, ch), b); err != nil {
		return supplierRoute{}, err
	}
	view := readSupplierView(a)
	return supplierRoute{At: now, Account: ch.Account, State: "调度中", Reason: b.Reason, Recover: p.Recover, Current: a.Current, Max: a.Concurrency, Available: true, Events: b.Events, Settings: &view}, nil
}

func (s *Service) supplierPool(ctx context.Context, key string) (map[int64]supplyAccount, bool) {
	all := map[int64]supplyAccount{}
	for page := 1; page <= 50; page++ {
		var data struct {
			Items []supplyAccount `json:"items"`
			Pages int             `json:"pages"`
			Total int             `json:"total"`
		}
		path := fmt.Sprintf("/admin/accounts?platform=openai&lite=1&page_size=100&sort_by=id&sort_order=asc&page=%d", page)
		if key == "" || s.adminCall(ctx, key, "GET", path, nil, &data) != nil || data.Items == nil {
			return nil, false
		}
		for _, a := range data.Items {
			all[a.ID] = a
		}
		if page >= data.Pages {
			return all, len(all) == data.Total
		}
	}
	return nil, false
}

func (s *Service) startRoutingLocked() {
	m := &s.suppliers
	if m.routing || s.host == nil {
		return
	}
	var providers []SupplierConfig
	rows := map[int64]*supplierChannelReport{}
	rounds := map[int64][]SyncRound{}
	stamps := map[string]time.Time{}
	mix := s.config.mix()
	for _, p := range s.config.Suppliers {
		if p.Paused {
			continue
		}
		for _, ch := range p.Channels {
			if !ch.Legacy && ch.Account > 0 {
				providers = append(providers, p)
				if j := m.jobs[p.ID]; j != nil && j.report != nil && !j.discard {
					stamps[p.ID] = j.report.At
					for _, c := range p.Channels {
						rows[c.Account] = j.report.Channels[c.KeyID]
					}
				}
				break
			}
		}
		for _, ch := range p.Channels {
			if !ch.Legacy && ch.Account > 0 {
				rounds[ch.Account] = slices.Clone(s.rounds[ch.Account])
			}
		}
	}
	if len(providers) == 0 {
		m.routes, m.mix = nil, nil

		return
	}
	m.routing = true
	key, h, base := s.config.supplierAdmin(), s.host, s.manualRoot
	if base == nil {
		base = context.Background()
	}
	go func() {
		ctx, cancel := context.WithTimeout(base, 45*time.Second)
		defer cancel()
		out := map[int64]supplierRoute{}

		pool, ok := s.supplierPool(ctx, key)
		now := time.Now()
		for _, p := range providers {
			for _, ch := range p.Channels {
				if ch.Legacy || ch.Account == 0 {
					continue
				}
				if !ok {
					out[ch.Account] = supplierRoute{At: now, Account: ch.Account, State: "保留原值", Recover: p.Recover, Warning: "本地账号列表不完整，请检查管理员 Key"}
					continue
				}
				out[ch.Account] = s.routeChannel(ctx, h, key, p, ch, pool, rows[ch.Account], rounds[ch.Account], now)

			}
		}
		var summary *supplierMixSummary
		if ok {
			summary = s.mixChannels(ctx, h, key, mix, providers, pool, rows, stamps, out, now)
		}
		s.mu.Lock()
		m.routes = out
		if ok {
			m.pool = pool
			m.mix = summary
		}
		m.routing = false
		s.mu.Unlock()
		if ok {
			s.syncSupplierAccounts(ctx, h)
		}
	}()
}
