package builtinmonitor

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
)

// The routing switch is independent of the host's temporary unavailability
// timer and of the plugin's review/cooldown state. Never expire a confirmed stop.
type statusStop struct {
	Code      int       `json:"code"`
	At        time.Time `json:"at"`
	Source    string    `json:"source"`
	Pending   bool      `json:"pending,omitempty"`
	Failed    bool      `json:"failed,omitempty"`
	retry     time.Time
	nextCheck time.Time
}

type stopMonitor struct {
	store                 sync.Mutex
	loaded, dirty         bool
	held                  map[int64]*statusStop
	released              map[int64]time.Time
	since, pollAt         time.Time
	storeError, pollError string
}

func (m *stopMonitor) problem() string {
	if m.storeError != "" {
		return m.storeError
	}
	for id, v := range m.held {
		if v.Failed {
			return fmt.Sprintf("#%d 停调未确认，请检查管理员 Key 和账号权限，将重试", id)
		}
	}
	return m.pollError
}

func (s *Service) updateStopCodesLocked(old, next *DispatchConfig) {
	var before, after []int
	if old != nil {
		before = old.StopCodes
	}
	if next != nil {
		after = next.StopCodes
	}
	if !slices.Equal(before, after) {
		s.stops.since = time.Now()
		s.stops.pollAt = time.Time{}
		s.stops.pollError = ""
	}
}

