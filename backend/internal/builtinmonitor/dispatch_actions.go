package builtinmonitor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

var channelNames = map[string]string{channelNormal: "正常", channelReview: "微降智", channelDown: "降智"}

func (c Config) bankQuestion(id string) (TestCase, bool) {
	for _, t := range c.QuestionBank {
		if t.ID == id {
			return t, true
		}
	}
	return TestCase{}, false
}

// dispatchProbeAllowed keeps the host's hard limits: no probes while the
// account is rate limited, expired, or has 5h/7d Codex quota >= 99% exhausted.
// Overload pauses may still be probed.
func dispatchProbeAllowed(raw []byte, now time.Time) bool {
	var state struct {
		AutoPauseOnExpired          bool
		ExpiresAt, RateLimitResetAt *time.Time
	}
	if json.Unmarshal(raw, &state) != nil {
		return false
	}
	if state.AutoPauseOnExpired && state.ExpiresAt != nil && !state.ExpiresAt.After(now) {
		return false
	}
	if state.RateLimitResetAt != nil && state.RateLimitResetAt.After(now) {
		return false
	}
	if exhausted, _ := quotaExhaustedForProbe(raw, now); exhausted {
		return false
	}
	return true
}

const quotaProbeSkipPercent = 99.0

// quotaExhaustedForProbe returns true when an OpenAI OAuth account's 5h or 7d Codex
// quota utilization is >= 99% and its reset window has not yet elapsed.
func quotaExhaustedForProbe(raw []byte, now time.Time) (bool, string) {
	if len(raw) == 0 {
		return false, ""
	}
	var snap struct {
		Extra map[string]any `json:"Extra"`
	}
	if json.Unmarshal(raw, &snap) != nil || len(snap.Extra) == 0 {
		return false, ""
	}
	extra := snap.Extra
	updatedAt := parseExtraTime(extra["codex_usage_updated_at"])

	type windowSpec struct {
		label      string
		pctKey     string
		resetAtKey string
		afterKey   string
		maxAge     time.Duration
	}
	windows := []windowSpec{
		{label: "5h", pctKey: "codex_5h_used_percent", resetAtKey: "codex_5h_reset_at", afterKey: "codex_5h_reset_after_seconds", maxAge: 5 * time.Hour},
		{label: "7d", pctKey: "codex_7d_used_percent", resetAtKey: "codex_7d_reset_at", afterKey: "codex_7d_reset_after_seconds", maxAge: 7 * 24 * time.Hour},
	}
	for _, w := range windows {
		pct, ok := parseExtraFloat(extra[w.pctKey])
		if !ok || pct < quotaProbeSkipPercent {
			continue
		}
		resetAt := parseExtraTime(extra[w.resetAtKey])
		if resetAt.IsZero() && !updatedAt.IsZero() {
			if afterSec, okAfter := parseExtraFloat(extra[w.afterKey]); okAfter && afterSec > 0 {
				resetAt = updatedAt.Add(time.Duration(afterSec * float64(time.Second)))
			}
		}
		if !resetAt.IsZero() {
			if !resetAt.After(now) {
				// Window already reset; resume probing.
				continue
			}
			return true, fmt.Sprintf("%s 额度已用 %.0f%%（≥99%%），暂缓探针", w.label, pct)
		}
		// Without explicit reset time, trust snapshot only while within window age.
		if !updatedAt.IsZero() && now.Sub(updatedAt) <= w.maxAge {
			return true, fmt.Sprintf("%s 额度已用 %.0f%%（≥99%%），暂缓探针", w.label, pct)
		}
	}
	return false, ""
}

func parseExtraFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(x, 64)
		return f, err == nil
	default:
		return 0, false
	}
}

