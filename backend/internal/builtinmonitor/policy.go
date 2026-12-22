package builtinmonitor

import (
	"errors"
	"math/rand/v2"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Policy contains reusable execution settings; questions remain shared by ID.
type Policy struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Model           string   `json:"model"`
	Reasoning       string   `json:"reasoning"`
	IntervalMinutes int      `json:"interval_minutes"`
	JitterMinutes   int      `json:"jitter_minutes,omitempty"`
	TimeoutSeconds  int      `json:"timeout_seconds"`
	Scheduled       bool     `json:"scheduled"`
	QuestionIDs     []string `json:"question_ids"`
	AutoQuestionIDs []string `json:"auto_question_ids"`
}
type PolicyBinding struct {
	PolicyID string `json:"policy_id"`
	Schedule string `json:"schedule"` // inherit, on, off
	Priority int    `json:"priority"`
}

func (c Config) policy(id string) Policy {
	for _, p := range c.Policies {
		if p.ID == id {
			return p
		}
	}
	return Policy{}
}

// statusOwner passes an account's status (status mode) through the owner list
// that policy lookups already take: group IDs are positive, a status is a
// negative pseudo-ID. Account.owners builds the list.
func statusOwner(code string) (int64, bool) {
	switch code {
	case channelNormal:
		return -1, true
	case channelReview:
		return -2, true
	case channelDown:
		return -3, true
	}
	return 0, false
}

func ownerStatus(owner int64) (string, bool) {
	code, ok := map[int64]string{-1: channelNormal, -2: channelReview, -3: channelDown}[owner]
	return code, ok
}

// owners: what the account inherits a policy from. Its status, when the plugin
// keeps one, ranks above its groups.
func (a Account) owners() []int64 {
	owner, ok := statusOwner(a.Channel)
	if !ok {
		return a.GroupIDs
	}
	return append(append(make([]int64, 0, len(a.GroupIDs)+1), a.GroupIDs...), owner)
}

