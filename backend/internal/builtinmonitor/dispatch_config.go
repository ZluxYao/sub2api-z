package builtinmonitor

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// DispatchConfig controls automatic channel moves. In group mode it reuses the
// naming channels 0/1/2 (normal, mild degradation, degraded) as the only group
// mapping, so there is one place to choose those three official groups. In
// status mode the same three codes are kept by the plugin per account and the
// official groups are never changed (see dispatch_status.go).
type DispatchConfig struct {
	Enabled            bool    `json:"enabled"`
	Mode               string  `json:"mode"`
	StopCodes          []int   `json:"stop_codes,omitempty"`
	AdminKey           string  `json:"admin_key,omitempty"`
	VerdictQuestion    string  `json:"verdict_question"`
	ProbeQuestion      string  `json:"probe_question"`
	CountOverloaded503 bool    `json:"count_overloaded_503"`
	CountOther503      bool    `json:"count_other_503"`
	WindowSeconds      int     `json:"window_seconds"`
	ProbeSeconds       int     `json:"probe_seconds"`
	BreakerPercent     int     `json:"breaker_percent"`
	MinNormal          int     `json:"min_normal"`
	LockedAccountIDs   []int64 `json:"locked_account_ids"`
	// Rules hold the per-plan parameters (503 threshold and action, review,
	// cooldown). DefaultRule applies unless PlanRules names a rule for the
	// account's plan tier (naming tier keys).
	Rules       []DispatchRule    `json:"rules"`
	DefaultRule string            `json:"default_rule"`
	PlanRules   map[string]string `json:"plan_rules,omitempty"`

	// Fields before v0.5.53. Read only to build Rules once, never written again.
	Plus503Action    string `json:"plus_503_action,omitempty"`
	Pro503Action     string `json:"pro_503_action,omitempty"`
	Go503Action      string `json:"go_503_action,omitempty"`
	Plus503          int    `json:"plus_503,omitempty"`
	Pro503           int    `json:"pro_503,omitempty"`
	Go503            int    `json:"go_503,omitempty"`
	ReviewMinutes    int    `json:"review_minutes,omitempty"`
	PassRounds       int    `json:"pass_rounds,omitempty"`
	FailRounds       int    `json:"fail_rounds,omitempty"`
	CooldownDays     int    `json:"cooldown_days,omitempty"`
	RecoolDays       int    `json:"recool_days,omitempty"`
	CooldownBasis    string `json:"cooldown_basis,omitempty"`
	AutoRetest       bool   `json:"auto_retest,omitempty"`
	RetestMinutes    int    `json:"retest_minutes,omitempty"`
	RetestPassRounds int    `json:"retest_pass_rounds,omitempty"`
}

// DispatchRule is one reusable set of move parameters.
type DispatchRule struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Threshold503     int    `json:"threshold_503"`
	Action503        string `json:"action_503"`
	ReviewMinutes    int    `json:"review_minutes"`
	PassRounds       int    `json:"pass_rounds"`
	FailRounds       int    `json:"fail_rounds"`
	CooldownDays     int    `json:"cooldown_days"`
	RecoolDays       int    `json:"recool_days"`
	CooldownBasis    string `json:"cooldown_basis"`
	AutoRetest       bool   `json:"auto_retest"`
	RetestMinutes    int    `json:"retest_minutes"`
	RetestPassRounds int    `json:"retest_pass_rounds"`
	// HoldRecovered: an account that reached the mild channel by passing its
	// post-cooldown retest stays there; no automatic review rounds or moves.
	HoldRecovered bool `json:"hold_recovered"`
	// Destinations (channel codes): wrong verdict in the normal channel ("1",
	// "2" or "none"), 503 threshold reached ("1" or "2"), and passing the
	// post-cooldown retest ("1" or "0").
	VerdictTo string `json:"verdict_to"`
	To503     string `json:"to_503"`
	RecoverTo string `json:"recover_to"`
	// 503 observation (503 threshold moved the account to the mild channel):
	// ObsQuestion is the verdict question used for its retests ("" = every
	// enabled verdict question), Obs503Fail enables the two-503 retest rule
	// during observation, ObsPassTo is where enough normal rounds lead ("0" back
	// to normal, "1" stay in the mild channel without further moves).
	ObsQuestion string `json:"obs_question"`
	Obs503Fail  bool   `json:"obs_503_fail"`
	ObsPassTo   string `json:"obs_pass_to"`
	// ReviewServing (status mode): mildly degraded accounts keep their
	// scheduling switch on. Off by default, like a mild group that is not sold.
	ReviewServing bool `json:"review_serving"`
}