func parseExtraTime(v any) time.Time {
	switch x := v.(type) {
	case string:
		if t, err := time.Parse(time.RFC3339Nano, x); err == nil {
			return t
		}
		if t, err := time.Parse(time.RFC3339, x); err == nil {
			return t
		}
		if sec, err := strconv.ParseInt(x, 10, 64); err == nil && sec > 0 {
			return time.Unix(sec, 0).UTC()
		}
	case float64:
		if x > 0 {
			return time.Unix(int64(x), 0).UTC()
		}
	case int64:
		if x > 0 {
			return time.Unix(x, 0).UTC()
		}
	}
	return time.Time{}
}

// Called with s.mu held by the planner.
func (s *Service) dispatchProbeAction(a Account, kind string) func() {
	s.dispatch.probing[a.ID] = true
	if kind == "fast" {
		s.dispatch.lastProbe[a.ID] = time.Now()
	}
	return func() { s.dispatchProbe(a.ID, kind) }
}

func (s *Service) dispatchProbe(id int64, kind string) {
	d := s.dispatch
	slot := d.slow
	if kind == "fast" {
		slot = d.fast
	}
	slot <- struct{}{}
	defer func() {
		<-slot
		s.mu.Lock()
		delete(d.probing, id)
		if kind == "fast" {
			d.lastProbe[id] = time.Now()
		}
		s.mu.Unlock()
	}()
	if !s.acquireAccount(context.Background(), id) {
		return
	}
	defer s.releaseAccount(id)
	s.mu.Lock()
	c, host := s.config, s.host
	cfg := c.Dispatch
	a, found := s.currentAccountLocked(id)
	retry := func(reason string) {
		if e := d.entries[id]; e != nil && kind != "fast" {
			e.NextCheck = time.Now().Add(30 * time.Second)
			if reason != "" && e.Reason != "503" {
				e.Reason = reason
			}
		}
		if kind == "fast" && reason != "" {
			delete(d.chain, id)
		}
	}
	if cfg == nil || !cfg.Enabled || !found || host == nil {
		s.mu.Unlock()
		return
	}
	code, managed, auto := s.dispatchManagedLocked(a)
	if !managed || !auto || kind == "fast" && (code != channelNormal || d.action503(id, cfg) != "retest_clear" || !d.chain[id] || !(cfg.CountOther503 || cfg.CountOverloaded503)) || kind == "review" && code != channelReview || kind == "cooldown" && code != channelDown {
		s.mu.Unlock()
		return
	}
	if a.quotaExhausted {
		retry(a.quotaExhaustedMsg)
		s.mu.Unlock()
		return
	}
	if !a.probeAllowed {
		retry("账号限流或已过期，暂缓自动检测")
		s.mu.Unlock()
		return
	}
	ids := []string{cfg.ProbeQuestion}
	if kind == "cooldown" || kind == "review" {
		ids = nil
		for _, t := range c.QuestionBank {
			if t.Enabled && t.Judge == judgeVerdict {
				ids = append(ids, t.ID)
			}
		}
		// 503 observation retests use the rule's chosen question when set.
		if q := d.rule(id, cfg).ObsQuestion; kind == "review" && q != "" && d.observing503(id) {
			ids = []string{q}
		}
	}
	ac := c.accountConfig(a.ID, a.owners()...)
	var tests []TestCase
	for _, qid := range ids {
		t, ok := c.bankQuestion(qid)
		if !ok || !t.Enabled || ac.forTest(t).Model == "" || len(ids) == 0 {
			retry("自动调度题目不可用或策略未设置模型")
			s.mu.Unlock()
			return
		}
		tests = append(tests, t)
	}
	s.mu.Unlock()
	round := s.newDispatchRun(a.ID, "dispatch")
	defer round.finish()
	for i, test := range tests {
		if i > 0 {
			time.Sleep(time.Second)
		}
		if s.isStopped(id) {
			break
		}
		timeout := time.Duration(ac.forTest(test).TimeoutSeconds+15) * time.Second
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		r := s.probe(ctx, host, a, ac, test)
		cancel()
		s.recordDetection(context.Background(), host, a.ID, test.Name, "dispatch", r)
		round.add(test, r)
		// A verdict round stops at the first answer that is not correct.
		if r.Status == "limited" || kind != "fast" && r.Status != "pass" {
			break
		}
	}
}

