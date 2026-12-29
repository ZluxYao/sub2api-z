package builtinmonitor

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
)

// supplierAccountsLocked lists the local accounts of supplier channels. They
// are tested like other accounts but are shown only on the supplier page.
func (s *Service) supplierAccountsLocked() []Account {
	var out []Account
	for _, p := range s.config.Suppliers {
		for _, ch := range p.Channels {
			if ch.Legacy || ch.Account <= 0 {
				continue
			}
			a := Account{ID: ch.Account, Name: clip(ch.Name, 120), GroupIDs: slices.Clone(ch.Groups), Schedulable: !p.Paused,
				Supplier: &SupplierRef{ID: p.ID, Name: p.Name, KeyID: ch.KeyID, Channel: ch.Name, Paused: p.Paused, Standalone: p.isStandalone(), OwnPool: p.isOwnPool()}}
			if p.isStandalone() {
				// sub2api-z: 独立/自营供应商通道直接走进程内原生 API Key 探针，无需上游 sub2api 登录。
				a.AccountType = "apikey"
			}
			if l, ok := s.suppliers.pool[ch.Account]; ok && l.Schedulable != nil {
				on := *l.Schedulable
				a.Name, a.GroupIDs, a.ScheduleEnabled = clip(l.Name, 120), slices.Clone(l.Groups), &on
			}
			out = append(out, a)
		}
	}
	return out
}

// monitoredLocked is every account the detection pipeline knows about.
func (s *Service) monitoredLocked() []Account {
	return append(append(slices.Clone(s.accounts), s.suppliers.accounts...), s.config.siteAccounts()...)
}

type supplierTarget struct {
	client            *http.Client
	url, token, model string
	skip              bool
}

type supplierKeyCache struct {
	at   time.Time
	keys []supplierKey
	c    *supplierClient
}

// supplierTarget resolves the upstream key and the model the local account
// would forward to. Keys are cached briefly so one round reads them once.
func (s *Service) supplierTarget(ctx context.Context, host pluginv1.HostServiceClient, a Account, model string) (supplierTarget, error) {
	s.mu.Lock()
	p, ok := s.config.supplierByID(a.Supplier.ID)
	s.mu.Unlock()
	var ch SupplierChannel
	for _, c := range p.Channels {
		if c.KeyID == a.Supplier.KeyID && c.Account == a.ID && !c.Legacy {
			ch = c
		}
	}
	if !ok || ch.Account == 0 {
		return supplierTarget{}, errors.New("供应商通道已解绑")
	}
	upstream, allowed := ch.upstreamModel(model)
	if !allowed {
		return supplierTarget{skip: true}, errors.New("策略模型 " + model + " 不在通道模型设置内")
	}
	id := p.ID + "/" + p.Session
	s.suppliers.keysMu.Lock()
	cache := s.suppliers.keys[id]
	s.suppliers.keysMu.Unlock()
	if cache.c == nil || time.Since(cache.at) > 3*time.Minute {
		c, _, err := s.openSupplier(ctx, host, p)
		if err != nil {
			return supplierTarget{}, err
		}
		keys, err := c.keys(ctx)
		if err != nil {
			return supplierTarget{}, err
		}
		cache = supplierKeyCache{at: time.Now(), keys: keys, c: c}
		s.suppliers.keysMu.Lock()
		if s.suppliers.keys == nil {
			s.suppliers.keys = map[string]supplierKeyCache{}
		}
		s.suppliers.keys[id] = cache
		s.suppliers.keysMu.Unlock()
	}
	drop := func() {
		s.suppliers.keysMu.Lock()
		delete(s.suppliers.keys, id)
		s.suppliers.keysMu.Unlock()
	}
	i := slices.IndexFunc(cache.keys, func(k supplierKey) bool { return k.ID == ch.KeyID })
	if i < 0 {
		drop()
		return supplierTarget{}, errors.New("上游 Key 已移除")
	}
	k := cache.keys[i]
	if k.GroupID != ch.GroupID || k.Status != "active" || !fullSupplierKey(k.Secret) {
		drop()
		return supplierTarget{}, errors.New("上游 Key 不可读、已停用或分组变化")
	}
	return supplierTarget{client: &cache.c.http, url: supplierResponsesURL(ch.apiBase(p)), token: k.Secret, model: upstream}, nil
}

// supplierPolicy is the policy a supplier channel picked for its local
// account; empty means it follows the groups like any other account.
func (c Config) supplierPolicy(id int64) (string, bool) {
	for _, p := range c.Suppliers {
		for _, ch := range p.Channels {
			if !ch.Legacy && ch.Account == id && ch.Policy != "" {
				return ch.Policy, true
			}
		}
	}
	return "", false
}

// supplierRetest: a degraded scheduled round of a supplier channel is retested
// right away, twice, so the breaker trips on three agreeing rounds. An open
// breaker needs no confirmation.
func (s *Service) supplierRetest(a Account, run *dispatchRun, attempt int) bool {
	if a.Supplier == nil || attempt >= supplierStrikes || roundResult(run.tests, run.result, run.wobble) != "degraded" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.suppliers.routes[a.ID].Open
}

// syncSupplierAccounts brings channel accounts into the detection pipeline
// between directory refreshes, so a new or renamed channel is tested without
// waiting for the next full run.
func (s *Service) syncSupplierAccounts(ctx context.Context, host pluginv1.HostServiceClient) {
	s.mu.Lock()
	supplied := s.supplierAccountsLocked()
	known := map[int64]bool{}
	for _, a := range s.accounts {
		known[a.ID] = true
	}
	s.mu.Unlock()
	supplied = slices.DeleteFunc(supplied, func(a Account) bool { return known[a.ID] })
	for _, a := range supplied {
		if !s.loadAccountData(ctx, host, a.ID, a.GroupIDs) {
			return
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.suppliers.accounts = supplied
	s.syncAccountTimersLocked(time.Now())
}
