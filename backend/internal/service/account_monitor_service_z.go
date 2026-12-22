package service

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"math/rand"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// sub2api-z: 原生账号智商监控与「健康分组 + 微降智/降智」三规则自动调度服务。

const monitorSchedulerTickInterval = 30 * time.Second

// MonitorLiveAccount represents an active account loaded for the monitor dashboard.
type MonitorLiveAccount struct {
	ID           int64
	Name         string
	Platform     string
	Type         string
	PlanType     string
	Status       string
	Schedulable  bool
	ErrorMessage string
	ProxyName    string
	ExpiresAt    *time.Time
	LastUsedAt   *time.Time
	Groups       []AccountLifecycleGroupSnapshot
}

type AccountMonitorRepository interface {
	GetConfig(ctx context.Context, platform string) (*AccountMonitorConfig, error)
	SaveConfig(ctx context.Context, cfg *AccountMonitorConfig) (*AccountMonitorConfig, error)
	ListQuestions(ctx context.Context) ([]AccountMonitorQuestion, error)
	CreateQuestion(ctx context.Context, q *AccountMonitorQuestion) (*AccountMonitorQuestion, error)
	UpdateQuestion(ctx context.Context, q *AccountMonitorQuestion) (*AccountMonitorQuestion, error)
	DeleteQuestion(ctx context.Context, id int64) error
	ReorderQuestions(ctx context.Context, orderedIDs []int64) error
	ListPolicies(ctx context.Context) ([]AccountMonitorPolicy, error)
	CreatePolicy(ctx context.Context, p *AccountMonitorPolicy) (*AccountMonitorPolicy, error)
	UpdatePolicy(ctx context.Context, p *AccountMonitorPolicy) (*AccountMonitorPolicy, error)
	DeletePolicy(ctx context.Context, id int64) error
	ListAccountStates(ctx context.Context) (map[int64]AccountMonitorAccountState, error)
	GetAccountState(ctx context.Context, accountID int64) (*AccountMonitorAccountState, error)
	UpsertAccountState(ctx context.Context, st *AccountMonitorAccountState) error
	InsertRun(ctx context.Context, run *AccountMonitorRun) error
	ListRecentRunsByAccounts(ctx context.Context, accountIDs []int64, perAccountLimit int) (map[int64][]AccountMonitorRun, error)
	ListRunsForAccount(ctx context.Context, accountID int64, limit int) ([]AccountMonitorRun, error)
	InsertDispatchLog(ctx context.Context, entry *AccountMonitorDispatchLog) error
	ListDispatchLogs(ctx context.Context, accountID int64, limit int) ([]AccountMonitorDispatchLog, error)
	ListMonitorableAccounts(ctx context.Context, platform string) ([]MonitorLiveAccount, error)
	ListPlatformGroups(ctx context.Context, platform string) ([]AccountMonitorGroupOption, error)
	CountRecent503ByAccount(ctx context.Context, since time.Time) (map[int64]int64, error)
	LoadBuiltinConfigEncrypted(ctx context.Context, pluginKey string) (string, bool, error)
	SaveBuiltinConfigEncrypted(ctx context.Context, pluginKey, ciphertext string) error
}

type AccountMonitorService struct {
	repo             AccountMonitorRepository
	accountRepo      AccountRepository
	probeRunner      MonitorProbeRunner
	lifecycleService *AccountLifecycleService
	legacySource     LegacyPluginDataSource
	builtin          *BuiltinAccountMonitorService

	ctx        context.Context
	cancel     context.CancelFunc
	wg         sync.WaitGroup
	startOnce  sync.Once
	stopOnce   sync.Once
	probingMu  sync.Mutex
	inFlight   map[int64]struct{}
}

func NewAccountMonitorService(
	repo AccountMonitorRepository,
	accountRepo AccountRepository,
	probeRunner MonitorProbeRunner,
	lifecycleService *AccountLifecycleService,
) *AccountMonitorService {
	ctx, cancel := context.WithCancel(context.Background())
	return &AccountMonitorService{
		repo:             repo,
		accountRepo:      accountRepo,
		probeRunner:      probeRunner,
		lifecycleService: lifecycleService,
		ctx:              ctx,
		cancel:           cancel,
		inFlight:         make(map[int64]struct{}),
	}
}

// SetLegacyPluginSource wires optional read-only access to legacy local.account-monitor plugin data.
func (s *AccountMonitorService) SetLegacyPluginSource(src LegacyPluginDataSource) {
	if s != nil {
		s.legacySource = src
	}
}

// SetBuiltinMonitor attaches the native in-process account-monitor engine and UI handler.
func (s *AccountMonitorService) SetBuiltinMonitor(b *BuiltinAccountMonitorService) {
	if s != nil {
		s.builtin = b
	}
}

// BuiltinHandler returns the HTTP handler serving /account-monitor/ and /account-monitor/api/*.
func (s *AccountMonitorService) BuiltinHandler() http.Handler {
	if s == nil || s.builtin == nil {
		return http.NotFoundHandler()
	}
	return s.builtin.Handler()
}

func (s *AccountMonitorService) Start() {
	if s == nil || s.repo == nil {
		return
	}
	s.startOnce.Do(func() {
		if s.builtin != nil {
			// Built-in account-monitor owns all periodic checks and auto-dispatch;
			// skip the superseded legacy scheduler ticker to avoid duplicate polling.
			s.builtin.Start()
			return
		}
		s.wg.Add(1)
		go s.runSchedulerLoop()
	})
}

func (s *AccountMonitorService) Stop() {
	if s == nil {
		return
	}
	s.stopOnce.Do(func() {
		if s.builtin != nil {
			s.builtin.Stop()
		}
		s.cancel()
		s.wg.Wait()
	})
}

func (s *AccountMonitorService) runSchedulerLoop() {
	defer s.wg.Done()
	ticker := time.NewTicker(monitorSchedulerTickInterval)
	defer ticker.Stop()

	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(s.ctx, 2*time.Minute)
			s.tickScheduler(ctx)
			cancel()
		}
	}
}

