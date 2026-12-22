package service

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// sub2api-z: 原生账号智商检测与「健康分组 + 微降智/降智」三规则调度域模型与纯逻辑引擎。

const (
	MonitorPlatformOpenAI = "openai"

	MonitorDispatchOff    = "off"
	MonitorDispatchShadow = "shadow"
	MonitorDispatchActive = "active"

	AccountMonitorStatusUnknown      = "unknown"
	AccountMonitorStatusNormal       = "normal"
	AccountMonitorStatusMildDegraded = "mild_degraded"
	AccountMonitorStatusDegraded     = "degraded"

	MonitorRoundNormal   = "normal"
	MonitorRoundWobble   = "wobble"
	MonitorRoundDegraded = "degraded"
	MonitorRoundError    = "error"
	MonitorRoundSkipped  = "skipped"

	MonitorMatchContains = "contains"
	MonitorMatchNumber   = "number"
	MonitorMatchExact    = "exact"
	MonitorMatchRegex    = "regex"

	MonitorRoleJudge   = "judge"
	MonitorRoleObserve = "observe"

	MonitorTriggerManual   = "manual"
	MonitorTriggerSchedule = "schedule"
	MonitorTriggerReview   = "review"
	MonitorTriggerCooldown = "cooldown"
	MonitorTriggerConnect  = "connect"
)

type AccountMonitorConfig struct {
	Platform                  string    `json:"platform"`
	DispatchMode              string    `json:"dispatch_mode"` // off | shadow | active
	MildDegradedGroupID       *int64    `json:"mild_degraded_group_id"`
	DegradedGroupID           *int64    `json:"degraded_group_id"`
	DefaultPolicyID           *int64    `json:"default_policy_id"`
	StatusPolicyNormalID      *int64    `json:"status_policy_normal_id"`
	StatusPolicyMildID        *int64    `json:"status_policy_mild_id"`
	StatusPolicyDegradedID    *int64    `json:"status_policy_degraded_id"`
	DegradeRounds             int       `json:"degrade_rounds"`
	RecoverRounds             int       `json:"recover_rounds"`
	MildReviewIntervalMinutes int       `json:"mild_review_interval_minutes"`
	DegradedCooldownHours     int       `json:"degraded_cooldown_hours"`
	StreakIgnoreHours         int       `json:"streak_ignore_hours"`
	UpgradeDays               int       `json:"upgrade_days"`
	ExpiryDays                int       `json:"expiry_days"`
	Obs503Enabled             bool      `json:"obs_503_enabled"`
	Obs503WindowMinutes       int       `json:"obs_503_window_minutes"`
	Obs503Threshold           int       `json:"obs_503_threshold"`
	Obs503CountRetry          bool      `json:"obs_503_count_retry"`
	StopCodes                 []int     `json:"stop_codes"`
	MinNormalReserve          int       `json:"min_normal_reserve"`
	MaxConcurrentProbes       int       `json:"max_concurrent_probes"`
	UpdatedAt                 time.Time `json:"updated_at"`
}

