package service

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestEvaluateMonitorAnswer(t *testing.T) {
	// Contains (case-insensitive)
	require.True(t, EvaluateMonitorAnswer("Ciallo～(∠・ω< )⌒★", "(∠・ω< )", MonitorMatchContains))
	require.True(t, EvaluateMonitorAnswer("True", "true", MonitorMatchContains))
	require.False(t, EvaluateMonitorAnswer("False", "True", MonitorMatchContains))

	// Standalone number boundary ("21" must NOT match "121" or "210")
	require.True(t, EvaluateMonitorAnswer("21", "21", MonitorMatchNumber))
	require.True(t, EvaluateMonitorAnswer("答案是最少需要取出21个糖果。", "21", MonitorMatchNumber))
	require.True(t, EvaluateMonitorAnswer("The answer is 21.", "21", MonitorMatchNumber))
	require.False(t, EvaluateMonitorAnswer("The answer is 121.", "21", MonitorMatchNumber))
	require.False(t, EvaluateMonitorAnswer("The answer is 210.", "21", MonitorMatchNumber))

	// Exact
	require.True(t, EvaluateMonitorAnswer("  True  ", "true", MonitorMatchExact))
	require.False(t, EvaluateMonitorAnswer("True!", "true", MonitorMatchExact))

	// Regex
	require.True(t, EvaluateMonitorAnswer("Result: 21 candies", `(?i)result:\s*21`, MonitorMatchRegex))
}

func TestGradeMonitorRound(t *testing.T) {
	// Observe fail + Judge pass => wobble
	res, has503 := GradeMonitorRound([]AccountMonitorQuestionResult{
		{Role: MonitorRoleObserve, Passed: false},
		{Role: MonitorRoleJudge, Passed: true},
	})
	require.Equal(t, MonitorRoundWobble, res)
	require.False(t, has503)

	// Any judge fail => degraded
	res, has503 = GradeMonitorRound([]AccountMonitorQuestionResult{
		{Role: MonitorRoleObserve, Passed: true},
		{Role: MonitorRoleJudge, Passed: true},
		{Role: MonitorRoleJudge, Passed: false},
	})
	require.Equal(t, MonitorRoundDegraded, res)
	require.False(t, has503)

	// Judge 503 error => error + hasJudge503
	res, has503 = GradeMonitorRound([]AccountMonitorQuestionResult{
		{Role: MonitorRoleObserve, Passed: true},
		{Role: MonitorRoleJudge, Error: "HTTP 503", HTTPStatus: 503},
	})
	require.Equal(t, MonitorRoundError, res)
	require.True(t, has503)

	// All pass => normal
	res, has503 = GradeMonitorRound([]AccountMonitorQuestionResult{
		{Role: MonitorRoleObserve, Passed: true},
		{Role: MonitorRoleJudge, Passed: true},
	})
	require.Equal(t, MonitorRoundNormal, res)
	require.False(t, has503)
}

func TestComputeMonitorTargetGroups_ThreeRules(t *testing.T) {
	mild := int64(20)
	degraded := int64(30)
	healthy := []int64{1, 2}

	// Rule 1: Normal -> remove [20, 30], add [1, 2], keep unrelated group 99 untouched.
	next, changed, action := ComputeMonitorTargetGroups([]int64{30, 99}, healthy, &mild, &degraded, AccountMonitorStatusNormal)
	require.True(t, changed)
	require.Equal(t, "move_healthy", action)
	require.Equal(t, []int64{1, 2, 99}, next)

	// Rule 2: Mild degraded -> remove [1, 2, 30], add [20], keep unrelated group 99 untouched.
	next, changed, action = ComputeMonitorTargetGroups([]int64{1, 2, 99}, healthy, &mild, &degraded, AccountMonitorStatusMildDegraded)
	require.True(t, changed)
	require.Equal(t, "move_mild", action)
	require.Equal(t, []int64{20, 99}, next)

	// Rule 2 with mild group unset -> mark only, no group move.
	next, changed, action = ComputeMonitorTargetGroups([]int64{1, 2, 99}, healthy, nil, &degraded, AccountMonitorStatusMildDegraded)
	require.False(t, changed)
	require.Empty(t, action)
	require.Equal(t, []int64{1, 2, 99}, next)

	// Rule 3: Degraded -> remove [1, 2, 20], add [30], keep unrelated group 99 untouched.
	next, changed, action = ComputeMonitorTargetGroups([]int64{20, 99}, healthy, &mild, &degraded, AccountMonitorStatusDegraded)
	require.True(t, changed)
	require.Equal(t, "move_degraded", action)
	require.Equal(t, []int64{30, 99}, next)

	// Unbound healthy groups -> never move.
	next, changed, action = ComputeMonitorTargetGroups([]int64{1, 2}, nil, &mild, &degraded, AccountMonitorStatusDegraded)
	require.False(t, changed)
	require.Empty(t, action)
	require.Equal(t, []int64{1, 2}, next)
}