func (s *AccountMonitorService) tickScheduler(ctx context.Context) {
	if s == nil || s.repo == nil || s.probeRunner == nil {
		return
	}
	cfg, err := s.repo.GetConfig(ctx, MonitorPlatformOpenAI)
	if err != nil || cfg == nil || cfg.DispatchMode == MonitorDispatchOff {
		return
	}
	accounts, err := s.repo.ListMonitorableAccounts(ctx, MonitorPlatformOpenAI)
	if err != nil || len(accounts) == 0 {
		return
	}
	states, err := s.repo.ListAccountStates(ctx)
	if err != nil {
		return
	}
	policies, err := s.repo.ListPolicies(ctx)
	if err != nil {
		return
	}
	policyMap := make(map[int64]AccountMonitorPolicy, len(policies))
	for _, p := range policies {
		policyMap[p.ID] = p
	}

	now := time.Now().UTC()

	// Optional 503 observation window check for normal OAuth accounts.
	var recent503 map[int64]int64
	if cfg.Obs503Enabled && cfg.Obs503WindowMinutes > 0 && cfg.Obs503Threshold > 0 {
		recent503, _ = s.repo.CountRecent503ByAccount(ctx, now.Add(-time.Duration(cfg.Obs503WindowMinutes)*time.Minute))
	}

	type dueJob struct {
		accountID int64
		trigger   string
	}
	jobs := make([]dueJob, 0)

	for _, acc := range accounts {
		if acc.Status != StatusActive {
			continue
		}
		st, ok := states[acc.ID]
		if !ok {
			st = AccountMonitorAccountState{
				AccountID:           acc.ID,
				HealthyGroupIDs:     []int64{},
				AutoDispatchEnabled: true,
				MonitorStatus:       AccountMonitorStatusUnknown,
			}
		}
		if st.StopCode > 0 {
			continue
		}

		// Trigger 503 observation transition from normal -> mild_degraded if enabled.
		if acc.Type != AccountTypeAPIKey && cfg.Obs503Enabled && st.AutoDispatchEnabled &&
			(st.MonitorStatus == AccountMonitorStatusNormal || st.MonitorStatus == AccountMonitorStatusUnknown) &&
			recent503[acc.ID] >= int64(cfg.Obs503Threshold) {
			s.transitionBy503Observation(ctx, cfg, acc, &st, recent503[acc.ID])
			continue
		}

		// Cooldown check for degraded accounts.
		if st.MonitorStatus == AccountMonitorStatusDegraded && st.CooldownUntil != nil {
			if now.Before(*st.CooldownUntil) {
				continue
			}
			jobs = append(jobs, dueJob{accountID: acc.ID, trigger: MonitorTriggerCooldown})
			continue
		}

		// Mild degraded review cadence.
		if st.MonitorStatus == AccountMonitorStatusMildDegraded && st.AutoDispatchEnabled {
			if st.NextCheckAt == nil || !now.Before(*st.NextCheckAt) {
				jobs = append(jobs, dueJob{accountID: acc.ID, trigger: MonitorTriggerReview})
			}
			continue
		}

		// Policy scheduled check (covers both OAuth primary and API Key accounts).
		pol, src := resolveEffectiveMonitorPolicy(cfg, &st, policyMap)
		if pol == nil || src == "disabled" || !pol.ScheduleEnabled || pol.IntervalMinutes <= 0 {
			continue
		}
		if st.NextCheckAt == nil || !now.Before(*st.NextCheckAt) {
			jobs = append(jobs, dueJob{accountID: acc.ID, trigger: MonitorTriggerSchedule})
		}
	}

	if len(jobs) == 0 {
		return
	}
	maxConc := cfg.MaxConcurrentProbes
	if maxConc <= 0 || maxConc > 10 {
		maxConc = 3
	}
	sem := make(chan struct{}, maxConc)
	var wg sync.WaitGroup
	for _, job := range jobs {
		if ctx.Err() != nil {
			break
		}
		sem <- struct{}{}
		wg.Add(1)
		go func(j dueJob) {
			defer wg.Done()
			defer func() { <-sem }()
			if _, err := s.ProbeAccount(ctx, j.accountID, j.trigger, nil); err != nil {
				slog.Debug("account_monitor_scheduled_probe_finished", "account_id", j.accountID, "trigger", j.trigger, "error", err)
			}
		}(job)
	}
	wg.Wait()
}

