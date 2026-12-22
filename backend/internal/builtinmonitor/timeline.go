package builtinmonitor

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
)

// Status timeline: how long each account stayed normal or degraded, judged by
// per-run verdicts (wobble counts as normal) and counted retest 503s.
// Raw rounds are stored run-length encoded, so segments can be
// rebuilt for any switching threshold and the threshold only affects display.
const (
	timelineNamespace   = "timeline"
	timeline503         = "retest_503" // timeline only, never exported as a verdict
	timelineKeepRuns    = 400
	timelineRowSegments = 4
	timelineDegrade     = 2
	timelineRecover     = 1
	// Degraded segments shorter than this still count as「连续正常」.
	timelineStreakIgnoreHours = 2
)

type TimelineConfig struct {
	DegradeRounds int `json:"degrade_rounds"`
	RecoverRounds int `json:"recover_rounds"`
	// Nil keeps the default; 0 ignores no degraded segment.
	StreakIgnoreHours *int `json:"streak_ignore_hours,omitempty"`
	UpgradeDays       *int `json:"upgrade_days,omitempty"` // nil uses 9 days in the UI
	ExpiryDays        *int `json:"expiry_days,omitempty"`  // nil uses 7 days in the UI
}

func (c Config) timelineStreakIgnore() int {
	if c.Timeline == nil || c.Timeline.StreakIgnoreHours == nil {
		return timelineStreakIgnoreHours
	}
	return *c.Timeline.StreakIgnoreHours
}

func (c Config) timelineRules() (degrade, recover int) {
	if c.Timeline == nil {
		return timelineDegrade, timelineRecover
	}
	return c.Timeline.DegradeRounds, c.Timeline.RecoverRounds
}

func (c *Config) validateTimeline() error {
	t := c.Timeline
	if t == nil {
		return nil
	}
	if t.DegradeRounds < 1 || t.DegradeRounds > 20 || t.RecoverRounds < 1 || t.RecoverRounds > 20 {
		return errors.New("状态时间线的切换轮数须为 1–20")
	}
	if days := t.ExpiryDays; days != nil && (*days < 1 || *days > 3650) {
		return errors.New("快到期提醒天数须为 1–3650")
	}
	if days := t.UpgradeDays; days != nil && (*days < 1 || *days > 3650) {
		return errors.New("可升级所需连续正常天数须为 1–3650")
	}
	if h := t.StreakIgnoreHours; h != nil && (*h < 0 || *h > 168) {
		return errors.New("连续正常忽略的降智时长须为 0–168 小时")
	}
	return nil
}

// timelineRun is a stretch of consecutive rounds with the same state.
type timelineRun struct {
	State       string    `json:"state"` // normal or degraded
	Start       time.Time `json:"start"`
	Last        time.Time `json:"last"`
	Rounds      int       `json:"rounds"`
	Wobble      int       `json:"wobble,omitempty"`
	Failures503 int       `json:"failures_503,omitempty"`
	// Seed marks runs rebuilt from rounds recorded before the timeline existed.
	Seed bool `json:"seed,omitempty"`
}

type TimelineSegment struct {
	State string     `json:"state"`
	Start time.Time  `json:"start"`
	End   *time.Time `json:"end,omitempty"` // nil for the current segment
	Last  time.Time  `json:"last"`          // last round counted in this segment
	// Rounds of this state; Blips are opposite rounds below the threshold.
	Rounds      int `json:"rounds"`
	Blips       int `json:"blips,omitempty"`
	Wobble      int `json:"wobble,omitempty"`
	Failures503 int `json:"failures_503,omitempty"` // in degraded rounds or in blips of a normal segment
}

type TimelinePending struct {
	State       string    `json:"state"`
	Rounds      int       `json:"rounds"`
	Need        int       `json:"need"`
	Failures503 int       `json:"failures_503,omitempty"`
	Since       time.Time `json:"since"`
}

// TimelineStreak is how long the account has stayed normal, counting degraded
// segments shorter than the ignore threshold as normal.
type TimelineStreak struct {
	Since       time.Time `json:"since"`
	FromStart   bool      `json:"from_start,omitempty"` // normal since the first kept round
	Ignored     int       `json:"ignored,omitempty"`    // short degraded segments inside
	IgnoredMs   int64     `json:"ignored_ms,omitempty"`
	Failures503 int       `json:"failures_503,omitempty"`
}

type TimelineView struct {
	Events        []DispatchEvent   `json:"events,omitempty"`
	Segments      []TimelineSegment `json:"segments"` // newest first
	Count         int               `json:"count"`    // all segments, even when Segments is cut
	Pending       *TimelinePending  `json:"pending,omitempty"`
	Since         time.Time         `json:"since"` // first recorded round
	Seeded        bool              `json:"seeded,omitempty"`
	DegradeRounds int               `json:"degrade_rounds"`
	RecoverRounds int               `json:"recover_rounds"`
	// Streak is nil while the current degraded segment is at least the threshold.
	Streak            *TimelineStreak `json:"streak,omitempty"`
	StreakIgnoreHours int             `json:"streak_ignore_hours"`
}