type stubMonitorRepo struct {
	mu           sync.Mutex
	cfg          AccountMonitorConfig
	questions    []AccountMonitorQuestion
	policies     []AccountMonitorPolicy
	states       map[int64]AccountMonitorAccountState
	runs         []AccountMonitorRun
	dispatchLogs []AccountMonitorDispatchLog
	liveAccounts []MonitorLiveAccount
	groups       []AccountMonitorGroupOption
}

func (r *stubMonitorRepo) GetConfig(_ context.Context, _ string) (*AccountMonitorConfig, error) {
	cp := r.cfg
	return &cp, nil
}
func (r *stubMonitorRepo) SaveConfig(_ context.Context, cfg *AccountMonitorConfig) (*AccountMonitorConfig, error) {
	r.cfg = *cfg
	cp := r.cfg
	return &cp, nil
}
func (r *stubMonitorRepo) ListQuestions(context.Context) ([]AccountMonitorQuestion, error) {
	return append([]AccountMonitorQuestion{}, r.questions...), nil
}
func (r *stubMonitorRepo) CreateQuestion(_ context.Context, q *AccountMonitorQuestion) (*AccountMonitorQuestion, error) {
	q.ID = int64(len(r.questions) + 1)
	r.questions = append(r.questions, *q)
	return q, nil
}
func (r *stubMonitorRepo) UpdateQuestion(_ context.Context, q *AccountMonitorQuestion) (*AccountMonitorQuestion, error) {
	for i := range r.questions {
		if r.questions[i].ID == q.ID {
			r.questions[i] = *q
		}
	}
	return q, nil
}
func (r *stubMonitorRepo) DeleteQuestion(_ context.Context, id int64) error {
	next := make([]AccountMonitorQuestion, 0, len(r.questions))
	for _, q := range r.questions {
		if q.ID != id {
			next = append(next, q)
		}
	}
	r.questions = next
	return nil
}
func (r *stubMonitorRepo) ReorderQuestions(context.Context, []int64) error { return nil }
func (r *stubMonitorRepo) ListPolicies(context.Context) ([]AccountMonitorPolicy, error) {
	return append([]AccountMonitorPolicy{}, r.policies...), nil
}
func (r *stubMonitorRepo) CreatePolicy(_ context.Context, p *AccountMonitorPolicy) (*AccountMonitorPolicy, error) {
	p.ID = int64(len(r.policies) + 1)
	r.policies = append(r.policies, *p)
	return p, nil
}
func (r *stubMonitorRepo) UpdatePolicy(_ context.Context, p *AccountMonitorPolicy) (*AccountMonitorPolicy, error) {
	for i := range r.policies {
		if r.policies[i].ID == p.ID {
			r.policies[i] = *p
		}
	}
	return p, nil
}
func (r *stubMonitorRepo) DeletePolicy(_ context.Context, id int64) error {
	next := make([]AccountMonitorPolicy, 0, len(r.policies))
	for _, p := range r.policies {
		if p.ID != id {
			next = append(next, p)
		}
	}
	r.policies = next
	return nil
}
func (r *stubMonitorRepo) ListAccountStates(context.Context) (map[int64]AccountMonitorAccountState, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := make(map[int64]AccountMonitorAccountState, len(r.states))
	for k, v := range r.states {
		cp[k] = v
	}
	return cp, nil
}
func (r *stubMonitorRepo) GetAccountState(_ context.Context, id int64) (*AccountMonitorAccountState, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if st, ok := r.states[id]; ok {
		return &st, nil
	}
	return &AccountMonitorAccountState{AccountID: id, HealthyGroupIDs: []int64{}, AutoDispatchEnabled: true, MonitorStatus: AccountMonitorStatusUnknown}, nil
}
func (r *stubMonitorRepo) UpsertAccountState(_ context.Context, st *AccountMonitorAccountState) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.states[st.AccountID] = *st
	return nil
}
func (r *stubMonitorRepo) InsertRun(_ context.Context, run *AccountMonitorRun) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	run.ID = int64(len(r.runs) + 1)
	r.runs = append(r.runs, *run)
	return nil
}
func (r *stubMonitorRepo) ListRecentRunsByAccounts(context.Context, []int64, int) (map[int64][]AccountMonitorRun, error) {
	return map[int64][]AccountMonitorRun{}, nil
}
func (r *stubMonitorRepo) ListRunsForAccount(context.Context, int64, int) ([]AccountMonitorRun, error) {
	return r.runs, nil
}
func (r *stubMonitorRepo) InsertDispatchLog(_ context.Context, entry *AccountMonitorDispatchLog) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.dispatchLogs = append(r.dispatchLogs, *entry)
	return nil
}
func (r *stubMonitorRepo) ListDispatchLogs(context.Context, int64, int) ([]AccountMonitorDispatchLog, error) {
	return r.dispatchLogs, nil
}
func (r *stubMonitorRepo) ListMonitorableAccounts(context.Context, string) ([]MonitorLiveAccount, error) {
	return r.liveAccounts, nil
}
func (r *stubMonitorRepo) ListPlatformGroups(context.Context, string) ([]AccountMonitorGroupOption, error) {
	return append([]AccountMonitorGroupOption{}, r.groups...), nil
}
func (r *stubMonitorRepo) CountRecent503ByAccount(context.Context, time.Time) (map[int64]int64, error) {
	return map[int64]int64{}, nil
}
func (r *stubMonitorRepo) LoadBuiltinConfigEncrypted(context.Context, string) (string, bool, error) {
	return "", false, nil
}
func (r *stubMonitorRepo) SaveBuiltinConfigEncrypted(context.Context, string, string) error {
	return nil
}