// Called with s.mu held by the planner.
func (s *Service) dispatchMoveAction(a Account, from, to, reason string, carry int) func() {
	s.dispatch.moving[a.ID] = from
	return func() { s.dispatchMove(a.ID, from, to, reason, carry) }
}

func (s *Service) dispatchMove(id int64, from, to, reason string, carry int) {
	d := s.dispatch
	d.moveGate <- struct{}{}
	defer func() { <-d.moveGate }()
	s.mu.Lock()
	c, host := s.config, s.host
	s.mu.Unlock()
	cfg, rule := c.Dispatch, c.Naming
	statusMode := cfg != nil && cfg.Mode == modeStatus
	verb := "换组"
	if statusMode {
		verb = "改状态"
	}
	release := func(message string, retry bool) {
		s.mu.Lock()
		delete(d.moving, id)
		// Back off either way so a disagreeing official record is not re-read every tick.
		d.retryAt[id] = time.Now().Add(dispatchMoveRetry)
		if retry {
			d.moveError = fmt.Sprintf(cfg.say("账号 #%d 移入%s失败：%s", "账号 #%d 改为%s失败：%s"), id, channelNames[to], message)
			s.recordLocked(id, "move_failed", from, to, verb+"失败："+message)
		} else {
			delete(d.demote, id)
			delete(d.promote, id)
			d.notice = message
			if message != "" {
				s.recordLocked(id, "skip", from, to, message)
			}
		}
		s.mu.Unlock()
	}
	if cfg == nil || !cfg.Enabled || host == nil || rule == nil && !statusMode || !s.dispatchMoveStillDue(id, from, to, carry) {
		// Settings, a lock or newer results may have changed while this move waited.
		s.mu.Lock()
		delete(d.moving, id)
		s.mu.Unlock()
		return
	}
	ctx := context.Background()
	current, err := s.adminAccount(ctx, cfg.AdminKey, id)
	if err != nil {
		release(err.Error(), true)
		return
	}
	// A person changed the account meanwhile; the next directory refresh wins.
	// In status mode the status itself is re-checked under the lock below.
	customHealthy := c.healthyGroupsFor(id)
	stale := current.Status != "active"
	if !statusMode {
		code, ok := rule.channelCodeForAccount(current.GroupIDs, customHealthy)
		stale = stale || !ok || code != from
	}
	if stale {
		release(fmt.Sprintf("账号 #%d 分组或状态已变化，取消本次自动%s", id, verb), false)
		go s.refresh(context.Background())
		return
	}
	// Hold the directory gate so an in-flight refresh cannot republish old groups.
	s.refreshGate <- struct{}{}
	if !s.dispatchMoveStillDue(id, from, to, carry) {
		<-s.refreshGate
		release(verb+"条件已变化，取消本次自动"+verb, false)
		return
	}
	var name, note, switched, switchNote string
	if statusMode {
		s.mu.Lock()
		serving := d.rule(id, cfg).serving(to)
		s.mu.Unlock()
		if name, note, err = s.applyStatus(ctx, cfg.AdminKey, rule, current, to, serving); err == nil {
			s.mu.Lock()
			s.commitStatusLocked(id, to, name, serving)
			s.mu.Unlock()
			switched, switchNote = "\n调度开关："+switchText(serving), "，调度开关"+switchText(serving)
		}
	} else {
		name, note, err = s.applyGroupMove(ctx, cfg.AdminKey, rule, current, to, customHealthy)
	}
	<-s.refreshGate
	if err != nil {
		release(err.Error(), true)
		return
	}
	now := time.Now()
	s.mu.Lock()
	delete(d.moving, id)
	delete(d.demote, id)
	delete(d.promote, id)
	delete(d.retryAt, id)
	d.recent[id] = recentMove{to: to, at: now}
	observation503 := from == channelNormal && to == channelReview && carry == 0 && d.action503(id, cfg) == "to_wobble"
	if observation503 {
		reason = "503 → 微降智观察；" + reason
	} else {
		d.clearHits(id)
	}
	d.moveError = ""
	round := 0
	if prev := d.entries[id]; prev != nil {
		round = prev.Round
	}
	dr := d.rule(id, cfg)
	switch to {
	case channelNormal:
		delete(d.entries, id)
	case channelReview:
		e := &dispatchEntry{Phase: "review", Channel: to, Since: now, NextCheck: now.Add(time.Duration(dr.ReviewMinutes) * time.Minute), Reason: reason}
		if from == channelDown {
			e.PassStreak, e.Round = carry, max(round, 1)
			if dr.HoldRecovered {
				e.Reason = reason + "；按规则「" + dr.Name + "」停留在微降智，不再自动复查或" + cfg.say("换组", "改状态")
			}
		} else {
			e.FailStreak = carry
		}
		if observation503 {
			e.Reason = "503"
		}
		d.entries[id] = e
	case channelDown:
		until := now.Add(time.Duration(dr.cooldownDays(round+1)) * 24 * time.Hour)
		d.entries[id] = &dispatchEntry{Phase: "cooldown", Channel: to, Since: now, Until: until, NextCheck: until, Reason: reason, Round: round + 1, CoolFrom: now}
	}
	d.dirty = true
	d.notice = fmt.Sprintf("账号 #%d：%s", id, reason)
	s.recordLocked(id, "move", from, to, reason+switchNote+note)
	s.mu.Unlock()
	if observation503 {
		s.logDiag("info", "dispatch", fmt.Sprintf("账号 #%d：%s", id, reason), "")
	}
	entry := logEntry{Result{At: now.UTC(), Status: "moved", Message: reason + note,
		Answer: fmt.Sprintf("%s → %s\n名称：%s%s", channelNames[from], channelNames[to], name, switched)}, "自动调度", "dispatch"}
	if err := s.appendLog(ctx, host, id, entry); err != nil {
		s.mu.Lock()
		d.moveError = fmt.Sprintf("账号 #%d 已%s，但写入调度日志失败", id, verb)
		s.mu.Unlock()
	}
	if statusMode {
		go s.refresh(context.Background()) // read the switch's effect on availability
	}
}