func (c Config) policyFor(id int64, groups ...int64) (Policy, bool, bool) {
	p := c.policy(c.DefaultPolicyID)
	if id < 0 {
		ch, ok := c.siteChannel(id)
		if !ok || ch.Policy == "off" {
			return p, false, false
		}
		p = c.policy(ch.Policy)
		return p, p.Scheduled, true
	}
	own, ok := c.supplierPolicy(id)
	if !ok {
		own, ok = c.AccountPolicies[strconv.FormatInt(id, 10)]
	}
	if ok {
		if own == "off" {
			return p, false, false
		}
		p = c.policy(own)
		return p, p.Scheduled, true
	}
	for _, g := range groups {
		code, isStatus := ownerStatus(g)
		own, ok := c.StatusPolicies[code]
		if !isStatus || !ok {
			continue
		}
		if own == "off" {
			return p, false, false
		}
		p = c.policy(own)
		return p, p.Scheduled, true
	}
	var gid int64
	var chosen PolicyBinding
	for _, g := range groups {
		b, ok := c.GroupPolicies[strconv.FormatInt(g, 10)]
		if ok && (gid == 0 || b.Priority < chosen.Priority || b.Priority == chosen.Priority && g < gid) {
			gid = g
			chosen = b
		}
	}
	if gid != 0 {
		if chosen.PolicyID == "off" {
			return p, false, false
		}
		p = c.policy(chosen.PolicyID)
		scheduled := p.Scheduled
		if chosen.Schedule == "on" {
			scheduled = true
		}
		if chosen.Schedule == "off" {
			scheduled = false
		}
		return p, scheduled, true
	}
	return p, c.AllAccounts && p.Scheduled, c.AllAccounts
}
func (c Config) policyQuestions(p Policy, ids []string) []TestCase {
	tests := c.questions(ids)
	for i := range tests {
		// Preserve explicit question models from older releases.
		if tests[i].Model == "" {
			tests[i].Model = p.Model
		}
		if tests[i].Reasoning == "" {
			tests[i].Reasoning = p.Reasoning
		}
		tests[i].ManualOnly = true
		for _, id := range p.AutoQuestionIDs {
			if tests[i].ID == id {
				tests[i].ManualOnly = false
			}
		}
	}
	return tests
}
func (c Config) accountConfig(id int64, groups ...int64) Config {
	if c.Policies != nil {
		p, _, _ := c.policyFor(id, groups...)
		c.Model = p.Model
		c.Reasoning = p.Reasoning
		c.TimeoutSeconds = p.TimeoutSeconds
		c.IntervalMinutes = p.IntervalMinutes
	}
	return c
}
func (c Config) scheduledPolicies() map[string]Policy {
	out := map[string]Policy{}
	add := func(p Policy, on bool) {
		if on && p.ID != "" {
			out[p.ID] = p
		}
	}
	if c.AllAccounts {
		p := c.policy(c.DefaultPolicyID)
		add(p, p.Scheduled)
	}
	for _, b := range c.GroupPolicies {
		p := c.policy(b.PolicyID)
		add(p, b.PolicyID != "off" && (b.Schedule == "on" || b.Schedule != "off" && p.Scheduled))
	}
	for _, id := range c.AccountPolicies {
		p := c.policy(id)
		add(p, id != "off" && p.Scheduled)
	}
	for _, ch := range c.SiteChannels {
		p := c.policy(ch.Policy)
		add(p, p.Scheduled)
	}
	for _, s := range c.Suppliers {
		for _, ch := range s.Channels {
			if p := c.policy(ch.Policy); !s.Paused && !ch.Legacy && ch.Account > 0 && ch.Policy != "" && ch.Policy != "off" {
				add(p, p.Scheduled)
			}
		}
	}
	for _, id := range c.StatusPolicies {
		p := c.policy(id)
		add(p, id != "off" && p.Scheduled)
	}
	return out
}
func (c *Config) validatePolicies() error {
	if len(c.Policies) < 1 || len(c.Policies) > 3001 {
		return errors.New("请保留 1–3001 个策略")
	}
	known := map[string]bool{}
	questions := map[string]bool{}
	for _, q := range c.QuestionBank {
		questions[q.ID] = true
	}
	for i := range c.Policies {
		p := &c.Policies[i]
		p.Name = strings.TrimSpace(p.Name)
		p.Model = strings.TrimSpace(p.Model)
		if !regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`).MatchString(p.ID) || p.ID == "off" || known[p.ID] {
			return errors.New("策略 ID 无效或重复")
		}
		known[p.ID] = true
		if p.Name == "" || len(p.Name) > 160 || len(p.Model) > 128 {
			return errors.New("策略名称或模型长度无效")
		}
		if p.IntervalMinutes < 1 || p.IntervalMinutes > 10080 || p.TimeoutSeconds < 10 || p.TimeoutSeconds > 600 {
			return errors.New("策略间隔须为 1–10080 分钟，超时须为 10–600 秒")
		}
		if p.JitterMinutes < 0 || p.JitterMinutes >= p.IntervalMinutes {
			return errors.New("随机抖动须为非负整数且小于检测间隔")
		}
		if p.Reasoning != "low" && p.Reasoning != "medium" && p.Reasoning != "high" && p.Reasoning != "xhigh" {
			return errors.New("策略推理强度无效")
		}
		if len(p.QuestionIDs) > 8 || len(p.AutoQuestionIDs) > 8 {
			return errors.New("每个策略最多 8 道题目")
		}
		seen := map[string]bool{}
		for _, id := range p.QuestionIDs {
			if !questions[id] || seen[id] {
				return errors.New("策略引用了不存在或重复的题目")
			}
			seen[id] = true
		}
		auto := map[string]bool{}
		for _, id := range p.AutoQuestionIDs {
			if !seen[id] || auto[id] {
				return errors.New("自动题目必须属于策略且不能重复")
			}
			auto[id] = true
		}
	}
	if !known[c.DefaultPolicyID] {
		return errors.New("默认策略不存在")
	}
	if len(c.GroupPolicies) > maxAccounts || len(c.AccountPolicies) > maxAccounts {
		return errors.New("策略分配超过 1000")
	}
	for id, b := range c.GroupPolicies {
		if !validOwner(id) || b.PolicyID != "off" && !known[b.PolicyID] || b.Priority < 1 || b.Priority > 100000 || b.Schedule != "inherit" && b.Schedule != "on" && b.Schedule != "off" {
			return errors.New("通道策略无效")
		}
	}
	for id, p := range c.AccountPolicies {
		if !validOwner(id) || p != "off" && !known[p] {
			return errors.New("账号策略无效")
		}
	}
	for code, p := range c.StatusPolicies {
		if code != channelNormal && code != channelReview && code != channelDown || p != "off" && !known[p] {
			return errors.New("状态策略无效")
		}
	}
	for _, p := range c.scheduledPolicies() {
		active := 0
		for _, t := range c.policyQuestions(p, p.AutoQuestionIDs) {
			if t.Enabled {
				active++
				if t.Model == "" {
					return errors.New("开启定时前请填写策略模型：" + p.Name)
				}
			}
		}
		if active == 0 {
			return errors.New("开启定时前请勾选自动测试题目：" + p.Name)
		}
	}
	c.Enabled = len(c.scheduledPolicies()) > 0
	return nil
}

// Each account samples its policy jitter when a deadline is created.
func (p Policy) nextDeadline(now time.Time) time.Time {
	interval := time.Duration(p.IntervalMinutes) * time.Minute
	spread := time.Duration(p.JitterMinutes) * time.Minute
	if spread > 0 {
		interval += time.Duration(rand.Int64N(int64(spread)*2+1)) - spread
	}
	return now.Add(interval)
}

// Directory refreshes preserve each account's sampled deadline until its timing changes.
type accountTimer struct {
	policyID         string
	interval, jitter int
	at               time.Time
}

func (t accountTimer) next(now time.Time) time.Time {
	return (Policy{IntervalMinutes: t.interval, JitterMinutes: t.jitter}).nextDeadline(now)
}
func (s *Service) syncAccountTimersLocked(now time.Time) {
	timers := make(map[int64]accountTimer)
	c := s.config
	for _, a := range s.monitoredLocked() {
		if !c.Enabled || !c.selected(a) || len(c.batchTestsFor(true, a.ID, a.owners()...)) == 0 || a.Supplier != nil && a.Supplier.Paused {
			continue
		}
		// Status mode: a manual account is tested only when the administrator asks.
		if s.stops.held[a.ID] != nil || c.statusMode() && s.dispatch.manual[a.ID] {
			continue
		}
		spec := accountTimer{interval: c.IntervalMinutes}
		if c.Policies != nil {
			p, _, _ := c.policyFor(a.ID, a.owners()...)
			spec.policyID = p.ID
			spec.interval = p.IntervalMinutes
			spec.jitter = p.JitterMinutes
		}
		old := s.accountTimers[a.ID]
		if old.policyID == spec.policyID && old.interval == spec.interval && old.jitter == spec.jitter {
			spec.at = old.at
		} else {
			spec.at = spec.next(now)
		}
		timers[a.ID] = spec
	}
	s.accountTimers = timers
	s.spaceTimersLocked(time.Time{})
}

// Randomize ties and separate neighboring deadlines. At higher account density,
// shorten the gap so the configured cadence remains achievable.
func (s *Service) spaceTimersLocked(previous time.Time) {
	ids := make([]int64, 0, len(s.accountTimers))
	var runsPerMinute float64
	for id, t := range s.accountTimers {
		ids = append(ids, id)
		runsPerMinute += 1 / float64(t.interval)
	}
	s.state.NextRun = time.Time{}
	if len(ids) == 0 {
		return
	}
	gap := min(time.Minute, time.Duration(float64(time.Minute)/(2*runsPerMinute)))
	rand.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
	sort.SliceStable(ids, func(i, j int) bool { return s.accountTimers[ids[i]].at.Before(s.accountTimers[ids[j]].at) })
	for _, id := range ids {
		timer := s.accountTimers[id]
		if !previous.IsZero() && timer.at.Before(previous.Add(gap)) {
			timer.at = previous.Add(gap + time.Duration(rand.Int64N(int64(2*gap)+1)))
			s.accountTimers[id] = timer
		}
		previous = timer.at
		if s.state.NextRun.IsZero() {
			s.state.NextRun = timer.at
		}
	}
}