type stubMonitorAccountRepo struct {
	AccountRepository
	accounts    map[int64]*Account
	boundGroups map[int64][]int64
}

func (r *stubMonitorAccountRepo) GetByID(_ context.Context, id int64) (*Account, error) {
	if a, ok := r.accounts[id]; ok {
		return a, nil
	}
	return nil, ErrAccountNotFound
}
func (r *stubMonitorAccountRepo) BindGroups(_ context.Context, accountID int64, groupIDs []int64) error {
	r.boundGroups[accountID] = append([]int64{}, groupIDs...)
	if a, ok := r.accounts[accountID]; ok {
		a.GroupIDs = append([]int64{}, groupIDs...)
	}
	return nil
}
func (r *stubMonitorAccountRepo) SetSchedulable(_ context.Context, accountID int64, schedulable bool) error {
	if a, ok := r.accounts[accountID]; ok {
		a.Schedulable = schedulable
	}
	return nil
}

type stubMonitorProbeRunner struct {
	outcome monitorProbeOutcome
}

func (p *stubMonitorProbeRunner) ProbePrompt(context.Context, *Account, string, string, string, time.Duration) monitorProbeOutcome {
	return p.outcome
}

func TestAccountMonitorService_StateMachineAndThreeRuleDispatch(t *testing.T) {
	mildGroup := int64(20)
	degradedGroup := int64(30)
	defaultPolID := int64(1)

	repo := &stubMonitorRepo{
		cfg: AccountMonitorConfig{
			Platform:                  MonitorPlatformOpenAI,
			DispatchMode:              MonitorDispatchActive,
			MildDegradedGroupID:       &mildGroup,
			DegradedGroupID:           &degradedGroup,
			DefaultPolicyID:           &defaultPolID,
			DegradeRounds:             2,
			RecoverRounds:             1,
			MildReviewIntervalMinutes: 15,
			DegradedCooldownHours:     24,
			Obs503CountRetry:          true,
		},
		questions: []AccountMonitorQuestion{
			{ID: 1, Name: "糖果推理", Prompt: "candy", ExpectedAnswer: "21", MatchMode: MonitorMatchNumber, Role: MonitorRoleJudge, Enabled: true},
		},
		policies: []AccountMonitorPolicy{
			{ID: 1, Name: "默认策略", Model: "gpt-5.4", TimeoutSeconds: 30, QuestionIDs: []int64{1}},
		},
		states: map[int64]AccountMonitorAccountState{
			10: {AccountID: 10, HealthyGroupIDs: []int64{1, 2}, AutoDispatchEnabled: true, MonitorStatus: AccountMonitorStatusNormal},
			11: {AccountID: 11, HealthyGroupIDs: []int64{1, 2}, AutoDispatchEnabled: true, MonitorStatus: AccountMonitorStatusNormal},
		},
	}
	acctRepo := &stubMonitorAccountRepo{
		accounts: map[int64]*Account{
			10: {ID: 10, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, GroupIDs: []int64{1, 2, 99}},
			11: {ID: 11, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, GroupIDs: []int64{1, 2}},
		},
		boundGroups: map[int64][]int64{},
	}
	probe := &stubMonitorProbeRunner{outcome: monitorProbeOutcome{AnswerText: "wrong 19", HTTPStatus: 200}}
	svc := NewAccountMonitorService(repo, acctRepo, probe, nil)

	// Round 1 fail -> OAuth moves to mild_degraded group [20, 99]
	_, err := svc.ProbeAccount(context.Background(), 10, MonitorTriggerManual, nil)
	require.NoError(t, err)
	require.Equal(t, AccountMonitorStatusMildDegraded, repo.states[10].MonitorStatus)
	require.Equal(t, []int64{20, 99}, acctRepo.boundGroups[10])

	// Round 2 fail -> reaches DegradeRounds=2 -> moves to degraded group [30, 99]
	_, err = svc.ProbeAccount(context.Background(), 10, MonitorTriggerReview, nil)
	require.NoError(t, err)
	require.Equal(t, AccountMonitorStatusDegraded, repo.states[10].MonitorStatus)
	require.Equal(t, []int64{30, 99}, acctRepo.boundGroups[10])
	require.NotNil(t, repo.states[10].CooldownUntil)

	// Round 3 pass -> recovers to normal -> moves back to healthy groups [1, 2, 99]
	probe.outcome = monitorProbeOutcome{AnswerText: "最少需要 21 个", HTTPStatus: 200}
	_, err = svc.ProbeAccount(context.Background(), 10, MonitorTriggerCooldown, nil)
	require.NoError(t, err)
	require.Equal(t, AccountMonitorStatusNormal, repo.states[10].MonitorStatus)
	require.Equal(t, []int64{1, 2, 99}, acctRepo.boundGroups[10])

	// API Key account: monitors intelligence status, NEVER moves groups!
	probe.outcome = monitorProbeOutcome{AnswerText: "wrong 19", HTTPStatus: 200}
	_, err = svc.ProbeAccount(context.Background(), 11, MonitorTriggerManual, nil)
	require.NoError(t, err)
	require.Equal(t, AccountMonitorStatusMildDegraded, repo.states[11].MonitorStatus)
	_, moved := acctRepo.boundGroups[11]
	require.False(t, moved, "API key account must never have groups moved")
}