func (s *AccountMonitorService) GetDashboard(ctx context.Context, platform string) (*AccountMonitorDashboardResponse, error) {
	if strings.TrimSpace(platform) == "" {
		platform = MonitorPlatformOpenAI
	}
	cfg, err := s.repo.GetConfig(ctx, platform)
	if err != nil {
		return nil, err
	}
	questions, err := s.repo.ListQuestions(ctx)
	if err != nil {
		return nil, err
	}
	policies, err := s.repo.ListPolicies(ctx)
	if err != nil {
		return nil, err
	}
	groups, err := s.repo.ListPlatformGroups(ctx, platform)
	if err != nil {
		return nil, err
	}
	liveAccounts, err := s.repo.ListMonitorableAccounts(ctx, platform)
	if err != nil {
		return nil, err
	}
	states, err := s.repo.ListAccountStates(ctx)
	if err != nil {
		return nil, err
	}
	dispatchLogs, err := s.repo.ListDispatchLogs(ctx, 0, 50)
	if err != nil {
		dispatchLogs = []AccountMonitorDispatchLog{}
	}

	// Build lookup maps.
	groupNameMap := make(map[int64]string, len(groups))
	for _, g := range groups {
		groupNameMap[g.ID] = g.Name
	}

	policyMap := make(map[int64]AccountMonitorPolicy, len(policies))
	qUsage := make(map[int64][]string)
	for i := range policies {
		p := &policies[i]
		if cfg.DefaultPolicyID != nil && *cfg.DefaultPolicyID == p.ID {
			p.UsedBySlots = append(p.UsedBySlots, "默认策略")
		}
		if cfg.StatusPolicyNormalID != nil && *cfg.StatusPolicyNormalID == p.ID {
			p.UsedBySlots = append(p.UsedBySlots, "正常状态策略")
		}
		if cfg.StatusPolicyMildID != nil && *cfg.StatusPolicyMildID == p.ID {
			p.UsedBySlots = append(p.UsedBySlots, "微降智策略")
		}
		if cfg.StatusPolicyDegradedID != nil && *cfg.StatusPolicyDegradedID == p.ID {
			p.UsedBySlots = append(p.UsedBySlots, "降智策略")
		}
		for _, qid := range p.QuestionIDs {
			qUsage[qid] = append(qUsage[qid], p.Name)
		}
	}
	for i := range questions {
		questions[i].UsedByPolicies = qUsage[questions[i].ID]
	}

	accountIDs := make([]int64, 0, len(liveAccounts))
	policyAccountCounts := make(map[int64]int64)
	for _, acc := range liveAccounts {
		accountIDs = append(accountIDs, acc.ID)
		if st, ok := states[acc.ID]; ok && st.PolicyID != nil {
			policyAccountCounts[*st.PolicyID]++
		}
	}
	for i := range policies {
		policies[i].UsedByAccounts = policyAccountCounts[policies[i].ID]
		policyMap[policies[i].ID] = policies[i]
	}

	runsByAccount, err := s.repo.ListRecentRunsByAccounts(ctx, accountIDs, 20)
	if err != nil {
		runsByAccount = map[int64][]AccountMonitorRun{}
	}

	now := time.Now().UTC()
	upgradeDays := cfg.UpgradeDays
	if upgradeDays <= 0 {
		upgradeDays = 9
	}
	expiryDays := cfg.ExpiryDays
	if expiryDays <= 0 {
		expiryDays = 7
	}

	rows := make([]AccountMonitorAccountRow, 0, len(liveAccounts))
	summary := AccountMonitorSummary{}
	regionMap := make(map[string]*AccountMonitorRegionStat)

	for _, acc := range liveAccounts {
		st, ok := states[acc.ID]
		if !ok {
			st = AccountMonitorAccountState{
				AccountID:           acc.ID,
				HealthyGroupIDs:     []int64{},
				AutoDispatchEnabled: true,
				MonitorStatus:       AccountMonitorStatusUnknown,
			}
		}
		if st.MonitorStatus == "" {
			st.MonitorStatus = AccountMonitorStatusUnknown
		}
		healthySnaps := make([]AccountLifecycleGroupSnapshot, 0, len(st.HealthyGroupIDs))
		for _, gid := range st.HealthyGroupIDs {
			name := groupNameMap[gid]
			if name == "" {
				name = fmt.Sprintf("#%d", gid)
			}
			healthySnaps = append(healthySnaps, AccountLifecycleGroupSnapshot{ID: gid, Name: name})
		}

		isAPIKey := acc.Type == AccountTypeAPIKey
		bound := len(st.HealthyGroupIDs) > 0
		canAutoMove := !isAPIKey && bound

		effPol, effSrc := resolveEffectiveMonitorPolicy(cfg, &st, policyMap)
		var effPolID *int64
		var effPolName, effModel string
		if effPol != nil {
			idCopy := effPol.ID
			effPolID = &idCopy
			effPolName = effPol.Name
			effModel = effPol.Model
		}

		streakDays := 0.0
		if st.MonitorStatus == AccountMonitorStatusNormal && st.StreakSince != nil && !st.StreakSince.IsZero() && now.After(*st.StreakSince) {
			streakDays = math.Round(now.Sub(*st.StreakSince).Hours()/24*10) / 10
		}
		upgradeReady := streakDays >= float64(upgradeDays)
		expiringSoon := false
		if acc.ExpiresAt != nil && acc.ExpiresAt.After(now) && acc.ExpiresAt.Sub(now) <= time.Duration(expiryDays)*24*time.Hour {
			expiringSoon = true
		}

		recentRuns := runsByAccount[acc.ID]
		if recentRuns == nil {
			recentRuns = []AccountMonitorRun{}
		}

		rows = append(rows, AccountMonitorAccountRow{
			AccountID:           acc.ID,
			AccountName:         acc.Name,
			Platform:            acc.Platform,
			AccountType:         acc.Type,
			PlanType:            acc.PlanType,
			LiveStatus:          acc.Status,
			Schedulable:         acc.Schedulable,
			ErrorMessage:        acc.ErrorMessage,
			ProxyName:           acc.ProxyName,
			ExpiresAt:           acc.ExpiresAt,
			LastUsedAt:          acc.LastUsedAt,
			CurrentGroups:       acc.Groups,
			HealthyGroups:       healthySnaps,
			CanAutoMove:         canAutoMove,
			HealthyGroupsBound:  bound,
			EffectivePolicyID:   effPolID,
			EffectivePolicyName: effPolName,
			EffectivePolicySrc:  effSrc,
			EffectiveModel:      effModel,
			StreakDays:          streakDays,
			UpgradeReady:        upgradeReady,
			ExpiringSoon:        expiringSoon,
			State:               st,
			RecentRuns:          recentRuns,
		})

		summary.TotalAccounts++
		if isAPIKey {
			summary.APIKeyCount++
		} else {
			summary.OAuthCount++
			if bound {
				summary.BoundHealthyCount++
			} else {
				summary.UnboundHealthyCount++
			}
		}
		if st.StopCode > 0 {
			summary.StoppedCount++
		}
		switch st.MonitorStatus {
		case AccountMonitorStatusNormal:
			summary.NormalCount++
		case AccountMonitorStatusMildDegraded:
			summary.MildDegradedCount++
		case AccountMonitorStatusDegraded:
			summary.DegradedCount++
		default:
			summary.UnknownCount++
		}

		// Paid OAuth accounts stats & region breakdown.
		if !isAPIKey && acc.PlanType != "" && acc.PlanType != "free" && acc.PlanType != "api" {
			summary.PaidTotal++
			if st.MonitorStatus == AccountMonitorStatusNormal {
				summary.PaidNormal++
			}
			regKey := strings.TrimSpace(st.Region)
			if regKey == "" {
				regKey = "未设置"
			}
			rs, exists := regionMap[regKey]
			if !exists {
				rs = &AccountMonitorRegionStat{Region: regKey}
				regionMap[regKey] = rs
			}
			rs.Total++
			switch st.MonitorStatus {
			case AccountMonitorStatusNormal:
				rs.Normal++
			case AccountMonitorStatusMildDegraded:
				rs.MildDegraded++
			case AccountMonitorStatusDegraded:
				rs.Degraded++
			default:
				rs.Unknown++
			}
			if upgradeReady {
				rs.UpgradeReady++
			}
		}
	}

	if summary.PaidTotal > 0 {
		rate := roundTo2(float64(summary.PaidNormal) * 100 / float64(summary.PaidTotal))
		summary.PaidNormalRate = &rate
	}
	regionStats := make([]AccountMonitorRegionStat, 0, len(regionMap))
	for _, rs := range regionMap {
		if rs.Total > 0 {
			rs.NormalRate = roundTo2(float64(rs.Normal) * 100 / float64(rs.Total))
			rs.SurvivalRate = roundTo2(float64(rs.UpgradeReady) * 100 / float64(rs.Total))
		}
		regionStats = append(regionStats, *rs)
	}
	sort.Slice(regionStats, func(i, j int) bool {
		if regionStats[i].Region == "未设置" {
			return false
		}
		if regionStats[j].Region == "未设置" {
			return true
		}
		if regionStats[i].Total != regionStats[j].Total {
			return regionStats[i].Total > regionStats[j].Total
		}
		return regionStats[i].Region < regionStats[j].Region
	})
	summary.RegionStats = regionStats

	return &AccountMonitorDashboardResponse{
		Config:       *cfg,
		Summary:      summary,
		Accounts:     rows,
		Questions:    questions,
		Policies:     policies,
		Groups:       groups,
		DispatchLogs: dispatchLogs,
	}, nil
}

func (s *AccountMonitorService) SaveConfig(ctx context.Context, cfg *AccountMonitorConfig) (*AccountMonitorConfig, error) {
	if cfg == nil {
		return nil, fmt.Errorf("invalid config")
	}
	if strings.TrimSpace(cfg.Platform) == "" {
		cfg.Platform = MonitorPlatformOpenAI
	}
	if !IsValidMonitorDispatchMode(cfg.DispatchMode) {
		return nil, fmt.Errorf("invalid dispatch_mode: %s", cfg.DispatchMode)
	}
	if cfg.MildDegradedGroupID != nil && cfg.DegradedGroupID != nil && *cfg.MildDegradedGroupID == *cfg.DegradedGroupID {
		return nil, fmt.Errorf("mild_degraded_group_id and degraded_group_id must be different groups")
	}
	if cfg.DegradeRounds < 1 || cfg.DegradeRounds > 20 {
		cfg.DegradeRounds = 2
	}
	if cfg.RecoverRounds < 1 || cfg.RecoverRounds > 20 {
		cfg.RecoverRounds = 1
	}
	if cfg.MildReviewIntervalMinutes < 1 || cfg.MildReviewIntervalMinutes > 1440 {
		cfg.MildReviewIntervalMinutes = 15
	}
	if cfg.DegradedCooldownHours < 1 || cfg.DegradedCooldownHours > 720 {
		cfg.DegradedCooldownHours = 24
	}
	if cfg.StreakIgnoreHours < 0 || cfg.StreakIgnoreHours > 168 {
		cfg.StreakIgnoreHours = 2
	}
	if cfg.UpgradeDays < 1 || cfg.UpgradeDays > 3650 {
		cfg.UpgradeDays = 9
	}
	if cfg.ExpiryDays < 1 || cfg.ExpiryDays > 3650 {
		cfg.ExpiryDays = 7
	}
	if cfg.Obs503WindowMinutes < 1 || cfg.Obs503WindowMinutes > 1440 {
		cfg.Obs503WindowMinutes = 10
	}
	if cfg.Obs503Threshold < 1 || cfg.Obs503Threshold > 1000 {
		cfg.Obs503Threshold = 5
	}
	if cfg.MinNormalReserve < 0 {
		cfg.MinNormalReserve = 0
	}
	if cfg.MaxConcurrentProbes < 1 || cfg.MaxConcurrentProbes > 10 {
		cfg.MaxConcurrentProbes = 3
	}
	// Normalize & deduplicate stop_codes in 400..599.
	codeSet := make(map[int]struct{})
	cleanCodes := make([]int, 0, len(cfg.StopCodes))
	for _, c := range cfg.StopCodes {
		if c >= 400 && c <= 599 {
			if _, ok := codeSet[c]; !ok {
				codeSet[c] = struct{}{}
				cleanCodes = append(cleanCodes, c)
			}
		}
	}
	sort.Ints(cleanCodes)
	cfg.StopCodes = cleanCodes
	return s.repo.SaveConfig(ctx, cfg)
}

