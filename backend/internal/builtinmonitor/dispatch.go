package builtinmonitor

import (
	"fmt"
	"strings"
	"time"
)

// Channel codes follow the naming rule: 0 normal, 1 mild degradation, 2 degraded.
const dispatchPanicPause = 10 * time.Minute

const (
	channelNormal = "0"
	channelReview = "1"
	channelDown   = "2"
)

const (
	dispatchPollEvery  = 10 * time.Second
	dispatchPlansEvery = 5 * time.Minute
	dispatchTripWindow = 5 * time.Minute
	dispatchBreakerFor = 10 * time.Minute
	dispatchMoveRetry  = time.Minute
	dispatchFastSlots  = 2
	dispatchSlowSlots  = 3
)

// dispatchEntry is persisted for automatic accounts in review or cooldown.
// Normal-channel accounts have no entry; manual accounts are listed separately.

type dispatchEntry struct {
	Phase      string    `json:"phase"`
	Channel    string    `json:"channel"`
	Since      time.Time `json:"since"`
	PassStreak int       `json:"pass_streak"`
	FailStreak int       `json:"fail_streak"`
	Pending503 bool      `json:"pending_503,omitempty"` // first verdict 503, not counted yet
	Counted503 int       `json:"counted_503,omitempty"` // failures in the ongoing 503 streak, excluding the first round
	NextCheck  time.Time `json:"next_check"`
	Until      time.Time `json:"until,omitempty"`
	Reason     string    `json:"reason"`
	// Round counts cooldowns since the account left the normal channel; a review
	// entry carries it so a relapse continues with the shorter cooldown.
	Round int `json:"round,omitempty"`
	// CoolFrom is when the current cooldown round began. Phase "retest" means the
	// cooldown is over and Until stays fixed while retest rounds are counted.
	CoolFrom time.Time `json:"cool_from,omitempty"`
	// Held: the account stays in the mild channel by its rule (503 observation
	// passed with ObsPassTo "1"); results are recorded, nothing moves.
	Held bool `json:"held,omitempty"`
	// MissingSince keeps state while an account is briefly absent from the directory.
	MissingSince time.Time `json:"missing_since,omitempty"`
}

type recentMove struct {
	to string
	at time.Time
}

type dispatcher struct {
	loaded, dirty, saving, polling, planning bool
	locksMigrated                            bool
	eventsLoaded, eventsDirty                bool
	events                                   []DispatchEvent
	emails                                   map[int64]string
	entries                                  map[int64]*dispatchEntry
	manual                                   map[int64]bool // accounts the administrator manages by hand
	// Status mode: the kept channel code per account, and since when an
	// account with a status has been absent from the directory.
	status                                  map[int64]string
	statusGone                              map[int64]time.Time
	plansLoaded                             bool
	hits                                    map[int64][]hit503
	counts503                               map[int64]map[int64]*count503
	chain                                   map[int64]bool
	lastProbe                               map[int64]time.Time
	probing                                 map[int64]bool
	moving                                  map[int64]string // source channel of a pending move
	recent                                  map[int64]recentMove
	clearedAt                               map[int64]time.Time
	demote                                  map[int64]string
	promote                                 map[int64]bool
	retryAt                                 map[int64]time.Time
	seen                                    map[int64]time.Time
	trips                                   map[int64]time.Time
	plans                                   map[int64]string
	plansAt, pollAt, lastPoll, breakerUntil time.Time
	loadError, pollError, moveError, notice string
	pausedUntil                             time.Time
	breakerNote                             string
	fast, slow, moveGate                    chan struct{}
}

