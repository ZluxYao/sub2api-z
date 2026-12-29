package builtinmonitor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"reflect"
	"sync"
	"time"

	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
)

// All job admission is under Service.mu. No host or supplier I/O runs under it.
// Published reports are immutable. A discarded generation cannot publish over a new one.
type supplierMonitor struct {
	writes    sync.Mutex
	routes    map[int64]supplierRoute
	mix       *supplierMixSummary
	routing   bool
	transport http.RoundTripper
	auth      [16]sync.Mutex
	jobs      map[string]*supplierJob
	slots     chan struct{}
	// Last full local account list from the routing pass, and the channel
	// accounts derived from it for the detection pipeline.
	pool     map[int64]supplyAccount
	accounts []Account
	// Last report per supplier, kept while a job restarts after a config change.
	last   map[string]*supplierReport
	keysMu sync.Mutex
	keys   map[string]supplierKeyCache
	// Latest out-of-funds answer from a check, per channel account.
	funds map[int64]supplierFundsMark
}
type supplierJob struct {
	report  *supplierReport
	next    time.Time
	retry   time.Time
	cancel  context.CancelFunc
	discard bool
}
type supplierReport struct {
	ID       string                           `json:"id"`
	At       time.Time                        `json:"at"`
	Balance  *float64                         `json:"balance"`
	Recharge float64                          `json:"recharge"`
	Fee      *float64                         `json:"fee"`
	Prices   supplierPrices                   `json:"prices"`
	Notes    []string                         `json:"notes"`
	Error    string                           `json:"error,omitempty"`
	Channels map[int64]*supplierChannelReport `json:"channels,omitempty"`
}
type supplierChannelReport struct {
	CostRate   *float64            `json:"cost_rate"`
	Source     string              `json:"source"`
	Errors     *supplierErrors     `json:"errors"`
	LocalCache *supplierCache      `json:"local_cache,omitempty"`
	Usage      []supplierUsageMark `json:"usage,omitempty"`

	Group      string            `json:"group"`
	Rate       *float64          `json:"rate"`
	Override   *float64          `json:"override"`
	Quote      bool              `json:"quote"`
	Prices     supplierPrices    `json:"prices"`
	LastSample int64             `json:"last_sample"`
	First      *float64          `json:"first"`
	FirstCount int               `json:"first_count"`
	Speed      *supplierSpeed    `json:"speed,omitempty"`
	Error      string            `json:"error,omitempty"`
	Bills      []supplierDayBill `json:"bills"`
}

func (c Config) supplierAdmin() string {
	if c.Dispatch != nil {
		return c.Dispatch.AdminKey
	}
	return ""
}
func (c Config) supplierByID(id string) (SupplierConfig, bool) {
	for _, p := range c.Suppliers {
		if p.ID == id {
			return p, true
		}
	}
	return SupplierConfig{}, false
}

func (s *Service) updateSuppliersLocked(next Config) {
	for id, j := range s.suppliers.jobs {
		old, _ := s.config.supplierByID(id)
		p, exists := next.supplierByID(id)
		if j.report != nil {
			if s.suppliers.last == nil {
				s.suppliers.last = map[string]*supplierReport{}
			}
			s.suppliers.last[id] = j.report
		}
		if !exists || !reflect.DeepEqual(old, p) || next.supplierAdmin() != s.config.supplierAdmin() || !reflect.DeepEqual(s.config.Policies, next.Policies) || !reflect.DeepEqual(s.config.GroupPolicies, next.GroupPolicies) || !reflect.DeepEqual(s.config.QuestionBank, next.QuestionBank) || !reflect.DeepEqual(s.config.AccountPolicies, next.AccountPolicies) || s.config.AllAccounts != next.AllAccounts || s.config.DefaultPolicyID != next.DefaultPolicyID {
			if j.cancel != nil {
				j.discard = true
				j.cancel()
			} else {
				delete(s.suppliers.jobs, id)
			}
		}
	}
}
func (s *Service) supplierLoop() {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	last := time.Time{}
	for now := range ticker.C {
		s.mu.Lock()
		if s.manualRoot != nil && s.manualRoot.Err() != nil {
			s.mu.Unlock()
			return
		}
		if now.Sub(last) >= 15*time.Second {
			s.startRoutingLocked()
			last = now
		}
		for _, p := range s.config.Suppliers {
			_ = s.queueSupplierLocked(p, now, "auto")
		}
		s.mu.Unlock()
	}
}