func (s *AccountMonitorService) CreateQuestion(ctx context.Context, q *AccountMonitorQuestion) (*AccountMonitorQuestion, error) {
	if err := validateMonitorQuestion(q); err != nil {
		return nil, err
	}
	return s.repo.CreateQuestion(ctx, q)
}

func (s *AccountMonitorService) UpdateQuestion(ctx context.Context, q *AccountMonitorQuestion) (*AccountMonitorQuestion, error) {
	if q == nil || q.ID <= 0 {
		return nil, fmt.Errorf("invalid question id")
	}
	if err := validateMonitorQuestion(q); err != nil {
		return nil, err
	}
	return s.repo.UpdateQuestion(ctx, q)
}

func (s *AccountMonitorService) DeleteQuestion(ctx context.Context, id int64, forceUnbind bool) error {
	if id <= 0 {
		return fmt.Errorf("invalid question id")
	}
	policies, err := s.repo.ListPolicies(ctx)
	if err != nil {
		return err
	}
	boundNames := make([]string, 0)
	boundPolicies := make([]AccountMonitorPolicy, 0)
	for _, p := range policies {
		for _, qid := range p.QuestionIDs {
			if qid == id {
				boundNames = append(boundNames, p.Name)
				boundPolicies = append(boundPolicies, p)
				break
			}
		}
	}
	if len(boundNames) > 0 && !forceUnbind {
		return &MonitorDeleteConflictError{Kind: "question", BoundNames: boundNames}
	}
	for _, p := range boundPolicies {
		nextIDs := make([]int64, 0, len(p.QuestionIDs))
		for _, qid := range p.QuestionIDs {
			if qid != id {
				nextIDs = append(nextIDs, qid)
			}
		}
		p.QuestionIDs = nextIDs
		if _, err := s.repo.UpdatePolicy(ctx, &p); err != nil {
			return err
		}
	}
	return s.repo.DeleteQuestion(ctx, id)
}

func (s *AccountMonitorService) ReorderQuestions(ctx context.Context, orderedIDs []int64) error {
	if len(orderedIDs) == 0 {
		return nil
	}
	return s.repo.ReorderQuestions(ctx, orderedIDs)
}

func (s *AccountMonitorService) ImportQuestions(ctx context.Context, items []AccountMonitorQuestion, replaceAll bool) ([]AccountMonitorQuestion, error) {
	if len(items) == 0 {
		return nil, fmt.Errorf("no questions provided")
	}
	for i := range items {
		if err := validateMonitorQuestion(&items[i]); err != nil {
			return nil, fmt.Errorf("question #%d: %w", i+1, err)
		}
	}
	if replaceAll {
		existing, err := s.repo.ListQuestions(ctx)
		if err != nil {
			return nil, err
		}
		for _, ex := range existing {
			if err := s.DeleteQuestion(ctx, ex.ID, true); err != nil {
				return nil, err
			}
		}
	}
	created := make([]AccountMonitorQuestion, 0, len(items))
	for i := range items {
		q := items[i]
		q.ID = 0
		if q.SortOrder <= 0 {
			q.SortOrder = i + 1
		}
		saved, err := s.repo.CreateQuestion(ctx, &q)
		if err != nil {
			return nil, err
		}
		created = append(created, *saved)
	}
	return created, nil
}

func (s *AccountMonitorService) CreatePolicy(ctx context.Context, p *AccountMonitorPolicy) (*AccountMonitorPolicy, error) {
	if err := validateMonitorPolicy(p); err != nil {
		return nil, err
	}
	return s.repo.CreatePolicy(ctx, p)
}

func (s *AccountMonitorService) UpdatePolicy(ctx context.Context, p *AccountMonitorPolicy) (*AccountMonitorPolicy, error) {
	if p == nil || p.ID <= 0 {
		return nil, fmt.Errorf("invalid policy id")
	}
	if err := validateMonitorPolicy(p); err != nil {
		return nil, err
	}
	return s.repo.UpdatePolicy(ctx, p)
}

func (s *AccountMonitorService) DeletePolicy(ctx context.Context, id int64, forceUnbind bool) error {
	if id <= 0 {
		return fmt.Errorf("invalid policy id")
	}
	cfg, _ := s.repo.GetConfig(ctx, MonitorPlatformOpenAI)
	states, _ := s.repo.ListAccountStates(ctx)
	boundNames := make([]string, 0)
	if cfg != nil {
		if cfg.DefaultPolicyID != nil && *cfg.DefaultPolicyID == id {
			boundNames = append(boundNames, "全局默认策略")
		}
		if cfg.StatusPolicyNormalID != nil && *cfg.StatusPolicyNormalID == id {
			boundNames = append(boundNames, "正常状态策略")
		}
		if cfg.StatusPolicyMildID != nil && *cfg.StatusPolicyMildID == id {
			boundNames = append(boundNames, "微降智策略")
		}
		if cfg.StatusPolicyDegradedID != nil && *cfg.StatusPolicyDegradedID == id {
			boundNames = append(boundNames, "降智策略")
		}
	}
	acctCnt := 0
	for _, st := range states {
		if st.PolicyID != nil && *st.PolicyID == id {
			acctCnt++
		}
	}
	if acctCnt > 0 {
		boundNames = append(boundNames, fmt.Sprintf("%d 个单账号策略覆盖", acctCnt))
	}
	if len(boundNames) > 0 && !forceUnbind {
		return &MonitorDeleteConflictError{Kind: "policy", BoundNames: boundNames}
	}
	return s.repo.DeletePolicy(ctx, id)
}