func newDispatcher() *dispatcher {
	return &dispatcher{counts503: map[int64]map[int64]*count503{}, entries: map[int64]*dispatchEntry{}, manual: map[int64]bool{}, status: map[int64]string{}, statusGone: map[int64]time.Time{}, hits: map[int64][]hit503{}, chain: map[int64]bool{}, lastProbe: map[int64]time.Time{},
		probing: map[int64]bool{}, moving: map[int64]string{}, recent: map[int64]recentMove{}, clearedAt: map[int64]time.Time{}, demote: map[int64]string{}, promote: map[int64]bool{}, retryAt: map[int64]time.Time{},
		seen: map[int64]time.Time{}, trips: map[int64]time.Time{}, plans: map[int64]string{}, emails: map[int64]string{},
		fast: make(chan struct{}, dispatchFastSlots), slow: make(chan struct{}, dispatchSlowSlots), moveGate: make(chan struct{}, 1)}
}

// DispatchStatus is the page-level summary in the health snapshot.
type DispatchStatus struct {
	Stops        map[int64]*statusStop `json:"stops,omitempty"`
	Watching     bool                  `json:"watching,omitempty"`
	Enabled      bool                  `json:"enabled"`
	Mode         string                `json:"mode,omitempty"`
	Error        string                `json:"error,omitempty"`
	Notice       string                `json:"notice,omitempty"`
	BreakerUntil *time.Time            `json:"breaker_until,omitempty"`
	LastPoll     *time.Time            `json:"last_poll,omitempty"`
	Review       int                   `json:"review"`
	Cooldown     int                   `json:"cooldown"`
	Manual       int                   `json:"manual"`
}

// DispatchView is the per-account state shown in the account table.
type DispatchView struct {
	Phase              string     `json:"phase"` // normal, review or cooldown (from the channel)
	Mode               string     `json:"mode"`  // auto or manual
	Expired            bool       `json:"expired,omitempty"`
	PassStreak         int        `json:"pass_streak,omitempty"`
	FailStreak         int        `json:"fail_streak,omitempty"`
	Pending503         bool       `json:"pending_503,omitempty"`
	Counted503         int        `json:"counted_503,omitempty"`
	NeedPass           int        `json:"need_pass,omitempty"`
	NeedFail           int        `json:"need_fail,omitempty"`
	Until              *time.Time `json:"until,omitempty"`
	CooldownRound      int        `json:"cooldown_round,omitempty"`
	CooldownDays       int        `json:"cooldown_days,omitempty"`
	CooldownBasis      string     `json:"cooldown_basis,omitempty"`
	AutoRetest         bool       `json:"auto_retest,omitempty"`
	Reason             string     `json:"reason,omitempty"`
	Rule               string     `json:"rule,omitempty"`
	Hold               bool       `json:"hold,omitempty"`
	Held               bool       `json:"held,omitempty"`
	Obs503Fail         bool       `json:"obs_503_fail,omitempty"`
	Since              *time.Time `json:"since,omitempty"`
	Action503          string     `json:"action_503,omitempty"`
	To503              string     `json:"to_503,omitempty"`
	Hits               int        `json:"hits,omitempty"`
	Other503           int        `json:"other_503,omitempty"`
	Overloaded503      int        `json:"overloaded_503,omitempty"`
	WindowSeconds      int        `json:"window_seconds"`
	CountOther503      bool       `json:"count_other_503"`
	CountOverloaded503 bool       `json:"count_overloaded_503"`
	Threshold          int        `json:"threshold,omitempty"`
	Busy               bool       `json:"busy,omitempty"`
}