type AccountMonitorQuestion struct {
	ID             int64     `json:"id"`
	Name           string    `json:"name"`
	Prompt         string    `json:"prompt"`
	ExpectedAnswer string    `json:"expected_answer"`
	MatchMode      string    `json:"match_mode"` // contains | number | exact | regex
	Role           string    `json:"role"`       // judge | observe
	Enabled        bool      `json:"enabled"`
	SortOrder      int       `json:"sort_order"`
	UsedByPolicies []string  `json:"used_by_policies,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type AccountMonitorPolicy struct {
	ID              int64     `json:"id"`
	Name            string    `json:"name"`
	Model           string    `json:"model"`
	ReasoningEffort string    `json:"reasoning_effort"`
	TimeoutSeconds  int       `json:"timeout_seconds"`
	ScheduleEnabled bool      `json:"schedule_enabled"`
	IntervalMinutes int       `json:"interval_minutes"`
	JitterPercent   int       `json:"jitter_percent"`
	QuestionIDs     []int64   `json:"question_ids"`
	IsDefault       bool      `json:"is_default"`
	UsedByAccounts  int64     `json:"used_by_accounts,omitempty"`
	UsedBySlots     []string  `json:"used_by_slots,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type AccountMonitorAccountState struct {
	AccountID             int64      `json:"account_id"`
	HealthyGroupIDs       []int64    `json:"healthy_group_ids"`
	PolicyID              *int64     `json:"policy_id"`
	PolicyDisabled        bool       `json:"policy_disabled"`
	AutoDispatchEnabled   bool       `json:"auto_dispatch_enabled"`
	MonitorStatus         string     `json:"monitor_status"`
	ConsecutiveFailRounds int        `json:"consecutive_fail_rounds"`
	ConsecutivePassRounds int        `json:"consecutive_pass_rounds"`
	Consecutive503Rounds  int        `json:"consecutive_503_rounds"`
	CooldownUntil         *time.Time `json:"cooldown_until"`
	NextCheckAt           *time.Time `json:"next_check_at"`
	LastCheckedAt         *time.Time `json:"last_checked_at"`
	LastRoundResult       string     `json:"last_round_result"`
	StreakSince           *time.Time `json:"streak_since"`
	Region                string     `json:"region"`
	RenewalOff            bool       `json:"renewal_off"`
	StopCode              int        `json:"stop_code"`
	StopReason            string     `json:"stop_reason"`
	StoppedAt             *time.Time `json:"stopped_at"`
	UpdatedAt             time.Time  `json:"updated_at"`
}

type AccountMonitorQuestionResult struct {
	QuestionID      int64  `json:"question_id"`
	QuestionName    string `json:"question_name"`
	Role            string `json:"role"`
	MatchMode       string `json:"match_mode"`
	ExpectedAnswer  string `json:"expected_answer"`
	Passed          bool   `json:"passed"`
	AnswerText      string `json:"answer_text"`
	HTTPStatus      int    `json:"http_status"`
	DurationMs      int    `json:"duration_ms"`
	Error           string `json:"error,omitempty"`
	ResponsePreview string `json:"response_preview,omitempty"`
}

type AccountMonitorRun struct {
	ID              int64                          `json:"id"`
	AccountID       int64                          `json:"account_id"`
	PolicyID        *int64                         `json:"policy_id"`
	TriggerSource   string                         `json:"trigger_source"`
	Model           string                         `json:"model"`
	RoundResult     string                         `json:"round_result"`
	DurationMs      int                            `json:"duration_ms"`
	HTTPStatus      int                            `json:"http_status"`
	ErrorMessage    string                         `json:"error_message,omitempty"`
	QuestionResults []AccountMonitorQuestionResult `json:"question_results"`
	CreatedAt       time.Time                      `json:"created_at"`
}

type AccountMonitorDispatchLog struct {
	ID           int64     `json:"id"`
	AccountID    int64     `json:"account_id"`
	AccountName  string    `json:"account_name,omitempty"`
	Action       string    `json:"action"`
	DryRun       bool      `json:"dry_run"`
	FromStatus   string    `json:"from_status"`
	ToStatus     string    `json:"to_status"`
	FromGroupIDs []int64   `json:"from_group_ids"`
	ToGroupIDs   []int64   `json:"to_group_ids"`
	Reason       string    `json:"reason"`
	CreatedAt    time.Time `json:"created_at"`
}

type AccountMonitorGroupOption struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
	Status   string `json:"status"`
}