func (s *Service) queueSupplierLocked(p SupplierConfig, now time.Time, action string) error {
	if s.host == nil {
		return errors.New("插件存储尚未就绪")
	}
	m := &s.suppliers
	if m.jobs == nil {
		m.jobs = map[string]*supplierJob{}
		m.slots = make(chan struct{}, 3)
	}
	j := m.jobs[p.ID]
	if j == nil {
		// A restarted job shows the last report until its first sync.
		j = &supplierJob{report: m.last[p.ID]}
		m.jobs[p.ID] = j
	}
	if j.cancel != nil {
		return errors.New("供应商正在同步，请稍后再试")
	}
	if action == "auto" {
		if now.Before(j.retry) || p.Paused && j.report != nil {
			return nil
		}
		if now.Before(j.next) {
			return nil
		}
	}
	parent := s.manualRoot
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, 20*time.Minute)
	j.cancel = cancel
	old := j.report
	admin, h := s.config.supplierAdmin(), s.host
	go func() {
		defer cancel()
		var r *supplierReport
		var err error
		select {
		case m.slots <- struct{}{}:
			r, err = s.collectSupplier(ctx, h, p, admin, action)
			<-m.slots
		case <-ctx.Done():
			err = ctx.Err()
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if j.discard {
			delete(m.jobs, p.ID)
			return
		}
		j.cancel = nil
		if err != nil {
			if r == nil {
				r = &supplierReport{ID: p.ID}
				if old != nil {
					*r = *old
				}
			}
			r.Error = err.Error()
			j.retry = time.Now().Add(time.Duration(p.Interval) * time.Minute)
		} else {
			j.retry = time.Time{}
			j.next = time.Now().Add(time.Duration(p.Interval) * time.Minute)
		}
		j.report = r
	}()
	return nil
}

