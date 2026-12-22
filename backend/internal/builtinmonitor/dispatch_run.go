package builtinmonitor

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"time"

	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
)

const dispatchNamespace = "dispatch"

func (s *Service) dispatchLoop() {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		func() { defer s.guard("自动调度", s.pauseDispatchAfterPanic); s.dispatchTick(time.Now()) }()
	}
}

// pauseDispatchAfterPanic stops automatic moves for a while instead of retrying
// the same failing step every two seconds; manual tests and traffic continue.
func (s *Service) pauseDispatchAfterPanic() {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.dispatch
	d.polling, d.planning = false, false
	d.pausedUntil = time.Now().Add(dispatchPanicPause)
	d.notice = "自动调度遇到内部错误，已暂停 10 分钟（检测和业务请求不受影响），详情见「插件日志」"
}

// dispatchTick does network I/O without holding the service lock and starts
// probes/moves as bounded background work.
func (s *Service) dispatchTick(now time.Time) {
	s.stopTick(now)
	s.mu.Lock()
	cfg, host, d := s.config.Dispatch, s.host, s.dispatch
	if cfg != nil && cfg.Enabled && now.Before(d.pausedUntil) {
		s.mu.Unlock()
		return
	}
	if cfg == nil || !cfg.Enabled || host == nil {
		d.pollError, d.moveError, d.notice = "", "", ""
		s.mu.Unlock()
		return
	}
	key := cfg.AdminKey
	loaded := d.loaded
	poll := !d.polling && now.Sub(d.pollAt) >= dispatchPollEvery
	plans := !d.planning && now.Sub(d.plansAt) >= dispatchPlansEvery
	if poll {
		d.polling, d.pollAt = true, now
	}
	if plans {
		d.planning, d.plansAt = true, now
	}
	window := time.Duration(cfg.WindowSeconds) * time.Second
	s.mu.Unlock()
	if !loaded {
		s.dispatchLoad(host)
	}
	s.mu.Lock()
	eventsLoaded := d.eventsLoaded
	s.mu.Unlock()
	if !eventsLoaded {
		s.loadDispatchEvents(host)
	}
	if plans {
		s.dispatchPlans(key)
	}
	if poll {
		s.dispatchPoll(key, now.Add(-window-time.Minute), now.Add(5*time.Second))
	}
	var actions []func()
	func() {
		s.mu.Lock()
		defer s.mu.Unlock() // never leave the lock held if planning panics
		actions = s.dispatchPlanLocked(time.Now())
	}()
	for _, action := range actions {
		go func() { defer s.guard("自动调度任务", nil); action() }()
	}
	s.dispatchSave(host)
	s.saveDispatchEvents(host)
}

// dispatchState is the persisted form. v0.5.18 stored only the entry map.
type dispatchState struct {
	Version       int                       `json:"version"`
	Entries       map[string]*dispatchEntry `json:"entries"`
	Manual        []int64                   `json:"manual"`
	LocksMigrated bool                      `json:"locks_migrated"`
	// Status (status mode): channel code per account ID.
	Status map[string]string `json:"status,omitempty"`
}