// AccountMonitorAccountRow combines live account metadata, monitor state, effective policy, and recent runs.
type AccountMonitorAccountRow struct {
	AccountID            int64                           `json:"account_id"`
	AccountName          string                          `json:"account_name"`
	Platform             string                          `json:"platform"`
	AccountType          string                          `json:"account_type"`
	PlanType             string                          `json:"plan_type"`
	LiveStatus           string                          `json:"live_status"`
	Schedulable          bool                            `json:"schedulable"`
	ErrorMessage         string                          `json:"error_message"`
	ProxyName            string                          `json:"proxy_name"`
	ExpiresAt            *time.Time                      `json:"expires_at"`
	LastUsedAt           *time.Time                      `json:"last_used_at"`
	CurrentGroups        []AccountLifecycleGroupSnapshot `json:"current_groups"`
	HealthyGroups        []AccountLifecycleGroupSnapshot `json:"healthy_groups"`
	CanAutoMove          bool                            `json:"can_auto_move"` // true only for OAuth primary with >=1 healthy group
	HealthyGroupsBound   bool                            `json:"healthy_groups_bound"`
	EffectivePolicyID    *int64                          `json:"effective_policy_id"`
	EffectivePolicyName  string                          `json:"effective_policy_name"`
	EffectivePolicySrc   string                          `json:"effective_policy_source"` // account | status | default | disabled | none
	EffectiveModel       string                          `json:"effective_model"`
	StreakDays           float64                         `json:"streak_days"`
	UpgradeReady         bool                            `json:"upgrade_ready"`
	ExpiringSoon         bool                            `json:"expiring_soon"`
	State                AccountMonitorAccountState      `json:"state"`
	RecentRuns           []AccountMonitorRun             `json:"recent_runs"`
}

type AccountMonitorRegionStat struct {
	Region        string  `json:"region"`
	Total         int64   `json:"total"`
	Normal        int64   `json:"normal"`
	MildDegraded  int64   `json:"mild_degraded"`
	Degraded      int64   `json:"degraded"`
	Unknown       int64   `json:"unknown"`
	UpgradeReady  int64   `json:"upgrade_ready"`
	NormalRate    float64 `json:"normal_rate"`
	SurvivalRate  float64 `json:"survival_rate"`
}

type AccountMonitorSummary struct {
	TotalAccounts       int64                      `json:"total_accounts"`
	OAuthCount          int64                      `json:"oauth_count"`
	APIKeyCount         int64                      `json:"apikey_count"`
	NormalCount         int64                      `json:"normal_count"`
	MildDegradedCount   int64                      `json:"mild_degraded_count"`
	DegradedCount       int64                      `json:"degraded_count"`
	UnknownCount        int64                      `json:"unknown_count"`
	BoundHealthyCount   int64                      `json:"bound_healthy_count"`
	UnboundHealthyCount int64                      `json:"unbound_healthy_count"`
	StoppedCount        int64                      `json:"stopped_count"`
	PaidTotal           int64                      `json:"paid_total"`
	PaidNormal          int64                      `json:"paid_normal"`
	PaidNormalRate      *float64                   `json:"paid_normal_rate"`
	RegionStats         []AccountMonitorRegionStat `json:"region_stats"`
}

type AccountMonitorDashboardResponse struct {
	Config       AccountMonitorConfig        `json:"config"`
	Summary      AccountMonitorSummary       `json:"summary"`
	Accounts     []AccountMonitorAccountRow  `json:"accounts"`
	Questions    []AccountMonitorQuestion    `json:"questions"`
	Policies     []AccountMonitorPolicy      `json:"policies"`
	Groups       []AccountMonitorGroupOption `json:"groups"`
	DispatchLogs []AccountMonitorDispatchLog `json:"dispatch_logs"`
}

type UpdateAccountMonitorAccountInput struct {
	HealthyGroupIDs     *[]int64 `json:"healthy_group_ids"`
	PolicyID            *int64   `json:"policy_id"`
	ClearPolicyID       bool     `json:"clear_policy_id"`
	PolicyDisabled      *bool    `json:"policy_disabled"`
	AutoDispatchEnabled *bool    `json:"auto_dispatch_enabled"`
	MonitorStatus       *string  `json:"monitor_status"`
	Region              *string  `json:"region"`
	RenewalOff          *bool    `json:"renewal_off"`
}