// Keep this separate from dispatch/state. A site can use status-code stops
// without enabling group moves, choosing a naming scheme or running retests.
func (s *Service) loadStops(host pluginv1.HostServiceClient) {
	m := &s.stops
	m.store.Lock()
	defer m.store.Unlock()
	s.mu.Lock()
	loaded := m.loaded
	s.mu.Unlock()
	if loaded {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	value, err := host.KVGet(ctx, &pluginv1.KVGetRequest{Namespace: dispatchNamespace, Key: "stops"})
	var stored map[int64]*statusStop
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil || value.GetFound() && json.Unmarshal(value.Value, &stored) != nil {
		m.storeError = "读取停调记录失败，将重试"
		return
	}
	if m.held == nil {
		m.held = make(map[int64]*statusStop)
	}
	for id, stop := range stored {
		if stop != nil && id > 0 && stop.Code >= 400 && stop.Code <= 599 && m.held[id] == nil {
			m.held[id] = stop
		}
	}
	m.loaded, m.storeError = true, ""
	if len(stored) > 0 {
		s.syncAccountTimersLocked(time.Now())
	}
}

func (s *Service) saveStops() {
	m := &s.stops
	m.store.Lock()
	defer m.store.Unlock()
	s.mu.Lock()
	host := s.host
	if !m.loaded || !m.dirty || host == nil {
		s.mu.Unlock()
		return
	}
	data, _ := json.Marshal(m.held)
	m.dirty = false
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := host.KVSet(ctx, &pluginv1.KVSetRequest{Namespace: dispatchNamespace, Key: "stops", Value: data})
	s.mu.Lock()
	defer s.mu.Unlock()
	m.storeError = ""
	if err != nil {
		m.dirty = true
		m.storeError = "停调记录保存失败，将重试"
	}
}

func (s *Service) isStopped(id int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stops.held[id] != nil
}

// Called with the directory gate held. Only the explicit switch comes back
// on after an administrator resumes the account. Availability alone never releases it.
func (s *Service) reconcileStopsLocked(accounts []Account) {
	m := &s.stops
	for _, a := range accounts {
		v := m.held[a.ID]
		if v == nil || v.Pending || a.ScheduleEnabled == nil || !*a.ScheduleEnabled {
			continue
		}
		delete(m.held, a.ID)
		if m.released == nil {
			m.released = make(map[int64]time.Time)
		}
		m.released[a.ID] = time.Now()
		m.dirty = true
		s.recordLocked(a.ID, "resume", "", "", fmt.Sprintf("已重新开启调度，解除 HTTP %d 停调", v.Code))
	}
}

func (s *Service) markStopLocked(id int64, code int, source string, at time.Time) bool {
	cfg, m := s.config.Dispatch, &s.stops
	if cfg == nil || !slices.Contains(cfg.StopCodes, code) || id <= 0 || m.held[id] != nil || !at.After(m.since) || !at.After(m.released[id]) {
		return false
	}
	if !slices.ContainsFunc(s.accounts, func(a Account) bool { return a.ID == id && a.Supplier == nil && !a.isAPIKey() }) {
		return false
	}
	if m.held == nil {
		m.held = make(map[int64]*statusStop)
	}
	m.held[id] = &statusStop{Code: code, At: at.UTC(), Source: source, Pending: true}
	m.dirty = true
	d := s.dispatch
	d.clearHits(id)
	delete(d.demote, id)
	delete(d.promote, id)
	delete(d.trips, id)
	delete(s.accountTimers, id)
	return true
}

// A direct probe has an authoritative status even when ops logging is disabled.
func (s *Service) stopOnProbe(id int64, code int, source string, at time.Time) {
	s.mu.Lock()
	host := s.host
	label := sourceNames[source]
	if source == "connection" {
		label = "连接测试"
	}
	hit := host != nil && s.markStopLocked(id, code, label, at)
	if hit {
		s.spaceTimersLocked(time.Time{})
	}
	s.mu.Unlock()
	if !hit {
		return
	}
	s.loadStops(host)
	s.saveStops()
	s.enforceStop(id)
	s.saveStops()
}

// Serialize with status moves and directory refreshes. Once marked, queued
// moves will no longer pass dispatchMoveStillDue. An in-flight move finishes
// before this final switch write.
func (s *Service) enforceStop(id int64) {
	d := s.dispatch
	d.moveGate <- struct{}{}
	defer func() { <-d.moveGate }()
	s.mu.Lock()
	v, cfg := s.stops.held[id], s.config.Dispatch
	if v == nil || !v.Pending || time.Now().Before(v.retry) {
		s.mu.Unlock()
		return
	}
	key := ""
	if cfg != nil {
		key = cfg.AdminKey
	}
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ok := false
	if key != "" {
		current, err := s.adminAccount(ctx, key, id)
		if err == nil && current.Platform == "openai" && current.Type == "oauth" && current.ParentID == 0 && current.ParentPlanType == "" && current.ParentEmail == "" && current.QuotaDimension != "spark" && current.Schedulable != nil {
			s.refreshGate <- struct{}{}
			defer func() { <-s.refreshGate }()
			ok = !*current.Schedulable
			if !ok {
				var updated adminAccount
				err = s.adminCall(ctx, key, http.MethodPost, accountPath(id)+"/schedulable", map[string]bool{"schedulable": false}, &updated)
				ok = err == nil && updated.ID == id && updated.Schedulable != nil && !*updated.Schedulable
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	reason := fmt.Sprintf("%s遇到 HTTP %d", v.Source, v.Code)
	if !ok {
		if !v.Failed {
			s.recordLocked(id, "stop_failed", "", "", reason+"，原版未确认停调，已暂停自动检测，30 秒后重试")
			v.Failed, s.stops.dirty = true, true
		}
		v.retry = time.Now().Add(30 * time.Second)
		return
	}
	v.Pending, v.Failed, s.stops.dirty = false, false, true
	for i := range s.accounts {
		a := &s.accounts[i]
		if a.ID == id {
			off := false
			a.ScheduleEnabled = &off
			a.manualPauseOnly, a.Schedulable = a.Schedulable || a.manualPauseOnly, false
			break
		}
	}
	s.recordLocked(id, "stop", "", "", reason+"，已关闭原版调度，等待人工处理")
}

// Absence from the active directory can also mean a disabled account.
// Only discard the record after the host confirms the account is gone.
func (s *Service) pruneDeletedStop(now time.Time) {
	s.mu.Lock()
	cfg := s.config.Dispatch
	if cfg == nil || cfg.AdminKey == "" || s.directoryError != "" || s.state.RefreshedAt.IsZero() {
		s.mu.Unlock()
		return
	}
	var id int64
	for candidate, v := range s.stops.held {
		if !now.Before(v.nextCheck) && !slices.ContainsFunc(s.accounts, func(a Account) bool { return a.ID == candidate }) {
			v.nextCheck = now.Add(time.Hour)
			id = candidate
			break
		}
	}
	s.mu.Unlock()
	if id == 0 {
		return
	}
	_, err := s.adminAccount(context.Background(), cfg.AdminKey, id)
	if e, ok := err.(*adminError); !ok || e.status != http.StatusNotFound {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slices.ContainsFunc(s.accounts, func(a Account) bool { return a.ID == id }) {
		delete(s.stops.held, id)
		s.stops.dirty = true
	}
}

const stopLookback = 2 * time.Minute

func (s *Service) stopTick(now time.Time) {
	s.mu.Lock()
	host := s.host
	s.mu.Unlock()
	if host == nil {
		return
	}
	s.loadStops(host)
	s.pruneDeletedStop(now)
	s.mu.Lock()
	m, cfg := &s.stops, s.config.Dispatch
	poll := cfg != nil && len(cfg.StopCodes) > 0 && now.Sub(m.pollAt) >= dispatchPollEvery && !s.state.RefreshedAt.IsZero()
	if poll {
		m.pollAt = now
	}
	for id, at := range m.released {
		if now.Sub(at) > stopLookback {
			delete(m.released, id)
		}
	}
	s.mu.Unlock()
	if poll {
		codes := make([]string, len(cfg.StopCodes))
		for i, code := range cfg.StopCodes {
			codes[i] = strconv.Itoa(code)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		rows, err := s.adminUpstreamErrors(ctx, cfg.AdminKey, strings.Join(codes, ","), now.Add(-stopLookback), now)
		cancel()
		s.mu.Lock()
		m.pollError = ""
		if s.config.Dispatch == nil || !slices.Equal(cfg.StopCodes, s.config.Dispatch.StopCodes) || cfg.AdminKey != s.config.Dispatch.AdminKey {
			m.pollAt = time.Time{}
		} else if err != nil {
			m.pollError = "上游错误日志读取失败，请检查运维监控和管理员 Key。插件检测仍可触发停调"
		} else {
			changed := false
			for _, row := range rows {
				if row.ID <= 0 || row.AccountID == nil || row.CreatedAt.Before(now.Add(-stopLookback)) || row.CreatedAt.After(now) {
					continue
				}
				if s.markStopLocked(*row.AccountID, row.StatusCode, "上游日志", row.CreatedAt) {
					changed = true
				}
			}
			if changed {
				s.spaceTimersLocked(time.Time{})
			}
		}
		s.mu.Unlock()
	}
	s.mu.Lock()
	var pending []int64
	for id, stop := range m.held {
		if stop.Pending && !now.Before(stop.retry) {
			pending = append(pending, id)
		}
	}
	events := s.dispatch.eventsDirty
	s.mu.Unlock()
	s.saveStops()
	for _, id := range pending {
		s.enforceStop(id)
	}
	if len(pending) > 0 {
		s.saveStops()
	}
	if events || len(pending) > 0 {
		s.saveDispatchEvents(host)
	}
}