func TestAccountMonitorService_ShadowModeAndDeleteReferenceCheck(t *testing.T) {
	mildGroup := int64(20)
	degradedGroup := int64(30)
	defaultPolID := int64(1)
	repo := &stubMonitorRepo{
		cfg: AccountMonitorConfig{
			Platform:            MonitorPlatformOpenAI,
			DispatchMode:        MonitorDispatchShadow,
			MildDegradedGroupID: &mildGroup,
			DegradedGroupID:     &degradedGroup,
			DefaultPolicyID:     &defaultPolID,
			DegradeRounds:       2,
			RecoverRounds:       1,
		},
		questions: []AccountMonitorQuestion{
			{ID: 1, Name: "tibo探针", Prompt: "tibo", ExpectedAnswer: "True", MatchMode: MonitorMatchContains, Role: MonitorRoleJudge, Enabled: true},
		},
		policies: []AccountMonitorPolicy{
			{ID: 1, Name: "默认策略", Model: "gpt-5.4", TimeoutSeconds: 30, QuestionIDs: []int64{1}},
		},
		states: map[int64]AccountMonitorAccountState{
			10: {AccountID: 10, HealthyGroupIDs: []int64{1}, AutoDispatchEnabled: true, MonitorStatus: AccountMonitorStatusNormal},
		},
	}
	acctRepo := &stubMonitorAccountRepo{
		accounts: map[int64]*Account{
			10: {ID: 10, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, GroupIDs: []int64{1}},
		},
		boundGroups: map[int64][]int64{},
	}
	probe := &stubMonitorProbeRunner{outcome: monitorProbeOutcome{AnswerText: "False", HTTPStatus: 200}}
	svc := NewAccountMonitorService(repo, acctRepo, probe, nil)

	// Shadow mode: records dry_run log, does NOT call BindGroups!
	_, err := svc.ProbeAccount(context.Background(), 10, MonitorTriggerManual, nil)
	require.NoError(t, err)
	_, moved := acctRepo.boundGroups[10]
	require.False(t, moved, "shadow mode must not modify account groups")
	require.Len(t, repo.dispatchLogs, 1)
	require.True(t, repo.dispatchLogs[0].DryRun)
	require.Equal(t, "shadow_move_mild", repo.dispatchLogs[0].Action)

	// Deleting a referenced question without force_unbind returns MonitorDeleteConflictError
	err = svc.DeleteQuestion(context.Background(), 1, false)
	var conflictErr *MonitorDeleteConflictError
	require.ErrorAs(t, err, &conflictErr)
	require.Equal(t, []string{"默认策略"}, conflictErr.BoundNames)

	// With force_unbind=true, cleanly unbinds from policy and deletes
	require.NoError(t, svc.DeleteQuestion(context.Background(), 1, true))
	require.Empty(t, repo.questions)
	require.Empty(t, repo.policies[0].QuestionIDs)
}