func (s *AccountMonitorService) UpdateAccountState(ctx context.Context, accountID int64, input *UpdateAccountMonitorAccountInput) (*AccountMonitorAccountState, error) {
	if accountID <= 0 || input == nil {
		return nil, fmt.Errorf("invalid input")
	}
	acc, err := s.accountRepo.GetByID(ctx, accountID)
	if err != nil {
		return nil, err
	}
	st, err := s.repo.GetAccountState(ctx, accountID)
	if err != nil {
		return nil, err
	}
	cfg, err := s.repo.GetConfig(ctx, acc.Platform)
	if err != nil {
		return nil, err
	}

	if input.HealthyGroupIDs != nil {
		if acc.Type == AccountTypeAPIKey {
			st.HealthyGroupIDs = []int64{}
		} else {
			st.HealthyGroupIDs = filterOutDegradedGroups(dedupePositiveInt64s(*input.HealthyGroupIDs), cfg)
		}
	}
	if input.ClearPolicyID {
		st.PolicyID = nil
	} else if input.PolicyID != nil {
		idCopy := *input.PolicyID
		st.PolicyID = &idCopy
	}
	if input.PolicyDisabled != nil {
		st.PolicyDisabled = *input.PolicyDisabled
	}
	if input.AutoDispatchEnabled != nil {
		st.AutoDispatchEnabled = *input.AutoDispatchEnabled
	}
	if input.Region != nil {
		st.Region = truncateLifecycleText(*input.Region, 64)
	}
	if input.RenewalOff != nil {
		st.RenewalOff = *input.RenewalOff
	}

	prevStatus := st.MonitorStatus
	statusChanged := false
	if input.MonitorStatus != nil {
		nextStatus := strings.TrimSpace(*input.MonitorStatus)
		if !IsValidMonitorStatus(nextStatus) {
			return nil, fmt.Errorf("invalid monitor_status: %s", nextStatus)
		}
		if nextStatus != prevStatus {
			st.MonitorStatus = nextStatus
			st.ConsecutiveFailRounds = 0
			st.ConsecutivePassRounds = 0
			st.Consecutive503Rounds = 0
			now := time.Now().UTC()
			if nextStatus == AccountMonitorStatusNormal {
				st.CooldownUntil = nil
				st.StreakSince = &now
			} else if nextStatus == AccountMonitorStatusDegraded {
				cd := now.Add(time.Duration(cfg.DegradedCooldownHours) * time.Hour)
				st.CooldownUntil = &cd
				st.StreakSince = nil
			} else {
				st.CooldownUntil = nil
			}
			statusChanged = true
		}
	}

	if err := s.repo.UpsertAccountState(ctx, st); err != nil {
		return nil, err
	}

	if statusChanged {
		s.recordLifecycleDegradationEvent(accountID, prevStatus, st.MonitorStatus, "管理员手动调整状态")
		if acc.Type != AccountTypeAPIKey && len(st.HealthyGroupIDs) > 0 && cfg.DispatchMode != MonitorDispatchOff {
			s.applyThreeRuleGroupMove(ctx, cfg, acc, st, prevStatus, st.MonitorStatus, "管理员手动调整监控状态", true)
		}
	}
	return st, nil
}

func (s *AccountMonitorService) BatchSetHealthyGroups(ctx context.Context, input *BatchHealthyGroupsInput) (*BatchHealthyGroupsResult, error) {
	if input == nil || len(input.AccountIDs) == 0 {
		return nil, fmt.Errorf("account_ids required")
	}
	cfg, err := s.repo.GetConfig(ctx, MonitorPlatformOpenAI)
	if err != nil {
		return nil, err
	}
	liveAccounts, err := s.repo.ListMonitorableAccounts(ctx, MonitorPlatformOpenAI)
	if err != nil {
		return nil, err
	}
	liveByID := make(map[int64]MonitorLiveAccount, len(liveAccounts))
	for _, a := range liveAccounts {
		liveByID[a.ID] = a
	}

	res := &BatchHealthyGroupsResult{IDs: make([]int64, 0, len(input.AccountIDs))}
	for _, id := range dedupePositiveInt64s(input.AccountIDs) {
		acc, ok := liveByID[id]
		if !ok || acc.Type == AccountTypeAPIKey {
			res.Skipped++
			continue
		}
		st, err := s.repo.GetAccountState(ctx, id)
		if err != nil {
			res.Skipped++
			continue
		}
		switch strings.TrimSpace(input.Mode) {
		case "clear":
			st.HealthyGroupIDs = []int64{}
		case "from_current":
			curIDs := make([]int64, 0, len(acc.Groups))
			for _, g := range acc.Groups {
				curIDs = append(curIDs, g.ID)
			}
			st.HealthyGroupIDs = filterOutDegradedGroups(dedupePositiveInt64s(curIDs), cfg)
		case "set", "":
			st.HealthyGroupIDs = filterOutDegradedGroups(dedupePositiveInt64s(input.HealthyGroupIDs), cfg)
		default:
			return nil, fmt.Errorf("invalid batch mode: %s", input.Mode)
		}
		if err := s.repo.UpsertAccountState(ctx, st); err != nil {
			res.Skipped++
			continue
		}
		res.Updated++
		res.IDs = append(res.IDs, id)
	}
	return res, nil
}