// applyGroupMove (group mode) puts the account in the target channel: that
// channel's group and the groups it carries (or the account's bound healthy groups
// when moving to normal channel "0") replace the ones of the channel it leaves,
// its other groups stay, and it is renamed in the same update.
func (s *Service) applyGroupMove(ctx context.Context, key string, rule *NamingRule, current adminAccount, to string, customHealthy []int64) (name, note string, err error) {
	groups := rule.channelGroupsForAccount(current.GroupIDs, to, customHealthy)
	body := map[string]any{"group_ids": groups}
	if want, nameErr := rule.generate(to, current.plan(), current.email(), current.Name); nameErr != nil {
		note = "；" + nameErr.Error()
	} else if want != current.Name {
		body["name"] = want
	}
	var updated adminAccount
	err = s.adminCall(ctx, key, http.MethodPut, "/admin/accounts/"+strconv.FormatInt(current.ID, 10), body, &updated)
	if err == nil && !sameIDs(updated.GroupIDs, groups) {
		err = fmt.Errorf("原版后台未确认新分组")
	}
	if err != nil {
		return "", "", err
	}
	s.mu.Lock()
	for i := range s.accounts {
		if s.accounts[i].ID == current.ID {
			s.accounts[i].GroupIDs = append([]int64{}, updated.GroupIDs...)
			s.accounts[i].Name = clip(updated.Name, 120)
		}
	}
	s.syncAccountTimersLocked(time.Now())
	s.mu.Unlock()
	return updated.Name, note, nil
}