// timelineStreak walks segments (oldest first) back from now and stops at the
// first degraded segment lasting at least ignore. Pending rounds are ignored.
func timelineStreak(segments []TimelineSegment, ignore time.Duration, now time.Time) *TimelineStreak {
	var streak *TimelineStreak
	for i := len(segments) - 1; i >= 0; i-- {
		s := segments[i]
		if s.State == "degraded" {
			end := now
			if s.End != nil {
				end = *s.End
			}
			d := end.Sub(s.Start)
			if d >= ignore {
				return streak
			}
			if streak == nil {
				streak = &TimelineStreak{}
			}
			streak.Ignored++
			streak.IgnoredMs += d.Milliseconds()
		} else if streak == nil {
			streak = &TimelineStreak{}
		}
		streak.Failures503 += s.Failures503
		streak.Since = s.Start
	}
	if streak != nil {
		streak.FromStart = true
	}
	return streak
}

func roundState(result string) string {
	if result == "degraded" || result == timeline503 {
		return "degraded"
	}
	return "normal"
}

func appendTimelineRun(runs []timelineRun, at time.Time, result string, seed bool) []timelineRun {
	state := roundState(result)
	wobble, failures503 := 0, 0
	switch result {
	case "wobble":
		wobble = 1
	case timeline503:
		failures503 = 1
	}
	if n := len(runs); n > 0 && runs[n-1].State == state {
		last := &runs[n-1]
		last.Rounds++
		last.Wobble += wobble
		last.Failures503 += failures503
		if at.After(last.Last) {
			last.Last = at
		}
		return runs
	}
	runs = append(runs, timelineRun{State: state, Start: at, Last: at, Rounds: 1, Wobble: wobble, Failures503: failures503, Seed: seed})
	if len(runs) > timelineKeepRuns {
		runs = runs[len(runs)-timelineKeepRuns:]
	}
	return runs
}

// buildTimeline turns runs into segments (oldest first). A run switches the
// segment only when it reaches the threshold for its state; shorter runs stay
// inside the current segment as blips, except a trailing one, which is pending.
func buildTimeline(runs []timelineRun, degrade, recover int) ([]TimelineSegment, *TimelinePending) {
	need := func(state string) int {
		if state == "degraded" {
			return degrade
		}
		return recover
	}
	first := -1
	for i, r := range runs {
		if r.Rounds >= need(r.State) {
			first = i
			break
		}
	}
	if first < 0 {
		if len(runs) == 0 {
			return nil, nil
		}
		r := runs[len(runs)-1]
		return nil, &TimelinePending{State: r.State, Rounds: r.Rounds, Need: need(r.State), Since: r.Start, Failures503: r.Failures503}
	}
	// Rounds before the first confirmed run belong to it; the record starts at the first round.
	cur := TimelineSegment{State: runs[first].State, Start: runs[0].Start}
	for _, r := range runs[:first+1] {
		cur.Failures503 += r.Failures503
		if r.State == cur.State {
			cur.Rounds += r.Rounds
			cur.Wobble += r.Wobble
		} else {
			cur.Blips += r.Rounds
		}
		cur.Last = r.Last
	}
	segments := []TimelineSegment{}
	var pending *TimelinePending
	for i := first + 1; i < len(runs); i++ {
		r := runs[i]
		switch {
		case r.State == cur.State:
			cur.Failures503 += r.Failures503
			cur.Rounds += r.Rounds
			cur.Wobble += r.Wobble
			cur.Last = r.Last
		case r.Rounds >= need(r.State):
			end := r.Start
			cur.End = &end
			segments = append(segments, cur)
			cur = TimelineSegment{State: r.State, Start: r.Start, Last: r.Last, Rounds: r.Rounds, Wobble: r.Wobble, Failures503: r.Failures503}
		case i == len(runs)-1:
			pending = &TimelinePending{State: r.State, Rounds: r.Rounds, Need: need(r.State), Since: r.Start, Failures503: r.Failures503}
			cur.Last = r.Last
		default:
			cur.Failures503 += r.Failures503
			cur.Blips += r.Rounds
			cur.Last = r.Last
		}
	}
	return append(segments, cur), pending
}