type BatchHealthyGroupsInput struct {
	AccountIDs      []int64 `json:"account_ids"`
	Mode            string  `json:"mode"` // "set" | "from_current" | "clear"
	HealthyGroupIDs []int64 `json:"healthy_group_ids"`
}

type BatchHealthyGroupsResult struct {
	Updated int   `json:"updated"`
	Skipped int   `json:"skipped"`
	IDs     []int64 `json:"ids"`
}

type MonitorDeleteConflictError struct {
	Kind       string   `json:"kind"`
	BoundNames []string `json:"bound_names"`
}

func (e *MonitorDeleteConflictError) Error() string {
	return fmt.Sprintf("%s is referenced by: %s", e.Kind, strings.Join(e.BoundNames, ", "))
}

// EvaluateMonitorAnswer checks a model's response text against a question rule.
func EvaluateMonitorAnswer(answerText, expected, matchMode string) bool {
	ans := strings.TrimSpace(answerText)
	exp := strings.TrimSpace(expected)
	if ans == "" || exp == "" {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(matchMode)) {
	case MonitorMatchExact:
		return strings.EqualFold(ans, exp)
	case MonitorMatchNumber:
		// Standalone numeric token boundary: matches "21", "答案是21个", "21." but NOT "121" or "210".
		pattern := `(?:^|[^0-9])` + regexp.QuoteMeta(exp) + `(?:[^0-9]|$)`
		re, err := regexp.Compile(pattern)
		if err != nil {
			return false
		}
		return re.MatchString(ans)
	case MonitorMatchRegex:
		re, err := regexp.Compile(exp)
		if err != nil {
			return false
		}
		return re.MatchString(ans)
	case MonitorMatchContains, "":
		return strings.Contains(strings.ToLower(ans), strings.ToLower(exp))
	default:
		return strings.Contains(strings.ToLower(ans), strings.ToLower(exp))
	}
}

// GradeMonitorRound determines the canonical round verdict from per-question results.
// Rules:
//   - If no judge question completed cleanly (all errored/skipped), return error/skipped.
//   - If any judge question failed (answered wrong), return degraded.
//   - If all judge questions passed, and any observe question answered wrong, return wobble.
//   - Otherwise return normal.
func GradeMonitorRound(results []AccountMonitorQuestionResult) (roundResult string, hasJudge503 bool) {
	judgeEvaluated := 0
	judgeFailed := 0
	judgeErrored := 0
	observeFailed := 0
	anyCompleted := false

	for _, r := range results {
		isJudge := strings.ToLower(strings.TrimSpace(r.Role)) != MonitorRoleObserve
		if r.Error != "" {
			if isJudge {
				judgeErrored++
				if r.HTTPStatus == 503 || r.HTTPStatus == 529 {
					hasJudge503 = true
				}
			}
			continue
		}
		anyCompleted = true
		if isJudge {
			judgeEvaluated++
			if !r.Passed {
				judgeFailed++
			}
		} else if !r.Passed {
			observeFailed++
		}
	}

	if judgeEvaluated == 0 {
		if judgeErrored > 0 || !anyCompleted {
			return MonitorRoundError, hasJudge503
		}
		// Only observe questions ran; does not count as a judge round.
		return MonitorRoundSkipped, false
	}
	if judgeFailed > 0 {
		return MonitorRoundDegraded, false
	}
	if judgeErrored > 0 {
		// Some judge questions errored and none explicitly answered wrong -> treat as error round.
		return MonitorRoundError, hasJudge503
	}
	if observeFailed > 0 {
		return MonitorRoundWobble, false
	}
	return MonitorRoundNormal, false
}

