package builtinmonitor

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const ID = "local.account-monitor"
const Version = "0.5.113"
const capability = "openai.oauth.outbound_transport.v1"
const historyLimit = 60
const maxAccounts = 1000

type ManualTestConfig struct {
	MaxConcurrency int `json:"max_concurrency"`
}

const defaultManualConcurrency = 3
const manualTimeoutSeconds = 300

type PlanMapping struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type Config struct {
	SiteChannels []SiteChannel    `json:"site_channels,omitempty"`
	Suppliers    []SupplierConfig `json:"suppliers,omitempty"`
	// SupplierMix: how channels are ordered against own accounts; nil = defaults, off.
	SupplierMix *SupplierMixConfig `json:"supplier_mix,omitempty"`
	Context503  Context503Config   `json:"context503"`
	ManualTest  ManualTestConfig   `json:"manual_test"`
	Dispatch    *DispatchConfig    `json:"dispatch,omitempty"`
	Timeline    *TimelineConfig    `json:"timeline,omitempty"`
	QuotaStats  *QuotaStatsConfig  `json:"quota_stats,omitempty"`
	// Profit: monthly fee of own accounts for the profit view (display only).
	Profit *ProfitConfig `json:"profit,omitempty"`
	// AddAccount: defaults for the page's「添加账号」(applied only when the admin adds one).
	AddAccount *AddAccountConfig `json:"add_account,omitempty"`
	// Fingerprint: official Codex request fingerprinting & per-account device profiles.
	Fingerprint *FingerprintConfig `json:"fingerprint,omitempty"`
	// ModelOrder: series keywords ordering the per-model concurrency list (display only).
	ModelOrder []string    `json:"model_order"` // null = default order; [] = no keywords
	SyncToken  string      `json:"sync_token,omitempty"`
	Naming     *NamingRule `json:"naming,omitempty"`
	// PlanModels: model whitelist per plan (naming tier keys). Applied to
	// accounts only from the page after a preview; the plugin never writes it on its own.
	PlanModels map[string][]string `json:"plan_models,omitempty"`
	// Absent plan preserves account mappings. An explicit [] clears them on apply.
	PlanMappings map[string][]PlanMapping `json:"plan_mappings,omitempty"`
	// PlanPriority: original account priority per plan; PriorityManualIDs keep
	// their own priority. Applied only from the page after a preview.
	PlanPriority      map[string]int `json:"plan_priority,omitempty"`
	PriorityManualIDs []int64        `json:"priority_manual_ids,omitempty"`
	// RenewalOffIDs records manual decisions only. Unmarked accounts default to renew.
	RenewalOffIDs []int64 `json:"renewal_off_ids,omitempty"`
	// AccountRegions: 充值地区 per account ID (display / filter only).
	AccountRegions map[string]string `json:"account_regions,omitempty"`
	// AccountHealthyGroups: per-account healthy group IDs restored when returning to normal channel ("0").
	// When unset for an account, dispatch falls back to naming.channels["0"] + naming.carry["0"].
	AccountHealthyGroups map[string][]int64 `json:"account_healthy_groups,omitempty"`
	// RegionOptions: quick-pick 充值地区 list; null = default list.
	RegionOptions   []string                 `json:"region_options"`
	Policies        []Policy                 `json:"policies,omitempty"`
	DefaultPolicyID string                   `json:"default_policy_id,omitempty"`
	GroupPolicies   map[string]PolicyBinding `json:"group_policies,omitempty"`
	AccountPolicies map[string]string        `json:"account_policies,omitempty"`
	// StatusPolicies (status mode): policy ID or "off" per status code 0/1/2.
	StatusPolicies     map[string]string       `json:"status_policies,omitempty"`
	Enabled            bool                    `json:"enabled"`
	AllAccounts        bool                    `json:"all_accounts"`
	GroupIDs           []int64                 `json:"group_ids"`
	AccountIDs         []int64                 `json:"account_ids"`
	ExcludedAccountIDs []int64                 `json:"excluded_account_ids"`
	IntervalMinutes    int                     `json:"interval_minutes"`
	TimeoutSeconds     int                     `json:"timeout_seconds"`
	Model              string                  `json:"model"`
	Reasoning          string                  `json:"reasoning"`
	Tests              []TestCase              `json:"tests,omitempty"`
	QuestionBank       []TestCase              `json:"question_bank,omitempty"`
	DefaultQuestionIDs []string                `json:"default_question_ids,omitempty"`
	AccountQuestions   map[string][]string     `json:"account_questions,omitempty"`
	AccountProfiles    map[string][]TestCase   `json:"account_profiles,omitempty"`
	GroupProfiles      map[string]GroupProfile `json:"group_profiles,omitempty"`
}