func (s *AccountMonitorService) ProbeAccount(ctx context.Context, accountID int64, trigger string, overridePolicyID *int64) (*AccountMonitorRun, error) {
	if accountID <= 0 {
		return nil, fmt.Errorf("invalid account id")
	}
	if s.probeRunner == nil {
		return nil, fmt.Errorf("probe runner unavailable")
	}
	if trigger == "" {
		trigger = MonitorTriggerManual
	}

	if !s.tryBeginProbe(accountID) {
		return nil, fmt.Errorf("account %d is already being probed", accountID)
	}
	defer s.endProbe(accountID)

	acc, err := s.accountRepo.GetByID(ctx, accountID)
	if err != nil {
		return nil, err
	}
	if acc.IsShadow() {
		return nil, fmt.Errorf("spark shadow accounts are excluded from intelligence monitor")
	}

	cfg, err := s.repo.GetConfig(ctx, acc.Platform)
	if err != nil {
		return nil, err
	}
	st, err := s.repo.GetAccountState(ctx, accountID)
	if err != nil {
		return nil, err
	}
	policies, err := s.repo.ListPolicies(ctx)
	if err != nil {
		return nil, err
	}
	questions, err := s.repo.ListQuestions(ctx)
	if err != nil {
		return nil, err
	}

	policyMap := make(map[int64]AccountMonitorPolicy, len(policies))
	for _, p := range policies {
		policyMap[p.ID] = p
	}
	questionMap := make(map[int64]AccountMonitorQuestion, len(questions))
	for _, q := range questions {
		questionMap[q.ID] = q
	}

	var effPolicy *AccountMonitorPolicy
	if overridePolicyID != nil && *overridePolicyID > 0 {
		if p, ok := policyMap[*overridePolicyID]; ok {
			effPolicy = &p
		}
	}
	if effPolicy == nil {
		effPolicy, _ = resolveEffectiveMonitorPolicy(cfg, st, policyMap)
	}
	if effPolicy == nil && len(policies) > 0 {
		p := policies[0]
		effPolicy = &p
	}

	modelID := "gpt-5.4"
	effort := ""
	timeout := 60 * time.Second
	var policyIDPtr *int64
	selectedQuestions := make([]AccountMonitorQuestion, 0)

	if effPolicy != nil {
		idCopy := effPolicy.ID
		policyIDPtr = &idCopy
		if strings.TrimSpace(effPolicy.Model) != "" {
			modelID = strings.TrimSpace(effPolicy.Model)
		}
		effort = strings.TrimSpace(effPolicy.ReasoningEffort)
		if effPolicy.TimeoutSeconds > 0 {
			timeout = time.Duration(effPolicy.TimeoutSeconds) * time.Second
		}
		for _, qid := range effPolicy.QuestionIDs {
			if q, ok := questionMap[qid]; ok && q.Enabled {
				selectedQuestions = append(selectedQuestions, q)
			}
		}
	}
	if len(selectedQuestions) == 0 {
		for _, q := range questions {
			if q.Enabled {
				selectedQuestions = append(selectedQuestions, q)
			}
		}
	}
	if len(selectedQuestions) == 0 {
		return nil, fmt.Errorf("no enabled monitor questions configured")
	}

	started := time.Now()
	qResults := make([]AccountMonitorQuestionResult, 0, len(selectedQuestions))
	lastHTTPStatus := 0
	lastErrMsg := ""

	for _, q := range selectedQuestions {
		out := s.probeRunner.ProbePrompt(ctx, acc, modelID, effort, q.Prompt, timeout)
		passed := false
		if out.Error == "" {
			passed = EvaluateMonitorAnswer(out.AnswerText, q.ExpectedAnswer, q.MatchMode)
		} else {
			lastErrMsg = out.Error
		}
		if out.HTTPStatus > 0 {
			lastHTTPStatus = out.HTTPStatus
		}
		qResults = append(qResults, AccountMonitorQuestionResult{
			QuestionID:      q.ID,
			QuestionName:    q.Name,
			Role:            q.Role,
			MatchMode:       q.MatchMode,
			ExpectedAnswer:  q.ExpectedAnswer,
			Passed:          passed,
			AnswerText:      truncateLifecycleText(out.AnswerText, 512),
			HTTPStatus:      out.HTTPStatus,
			DurationMs:      out.DurationMs,
			Error:           out.Error,
			ResponsePreview: out.ResponsePreview,
		})
	}

	roundResult, hasJudge503 := GradeMonitorRound(qResults)
	run := &AccountMonitorRun{
		AccountID:       accountID,
		PolicyID:        policyIDPtr,
		TriggerSource:   trigger,
		Model:           modelID,
		RoundResult:     roundResult,
		DurationMs:      int(time.Since(started).Milliseconds()),
		HTTPStatus:      lastHTTPStatus,
		ErrorMessage:    lastErrMsg,
		QuestionResults: qResults,
	}
	if err := s.repo.InsertRun(ctx, run); err != nil {
		slog.Warn("account_monitor_insert_run_failed", "account_id", accountID, "error", err)
	}

	// Apply state transitions, stop-code check, and 3-rule group dispatch.
	s.applyProbeOutcome(ctx, cfg, acc, st, effPolicy, run, hasJudge503)
	return run, nil
}

func (s *AccountMonitorService) BatchProbeAccounts(ctx context.Context, accountIDs []int64) map[int64]string {
	ids := dedupePositiveInt64s(accountIDs)
	cfg, _ := s.repo.GetConfig(ctx, MonitorPlatformOpenAI)
	maxConc := 3
	if cfg != nil && cfg.MaxConcurrentProbes > 0 && cfg.MaxConcurrentProbes <= 10 {
		maxConc = cfg.MaxConcurrentProbes
	}
	sem := make(chan struct{}, maxConc)
	var (
		wg  sync.WaitGroup
		mu  sync.Mutex
		out = make(map[int64]string, len(ids))
	)
	for _, id := range ids {
		sem <- struct{}{}
		wg.Add(1)
		go func(aid int64) {
			defer wg.Done()
			defer func() { <-sem }()
			run, err := s.ProbeAccount(ctx, aid, MonitorTriggerManual, nil)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				out[aid] = "error: " + err.Error()
			} else if run != nil {
				out[aid] = run.RoundResult
			}
		}(id)
	}
	wg.Wait()
	return out
}

func (s *AccountMonitorService) ResumeStoppedAccount(ctx context.Context, accountID int64) (*AccountMonitorAccountState, error) {
	st, err := s.repo.GetAccountState(ctx, accountID)
	if err != nil {
		return nil, err
	}
	prevCode := st.StopCode
	st.StopCode = 0
	st.StopReason = ""
	st.StoppedAt = nil
	if err := s.repo.UpsertAccountState(ctx, st); err != nil {
		return nil, err
	}
	if s.accountRepo != nil {
		_ = s.accountRepo.SetSchedulable(ctx, accountID, true)
	}
	_ = s.repo.InsertDispatchLog(ctx, &AccountMonitorDispatchLog{
		AccountID:  accountID,
		Action:     "resume",
		FromStatus: st.MonitorStatus,
		ToStatus:   st.MonitorStatus,
		Reason:     fmt.Sprintf("人工解除状态码 %d 停调并恢复调度", prevCode),
	})
	return st, nil
}

func (s *AccountMonitorService) ListRunsForAccount(ctx context.Context, accountID int64, limit int) ([]AccountMonitorRun, error) {
	return s.repo.ListRunsForAccount(ctx, accountID, limit)
}

func (s *AccountMonitorService) ListDispatchLogs(ctx context.Context, accountID int64, limit int) ([]AccountMonitorDispatchLog, error) {
	return s.repo.ListDispatchLogs(ctx, accountID, limit)
}

func (s *AccountMonitorService) ListQuestions(ctx context.Context) ([]AccountMonitorQuestion, error) {
	return s.repo.ListQuestions(ctx)
}

func (s *AccountMonitorService) ListPolicies(ctx context.Context) ([]AccountMonitorPolicy, error) {
	return s.repo.ListPolicies(ctx)
}