// timelineViewLocked returns nil for accounts without any recorded round.
func (s *Service) timelineViewLocked(id int64, limit int) *TimelineView {
	runs := s.timelines[id]
	events := []DispatchEvent{}
	if limit <= 0 {
		for _, e := range s.dispatch.events {
			if e.AccountID == id && e.Kind == "move" && strings.HasPrefix(e.Text, "503 → 微降智观察") {
				events = append(events, e)
			}
		}
	}
	if len(runs) == 0 && len(events) == 0 {
		return nil
	}
	degrade, recover := s.config.timelineRules()
	segments, pending := buildTimeline(runs, degrade, recover)
	ignore := s.config.timelineStreakIgnore()
	view := &TimelineView{Segments: []TimelineSegment{}, Count: len(segments), Pending: pending, Events: events, DegradeRounds: degrade, RecoverRounds: recover,
		Streak: timelineStreak(segments, time.Duration(ignore)*time.Hour, time.Now()), StreakIgnoreHours: ignore}
	if len(runs) > 0 {
		view.Since, view.Seeded = runs[0].Start, runs[0].Seed
	}
	for i := len(segments) - 1; i >= 0 && (limit <= 0 || len(view.Segments) < limit); i-- {
		view.Segments = append(view.Segments, segments[i])
	}
	return view
}

// A 503 has no answer to sync. Write only the timeline, serialized with
// ordinary verdicts so concurrent writes cannot undo a newer round.
func (s *Service) recordTimeline503(id int64) {
	s.roundsMu.Lock()
	defer s.roundsMu.Unlock()
	s.mu.Lock()
	data := s.appendTimelineLocked(id, time.Now().UTC(), timeline503)
	host := s.host
	s.mu.Unlock()
	if data == nil {
		s.logDiag("warn", "timeline", "账号 #"+strconv.FormatInt(id, 10)+" 的状态时间线未加载，本轮 503 仅计入调度", "")
		return
	}
	s.persistTimeline(host, id, data)
}

// appendTimelineLocked records one round; callers hold roundsMu and s.mu.
// It returns the data to persist, or nil while the account is not loaded yet
// (loadTimeline can catch up ordinary verdicts from the stored rounds).
func (s *Service) appendTimelineLocked(id int64, at time.Time, result string) []byte {
	runs, loaded := s.timelines[id]
	if !loaded {
		return nil
	}
	runs = appendTimelineRun(append([]timelineRun{}, runs...), at, result, false)
	s.timelines[id] = runs
	data, _ := json.Marshal(runs)
	return data
}

func (s *Service) persistTimeline(host pluginv1.HostServiceClient, id int64, data []byte) {
	if host == nil || data == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := host.KVSet(ctx, &pluginv1.KVSetRequest{Namespace: timelineNamespace, Key: strconv.FormatInt(id, 10), Value: data}); err != nil {
		s.logDiag("warn", "timeline", "保存账号 #"+strconv.FormatInt(id, 10)+" 的状态时间线失败（内存中仍保留）", err.Error())
	}
}

// loadTimeline reads the stored runs once per account and appends rounds that
// are newer than the stored record. Accounts without a timeline (upgrades) are
// seeded from their kept rounds, or from verdict answers in the history.
func (s *Service) loadTimeline(ctx context.Context, host pluginv1.HostServiceClient, id int64, groupIDs []int64) {
	s.mu.Lock()
	_, loaded := s.timelines[id]
	s.mu.Unlock()
	if loaded {
		return
	}
	v, err := host.KVGet(ctx, &pluginv1.KVGetRequest{Namespace: timelineNamespace, Key: strconv.FormatInt(id, 10)})
	if err != nil {
		return // retried on the next refresh
	}
	runs := []timelineRun{}
	if v.GetFound() && json.Unmarshal(v.Value, &runs) != nil {
		s.logDiag("warn", "timeline", "账号 #"+strconv.FormatInt(id, 10)+" 的状态时间线数据损坏，已从保留的检测轮次重建", "")
		runs = []timelineRun{}
	}
	s.roundsMu.Lock()
	defer s.roundsMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.timelines[id]; exists {
		return
	}
	var after time.Time
	if n := len(runs); n > 0 {
		after = runs[n-1].Last
	}
	rounds := s.rounds[id]
	if len(rounds) == 0 {
		rounds = s.legacyRoundsLocked(Account{ID: id, GroupIDs: groupIDs})
	}
	for _, r := range rounds {
		if r.At.After(after) {
			runs = appendTimelineRun(runs, r.At, r.Result, true)
		}
	}
	s.timelines[id] = runs
}

// fullTimeline serves GET api/timeline/<id> for the timeline dialog.
func (s *Service) fullTimeline(id int64) (*TimelineView, bool) {
	s.mu.Lock()
	host, loaded := s.host, s.dispatch.eventsLoaded
	s.mu.Unlock()
	if host != nil && !loaded {
		s.loadDispatchEvents(host)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.currentAccountLocked(id); !ok {
		return nil, false
	}
	return s.timelineViewLocked(id, 0), true
}