// ComputeMonitorTargetGroups implements the exact 3-rule group transition model:
//   - normal        : remove [mild, degraded], add [healthy...]
//   - mild_degraded : if mild configured, remove [healthy..., degraded], add [mild]; else keep unchanged
//   - degraded      : if degraded configured, remove [healthy..., mild], add [degraded]; else keep unchanged
//
// Any groups outside {healthy..., mild, degraded} are NEVER touched.
// Returns (nextGroupIDs, changed, actionName).
func ComputeMonitorTargetGroups(
	currentGroupIDs []int64,
	healthyGroupIDs []int64,
	mildGroupID *int64,
	degradedGroupID *int64,
	targetStatus string,
) ([]int64, bool, string) {
	healthy := dedupePositiveInt64s(healthyGroupIDs)
	current := dedupePositiveInt64s(currentGroupIDs)
	if len(healthy) == 0 {
		return current, false, ""
	}

	removeSet := make(map[int64]struct{})
	addList := make([]int64, 0, len(healthy)+1)
	action := ""

	switch targetStatus {
	case AccountMonitorStatusNormal:
		if mildGroupID != nil && *mildGroupID > 0 {
			removeSet[*mildGroupID] = struct{}{}
		}
		if degradedGroupID != nil && *degradedGroupID > 0 {
			removeSet[*degradedGroupID] = struct{}{}
		}
		addList = append(addList, healthy...)
		action = "move_healthy"

	case AccountMonitorStatusMildDegraded:
		if mildGroupID == nil || *mildGroupID <= 0 {
			// Optional mild group not configured -> mark status only, do not move groups.
			return current, false, ""
		}
		for _, id := range healthy {
			removeSet[id] = struct{}{}
		}
		if degradedGroupID != nil && *degradedGroupID > 0 {
			removeSet[*degradedGroupID] = struct{}{}
		}
		addList = append(addList, *mildGroupID)
		action = "move_mild"

	case AccountMonitorStatusDegraded:
		if degradedGroupID == nil || *degradedGroupID <= 0 {
			return current, false, ""
		}
		for _, id := range healthy {
			removeSet[id] = struct{}{}
		}
		if mildGroupID != nil && *mildGroupID > 0 {
			removeSet[*mildGroupID] = struct{}{}
		}
		addList = append(addList, *degradedGroupID)
		action = "move_degraded"

	default:
		return current, false, ""
	}

	// Build next = (current \ removeSet) U addList
	nextMap := make(map[int64]struct{}, len(current)+len(addList))
	for _, id := range current {
		if _, rm := removeSet[id]; !rm {
			nextMap[id] = struct{}{}
		}
	}
	for _, id := range addList {
		if id > 0 {
			nextMap[id] = struct{}{}
		}
	}

	next := make([]int64, 0, len(nextMap))
	for id := range nextMap {
		next = append(next, id)
	}
	sort.Slice(next, func(i, j int) bool { return next[i] < next[j] })

	changed := !equalInt64Slices(current, next)
	return next, changed, action
}

func dedupePositiveInt64s(in []int64) []int64 {
	seen := make(map[int64]struct{}, len(in))
	out := make([]int64, 0, len(in))
	for _, v := range in {
		if v <= 0 {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func equalInt64Slices(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func IsValidMonitorDispatchMode(m string) bool {
	switch strings.TrimSpace(m) {
	case MonitorDispatchOff, MonitorDispatchShadow, MonitorDispatchActive:
		return true
	default:
		return false
	}
}

func IsValidMonitorStatus(s string) bool {
	switch strings.TrimSpace(s) {
	case AccountMonitorStatusUnknown, AccountMonitorStatusNormal, AccountMonitorStatusMildDegraded, AccountMonitorStatusDegraded:
		return true
	default:
		return false
	}
}

func IsValidMonitorMatchMode(m string) bool {
	switch strings.TrimSpace(m) {
	case MonitorMatchContains, MonitorMatchNumber, MonitorMatchExact, MonitorMatchRegex:
		return true
	default:
		return false
	}
}

func IsValidMonitorRole(r string) bool {
	switch strings.TrimSpace(r) {
	case MonitorRoleJudge, MonitorRoleObserve:
		return true
	default:
		return false
	}
}