func (s *AccountMonitorService) applyProbeOutcome(
	ctx context.Context,
	cfg *AccountMonitorConfig,
	acc *Account,
	st *AccountMonitorAccountState,
	effPolicy *AccountMonitorPolicy,
	run *AccountMonitorRun,
	hasJudge503 bool,
) {
	now := time.Now().UTC()
	st.LastCheckedAt = &now
	st.LastRoundResult = run.RoundResult

	// 1. Stop-by-status-code rule (OAuth primary accounts only).
	if acc.Type != AccountTypeAPIKey && run.HTTPStatus >= 400 && containsInt(cfg.StopCodes, run.HTTPStatus) {
		st.StopCode = run.HTTPStatus
		st.StopReason = fmt.Sprintf("检测命中停调状态码 HTTP %d: %s", run.HTTPStatus, run.ErrorMessage)
		st.StoppedAt = &now
		_ = s.repo.UpsertAccountState(ctx, st)
		if cfg.DispatchMode == MonitorDispatchActive && s.accountRepo != nil {
			_ = s.accountRepo.SetSchedulable(ctx, acc.ID, false)
		}
		_ = s.repo.InsertDispatchLog(ctx, &AccountMonitorDispatchLog{
			AccountID:  acc.ID,
			Action:     "stop_by_code",
			DryRun:     cfg.DispatchMode != MonitorDispatchActive,
			FromStatus: st.MonitorStatus,
			ToStatus:   st.MonitorStatus,
			Reason:     st.StopReason,
		})
		return
	}

	prevStatus := st.MonitorStatus
	if prevStatus == "" {
		prevStatus = AccountMonitorStatusUnknown
	}
	nextStatus := prevStatus

	// Evaluate effective fail (degraded verdict or consecutive 503 during review/cooldown if enabled).
	effectiveFail := run.RoundResult == MonitorRoundDegraded
	if !effectiveFail && hasJudge503 && cfg.Obs503CountRetry &&
		(prevStatus == AccountMonitorStatusMildDegraded || prevStatus == AccountMonitorStatusDegraded) {
		st.Consecutive503Rounds++
		if st.Consecutive503Rounds >= 2 {
			effectiveFail = true
		}
	} else if !hasJudge503 {
		st.Consecutive503Rounds = 0
	}

	isPass := run.RoundResult == MonitorRoundNormal || run.RoundResult == MonitorRoundWobble

	if isPass {
		st.ConsecutiveFailRounds = 0
		st.Consecutive503Rounds = 0
		st.ConsecutivePassRounds++
		if prevStatus == AccountMonitorStatusUnknown || prevStatus == AccountMonitorStatusNormal {
			nextStatus = AccountMonitorStatusNormal
			if st.StreakSince == nil {
				st.StreakSince = &now
			}
		} else if st.ConsecutivePassRounds >= cfg.RecoverRounds {
			nextStatus = AccountMonitorStatusNormal
			st.CooldownUntil = nil
			st.StreakSince = &now
		}
	} else if effectiveFail {
		st.ConsecutivePassRounds = 0
		st.ConsecutiveFailRounds++
		switch prevStatus {
		case AccountMonitorStatusUnknown, AccountMonitorStatusNormal:
			if cfg.DegradeRounds <= 1 {
				nextStatus = AccountMonitorStatusDegraded
				cd := now.Add(time.Duration(cfg.DegradedCooldownHours) * time.Hour)
				st.CooldownUntil = &cd
				st.StreakSince = nil
			} else {
				nextStatus = AccountMonitorStatusMildDegraded
			}
		case AccountMonitorStatusMildDegraded:
			if st.ConsecutiveFailRounds >= cfg.DegradeRounds {
				nextStatus = AccountMonitorStatusDegraded
				cd := now.Add(time.Duration(cfg.DegradedCooldownHours) * time.Hour)
				st.CooldownUntil = &cd
				st.StreakSince = nil
			}
		case AccountMonitorStatusDegraded:
			cd := now.Add(time.Duration(cfg.DegradedCooldownHours) * time.Hour)
			st.CooldownUntil = &cd
			st.StreakSince = nil
		}
	}

	st.MonitorStatus = nextStatus
	st.NextCheckAt = computeNextCheckAt(now, nextStatus, cfg, effPolicy)
	_ = s.repo.UpsertAccountState(ctx, st)

	if nextStatus != prevStatus {
		s.recordLifecycleDegradationEvent(acc.ID, prevStatus, nextStatus, fmt.Sprintf("检测结论 %s（模型 %s）", run.RoundResult, run.Model))
	}

	// Execute 3-rule group transition for OAuth primary accounts with bound healthy groups.
	if acc.Type != AccountTypeAPIKey && st.AutoDispatchEnabled && len(st.HealthyGroupIDs) > 0 &&
		cfg.DispatchMode != MonitorDispatchOff && nextStatus != AccountMonitorStatusUnknown {
		reason := fmt.Sprintf("检测结论 %s（%s → %s）", run.RoundResult, prevStatus, nextStatus)
		s.applyThreeRuleGroupMove(ctx, cfg, acc, st, prevStatus, nextStatus, reason, false)
	}
}

func (s *AccountMonitorService) transitionBy503Observation(ctx context.Context, cfg *AccountMonitorConfig, acc MonitorLiveAccount, st *AccountMonitorAccountState, count503 int64) {
	now := time.Now().UTC()
	prevStatus := st.MonitorStatus
	st.MonitorStatus = AccountMonitorStatusMildDegraded
	st.ConsecutiveFailRounds = 0
	st.ConsecutivePassRounds = 0
	next := now.Add(time.Duration(cfg.MildReviewIntervalMinutes) * time.Minute)
	st.NextCheckAt = &next
	_ = s.repo.UpsertAccountState(ctx, st)

	reason := fmt.Sprintf("近 %d 分钟命中 %d 次 503/529，转入微降智观察", cfg.Obs503WindowMinutes, count503)
	s.recordLifecycleDegradationEvent(acc.ID, prevStatus, AccountMonitorStatusMildDegraded, reason)

	if len(st.HealthyGroupIDs) > 0 && cfg.DispatchMode != MonitorDispatchOff {
		if fullAcc, err := s.accountRepo.GetByID(ctx, acc.ID); err == nil && fullAcc != nil {
			s.applyThreeRuleGroupMove(ctx, cfg, fullAcc, st, prevStatus, AccountMonitorStatusMildDegraded, reason, false)
		}
	}
}

func (s *AccountMonitorService) applyThreeRuleGroupMove(
	ctx context.Context,
	cfg *AccountMonitorConfig,
	acc *Account,
	st *AccountMonitorAccountState,
	fromStatus, toStatus, reason string,
	isManual bool,
) {
	currentIDs := acc.GroupIDs
	if len(currentIDs) == 0 && len(acc.Groups) > 0 {
		currentIDs = make([]int64, 0, len(acc.Groups))
		for _, g := range acc.Groups {
			if g != nil {
				currentIDs = append(currentIDs, g.ID)
			}
		}
	}

	// Minimum normal reserve circuit breaker when moving out of normal automatically.
	if !isManual && cfg.MinNormalReserve > 0 && fromStatus == AccountMonitorStatusNormal && toStatus != AccountMonitorStatusNormal {
		if states, err := s.repo.ListAccountStates(ctx); err == nil {
			normalCnt := 0
			for _, item := range states {
				if item.MonitorStatus == AccountMonitorStatusNormal {
					normalCnt++
				}
			}
			if normalCnt < cfg.MinNormalReserve {
				_ = s.repo.InsertDispatchLog(ctx, &AccountMonitorDispatchLog{
					AccountID:    acc.ID,
					Action:       "fuse_blocked",
					DryRun:       cfg.DispatchMode != MonitorDispatchActive,
					FromStatus:   fromStatus,
					ToStatus:     toStatus,
					FromGroupIDs: dedupePositiveInt64s(currentIDs),
					ToGroupIDs:   dedupePositiveInt64s(currentIDs),
					Reason:       fmt.Sprintf("触发正常池最低保留数保护（当前正常 %d < 阈值 %d），暂停自动挪组", normalCnt, cfg.MinNormalReserve),
				})
				return
			}
		}
	}

	nextIDs, changed, action := ComputeMonitorTargetGroups(
		currentIDs,
		st.HealthyGroupIDs,
		cfg.MildDegradedGroupID,
		cfg.DegradedGroupID,
		toStatus,
	)
	if !changed || action == "" {
		return
	}

	dryRun := cfg.DispatchMode != MonitorDispatchActive
	logAction := action
	if dryRun {
		logAction = "shadow_" + action
	} else if s.accountRepo != nil {
		if err := s.accountRepo.BindGroups(ctx, acc.ID, nextIDs); err != nil {
			slog.Warn("account_monitor_bind_groups_failed", "account_id", acc.ID, "error", err)
			_ = s.repo.InsertDispatchLog(ctx, &AccountMonitorDispatchLog{
				AccountID:    acc.ID,
				Action:       action + "_failed",
				DryRun:       false,
				FromStatus:   fromStatus,
				ToStatus:     toStatus,
				FromGroupIDs: dedupePositiveInt64s(currentIDs),
				ToGroupIDs:   nextIDs,
				Reason:       "更新分组失败: " + err.Error(),
			})
			return
		}
	}

	_ = s.repo.InsertDispatchLog(ctx, &AccountMonitorDispatchLog{
		AccountID:    acc.ID,
		Action:       logAction,
		DryRun:       dryRun,
		FromStatus:   fromStatus,
		ToStatus:     toStatus,
		FromGroupIDs: dedupePositiveInt64s(currentIDs),
		ToGroupIDs:   nextIDs,
		Reason:       reason,
	})
}