func defaultRule() DispatchRule {
	return DispatchRule{ID: "default", Name: "默认", Threshold503: 3, Action503: "to_wobble", ReviewMinutes: 3, PassRounds: 3, FailRounds: 3,
		CooldownDays: 4, RecoolDays: 3, CooldownBasis: basisLastUsed, RetestMinutes: 3, RetestPassRounds: 3, HoldRecovered: true,
		VerdictTo: channelReview, To503: channelReview, RecoverTo: channelReview, Obs503Fail: true, ObsPassTo: channelNormal}
}

func (r *DispatchRule) UnmarshalJSON(data []byte) error {
	type plain DispatchRule
	value := plain(defaultRule())
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return err
	}
	*r = DispatchRule(value)
	return nil
}

// planTiers are the naming tier keys a rule can be assigned to.
var planTiers = []string{"pro500", "pro200", "pro100", "plus", "team", "go", "free"}

// ruleFor returns the rule for a plan; unknown plans use the default rule.
func (d *DispatchConfig) ruleFor(plan string) *DispatchRule {
	id := d.DefaultRule
	if own := d.PlanRules[planTier(plan)]; own != "" {
		id = own
	}
	for i := range d.Rules {
		if d.Rules[i].ID == id {
			return &d.Rules[i]
		}
	}
	for i := range d.Rules {
		if d.Rules[i].ID == d.DefaultRule {
			return &d.Rules[i]
		}
	}
	if len(d.Rules) > 0 {
		return &d.Rules[0]
	}
	fallback := defaultRule()
	return &fallback
}

// maxCooldownDays bounds how long state of a missing account is kept.
func (d *DispatchConfig) maxCooldownDays() int {
	days := 4
	for _, r := range d.Rules {
		days = max(days, r.CooldownDays, r.RecoolDays)
	}
	return days
}

// migrateRules turns the single pre-v0.5.53 parameter set into rules: the Plus
// values become the default rule; Pro and Go get their own rule only when
// their 503 threshold or action differed.
func (d *DispatchConfig) migrateRules() {
	if len(d.Rules) == 0 {
		base := DispatchRule{ID: "default", Name: "默认", Threshold503: d.Plus503, Action503: d.Plus503Action, ReviewMinutes: d.ReviewMinutes, PassRounds: d.PassRounds, FailRounds: d.FailRounds,
			CooldownDays: d.CooldownDays, RecoolDays: d.RecoolDays, CooldownBasis: d.CooldownBasis, AutoRetest: d.AutoRetest, RetestMinutes: d.RetestMinutes, RetestPassRounds: d.RetestPassRounds, HoldRecovered: true,
			VerdictTo: channelReview, To503: channelReview, RecoverTo: channelReview, Obs503Fail: true, ObsPassTo: channelNormal}
		d.Rules, d.DefaultRule, d.PlanRules = []DispatchRule{base}, "default", map[string]string{}
		if d.Pro503 != d.Plus503 || d.Pro503Action != d.Plus503Action {
			pro := base
			pro.ID, pro.Name, pro.Threshold503, pro.Action503 = "pro", "Pro", d.Pro503, d.Pro503Action
			d.Rules = append(d.Rules, pro)
			for _, tier := range []string{"pro500", "pro200", "pro100"} {
				d.PlanRules[tier] = "pro"
			}
		}
		if d.Go503 != d.Plus503 || d.Go503Action != d.Plus503Action {
			goRule := base
			goRule.ID, goRule.Name, goRule.Threshold503, goRule.Action503 = "go", "Go", d.Go503, d.Go503Action
			d.Rules = append(d.Rules, goRule)
			d.PlanRules["go"] = "go"
		}
	}
	if d.DefaultRule == "" && len(d.Rules) > 0 {
		d.DefaultRule = d.Rules[0].ID
	}
	d.Plus503Action, d.Pro503Action, d.Go503Action, d.CooldownBasis = "", "", "", ""
	d.Plus503, d.Pro503, d.Go503, d.ReviewMinutes, d.PassRounds, d.FailRounds = 0, 0, 0, 0, 0, 0
	d.CooldownDays, d.RecoolDays, d.RetestMinutes, d.RetestPassRounds, d.AutoRetest = 0, 0, 0, 0, false
}