// dispatchMoveStillDue re-checks the trigger after waiting for the move gate.
func (s *Service) dispatchMoveStillDue(id int64, from, to string, carry int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg, d := s.config.Dispatch, s.dispatch
	if cfg == nil || !cfg.Enabled || d.manual[id] || s.stops.held[id] != nil {
		return false
	}
	e := d.entries[id]
	if cfg.Mode == modeStatus && d.status[id] != from {
		return false // the administrator changed the status meanwhile
	}
	if from == channelNormal {
		normal := 0
		for _, a := range s.accounts {
			if code, ok := s.channelLocked(a); ok && code == channelNormal && !d.manual[a.ID] && s.stops.held[a.ID] == nil {
				normal++
			}
		}
		if normal-1 < cfg.MinNormal {
			return false
		}
		if carry == 0 && (d.action503(id, cfg) == "none" || time.Now().Before(d.breakerUntil)) {
			return false
		}
	}
	switch {
	case from == channelNormal && carry > 0:
		return d.demote[id] != ""
	case from == channelNormal:
		return len(d.recentHits(id, time.Now(), cfg)) >= d.threshold(id, cfg)
	case from == channelDown:
		return d.promote[id]
	case e != nil && d.holding(id, cfg):
		return false
	case to == channelNormal:
		return e != nil && e.PassStreak >= d.rule(id, cfg).PassRounds
	default:
		return e != nil && e.FailStreak >= d.rule(id, cfg).FailRounds
	}
}

func sameIDs(a, b []int64) bool {
	x, _ := normalizeIDs(a)
	y, _ := normalizeIDs(b)
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}

// setDispatchMode lets the administrator manage an account by hand or hand it
// back. Handed-back accounts are adopted afresh in their current channel.
func (s *Service) setDispatchMode(id int64, mode string) (*DispatchView, error) {
	if mode != "auto" && mode != "manual" {
		return nil, errors.New("调度方式无效")
	}
	s.mu.Lock()
	cfg, d, host := s.config.Dispatch, s.dispatch, s.host
	a, found := s.currentAccountLocked(id)
	switch {
	case cfg == nil || !cfg.Enabled:
		s.mu.Unlock()
		return nil, errors.New("自动调度未开启")
	case !d.loaded || host == nil:
		s.mu.Unlock()
		return nil, errors.New("自动调度状态尚未读取，请稍后重试")
	case !found:
		s.mu.Unlock()
		return nil, errors.New("账号不在检测目录中")
	case d.moving[id] != "":
		s.mu.Unlock()
		return nil, errors.New("该账号正在自动处理，请稍后再试")
	}
	if _, ok := s.channelLocked(a); !ok {
		s.mu.Unlock()
		if cfg.Mode == modeStatus {
			return nil, errors.New("账号状态尚未读取，请稍后重试")
		}
		return nil, errors.New("账号需只属于 0、1、2 命名通道中的一个")
	}
	delete(d.demote, id)
	delete(d.promote, id)
	d.clearHits(id)
	// Either way the account starts afresh; the planner adopts automatic ones.
	delete(d.entries, id)
	if mode == "manual" {
		d.manual[id] = true
		text := "改为手动管理：不再自动测试或换组"
		if cfg.Mode == modeStatus {
			text = "改为手动管理：不再定时检测、自动复查或改状态"
		}
		s.recordLocked(id, "mode", "", "", text)
	} else {
		delete(d.manual, id)
		s.recordLocked(id, "mode", "", "", "交给自动调度")
	}
	d.dirty = true
	// Status mode: manual accounts have no scheduled checks.
	s.syncAccountTimersLocked(time.Now())
	s.mu.Unlock()
	if err := s.dispatchSave(host); err != nil {
		return nil, errors.New("保存失败，请重试")
	}
	s.saveDispatchEvents(host)
	s.mu.Lock()
	defer s.mu.Unlock()
	a, _ = s.currentAccountLocked(id)
	return s.dispatchViewLocked(a, time.Now()), nil
}