func (s *AccountMonitorService) recordLifecycleDegradationEvent(accountID int64, fromStatus, toStatus, detail string) {
	if s.lifecycleService == nil {
		return
	}
	sev := LifecycleSeverityInfo
	switch toStatus {
	case AccountMonitorStatusNormal:
		sev = LifecycleSeveritySuccess
	case AccountMonitorStatusMildDegraded:
		sev = LifecycleSeverityWarning
	case AccountMonitorStatusDegraded:
		sev = LifecycleSeverityError
	}
	s.lifecycleService.RecordEvent(
		accountID,
		LifecycleEventDegradationChanged,
		sev,
		LifecycleSourceMonitor,
		fmt.Sprintf("智商状态变更：%s → %s", fromStatus, toStatus),
		detail,
		map[string]any{"from": fromStatus, "to": toStatus},
	)
}

func (s *AccountMonitorService) tryBeginProbe(accountID int64) bool {
	s.probingMu.Lock()
	defer s.probingMu.Unlock()
	if _, busy := s.inFlight[accountID]; busy {
		return false
	}
	s.inFlight[accountID] = struct{}{}
	return true
}

func (s *AccountMonitorService) endProbe(accountID int64) {
	s.probingMu.Lock()
	defer s.probingMu.Unlock()
	delete(s.inFlight, accountID)
}

func resolveEffectiveMonitorPolicy(cfg *AccountMonitorConfig, st *AccountMonitorAccountState, policyMap map[int64]AccountMonitorPolicy) (*AccountMonitorPolicy, string) {
	if st != nil && st.PolicyDisabled {
		return nil, "disabled"
	}
	if st != nil && st.PolicyID != nil {
		if p, ok := policyMap[*st.PolicyID]; ok {
			return &p, "account"
		}
	}
	if cfg != nil && st != nil {
		var slotID *int64
		switch st.MonitorStatus {
		case AccountMonitorStatusNormal:
			slotID = cfg.StatusPolicyNormalID
		case AccountMonitorStatusMildDegraded:
			slotID = cfg.StatusPolicyMildID
		case AccountMonitorStatusDegraded:
			slotID = cfg.StatusPolicyDegradedID
		}
		if slotID != nil {
			if p, ok := policyMap[*slotID]; ok {
				return &p, "status"
			}
		}
	}
	if cfg != nil && cfg.DefaultPolicyID != nil {
		if p, ok := policyMap[*cfg.DefaultPolicyID]; ok {
			return &p, "default"
		}
	}
	return nil, "none"
}

func computeNextCheckAt(now time.Time, status string, cfg *AccountMonitorConfig, pol *AccountMonitorPolicy) *time.Time {
	if status == AccountMonitorStatusMildDegraded && cfg != nil && cfg.MildReviewIntervalMinutes > 0 {
		t := now.Add(time.Duration(cfg.MildReviewIntervalMinutes) * time.Minute)
		return &t
	}
	if status == AccountMonitorStatusDegraded && cfg != nil && cfg.DegradedCooldownHours > 0 {
		t := now.Add(time.Duration(cfg.DegradedCooldownHours) * time.Hour)
		return &t
	}
	if pol != nil && pol.ScheduleEnabled && pol.IntervalMinutes > 0 {
		baseSec := float64(pol.IntervalMinutes * 60)
		jitterPct := pol.JitterPercent
		if jitterPct < 0 {
			jitterPct = 0
		}
		if jitterPct > 50 {
			jitterPct = 50
		}
		delta := baseSec * float64(jitterPct) / 100.0
		offset := (rand.Float64()*2 - 1) * delta
		t := now.Add(time.Duration(baseSec+offset) * time.Second)
		return &t
	}
	return nil
}

func filterOutDegradedGroups(ids []int64, cfg *AccountMonitorConfig) []int64 {
	if cfg == nil {
		return ids
	}
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if cfg.MildDegradedGroupID != nil && *cfg.MildDegradedGroupID == id {
			continue
		}
		if cfg.DegradedGroupID != nil && *cfg.DegradedGroupID == id {
			continue
		}
		out = append(out, id)
	}
	return out
}

func validateMonitorQuestion(q *AccountMonitorQuestion) error {
	if q == nil {
		return fmt.Errorf("question is required")
	}
	q.Name = strings.TrimSpace(q.Name)
	q.Prompt = strings.TrimSpace(q.Prompt)
	q.ExpectedAnswer = strings.TrimSpace(q.ExpectedAnswer)
	if q.Name == "" || q.Prompt == "" || q.ExpectedAnswer == "" {
		return fmt.Errorf("name, prompt, and expected_answer are required")
	}
	if !IsValidMonitorMatchMode(q.MatchMode) {
		return fmt.Errorf("invalid match_mode: %s", q.MatchMode)
	}
	if !IsValidMonitorRole(q.Role) {
		return fmt.Errorf("invalid role: %s", q.Role)
	}
	return nil
}

func validateMonitorPolicy(p *AccountMonitorPolicy) error {
	if p == nil {
		return fmt.Errorf("policy is required")
	}
	p.Name = strings.TrimSpace(p.Name)
	p.Model = strings.TrimSpace(p.Model)
	if p.Name == "" || p.Model == "" {
		return fmt.Errorf("policy name and model are required")
	}
	if p.TimeoutSeconds < 5 || p.TimeoutSeconds > 600 {
		p.TimeoutSeconds = 60
	}
	if p.IntervalMinutes < 1 || p.IntervalMinutes > 10080 {
		p.IntervalMinutes = 60
	}
	if p.JitterPercent < 0 || p.JitterPercent > 50 {
		p.JitterPercent = 15
	}
	p.QuestionIDs = dedupePositiveInt64s(p.QuestionIDs)
	return nil
}

func containsInt(list []int, target int) bool {
	for _, v := range list {
		if v == target {
			return true
		}
	}
	return false
}