// Cooldown basis: count from the account's latest business use (the host's
// last_used_at; the plugin's own checks do not count), or only from the moment
// the cooldown round began.
const (
	basisLastUsed = "last_used"
	basisEntered  = "entered"
)

// cooldownDays: the first cooldown after leaving review uses CooldownDays; every
// later one, until the account is back in the normal channel, uses RecoolDays.
func (r *DispatchRule) cooldownDays(round int) int {
	if round > 1 {
		return r.RecoolDays
	}
	return r.CooldownDays
}

// legacyDispatch carries the pre-v0.5.53 defaults so configs missing fields
// migrate to the same behaviour they had.
func legacyDispatch() DispatchConfig {
	return DispatchConfig{Mode: modeGroup, CountOther503: true, VerdictQuestion: "candy", ProbeQuestion: "ciallo", Plus503: 3, Pro503: 5, Go503: 3, Plus503Action: "to_wobble", Pro503Action: "retest_clear", Go503Action: "to_wobble", WindowSeconds: 60, ProbeSeconds: 10,
		ReviewMinutes: 3, PassRounds: 3, FailRounds: 3, CooldownDays: 4, RecoolDays: 3, CooldownBasis: basisLastUsed, RetestMinutes: 3, RetestPassRounds: 3, BreakerPercent: 30, MinNormal: 1, LockedAccountIDs: []int64{}}
}

func defaultDispatch() DispatchConfig {
	d := legacyDispatch()
	d.migrateRules()
	return d
}

// Missing fields keep their defaults; zero is a meaningful value for some limits.
func (d *DispatchConfig) UnmarshalJSON(data []byte) error {
	type plain DispatchConfig
	value := plain(legacyDispatch())
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return err
	}
	*d = DispatchConfig(value)
	d.migrateRules()
	return nil
}

var questionID = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

func (c *Config) validateDispatch() error {
	d := c.Dispatch
	if d == nil {
		return nil
	}
	d.AdminKey = strings.TrimSpace(d.AdminKey)
	if len(d.AdminKey) > 512 || strings.ContainsAny(d.AdminKey, " \t\r\n") {
		return errors.New("管理员 Key 格式无效")
	}
	for _, r := range []struct {
		value    int
		min, max int
		name     string
	}{{d.WindowSeconds, 10, 3600, "503 计数时间"}, {d.ProbeSeconds, 3, 300, "503 后复测间隔"}, {d.BreakerPercent, 0, 100, "熔断比例"}, {d.MinNormal, 0, 1000, "正常通道最少保留账号数"}} {
		if r.value < r.min || r.value > r.max {
			return errors.New(r.name + "须为 " + strconv.Itoa(r.min) + "–" + strconv.Itoa(r.max))
		}
	}
	if d.Mode != modeGroup && d.Mode != modeStatus {
		return errors.New("调度方式无效")
	}
	if err := d.validateRules(); err != nil {
		return err
	}
	if !questionID.MatchString(d.VerdictQuestion) || !questionID.MatchString(d.ProbeQuestion) {
		return errors.New("请选择降智判定题和 503 复测题")
	}
	var err error
	if d.LockedAccountIDs, err = normalizeIDs(d.LockedAccountIDs); err != nil {
		return err
	}
	for _, code := range d.StopCodes {
		if code < 400 || code > 599 {
			return errors.New("停调状态码须为 400–599 的整数")
		}
	}
	slices.Sort(d.StopCodes)
	d.StopCodes = slices.Compact(d.StopCodes)
	if !d.Enabled {
		return nil
	}
	probe, verdict := false, false
	for _, t := range c.QuestionBank {
		probe = probe || t.ID == d.ProbeQuestion && t.Enabled
		verdict = verdict || t.Judge == judgeVerdict && t.Enabled
	}
	retest := false
	for _, r := range d.Rules {
		retest = retest || r.Action503 == "retest_clear"
	}
	if !probe && (d.CountOther503 || d.CountOverloaded503) && retest {
		return errors.New("503 复测题不存在或已停用")
	}
	if !verdict {
		return errors.New("开启自动调度前，请在题库中至少把一道启用的题设为「降智判定」")
	}
	for _, r := range d.Rules {
		if r.ObsQuestion == "" {
			continue
		}
		ok := false
		for _, t := range c.QuestionBank {
			ok = ok || t.ID == r.ObsQuestion && t.Enabled && t.Judge == judgeVerdict
		}
		if !ok {
			return errors.New("调度规则「" + r.Name + "」：503 观察复测题须为启用的降智判定题")
		}
	}
	// Status mode keeps the three states itself and needs no group binding.
	if d.Mode == modeGroup && (c.Naming == nil || len(c.Naming.Channels) != 3) {
		return errors.New("开启自动调度前请在统一命名中绑定 0、1、2 三个通道")
	}
	return nil
}