func readSupplierKV(ctx context.Context, h pluginv1.HostServiceClient, key string, out any) error {
	row, err := h.KVGet(ctx, &pluginv1.KVGetRequest{Namespace: supplierNS, Key: key})
	if err != nil || row.Found && json.Unmarshal(row.Value, out) != nil {
		return errors.New("读取供应商历史失败，已保留原记录")
	}
	return nil
}
func writeSupplierKV(ctx context.Context, h pluginv1.HostServiceClient, key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil || len(b) > 250*1024 {
		return errors.New("供应商记录超出存储限制")
	}
	if _, err = h.KVSet(ctx, &pluginv1.KVSetRequest{Namespace: supplierNS, Key: key, Value: b, TtlSeconds: 90 * 86400}); err != nil {
		return errors.New("供应商记录保存失败")
	}
	return nil
}
func supplierChannelKey(id string, key int64) string { return fmt.Sprintf("%s.%d", id, key) }
func (s *Service) collectSupplier(ctx context.Context, h pluginv1.HostServiceClient, p SupplierConfig, admin string, action string) (*supplierReport, error) {
	var r supplierReport
	if err := readSupplierKV(ctx, h, p.ID, &r); err != nil {
		return nil, err
	}
	r.ID = p.ID
	r.Channels = map[int64]*supplierChannelReport{}
	for _, ch := range p.Channels {
		var row supplierChannelReport
		if err := readSupplierKV(ctx, h, supplierChannelKey(p.ID, ch.KeyID), &row); err != nil {
			return nil, err
		}
		r.Channels[ch.KeyID] = &row
	}
	if action == "auto" && p.Paused {
		if p.isStandalone() {
			return &r, nil
		}
		defer s.lockSupplierSession(p)()
		return &r, extendSupplierSession(ctx, h, p)
	}
	if p.isStandalone() {
		return s.collectStandaloneSupplier(ctx, h, p, admin, &r)
	}
	c, profile, err := s.openSupplier(ctx, h, p)
	if err != nil {
		return &r, err
	}
	keys, err := c.keys(ctx)
	if err != nil {
		return &r, err
	}
	list := map[int64]supplierKey{}
	for _, k := range keys {
		list[k.ID] = k
	}
	now := time.Now()
	r.Balance = profile.Balance
	r.At = now
	market := s.supplierMarket(ctx, c, p, admin)
	r.Recharge = market.Rate
	r.Fee = market.Fee
	r.Notes = market.Notes
	if r.Recharge > 0 {
		r.Prices.record(now, "充值倍率", priceString(r.Recharge))
	}
	if r.Fee != nil {
		r.Prices.record(now, "充值手续费", priceString(*r.Fee)+"%")
	}
	header := r
	header.Channels = nil
	if err = writeSupplierKV(ctx, h, p.ID, header); err != nil {
		return &r, err
	}
	for _, ch := range p.Channels {
		if ctx.Err() != nil {
			return &r, errors.New("同步超时或已取消，部分通道未更新")
		}
		row := r.Channels[ch.KeyID]
		k, ok := list[ch.KeyID]
		row.Error = ""
		row.CostRate = nil
		row.Source = "无有效报价"
		if !ok {
			row.Error = "供应商已移除此 Key，保留上次数据"
		} else {
			for _, model := range ch.upstreamModels() {
				market.prices(now, k, model, row)
			}
			rate, source := market.groupRate(k)
			recharge := market.Rate
			if p.UpRate > 0 {
				recharge = p.UpRate
				source += " / 手填充值"
			} else {
				source += " / 网站充值"
			}
			row.CostRate = supplierCost(rate, recharge)
			row.Source = source
			s.syncSupplierChannel(ctx, h, c, p, ch, k, admin, market, row, now)
			if k.GroupID != ch.GroupID {
				row.Error = joinSupplierNote(row.Error, "分组已变，请重新确认通道")
			}
			if k.Status != "active" {
				row.Error = joinSupplierNote(row.Error, "Key 已停用或失效")
			}
		}
		if err = writeSupplierKV(ctx, h, supplierChannelKey(p.ID, ch.KeyID), row); err != nil {
			return &r, err
		}
	}
	return &r, nil
}
func joinSupplierNote(a, b string) string {
	if a == "" {
		return b
	}
	return a + " · " + b
}
func (s *Service) syncSupplierChannel(ctx context.Context, h pluginv1.HostServiceClient, c *supplierClient, p SupplierConfig, ch SupplierChannel, k supplierKey, admin string, m supplierMarket, r *supplierChannelReport, now time.Time) {
	upRate := m.Rate
	if p.UpRate > 0 {
		upRate = p.UpRate
	}
	sub := k.Group != nil && k.Group.Plan == "subscription"
	today := supplierDay(now)
	// Finalize yesterday with yesterday's observed conversion rates, never
	// extrapolate missing days, and replace today's cumulative bill on refresh.
	yesterday := supplierDay(now.Add(-24 * time.Hour))
	if len(r.Bills) > 0 && r.Bills[0].Day == yesterday && r.Bills[0].Account == ch.Account {
		prev := r.Bills[0]
		if d, e := s.supplierBill(ctx, c, admin, ch, yesterday, prev.UpRate, prev.LocalRate, sub, m.Plans); e == nil && (d.Sales != nil || prev.Sales == nil) {
			r.Bills[0] = d
		} else {
			r.Error = "昨日报表为上次快照"
		}
	}
	d, err := s.supplierBill(ctx, c, admin, ch, today, upRate, m.Local, sub, m.Plans)
	if err != nil {
		r.Error = joinSupplierNote(r.Error, "用量同步失败，保留上次数据 · "+err.Error())
	} else {
		bills := []supplierDayBill{d}
		start := supplierDay(now.Add(-29 * 24 * time.Hour))
		for _, old := range r.Bills {
			if old.Day >= start && old.Day < today {
				bills = append(bills, old)
			}
		}
		r.Bills = bills
	}
	// The window restarts at the latest breaker change, so failures from
	// before a recovery cannot stop the channel again.
	var b supplierBreaker
	r.LocalCache = nil
	if readSupplierKV(ctx, h, holdKey(p, ch), &b) == nil {
		r.Errors = s.supplierErrorWindow(ctx, admin, ch.Account, r, b.Changed, now)
	} else {
		r.Errors = nil
	}
	if speed, e := s.supplierSpeedSync(ctx, h, admin, p, ch, now); e != nil {
		r.Error = joinSupplierNote(r.Error, "本地首字与输出速度读取失败")
	} else {
		r.Speed = speed
	}
	if err = c.samples(ctx, ch.KeyID, r, now); err != nil {
		r.First = nil
		r.FirstCount = 0
		r.Error = joinSupplierNote(r.Error, "首字与实扣样本读取失败")
	}
}
func (s *Service) serveSuppliers(w http.ResponseWriter, r *http.Request, path string, fail func(int, string)) {
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	s.mu.Lock()
	h := s.host
	if path == "suppliers" && r.Method == "GET" {
		results := map[string]any{}
		for _, p := range s.config.Suppliers {
			item := map[string]any{}
			if j := s.suppliers.jobs[p.ID]; j != nil && !j.discard {
				item["report"] = j.report
				item["running"] = j.cancel != nil
				item["next"] = j.next
			}
			results[p.ID] = item
		}
		routes, mix, settings := s.suppliers.routes, s.suppliers.mix, s.config.mix()

		s.mu.Unlock()
		reply(map[string]any{"items": results, "routes": routes, "mix": mix, "mix_settings": settings, "day": supplierDay(time.Now())})
		return
	}
	s.mu.Unlock()
	if h == nil {
		fail(503, "插件尚未就绪")
		return
	}
	if r.Method != "POST" {
		fail(405, "请求方式无效")
		return
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	decoder.DisallowUnknownFields()
	decode := func(v any) bool { return decoder.Decode(v) == nil && decoder.Decode(new(any)) == io.EOF }
	if path == "suppliers/traffic" {
		var in trafficQuery
		if !decode(&in) {
			fail(400, "统计参数无效")
			return
		}
		out, err := s.traffic(ctx, r.Header.Get("X-Account-Monitor-Authorization"), in)
		if err != nil {
			fail(502, err.Error())
			return
		}
		reply(out)
		return
	}
	if path == "suppliers/site-key" {
		var in struct {
			Key string `json:"key"`
		}
		if !decode(&in) {
			fail(400, "本站 Key 参数无效")
			return
		}
		sealed, err := s.sealSiteChannel(ctx, h, in.Key)
		if err != nil {
			fail(409, err.Error())
			return
		}
		reply(sealed)
		return
	}
	if path == "suppliers/apply" || path == "suppliers/detach" {
		var in supplierEdit
		if !decode(&in) {
			fail(400, "通道参数无效")
			return
		}
		out, err := s.editSupplier(ctx, h, in, path == "suppliers/detach")
		if err != nil {
			out.Error = err.Error()
		}
		reply(out)
		return
	}
	if path == "suppliers/models" {
		var in supplierEdit
		if !decode(&in) {
			fail(400, "通道参数无效")
			return
		}
		// The original fetches the catalog live and may take longer.
		mctx, mcancel := context.WithTimeout(r.Context(), 40*time.Second)
		defer mcancel()
		out, err := s.supplierModels(mctx, h, in)
		if err != nil {
			fail(422, err.Error())
			return
		}
		reply(out)
		return
	}
	if path == "suppliers/profit" {
		var in struct {
			Range string `json:"range"`
		}
		if !decode(&in) || !profitRanges[in.Range] {
			fail(400, "利润参数无效")
			return
		}
		pctx, pcancel := context.WithTimeout(r.Context(), 60*time.Second)
		defer pcancel()
		out, err := s.profit(pctx, in.Range)
		if err != nil {
			fail(422, err.Error())
			return
		}
		reply(out)
		return
	}
	if path == "suppliers/compare" {
		var in struct {
			ID    string `json:"id"`
			KeyID int64  `json:"key_id"`
			Range string `json:"range"`
		}
		if !decode(&in) {
			fail(400, "对比参数无效")
			return
		}
		// Upstream dashboards are heavy queries; allow them time.
		cctx, ccancel := context.WithTimeout(r.Context(), 40*time.Second)
		defer ccancel()
		out, err := s.supplierCompare(cctx, h, in.ID, in.KeyID, in.Range)
		if err != nil {
			fail(422, err.Error())
			return
		}
		reply(out)
		return
	}
	if path == "suppliers/account" {
		var in struct {
			Account int64 `json:"account_id"`
		}
		if !decode(&in) || in.Account <= 0 {
			fail(400, "账号参数无效")
			return
		}
		view, err := s.supplierAccount(ctx, in.Account)
		if err != nil {
			fail(422, err.Error())
			return
		}
		reply(view)
		return
	}
	if path == "suppliers/connect" {
		var in supplierLogin
		if !decode(&in) {
			fail(400, "登录参数无效")
			return
		}
		if in.RefreshToken != "" {
			p, err := s.importSupplierToken(ctx, h, in)
			if err != nil {
				fail(422, err.Error())
				return
			}
			reply(map[string]string{"origin": p.Origin, "preview": p.Session})
			return
		}
		p, options, err := s.connectSupplier(ctx, h, in)
		if err != nil {
			fail(422, err.Error())
			return
		}
		reply(map[string]any{"id": p.ID, "origin": p.Origin, "session": p.Session, "keys": options})
		return
	}
	var in struct {
		ID    string `json:"id"`
		KeyID int64  `json:"key_id"`
		Held  bool   `json:"held"`
		Mode  string `json:"mode"`
	}
	if !decode(&in) {
		fail(400, "供应商参数无效")
		return
	}
	s.mu.Lock()
	p, ok := s.config.supplierByID(in.ID)
	if !ok {
		s.mu.Unlock()
		fail(404, "供应商配置已变化，请重新打开")
		return
	}
	if path == "suppliers/catalog" {
		s.mu.Unlock()
		if p.isStandalone() {
			fail(422, "独立供应商无需读取上游 Key 列表")
			return
		}
		c, _, err := s.openSupplier(ctx, h, p)
		if err != nil {
			fail(422, err.Error())
			return
		}
		list, err := c.keys(ctx)
		if err != nil {
			fail(422, err.Error())
			return
		}
		reply(map[string]any{"keys": c.catalog(ctx, list)})
		return
	}
	if path == "suppliers/recover" {
		s.mu.Unlock()
		route, err := s.recoverChannel(ctx, h, p, in.KeyID)
		if err != nil {
			fail(409, err.Error())
			return
		}
		s.mu.Lock()
		// Published maps are read without the lock; replace, never mutate.
		next := maps.Clone(s.suppliers.routes)
		if next == nil {
			next = map[int64]supplierRoute{}
		}
		next[route.Account] = route
		s.suppliers.routes = next
		s.mu.Unlock()
		reply(map[string]bool{"recovered": true})
		return
	}
	if path == "suppliers/mix-hold" {
		s.mu.Unlock()
		if err := s.holdMix(ctx, h, p, in.KeyID, in.Held); err != nil {
			fail(409, err.Error())
			return
		}
		// Show the switch at once; the next routing pass confirms it.
		s.mu.Lock()
		for _, ch := range p.Channels {
			if route, ok := s.suppliers.routes[ch.Account]; ok && ch.KeyID == in.KeyID && route.Mix != nil {
				next := maps.Clone(s.suppliers.routes)
				view := *route.Mix
				view.Held = in.Held
				route.Mix = &view
				next[ch.Account] = route
				s.suppliers.routes = next
			}
		}
		s.mu.Unlock()
		reply(map[string]bool{"held": in.Held})
		return
	}
	if path == "suppliers/mix-mode" {
		s.mu.Unlock()
		res, err := s.setChannelMixMode(ctx, h, in.ID, in.KeyID, in.Mode)
		if err != nil {
			fail(409, err.Error())
			return
		}
		reply(res)
		return
	}
	if path != "suppliers/refresh" {
		s.mu.Unlock()
		fail(404, "供应商操作无效")
		return
	}
	s.startRoutingLocked()
	err := s.queueSupplierLocked(p, time.Now(), "refresh")
	s.mu.Unlock()
	if err != nil {
		fail(409, err.Error())
		return
	}
	reply(map[string]bool{"queued": true})
}