func timeRef(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// dispatchManagedLocked reports the account's channel and whether the engine acts on it.
func (s *Service) dispatchManagedLocked(a Account) (string, bool, bool) {
	code, ok := s.channelLocked(a)
	if !ok {
		return "", false, false
	}
	d := s.dispatch
	if d.manual[a.ID] || s.stops.held[a.ID] != nil {
		return code, true, false
	}
	// Every account with a channel is automatic unless set to manual.
	return code, true, true
}

// dispatchViewLocked returns nil for accounts without a channel: outside the
// three naming channels, or (status mode) not yet given a status.
func (s *Service) dispatchViewLocked(a Account, now time.Time) *DispatchView {
	cfg := s.config.Dispatch
	if cfg == nil || !cfg.Enabled {
		return nil
	}
	code, ok, auto := s.dispatchManagedLocked(a)
	if !ok {
		return nil
	}
	d := s.dispatch
	view := &DispatchView{Phase: map[string]string{channelNormal: "normal", channelReview: "review", channelDown: "cooldown"}[code], Mode: "manual",
		Hits: len(d.recentHits(a.ID, now, cfg)), Threshold: d.threshold(a.ID, cfg), Busy: d.probing[a.ID] || d.moving[a.ID] != ""}
	view.Other503, view.Overloaded503 = d.recentCounts(a.ID, now, cfg.WindowSeconds)
	view.WindowSeconds, view.CountOther503, view.CountOverloaded503 = cfg.WindowSeconds, cfg.CountOther503, cfg.CountOverloaded503
	if !auto {
		return view
	}
	view.Mode = "auto"
	rule := d.rule(a.ID, cfg)
	view.Action503, view.Rule, view.To503 = rule.Action503, rule.Name, rule.To503
	view.Obs503Fail = rule.Obs503Fail
	if e := d.entries[a.ID]; e != nil && code != channelNormal {
		view.PassStreak, view.FailStreak = e.PassStreak, e.FailStreak
		if e.Channel == code && d.countsRetest503(a.ID, cfg, now) {
			view.Pending503, view.Counted503 = e.Pending503, e.Counted503
		}
		view.NeedPass, view.NeedFail = rule.PassRounds, rule.FailRounds
		view.Reason = e.Reason
		view.Since = timeRef(e.Since)
		if code == channelReview && d.holding(a.ID, cfg) {
			view.Hold, view.PassStreak, view.FailStreak, view.NeedPass, view.NeedFail = true, 0, 0, 0, 0
			view.Held = e.Held
		}
		if code == channelDown {
			view.Until = timeRef(e.Until)
			view.Expired = e.Phase == "retest" || !now.Before(e.Until)
			view.NeedPass, view.NeedFail = rule.RetestPassRounds, 0
			view.CooldownRound, view.CooldownDays = max(e.Round, 1), rule.cooldownDays(e.Round)
			view.CooldownBasis, view.AutoRetest = rule.CooldownBasis, rule.AutoRetest
		}
	}
	if reason := d.demote[a.ID]; reason != "" {
		view.Reason = reason
	}
	return view
}

func (s *Service) dispatchStatusLocked(now time.Time) *DispatchStatus {
	cfg := s.config.Dispatch
	status := &DispatchStatus{Stops: s.stops.held, Watching: cfg != nil && len(cfg.StopCodes) > 0, Error: s.stops.problem()}
	if cfg == nil || !cfg.Enabled {
		if !status.Watching && len(status.Stops) == 0 && status.Error == "" {
			return nil
		}
		return status
	}
	d := s.dispatch
	status.Enabled, status.Mode, status.Notice, status.LastPoll = true, cfg.Mode, d.notice, timeRef(d.lastPoll)
	for _, message := range []string{d.loadError, d.pollError, d.moveError} {
		if message != "" && status.Error == "" {
			status.Error = message
			break
		}
	}
	if now.Before(d.breakerUntil) {
		status.BreakerUntil = timeRef(d.breakerUntil)
		status.Notice = d.breakerNote
	}
	for _, a := range s.accounts {
		code, ok, auto := s.dispatchManagedLocked(a)
		switch {
		case !ok || s.stops.held[a.ID] != nil:
		case !auto:
			status.Manual++
		case code == channelReview:
			status.Review++
		case code == channelDown:
			status.Cooldown++
		}
	}
	return status
}

// cooldownUntil: the cooldown ends a fixed number of days after the round began,
// or after the account's latest business use when that is later and chosen.
func cooldownUntil(a Account, e *dispatchEntry, rule *DispatchRule) time.Time {
	from := e.CoolFrom
	if rule.CooldownBasis == basisLastUsed && a.LastUsedAt != nil && a.LastUsedAt.After(from) {
		from = *a.LastUsedAt
	}
	return from.Add(time.Duration(rule.cooldownDays(e.Round)) * 24 * time.Hour)
}

// rule returns the dispatch rule assigned to the account's plan.
func (d *dispatcher) rule(id int64, cfg *DispatchConfig) *DispatchRule {
	return cfg.ruleFor(d.plans[id])
}

func (d *dispatcher) action503(id int64, cfg *DispatchConfig) string {
	return d.rule(id, cfg).Action503
}

// holding: the account reached the mild channel by passing its post-cooldown
// retest (Round > 0) and its rule keeps such accounts where they are.
func (d *dispatcher) holding(id int64, cfg *DispatchConfig) bool {
	e := d.entries[id]
	return e != nil && e.Channel == channelReview && (e.Held || e.Round > 0 && d.rule(id, cfg).HoldRecovered)
}

func (d *dispatcher) observing503(id int64) bool {
	e := d.entries[id]
	return e != nil && e.Channel == channelReview && e.Reason == "503"
}

// Only active retests count consecutive 503s. The short traffic window has a different
// lifetime and can contain both business errors and multiple hits per run.
func (d *dispatcher) countsRetest503(id int64, cfg *DispatchConfig, at time.Time) bool {
	e := d.entries[id]
	if e == nil || at.Before(e.Since) {
		return false
	}
	switch e.Channel {
	case channelReview:
		return !d.holding(id, cfg) && (!d.observing503(id) || d.rule(id, cfg).Obs503Fail)
	case channelDown:
		return !at.Before(e.Until)
	}
	return false
}

func (d *dispatcher) threshold(id int64, cfg *DispatchConfig) int {
	return d.rule(id, cfg).Threshold503
}

func (d *dispatcher) recentHits(id int64, now time.Time, cfg *DispatchConfig) []hit503 {
	cutoff := now.Add(-time.Duration(cfg.WindowSeconds) * time.Second)
	hits := d.hits[id][:0:0]
	for _, hit := range d.hits[id] {
		if hit.At.After(cutoff) && cfg.counts503(hit.Kind) {
			hits = append(hits, hit)
		}
	}
	return hits
}

func (d *dispatcher) addHit(id int64, at time.Time, kinds ...string) {
	kind := "other"
	if len(kinds) > 0 && kinds[0] == "overloaded" {
		kind = "overloaded"
	}
	// 503s that happened before a normal probe reply were already answered.
	if !at.After(d.clearedAt[id]) {
		return
	}
	d.hits[id] = append(d.hits[id], hit503{At: at, Kind: kind})
	if len(d.hits[id]) > 100 {
		d.hits[id] = d.hits[id][len(d.hits[id])-100:]
	}
	d.chain[id] = true
}

func (d *dispatcher) clearHits(id int64) {
	d.clearedAt[id] = time.Now()
	delete(d.hits, id)
	delete(d.chain, id)
}

const poolSource = "pool"

var sourceNames = map[string]string{"scheduled": "定时检测", "intelligence": "手动检测", "dispatch": "自动复测", poolSource: "号池检测"}

// dispatchRun groups one account's check run. 503 signals are handled per
// answer; degradation is decided once per run from all verdict questions in it,
// so testing one or several verdict questions counts as a single round.
type dispatchRun struct {
	s       *Service
	id      int64
	source  string
	tests   []TestCase
	result  []Result
	started time.Time
	invalid bool
	got503  bool // a verdict question got HTTP 503
	wobble  bool // an observe-only question was answered wrong
}

func (s *Service) newDispatchRun(id int64, source string) *dispatchRun {
	if id < 0 && source != "connection" {
		source = poolSource
	}
	return &dispatchRun{s: s, id: id, source: source, started: time.Now()}
}

func (run *dispatchRun) add(test TestCase, r Result) {
	if run.id > 0 {
		run.s.supplierFundsSeen(run.id, r)
	}
	if run.source != poolSource {
		run.s.dispatchObserve(run.id, test, r, run.source)
	}
	if r.Status == "timeout" || r.Status == "error" && r.Message == httpMessage(503) {
		run.invalid = true
	}
	if test.Judge == judgeVerdict && r.Status == "error" && r.Message == httpMessage(503) {
		run.got503 = true
	}
	if test.Judge == judgeVerdict {
		run.tests = append(run.tests, test)
		run.result = append(run.result, r)
	} else if r.Status == "wrong" {
		run.wobble = true
	}
}

type roundOutcome int

const (
	roundVerdict roundOutcome = iota
	roundIgnored
	roundRetest503
)

func (run *dispatchRun) finish() {
	outcome := roundVerdict
	if run.source != poolSource {
		outcome = run.s.dispatchRound(run.id, run.tests, run.result, run.source, run.started, run.invalid, run.got503)
	}
	switch outcome {
	case roundVerdict:
		run.s.recordRound(run.id, run.source, run.tests, run.result, run.wobble)
	case roundRetest503:
		run.s.recordTimeline503(run.id)
	}
}

// dispatchObserve handles 503 counting and the 503 probe question.
func (s *Service) dispatchObserve(id int64, test TestCase, r Result, source string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg := s.config.Dispatch
	if cfg == nil || !cfg.Enabled || source == "connection" {
		return
	}
	d := s.dispatch
	a, found := s.currentAccountLocked(id)
	if !found {
		return
	}
	if _, managed, auto := s.dispatchManagedLocked(a); !managed || !auto {
		return
	}
	if r.Status == "error" && r.Message == httpMessage(503) {
		d.record503(id, time.Now(), r.Kind503, cfg)
	} else if test.ID == cfg.ProbeQuestion && d.action503(id, cfg) == "retest_clear" && !d.observing503(id) {
		// Any normal reply proves the account works again; other errors end the chain.
		if r.Status == "pass" || r.Status == "wrong" {
			d.clearHits(id)
		} else {
			delete(d.chain, id)
		}
	}
}

// dispatchRound: any verdict question wrong makes a failed round; a passed round
// needs every verdict question of the run answered correctly. Unanswered
// questions normally do not count. Starting with the second consecutive
// verdict 503, each such round advances dispatch and the timeline only.
func (s *Service) dispatchRound(id int64, tests []TestCase, results []Result, source string, started time.Time, invalid, got503 bool) roundOutcome {
	if len(tests) == 0 || source == "connection" {
		return roundVerdict
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg, d := s.config.Dispatch, s.dispatch
	if cfg == nil || !cfg.Enabled {
		return roundVerdict
	}
	rule := d.rule(id, cfg)
	e := d.entries[id]
	observing := d.observing503(id)
	if observing && started.Before(e.Since) {
		return roundIgnored
	}
	var wrong, passed []string
	attempted := false
	for i, r := range results {
		attempted = attempted || r.Status != "skipped"
		switch r.Status {
		case "wrong":
			wrong = append(wrong, tests[i].Name)
		case "pass":
			passed = append(passed, tests[i].Name)
		}
	}
	a, ok := s.currentAccountLocked(id)
	if !ok {
		return roundVerdict
	}
	code, ok, auto := s.dispatchManagedLocked(a)
	if !ok || !auto {
		return roundVerdict
	}
	counted503 := false
	if e != nil && e.Channel == code && attempted && d.countsRetest503(id, cfg, started) {
		// A real wrong answer wins even when another question returned 503.
		if got503 && len(wrong) == 0 {
			if !e.Pending503 && e.Counted503 == 0 {
				e.Pending503, d.dirty = true, true
				s.recordLocked(id, "round", code, code, "判定题 503 进度 1/2，下一轮仍为 503 则计一轮降智（"+sourceNames[source]+"）")
				return roundIgnored
			}
			e.Pending503 = false
			e.Counted503++
			counted503 = true
		} else if e.Pending503 || e.Counted503 > 0 {
			e.Pending503, e.Counted503, d.dirty = false, 0, true
		}
	}
	if observing && invalid && !(got503 && rule.Obs503Fail) {
		return roundIgnored
	}
	failed := len(wrong) > 0 || counted503
	if !failed && len(passed) != len(tests) {
		return roundVerdict
	}
	now := time.Now()
	names := strings.Join(wrong, "、")
	switch {
	case code == channelNormal && !failed:
		delete(d.demote, id)
	case code == channelNormal && rule.VerdictTo == "none":
		delete(d.demote, id)
		s.recordLocked(id, "round", code, code, names+"答错（"+sourceNames[source]+"），规则「"+rule.Name+"」设为只记录")
	case code == channelNormal && rule.VerdictTo == channelDown:
		d.demote[id] = names + "答错（" + sourceNames[source] + "），" + cfg.say("移入降智冷却", "改为降智冷却")
	case code == channelNormal:
		d.demote[id] = names + "答错（" + sourceNames[source] + "），" + cfg.say("移入微降智复查", "改为微降智复查")
	case e == nil:
		// Not yet adopted by the planner; the next round counts.
	case code == channelReview && d.holding(id, cfg):
		// Recovered from cooldown and held: results are recorded, nothing moves.
	case code == channelReview:
		var detail string
		if failed {
			e.FailStreak++
			e.PassStreak = 0
			detail = fmt.Sprintf("连续 %d/%d 轮判定题答错（本轮：%s）", e.FailStreak, rule.FailRounds, names)
			if counted503 {
				reason := "判定题连续两轮 503"
				if e.Counted503 > 1 {
					reason = fmt.Sprintf("判定题连续第 %d 轮 503", e.Counted503+1)
				}
				detail = fmt.Sprintf("%s，计一轮降智（连续 %d/%d 轮）", reason, e.FailStreak, rule.FailRounds)
			}
		} else {
			e.PassStreak++
			e.FailStreak = 0
			detail = fmt.Sprintf("连续 %d/%d 轮判定题全部答对", e.PassStreak, rule.PassRounds)
		}
		if e.Reason != "503" {
			e.Reason = detail
		}
		d.dirty = true
		s.recordLocked(id, "round", code, code, detail+"（"+sourceNames[source]+"）")
	case code == channelDown && (e.Phase == "retest" || !now.Before(e.Until)):
		// After the cooldown, manual or automatic retest rounds decide the next
		// step: enough consecutive normal rounds move on to review, one wrong
		// round starts the next (shorter) cooldown.
		d.dirty = true
		if !failed {
			e.Phase = "retest"
			e.PassStreak++
			e.Reason = fmt.Sprintf("冷却期满复测连续 %d/%d 轮正常", e.PassStreak, rule.RetestPassRounds)
			if e.PassStreak >= rule.RetestPassRounds {
				d.promote[id] = true
			}
			s.recordLocked(id, "round", code, code, e.Reason+"（"+sourceNames[source]+"）")
		} else {
			delete(d.promote, id)
			e.Round = max(e.Round, 1) + 1
			days := rule.cooldownDays(e.Round)
			e.Phase, e.PassStreak, e.CoolFrom = "cooldown", 0, now
			e.Pending503, e.Counted503 = false, 0
			e.Until = now.Add(time.Duration(days) * 24 * time.Hour)
			e.NextCheck = e.Until
			e.Reason = fmt.Sprintf("冷却期满复测%s仍答错，再冷却 %d 天", names, days)
			if counted503 {
				e.Reason = fmt.Sprintf("冷却期满复测连续两轮 503，计一轮降智，再冷却 %d 天", days)
			}
			s.recordLocked(id, "cooldown", code, code, e.Reason+"（"+sourceNames[source]+"）")
		}
	}
	if counted503 {
		return roundRetest503
	}
	return roundVerdict
}