func (d *DispatchConfig) validateRules() error {
	if len(d.Rules) == 0 || len(d.Rules) > 20 {
		return errors.New("调度规则须为 1–20 套")
	}
	ids := map[string]bool{}
	for _, r := range d.Rules {
		name := strings.TrimSpace(r.Name)
		if !questionID.MatchString(r.ID) || ids[r.ID] {
			return errors.New("调度规则 ID 无效或重复")
		}
		ids[r.ID] = true
		if name == "" || utf8.RuneCountInString(name) > 40 {
			return errors.New("调度规则名称须为 1–40 个字符")
		}
		prefix := "调度规则「" + name + "」："
		if r.Action503 != "retest_clear" && r.Action503 != "to_wobble" && r.Action503 != "none" {
			return errors.New(prefix + "503 达到阈值后的处理方式无效")
		}
		if r.VerdictTo != channelReview && r.VerdictTo != channelDown && r.VerdictTo != "none" {
			return errors.New(prefix + "判定答错后的去向无效")
		}
		if r.To503 != channelReview && r.To503 != channelDown {
			return errors.New(prefix + "503 达到次数后的去向无效")
		}
		if r.RecoverTo != channelReview && r.RecoverTo != channelNormal {
			return errors.New(prefix + "冷却复测通过后的去向无效")
		}
		if r.ObsPassTo != channelNormal && r.ObsPassTo != channelReview {
			return errors.New(prefix + "503 观察复测通过后的去向无效")
		}
		if r.ObsQuestion != "" && !questionID.MatchString(r.ObsQuestion) {
			return errors.New(prefix + "503 观察复测题无效")
		}
		if r.CooldownBasis != basisLastUsed && r.CooldownBasis != basisEntered {
			return errors.New(prefix + "冷却起算方式无效")
		}
		for _, f := range []struct {
			value    int
			min, max int
			name     string
		}{{r.Threshold503, 1, 50, "503 次数"}, {r.ReviewMinutes, 0, 1440, "复查间隔"}, {r.PassRounds, 1, 20, "回正常所需连续正常次数"}, {r.FailRounds, 1, 20, "判定降智所需连续答错次数"},
			{r.CooldownDays, 1, 30, "首次冷却天数"}, {r.RecoolDays, 1, 30, "再次冷却天数"}, {r.RetestMinutes, 1, 1440, "冷却期满复测间隔"}, {r.RetestPassRounds, 1, 20, "冷却期满转微降智所需连续正常次数"}} {
			if f.value < f.min || f.value > f.max {
				return errors.New(prefix + f.name + "须为 " + strconv.Itoa(f.min) + "–" + strconv.Itoa(f.max))
			}
		}
	}
	if !ids[d.DefaultRule] {
		return errors.New("请选择默认调度规则")
	}
	known := map[string]bool{}
	for _, tier := range planTiers {
		known[tier] = true
	}
	for tier, id := range d.PlanRules {
		if !known[tier] {
			return errors.New("调度规则分配的套餐无效")
		}
		if id == "" {
			delete(d.PlanRules, tier)
		} else if !ids[id] {
			return errors.New("套餐分配的调度规则不存在")
		}
	}
	return nil
}

const (
	judgeVerdict = "verdict"
	judgeObserve = "observe"
)