func (s *Service) dispatchLoad(host pluginv1.HostServiceClient) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	v, err := host.KVGet(ctx, &pluginv1.KVGetRequest{Namespace: dispatchNamespace, Key: "state"})
	state := dispatchState{Entries: map[string]*dispatchEntry{}}
	notice, dirty := "", false
	if err == nil && v.GetFound() {
		var legacy map[string]json.RawMessage
		switch {
		case json.Unmarshal(v.Value, &state) == nil && state.Version == 2:
		case json.Unmarshal(v.Value, &legacy) == nil:
			// v0.5.18 stored only the entry map; keep its progress.
			state = dispatchState{Entries: map[string]*dispatchEntry{}}
			for key, raw := range legacy {
				var e dispatchEntry
				if json.Unmarshal(raw, &e) == nil {
					state.Entries[key] = &e
				}
			}
			dirty = true
		default:
			// Keep the unreadable value for inspection and start again.
			backup := fmt.Sprintf("state.corrupt-%d", time.Now().Unix())
			if _, err = host.KVSet(ctx, &pluginv1.KVSetRequest{Namespace: dispatchNamespace, Key: backup, Value: v.Value}); err == nil {
				state = dispatchState{Entries: map[string]*dispatchEntry{}}
				notice, dirty = "自动调度状态无法读取，已备份为 "+backup+"，按账号当前所在通道或名称重新接管", true
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.dispatch
	if err != nil {
		d.loadError = "读取自动调度状态失败，暂不自动换组或改状态，将自动重试"
		return
	}
	d.entries, d.manual = map[int64]*dispatchEntry{}, map[int64]bool{}
	for key, e := range state.Entries {
		var id int64
		if _, scanErr := fmt.Sscan(key, &id); scanErr == nil && id > 0 && e != nil {
			d.entries[id] = e
		}
	}
	for _, id := range state.Manual {
		d.manual[id] = true
	}
	d.status, d.statusGone = map[int64]string{}, map[int64]time.Time{}
	for key, code := range state.Status {
		var id int64
		if _, scanErr := fmt.Sscan(key, &id); scanErr == nil && id > 0 && channelNames[code] != "" {
			d.status[id] = code
		}
	}
	d.locksMigrated = state.LocksMigrated
	if cfg := s.config.Dispatch; cfg != nil && !d.locksMigrated {
		for _, id := range cfg.LockedAccountIDs {
			d.manual[id] = true
			delete(d.entries, id)
		}
		d.locksMigrated, dirty = true, true
	}
	if notice != "" {
		d.notice = notice
	}
	d.loaded, d.loadError, d.dirty = true, "", d.dirty || dirty
}

func (s *Service) dispatchSave(host pluginv1.HostServiceClient) error {
	s.mu.Lock()
	d := s.dispatch
	if !d.loaded || !d.dirty || d.saving {
		s.mu.Unlock()
		return nil
	}
	state := dispatchState{Version: 2, Entries: make(map[string]*dispatchEntry, len(d.entries)), Manual: []int64{}, LocksMigrated: d.locksMigrated}
	for id, e := range d.entries {
		copy := *e
		state.Entries[fmt.Sprint(id)] = &copy
	}
	for id := range d.manual {
		state.Manual = append(state.Manual, id)
	}
	sort.Slice(state.Manual, func(i, j int) bool { return state.Manual[i] < state.Manual[j] })
	if len(d.status) > 0 {
		state.Status = make(map[string]string, len(d.status))
		for id, code := range d.status {
			state.Status[fmt.Sprint(id)] = code
		}
	}
	d.dirty, d.saving = false, true
	s.mu.Unlock()
	data, _ := json.Marshal(state)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	_, err := host.KVSet(ctx, &pluginv1.KVSetRequest{Namespace: dispatchNamespace, Key: "state", Value: data})
	cancel()
	s.mu.Lock()
	d.saving = false
	if err != nil {
		d.dirty = true
		d.moveError = "保存自动调度状态失败，将自动重试"
	}
	s.mu.Unlock()
	return err
}

func (s *Service) dispatchPlans(key string) {
	plans, emails, err := s.adminPlans(context.Background(), key)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dispatch.planning = false
	if err != nil {
		// Unknown plans fall back to the stricter Plus threshold.
		s.dispatch.plansAt = time.Now().Add(-dispatchPlansEvery + time.Minute)
		s.dispatch.pollError = "读取套餐失败：" + err.Error()
		return
	}
	s.dispatch.plans, s.dispatch.emails, s.dispatch.plansLoaded = plans, emails, true
}

func (s *Service) dispatchPoll(key string, since, until time.Time) {
	rows, err := s.admin503s(context.Background(), key, since, until)
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.dispatch
	d.polling = false
	if err != nil {
		d.pollError = "读取 503 记录失败：" + err.Error()
		return
	}
	d.pollError, d.lastPoll = "", time.Now()
	for _, row := range rows {
		if row.ID <= 0 || row.AccountID == nil || row.StatusCode != 503 {
			continue
		}
		a, visible := s.currentAccountLocked(*row.AccountID)
		if !visible {
			continue
		}
		if _, managed, auto := s.dispatchManagedLocked(a); !managed || !auto {
			continue
		}
		if _, done := d.seen[row.ID]; done {
			continue
		}
		d.seen[row.ID] = row.CreatedAt
		if cfg := s.config.Dispatch; cfg != nil && cfg.Enabled {
			d.record503(*row.AccountID, row.CreatedAt, row.Kind503, cfg)
		}
	}
	cutoff := since.Add(-5 * time.Minute)
	for id, at := range d.seen {
		if at.Before(cutoff) {
			delete(d.seen, id)
		}
	}
}

// dispatchPlanLocked reconciles state with the directory and returns work to run.
func (s *Service) dispatchPlanLocked(now time.Time) []func() {
	cfg, d := s.config.Dispatch, s.dispatch
	// Never reconcile against an account list that has not been loaded yet.
	if cfg == nil || !cfg.Enabled || !d.loaded || !s.stops.loaded && s.stops.storeError != "" || s.directoryError != "" || s.host == nil || s.state.RefreshedAt.IsZero() {
		return nil
	}
	statusMode, noun := cfg.Mode == modeStatus, cfg.noun()
	if statusMode {
		s.adoptStatusLocked(now)
	} else if len(d.status) > 0 {
		// Back in group mode the groups say where an account is; a later return
		// to status mode adopts afresh from the names this mode keeps current.
		d.status, d.statusGone, d.dirty = map[int64]string{}, map[int64]time.Time{}, true
	}
	if s.stampChannelsLocked() {
		s.syncAccountTimersLocked(now)
	}
	for id, at := range d.trips {
		if now.Sub(at) > dispatchTripWindow {
			delete(d.trips, id)
		}
	}
	visible, normalIDs := map[int64]bool{}, map[int64]bool{}
	normal := 0
	for _, a := range s.accounts {
		visible[a.ID] = true
		// Accounts already being moved out no longer count towards the floor.
		if code, ok := s.channelLocked(a); ok && code == channelNormal && !d.manual[a.ID] && s.stops.held[a.ID] == nil && d.moving[a.ID] != channelNormal {
			normal++
			normalIDs[a.ID] = true
		}
	}
	grace := time.Duration(cfg.maxCooldownDays()+1) * 24 * time.Hour
	for id, e := range d.entries {
		switch {
		case visible[id] && !e.MissingSince.IsZero():
			e.MissingSince = time.Time{}
			d.dirty = true
		case !visible[id] && e.MissingSince.IsZero():
			e.MissingSince = now
			d.dirty = true
		case !visible[id] && now.Sub(e.MissingSince) > grace:
			delete(d.entries, id)
			d.dirty = true
		}
	}
	for id := range d.hits {
		if !visible[id] {
			d.clearHits(id)
		}
	}
	for id := range d.counts503 {
		if !visible[id] {
			delete(d.counts503, id)
		} else {
			d.recentCounts(id, now, cfg.WindowSeconds)
		}
	}
	for id, at := range d.clearedAt {
		if now.Sub(at) > time.Hour {
			delete(d.clearedAt, id)
		}
	}
	var actions []func()
	for _, a := range s.accounts {
		id := a.ID
		hits := d.recentHits(id, now, cfg)
		if len(hits) == 0 {
			delete(d.hits, id)
		} else {
			d.hits[id] = hits
		}
		code, ok := s.channelLocked(a)
		if s.stops.held[id] != nil {
			continue
		}
		if !ok || d.manual[id] {
			if d.entries[id] != nil {
				delete(d.entries, id)
				d.dirty = true
			}
			delete(d.demote, id)
			delete(d.promote, id)
			continue
		}
		if d.moving[id] != "" || now.Before(d.retryAt[id]) {
			continue
		}
		if r, ok := d.recent[id]; ok {
			// A directory read may briefly trail a move this engine just made.
			if code != r.to && now.Sub(r.at) < 2*time.Minute {
				continue
			}
			delete(d.recent, id)
		}
		e := d.entries[id]
		if e != nil && e.Channel != code {
			// The official group changed outside this engine: follow the new channel.
			// Keep the old channel before dropping the entry (v0.5.21–0.5.23 read it
			// after e = nil and crashed the whole plugin process).
			from := e.Channel
			delete(d.entries, id)
			e = nil
			d.dirty = true
			delete(d.promote, id)
			d.notice = fmt.Sprintf("账号 #%d 已被手动移到%s通道，按新通道继续自动调度", id, channelNames[code])
			s.recordLocked(id, "human", from, code, "分组在原版后台被改动，按新通道继续自动调度")
		}
		dr := d.rule(id, cfg)
		if e == nil && code != channelNormal {
			e = &dispatchEntry{Channel: code, Since: now}
			if code == channelReview {
				e.Phase, e.Reason = "review", "已在微降智"+noun+"，开始复查"
				e.NextCheck = now.Add(time.Duration(len(d.entries)%30) * 20 * time.Second)
			} else {
				e.Phase, e.Reason, e.Round = "cooldown", "已在降智"+noun, 1
				// Without a recorded wrong answer the fixed part of the cooldown is over.
				if e.CoolFrom = s.lastVerdictWrongLocked(id); e.CoolFrom.IsZero() {
					e.CoolFrom = now.Add(-time.Duration(dr.CooldownDays) * 24 * time.Hour)
				}
				e.Until = cooldownUntil(a, e, dr)
				e.NextCheck = e.Until
			}
			d.entries[id] = e
			d.dirty = true
			s.recordLocked(id, "adopt", code, code, e.Reason)
		}
		threshold := d.threshold(id, cfg)
		switch code {
		case channelNormal:
			delete(d.promote, id)
			if dr.VerdictTo == "none" && d.demote[id] != "" {
				delete(d.demote, id) // rule changed to "no move" after the wrong answer
			}
			if reason := d.demote[id]; reason != "" {
				if normal-1 < cfg.MinNormal {
					d.notice = fmt.Sprintf(cfg.say("正常通道仅剩 %d 个账号，暂不移出 #%d", "正常账号仅剩 %d 个，暂不改 #%d 的状态"), normal, id)
					continue
				}
				normal--
				actions = append(actions, s.dispatchMoveAction(a, channelNormal, dr.VerdictTo, reason, 1))
				continue
			}
			if d.action503(id, cfg) != "none" && len(hits) >= threshold && !now.Before(d.breakerUntil) {
				if _, seen := d.trips[id]; !seen {
					d.trips[id] = now
				}
				// Count accounts that already left the normal channel in this storm.
				pool := normal
				for tripped := range d.trips {
					if tripped != id && !normalIDs[tripped] {
						pool++
					}
				}
				need := int(math.Max(2, math.Ceil(float64(cfg.BreakerPercent)*float64(pool)/100)))
				switch {
				case cfg.BreakerPercent > 0 && len(d.trips) >= need:
					d.breakerUntil = now.Add(dispatchBreakerFor)
					d.breakerNote = fmt.Sprintf("%d 个正常账号同时频繁 503，疑似上游整体故障，暂停 503 处理 %d 分钟", len(d.trips), int(dispatchBreakerFor.Minutes()))
					s.recordLocked(0, "breaker", "", "", d.breakerNote)
				case normal-1 < cfg.MinNormal:
					d.notice = fmt.Sprintf(cfg.say("正常通道仅剩 %d 个账号，暂不移出 #%d", "正常账号仅剩 %d 个，暂不改 #%d 的状态"), normal, id)
				default:
					normal--
					target := cfg.say("移入", "改为") + map[string]string{channelReview: "微降智观察", channelDown: "降智冷却"}[dr.To503]
					reason := fmt.Sprintf("%d 秒内%s（阈值 %d），%s", cfg.WindowSeconds, hit503Summary(hits), threshold, target)
					actions = append(actions, s.dispatchMoveAction(a, channelNormal, dr.To503, reason, 0))
					continue
				}
			}
			if d.action503(id, cfg) == "retest_clear" && d.chain[id] && !d.probing[id] && now.Sub(d.lastProbe[id]) >= time.Duration(cfg.ProbeSeconds)*time.Second {
				actions = append(actions, s.dispatchProbeAction(a, "fast"))
			}
		case channelReview:
			if (e.Pending503 || e.Counted503 > 0) && !d.countsRetest503(id, cfg, now) {
				e.Pending503, e.Counted503, d.dirty = false, 0, true
			}
			if d.holding(id, cfg) {
				// Recovered from cooldown and held by its rule: no rounds, no moves.
				continue
			}
			if !d.observing503(id) && d.action503(id, cfg) != "none" && len(hits) >= threshold && e.PassStreak > 0 {
				e.PassStreak = 0
				e.Reason = fmt.Sprintf("复查期间 %d 秒内再次 503 %d 次，正常次数清零", cfg.WindowSeconds, len(hits))
				d.clearHits(id)
				d.dirty = true
			}
			switch {
			case e.FailStreak >= dr.FailRounds:
				reason := fmt.Sprintf(cfg.say("连续 %d 轮判为降智，移入降智通道冷却 %d 天", "连续 %d 轮判为降智，改为降智，冷却 %d 天"), e.FailStreak, dr.cooldownDays(e.Round+1))
				actions = append(actions, s.dispatchMoveAction(a, channelReview, channelDown, reason, 0))
			case e.PassStreak >= dr.PassRounds && d.observing503(id) && dr.ObsPassTo == channelReview:
				e.Held, e.PassStreak, e.FailStreak = true, 0, 0
				e.Pending503, e.Counted503 = false, 0
				e.Reason = fmt.Sprintf("503 观察复测连续 %d 轮正常，按规则「%s」停留在微降智，不再自动复查或移动", dr.PassRounds, dr.Name)
				d.clearHits(id)
				d.dirty = true
				s.recordLocked(id, "round", code, code, e.Reason)
			case e.PassStreak >= dr.PassRounds:
				reason := fmt.Sprintf(cfg.say("连续 %d 轮正常，放回正常通道", "连续 %d 轮正常，改回正常"), e.PassStreak)
				actions = append(actions, s.dispatchMoveAction(a, channelReview, channelNormal, reason, 0))
			case dr.ReviewMinutes > 0 && !d.probing[id] && !now.Before(e.NextCheck):
				// Fast review rounds until the streak decides; strategy runs count too.
				e.NextCheck = now.Add(time.Duration(dr.ReviewMinutes) * time.Minute)
				d.dirty = true
				actions = append(actions, s.dispatchProbeAction(a, "review"))
			}
		case channelDown:
			if e.Round < 1 {
				e.Round = 1 // entries saved before v0.5.52
				d.dirty = true
			}
			if e.Phase != "retest" {
				if e.CoolFrom.IsZero() {
					e.CoolFrom = e.Until.Add(-time.Duration(dr.cooldownDays(e.Round)) * 24 * time.Hour)
					d.dirty = true
				}
				// Recomputed every tick, so new traffic or changed settings apply at once.
				if until := cooldownUntil(a, e, dr); !until.Equal(e.Until) {
					e.Until, e.NextCheck = until, until
					d.dirty = true
				}
				if !now.Before(e.Until) {
					// Fixed from here on: retest requests must not restart the cooldown.
					e.Phase, e.PassStreak, e.NextCheck = "retest", 0, now
					d.dirty = true
				}
			}
			if e.Phase == "retest" && e.PassStreak >= dr.RetestPassRounds {
				d.promote[id] = true // also after a restart or a lowered setting
			}
			if d.promote[id] {
				reason := fmt.Sprintf(cfg.say("冷却期满复测连续 %d 轮正常，移入微降智复查", "冷却期满复测连续 %d 轮正常，改为微降智复查"), e.PassStreak)
				if dr.RecoverTo == channelNormal {
					reason = fmt.Sprintf(cfg.say("冷却期满复测连续 %d 轮正常，放回正常通道", "冷却期满复测连续 %d 轮正常，改回正常"), e.PassStreak)
				}
				actions = append(actions, s.dispatchMoveAction(a, channelDown, dr.RecoverTo, reason, 0))
				continue
			}
			if dr.AutoRetest && e.Phase == "retest" && !d.probing[id] && !now.Before(e.NextCheck) {
				e.NextCheck = now.Add(time.Duration(dr.RetestMinutes) * time.Minute)
				d.dirty = true
				actions = append(actions, s.dispatchProbeAction(a, "cooldown"))
			}
		}
	}
	return actions
}

// lastVerdictWrongLocked dates adopted cooldown accounts from their latest wrong
// verdict answer; without one, the cooldown counts as finished.
func (s *Service) lastVerdictWrongLocked(id int64) time.Time {
	a, _ := s.currentAccountLocked(id)
	ac := s.config.accountConfig(id, a.owners()...)
	suites := map[string]bool{}
	for _, t := range s.config.QuestionBank {
		if t.Judge == judgeVerdict {
			suites[ac.suiteID(t)] = true
			suites[s.config.suiteID(t)] = true
		}
	}
	var last time.Time
	for _, r := range s.histories[id] {
		if suites[r.Suite] && r.Status == "wrong" && r.At.After(last) {
			last = r.At
		}
	}
	return last
}