type GroupProfile struct {
	ScheduleOverride bool       `json:"schedule_override,omitempty"`
	Priority         int        `json:"priority"`
	Tests            []TestCase `json:"tests,omitempty"`
	QuestionIDs      []string   `json:"question_ids,omitempty"`
}

type TestCase struct {
	ManualOnly bool `json:"manual_only,omitempty"`
	// Judge is "verdict" (a wrong answer means degraded) or "observe".
	Judge     string `json:"judge,omitempty"`
	HistoryID string `json:"history_id,omitempty"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	Enabled   bool   `json:"enabled"`
	Prompt    string `json:"prompt"`
	Expected  string `json:"expected"`
	MatchMode string `json:"match_mode"`
	Model     string `json:"model,omitempty"`
	Reasoning string `json:"reasoning,omitempty"`
}

const candyPrompt = `不使用任何外部工具回答以下问题：
在一个黑色的袋子里放有三种口味的糖果，每种糖果有两种不同的形状（圆形和五角星形，不同的形状靠手感可以分辨）。现已知不同口味的糖和不同形状的数量统计如下表。参赛者需要在活动前决定摸出的糖果数目，那么，最少取出多少个糖果才能保证手中同时拥有不同形状的苹果味和桃子味的糖？（同时手中有圆形苹果味匹配五角星桃子味糖果，或者有圆形桃子味匹配五角星苹果味糖果都满足要求）
          苹果味  桃子味  西瓜味
圆形         7      9      8
五角星形     7      6      4`

// Question roles are filled by normalizeJudges: decoding legacy tests into this
// slice reuses its elements, so defaults must not carry fields old configs lack.
func DefaultConfig() Config {
	dispatch := defaultDispatch()
	return Config{Context503: defaultContext503(), Dispatch: &dispatch, ManualTest: ManualTestConfig{MaxConcurrency: defaultManualConcurrency}, GroupIDs: []int64{}, AccountIDs: []int64{}, ExcludedAccountIDs: []int64{}, IntervalMinutes: 60, TimeoutSeconds: 120, Reasoning: "medium", Tests: []TestCase{
		{ID: "candy", Name: "糖果推理", Enabled: true, Prompt: candyPrompt, Expected: "21", MatchMode: "number"},
		{ID: "ciallo", Name: "Ciallo 暗号", Enabled: true, Prompt: "ciallo", Expected: "Ciallo～(∠・ω< )⌒", MatchMode: "contains"},
	}}
}

func parseConfig(data []byte) (Config, error) {
	c := DefaultConfig()
	if len(data) > 3*1024*1024 {
		return c, errors.New("配置总大小超过 3 MiB")
	}
	if len(data) == 0 {
		data = []byte(`{}`)
	}
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return c, errors.New("配置必须是对象")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&c); err != nil {
		return c, errors.New("配置格式不正确或含未知字段")
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return c, errors.New("配置只能包含一个 JSON 对象")
	}
	if err := c.Context503.validate(); err != nil {
		return c, err
	}
	if err := c.Fingerprint.validate(); err != nil {
		return c, err
	}
	if c.ManualTest.MaxConcurrency < 1 || c.ManualTest.MaxConcurrency > 100 {
		return c, errors.New("手动测试并发账号数须为 1–100 的整数")
	}
	migrateSuppliers(c.Suppliers)
	if err := validateSuppliers(c.Suppliers); err != nil {
		return c, err
	}
	if err := validateSupplierMix(c.SupplierMix); err != nil {
		return c, err
	}
	if err := validatePlanModels(c.PlanModels); err != nil {
		return c, err
	}
	if err := validatePlanMappings(c.PlanMappings, c.PlanModels); err != nil {
		return c, err
	}
	if err := validatePlanPriority(c.PlanPriority, c.PriorityManualIDs); err != nil {
		return c, err
	}
	if err := validateAccountRegions(c.AccountRegions); err != nil {
		return c, err
	}
	if err := validateRegionOptions(c.RegionOptions); err != nil {
		return c, err
	}
	if c.Naming != nil {
		c.Naming.addGoTier()
		if err := c.Naming.validate(); err != nil {
			return c, err
		}
	}
	if err := validateAccountHealthyGroups(c.AccountHealthyGroups, c.Naming); err != nil {
		return c, err
	}
	if len(c.AccountHealthyGroups) == 0 {
		c.AccountHealthyGroups = nil
	}
	// Defaults contain legacy tests; do not mix them into a bank configuration.
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(data, &fields)
	if _, hasBank := fields["question_bank"]; hasBank {
		if _, hasTests := fields["tests"]; !hasTests {
			c.Tests = nil
		}
	}
	if c.Policies == nil && (c.DefaultPolicyID != "" || len(c.GroupPolicies) > 0 || len(c.AccountPolicies) > 0) {
		return c, errors.New("策略分配缺少策略库")
	}
	if err := c.normalizeBank(); err != nil {
		return c, err
	}
	c.Model = strings.TrimSpace(c.Model)
	if c.IntervalMinutes < 1 || c.IntervalMinutes > 10080 {
		return c, errors.New("测试间隔须为 1–10080 分钟")
	}
	if c.TimeoutSeconds < 10 || c.TimeoutSeconds > 600 {
		return c, errors.New("超时须为 10–600 秒")
	}
	if len(c.Model) > 128 {
		return c, errors.New("模型名称过长")
	}
	if err := c.validateBank(); err != nil {
		return c, err
	}
	c.normalizeJudges()
	if err := validSyncToken(c.SyncToken); err != nil {
		return c, err
	}
	if err := c.validateTimeline(); err != nil {
		return c, err
	}
	if err := c.validateDispatch(); err != nil {
		return c, err
	}
	if err := c.QuotaStats.validate(); err != nil {
		return c, err
	}
	if err := c.Profit.validate(); err != nil {
		return c, err
	}
	if err := validateModelOrder(c.ModelOrder); err != nil {
		return c, err
	}
	if err := c.AddAccount.validate(); err != nil {
		return c, err
	}

	switch c.Reasoning {
	case "low", "medium", "high", "xhigh":
	default:
		return c, errors.New("推理强度无效")
	}
	var err error
	if c.GroupIDs, err = normalizeIDs(c.GroupIDs); err != nil {
		return c, err
	}
	if c.AccountIDs, err = normalizeIDs(c.AccountIDs); err != nil {
		return c, err
	}
	if c.RenewalOffIDs, err = normalizeIDs(c.RenewalOffIDs); err != nil {
		return c, fmt.Errorf("订阅标记：%w", err)
	}
	if c.ExcludedAccountIDs, err = normalizeIDs(c.ExcludedAccountIDs); err != nil {
		return c, err
	}
	if c.Policies != nil {
		if err = c.validatePolicies(); err != nil {
			return c, err
		}
	}
	if err = c.validateSiteChannels(); err != nil {
		return c, err
	}
	if c.Enabled {
		if err = c.ready(); err != nil {
			return c, err
		}
	}
	return c, nil
}

func validateTests(tests []TestCase) error {
	return validateQuestionList(tests, 8)
}

func validateQuestionList(tests []TestCase, limit int) error {
	if len(tests) == 0 || len(tests) > limit {
		return errors.New("每个账号请配置 1–8 套智商检测方案")
	}
	seen := map[string]bool{}
	for i := range tests {
		t := &tests[i]
		if !regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`).MatchString(t.ID) || seen[t.ID] {
			return errors.New("测试 ID 无效或重复")
		}
		seen[t.ID] = true
		if t.HistoryID != "" && !regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`).MatchString(t.HistoryID) {
			return errors.New("历史题目 ID 无效")
		}
		t.Model = strings.TrimSpace(t.Model)
		if len(t.Model) > 128 {
			return errors.New("方案模型名称过长")
		}
		if t.Reasoning != "" && t.Reasoning != "low" && t.Reasoning != "medium" && t.Reasoning != "high" && t.Reasoning != "xhigh" {
			return errors.New("方案推理强度无效")
		}
		t.Prompt = strings.TrimSpace(t.Prompt)
		t.Expected = strings.TrimSpace(t.Expected)
		t.Name = strings.TrimSpace(t.Name)
		if t.Name == "" || len(t.Name) > 100 || len(t.Prompt) > 16384 || len(t.Expected) > 4096 {
			return errors.New("测试名称、题目或答案长度无效")
		}
		if t.Prompt == "" || t.Expected == "" {
			return errors.New("题目和标准答案不能为空")
		}
		if t.Judge != "" && t.Judge != judgeVerdict && t.Judge != judgeObserve {
			return errors.New("题目判定类型无效")
		}
		switch t.MatchMode {
		case "exact", "contains":
		case "number":
			if !regexp.MustCompile(`^[0-9]+$`).MatchString(t.Expected) {
				return errors.New("数字匹配需要整数答案")
			}
		default:
			return errors.New("未知判定方式")
		}
	}

	return nil
}

func normalizeIDs(ids []int64) ([]int64, error) {
	if len(ids) > maxAccounts {
		return nil, errors.New("选择数量超过 1000")
	}
	out := []int64{}
	seen := map[int64]bool{}
	for _, id := range ids {
		if id <= 0 {
			return nil, errors.New("账号和分组 ID 必须为正整数")
		}
		if !seen[id] {
			out = append(out, id)
			seen[id] = true
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out, nil
}

func (c Config) ready() error {
	if c.Policies != nil {
		return nil
	}
	if c.Model == "" {
		return errors.New("请填写测试模型")
	}
	if !c.AllAccounts && len(c.GroupIDs) == 0 && len(c.AccountIDs) == 0 {
		return errors.New("请选择测试分组或账号")
	}
	active := len(c.activeTests())
	for _, ids := range c.AccountQuestions {
		for _, t := range c.questions(ids) {
			if t.Enabled {
				active++
			}
		}
	}
	for _, tests := range c.AccountProfiles {
		for _, test := range tests {
			if test.Enabled {
				active++
			}
		}
	}
	for _, profile := range c.GroupProfiles {
		for _, test := range c.groupTests(profile) {
			if test.Enabled {
				active++
			}
		}
	}
	if active == 0 {
		return errors.New("请至少启用一项测试")
	}
	return nil
}

func (c Config) activeTests() []TestCase {
	out := []TestCase{}
	for _, t := range c.defaultTests() {
		if t.Enabled {
			out = append(out, t)
		}
	}
	return out
}

func (c Config) testsFor(id int64, groups ...int64) []TestCase {
	if c.Policies != nil {
		p, _, _ := c.policyFor(id, groups...)
		return c.policyQuestions(p, p.QuestionIDs)
	}
	if ids, ok := c.AccountQuestions[strconv.FormatInt(id, 10)]; ok {
		return c.questions(ids)
	}
	if tests, ok := c.AccountProfiles[strconv.FormatInt(id, 10)]; ok {
		return tests
	}
	// A complete group suite wins; never merge profiles with colliding IDs.
	var chosenID int64
	var chosen GroupProfile
	for _, groupID := range groups {
		profile, ok := c.GroupProfiles[strconv.FormatInt(groupID, 10)]
		if ok && (chosenID == 0 || profile.Priority < chosen.Priority || (profile.Priority == chosen.Priority && groupID < chosenID)) {
			chosenID = groupID
			chosen = profile
		}
	}
	if chosenID != 0 {
		return c.groupTests(chosen)
	}
	return c.defaultTests()
}
func (c Config) activeFor(id int64, groups ...int64) []TestCase {
	out := []TestCase{}
	for _, test := range c.testsFor(id, groups...) {
		if test.Enabled {
			out = append(out, test)
		}
	}
	return out
}

// Explicit manual selections can use any enabled bank question, independently
// of a group's automatic assignment. Legacy in-memory configs retain fallback.
func (c Config) manualTestsFor(id int64, groups ...int64) []TestCase {
	if c.QuestionBank == nil {
		return c.activeFor(id, groups...)
	}
	out := []TestCase{}
	bank := c.QuestionBank
	if c.Policies != nil {
		p, _, _ := c.policyFor(id, groups...)
		ids := []string{}
		for _, t := range bank {
			ids = append(ids, t.ID)
		}
		bank = c.policyQuestions(p, ids)
	}
	for _, t := range bank {
		if t.Enabled {
			out = append(out, t)
		}
	}
	return out
}

// Manual-only questions stay available to explicit batch and account runs.
func (c Config) batchTestsFor(automatic bool, id int64, groups ...int64) []TestCase {
	tests := c.activeFor(id, groups...)
	if automatic && c.Policies != nil {
		_, on, selected := c.policyFor(id, groups...)
		if !on || !selected {
			return nil
		}
	}
	if !automatic {
		return tests
	}
	out := make([]TestCase, 0, len(tests))
	for _, t := range tests {
		if !t.ManualOnly {
			out = append(out, t)
		}
	}
	return out
}

func (c Config) forTest(test TestCase) Config {
	if test.Model != "" {
		c.Model = test.Model
	}
	if test.Reasoning != "" {
		c.Reasoning = test.Reasoning
	}
	return c
}

func (c Config) selected(a Account) bool {
	if a.ID < 0 && c.Policies == nil {
		return false
	}
	if c.Policies != nil {
		_, _, selected := c.policyFor(a.ID, a.owners()...)
		return selected
	}
	for _, id := range c.ExcludedAccountIDs {
		if id == a.ID {
			return false
		}
	}
	if c.AllAccounts {
		return true
	}
	for _, id := range c.AccountIDs {
		if id == a.ID {
			return true
		}
	}
	for _, gid := range c.GroupIDs {
		for _, ag := range a.GroupIDs {
			if gid == ag {
				return true
			}
		}
	}
	return false
}

// suiteID identifies the grading rule. Since v0.5.43 it depends only on
// the question itself (history id, prompt, expected answer, match mode): changing
// a policy's model or reasoning continues the same history, and each Result
// records the model it ran with. Editing the question text still starts anew.
func (c Config) suiteID(t TestCase) string {
	data, _ := json.Marshal([]string{"q2", historyIDOf(t), t.Prompt, t.Expected, t.MatchMode})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}

func historyIDOf(t TestCase) string {
	if t.HistoryID != "" {
		return t.HistoryID
	}
	return t.ID
}

// legacySuiteID is the pre-v0.5.43 key, which also hashed model and reasoning.
func legacySuiteID(t TestCase, model, reasoning string) string {
	data, _ := json.Marshal([]string{model, reasoning, historyIDOf(t), t.Prompt, t.Expected, t.MatchMode})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}

var legacyReasonings = []string{"low", "medium", "high", "xhigh"}

// migrateLegacySuites re-keys results stored under the old model-dependent
// suite to the current one. Results carry the model they ran with; reasoning
// was not stored, so every valid level is tried. Returns whether anything moved.
func (c Config) migrateLegacySuites(history []Result) bool {
	tests := c.QuestionBank
	if tests == nil {
		tests = append(append([]TestCase{}, c.Tests...), c.manualTestsFor(0)...)
		for _, ts := range c.AccountProfiles {
			tests = append(tests, ts...)
		}
		for _, p := range c.GroupProfiles {
			tests = append(tests, c.groupTests(p)...)
		}
	}
	current := map[string]bool{}
	for _, t := range tests {
		current[c.suiteID(t)] = true
	}
	cache := map[string]map[string]string{} // model -> legacy suite -> new suite
	changed := false
	for i := range history {
		r := &history[i]
		if r.HistoryKey != "" || current[r.Suite] {
			continue
		}
		m, ok := cache[r.Model]
		if !ok {
			m = map[string]string{}
			for _, t := range tests {
				for _, level := range legacyReasonings {
					m[legacySuiteID(t, r.Model, level)] = c.suiteID(t)
				}
			}
			cache[r.Model] = m
		}
		if next, ok := m[r.Suite]; ok {
			r.Suite = next
			changed = true
		}
	}
	return changed
}

func matches(answer string, c TestCase) bool {
	if c.MatchMode == "number" {
		return regexp.MustCompile(`(^|[^0-9])` + regexp.QuoteMeta(c.Expected) + `([^0-9]|$)`).MatchString(answer)
	}
	answer = strings.TrimSpace(answer)
	if c.MatchMode == "contains" {
		return strings.Contains(answer, c.Expected)
	}
	return answer == c.Expected
}

func validatePlanModels(m map[string][]string) error {
	known := map[string]bool{}
	for _, k := range namingTierKeys {
		known[k] = true
	}
	for plan, models := range m {
		if !known[plan] || len(models) > 300 {
			return errors.New("套餐模型：套餐无效或模型超过 300 个")
		}
		seen := map[string]bool{}
		for _, id := range models {
			if id == "" || len(id) > 128 || strings.TrimSpace(id) != id || strings.ContainsAny(id, "* \t\r\n") || seen[id] {
				return errors.New("套餐模型：模型 ID 须为 1–128 个字符、不含空格和 *，且不重复")
			}
			seen[id] = true
		}
	}
	return nil
}

func validatePlanMappings(plans map[string][]PlanMapping, allowed map[string][]string) error {
	known := map[string]bool{}
	for _, key := range namingTierKeys {
		known[key] = true
	}
	for plan, rows := range plans {
		if !known[plan] || rows == nil || len(rows)+len(allowed[plan]) > 500 {
			return errors.New("套餐模型映射：套餐或列表无效，白名单与映射合计最多 500 条")
		}
		seen := map[string]bool{}
		for _, id := range allowed[plan] {
			seen[id] = true
		}
		for _, row := range rows {
			from, to := row.From, row.To
			if from == "" || to == "" || len(from) > 200 || len(to) > 200 ||
				strings.ContainsAny(from+to, " \t\r\n") || strings.Contains(to, "*") ||
				from == "*" || strings.Contains(strings.TrimSuffix(from, "*"), "*") {
				return errors.New("套餐模型映射：模型 ID 须为 1–200 字节，不含空格，仅请求模型末尾可用 *")
			}
			if seen[from] || from == to {
				return errors.New("套餐模型映射：请求模型不能重复、与白名单重名或与实际模型相同")
			}
			seen[from] = true
		}
	}
	return nil
}

func validatePlanPriority(m map[string]int, manual []int64) error {
	known := map[string]bool{}
	for _, k := range namingTierKeys {
		known[k] = true
	}
	for plan, p := range m {
		if !known[plan] || p < 1 || p > 100000 {
			return errors.New("套餐优先级：套餐无效或优先级不是 1–100000")
		}
	}
	if len(manual) > 5000 {
		return errors.New("手动优先级账号过多")
	}
	seen := map[int64]bool{}
	for _, id := range manual {
		if id <= 0 || seen[id] {
			return errors.New("手动优先级账号 ID 无效或重复")
		}
		seen[id] = true
	}
	return nil
}

// healthyGroupsFor returns a defensive copy of the per-account healthy group IDs,
// or nil when the account uses the default normal channel ("0") group set.
func (c Config) healthyGroupsFor(id int64) []int64 {
	if id <= 0 || len(c.AccountHealthyGroups) == 0 {
		return nil
	}
	ids := c.AccountHealthyGroups[strconv.FormatInt(id, 10)]
	if len(ids) == 0 {
		return nil
	}
	out := make([]int64, len(ids))
	copy(out, ids)
	return out
}

// validateAccountHealthyGroups validates and normalizes per-account bound healthy groups.
func validateAccountHealthyGroups(m map[string][]int64, naming *NamingRule) error {
	if len(m) > 5000 {
		return errors.New("账号健康分组：账号过多")
	}
	var forbidden1, forbidden2 int64
	if naming != nil {
		forbidden1 = naming.Channels[channelReview]
		forbidden2 = naming.Channels[channelDown]
	}
	for id, ids := range m {
		n, err := strconv.ParseInt(id, 10, 64)
		if err != nil || n <= 0 || strconv.FormatInt(n, 10) != id {
			return errors.New("账号健康分组：账号 ID 无效")
		}
		if len(ids) == 0 {
			delete(m, id)
			continue
		}
		if len(ids) > maxCarryGroups {
			return fmt.Errorf("账号健康分组：单个账号最多绑定 %d 个分组", maxCarryGroups)
		}
		norm, err := normalizeIDs(ids)
		if err != nil {
			return fmt.Errorf("账号健康分组：%w", err)
		}
		for _, gid := range norm {
			if (forbidden1 > 0 && gid == forbidden1) || (forbidden2 > 0 && gid == forbidden2) {
				return errors.New("账号健康分组：不能绑定微降智或降智主通道分组")
			}
		}
		m[id] = norm
	}
	return nil
}

// validateAccountRegions checks the per-account 充值地区 labels.
func validateAccountRegions(m map[string]string) error {
	if len(m) > 5000 {
		return errors.New("充值地区：账号过多")
	}
	for id, region := range m {
		n, err := strconv.ParseInt(id, 10, 64)
		if err != nil || n <= 0 || strconv.FormatInt(n, 10) != id {
			return errors.New("充值地区：账号 ID 无效")
		}
		if !validRegionName(region) {
			return errors.New("充值地区：名称须为 1–20 个字符，不含换行和首尾空格")
		}
	}
	return nil
}

func validRegionName(region string) bool {
	n := len([]rune(region))
	return strings.TrimSpace(region) == region && n >= 1 && n <= 20 && !strings.ContainsAny(region, "\r\n\t")
}

// validateRegionOptions checks the quick-pick region list.
func validateRegionOptions(list []string) error {
	if len(list) > 30 {
		return errors.New("充值地区选项最多 30 个")
	}
	seen := map[string]bool{}
	for _, r := range list {
		if !validRegionName(r) || seen[r] {
			return errors.New("充值地区选项：名称须为 1–20 个字符，且不能重复")
		}
		seen[r] = true
	}
	return nil
}