// normalizeJudges gives configs saved before question roles existed an explicit
// role: the former dispatch verdict question (default candy) judges; when it is
// absent, every question keeps the old "any wrong answer" meaning.
func (c *Config) normalizeJudges() {
	for _, t := range c.QuestionBank {
		if t.Judge != "" {
			for i := range c.QuestionBank {
				if c.QuestionBank[i].Judge == "" {
					c.QuestionBank[i].Judge = judgeObserve
				}
			}
			return
		}
	}
	legacy := "candy"
	if c.Dispatch != nil && c.Dispatch.VerdictQuestion != "" {
		legacy = c.Dispatch.VerdictQuestion
	}
	found := false
	for _, t := range c.QuestionBank {
		found = found || t.ID == legacy
	}
	for i := range c.QuestionBank {
		c.QuestionBank[i].Judge = judgeObserve
		if !found || c.QuestionBank[i].ID == legacy {
			c.QuestionBank[i].Judge = judgeVerdict
		}
	}
}

// locked lists accounts locked by v0.5.18; they migrate to manual mode once.
func (d DispatchConfig) locked(id int64) bool {
	for _, locked := range d.LockedAccountIDs {
		if locked == id {
			return true
		}
	}
	return false
}

// planTier mirrors ui/assets/naming.js aliases.
var tierAliases = map[string]string{"promax": "pro500", "pro500": "pro500", "pro": "pro200", "chatgptpro": "pro200", "pro200": "pro200",
	"prolite": "pro100", "pro100": "pro100", "plus": "plus", "go": "go", "chatgptgo": "go", "team": "team", "selfservebusinessusagebased": "team", "selfservebusinessprolite": "team", "free": "free", "basic": "free"}

func planTier(raw string) string {
	key := strings.ToLower(strings.NewReplacer(" ", "", "_", "", "-", "", "\t", "").Replace(strings.TrimSpace(raw)))
	return tierAliases[key]
}
func isPro(raw string) bool { return strings.HasPrefix(planTier(raw), "pro") }

var emailPattern = regexp.MustCompile(`^[^\s@<>]+@[^\s@<>]+\.[^\s@<>]+$`)

func emailOf(official, name string) string {
	email := strings.TrimSpace(official)
	if email == "" {
		fields := strings.Fields(name)
		if len(fields) > 0 {
			email = fields[len(fields)-1]
		}
	}
	if !emailPattern.MatchString(email) {
		return ""
	}
	return email
}

// channelCode returns the single naming channel an account belongs to.
func (r *NamingRule) channelCode(groups []int64) (string, bool) {
	if r == nil {
		return "", false
	}
	code := ""
	for key, id := range r.Channels {
		for _, g := range groups {
			if g == id {
				if code != "" {
					return "", false
				}
				code = key
			}
		}
	}
	return code, code != ""
}

// channelCodeForAccount resolves an account's active channel, honoring per-account
// bound healthy groups (recognized as normal channel "0" when not in channel "1" or "2").
func (r *NamingRule) channelCodeForAccount(groups []int64, customHealthy []int64) (string, bool) {
	if r == nil {
		return "", false
	}
	if len(customHealthy) == 0 {
		return r.channelCode(groups)
	}
	hasGroup := func(target int64) bool {
		if target <= 0 {
			return false
		}
		for _, g := range groups {
			if g == target {
				return true
			}
		}
		return false
	}
	has0Main := hasGroup(r.Channels[channelNormal])
	has1 := hasGroup(r.Channels[channelReview])
	has2 := hasGroup(r.Channels[channelDown])
	if (has1 && has2) || (has1 && has0Main) || (has2 && has0Main) {
		return "", false
	}
	if has1 {
		return channelReview, true
	}
	if has2 {
		return channelDown, true
	}
	if has0Main {
		return channelNormal, true
	}
	for _, h := range customHealthy {
		if hasGroup(h) {
			return channelNormal, true
		}
	}
	return "", false
}

// generate mirrors monitorNaming.generate in the UI.
func (r *NamingRule) generate(code, plan, email, current string) (string, error) {
	tier := planTier(plan)
	if r == nil || tier == "" {
		return "", errors.New("没有可匹配的套餐，保留原名")
	}
	email = emailOf(email, current)
	if email == "" {
		return "", errors.New("未识别到账号邮箱，保留原名")
	}
	t := r.Tiers[tier]
	values := map[string]string{"通道码": code, "状态码": code, "档位码": t.Code, "套餐": t.Label, "邮箱": email}
	name := namingToken.ReplaceAllStringFunc(r.Format, func(token string) string { return values[token[1:len(token)-1]] })
	if utf8.RuneCountInString(name) > 200 {
		return "", errors.New("生成的名称超过 200 个字符，保留原名")
	}
	return name, nil
}
