package builtinmonitor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"sync"
	"time"

	hcplugin "github.com/hashicorp/go-plugin"
	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
)

type Account struct {
	manualPauseOnly   bool
	probeAllowed      bool
	quotaExhausted    bool
	quotaExhaustedMsg string
	ID                int64   `json:"id"`
	AccountType     string  `json:"account_type,omitempty"`
	Name            string  `json:"name"`
	GroupIDs        []int64 `json:"group_ids"`
	// Channel: the status code the plugin keeps for the account (status mode
	// only; empty otherwise). Stamped from the dispatcher, see stampChannelsLocked.
	Channel         string     `json:"channel,omitempty"`
	Schedulable     bool       `json:"schedulable"`
	ScheduleEnabled *bool      `json:"schedule_enabled,omitempty"`
	LastUsedAt      *time.Time `json:"last_used_at,omitempty"`
	// Supplier marks a supplier channel's local API key account. It shares
	// the detection pipeline but never joins automatic dispatch.
	Supplier *SupplierRef `json:"supplier,omitempty"`
}
type SupplierRef struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	KeyID      int64  `json:"key_id"`
	Channel    string `json:"channel"`
	Paused     bool   `json:"paused,omitempty"`
	Standalone bool   `json:"standalone,omitempty"` // sub2api-z: 独立 API / 自营号池供应商
	OwnPool    bool   `json:"own_pool,omitempty"`   // sub2api-z: 标记为自有号池（如 CPR）
}

func (a Account) isAPIKey() bool { return a.AccountType == "apikey" }

// The host lists only active, non-shadow OpenAI OAuth accounts here. For an
// explicit single-account probe, distinguish the routing switch from cooldowns.
func manualPauseOnly(raw []byte, now time.Time) bool {
	var state struct {
		AutoPauseOnExpired                                                 bool
		ExpiresAt, RateLimitResetAt, OverloadUntil, TempUnschedulableUntil *time.Time
	}
	if json.Unmarshal(raw, &state) != nil {
		return false
	}
	if state.AutoPauseOnExpired && state.ExpiresAt != nil && !state.ExpiresAt.After(now) {
		return false
	}
	for _, until := range []*time.Time{state.RateLimitResetAt, state.OverloadUntil, state.TempUnschedulableUntil} {
		if until != nil && until.After(now) {
			return false
		}
	}
	return true
}

type Result struct {
	HTTPStatus      int       `json:"http_status,omitempty"`
	At              time.Time `json:"at"`
	Status          string    `json:"status"`
	Model           string    `json:"model"`
	Reasoning       string    `json:"reasoning,omitempty"`
	Suite           string    `json:"suite"`
	HistoryKey      string    `json:"history_key,omitempty"`
	DurationMS      int64     `json:"duration_ms"`
	Answer          string    `json:"answer,omitempty"`
	Message         string    `json:"message,omitempty"`
	Detail          string    `json:"detail,omitempty"`
	ResponsePreview string    `json:"response_preview,omitempty"`
	Kind503         string    `json:"kind503,omitempty"`
}
type Assessment struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	History  []string `json:"history"`
	Times    []int64  `json:"times,omitempty"` // unix seconds, parallel to History
	Details  []Result `json:"details,omitempty"`
	Last     *Result  `json:"last,omitempty"`
	Passed   int      `json:"passed"`
	Answered int      `json:"answered"`
}
type Row struct {
	Account
	PoolEligible bool          `json:"pool_eligible,omitempty"`
	LastProbeUse *ProbeUse     `json:"last_probe_use,omitempty"`
	Selected     bool          `json:"selected"`
	NextRun      *time.Time    `json:"next_run,omitempty"`
	Tests        []Assessment  `json:"tests"`
	Dispatch     *DispatchView `json:"dispatch,omitempty"`
	RegisteredAt *time.Time    `json:"registered_at,omitempty"`
	Timeline     *TimelineView `json:"timeline,omitempty"`
}
type Snapshot struct {
	Compact  bool       `json:"compact,omitempty"`
	Web      *WebStatus `json:"web,omitempty"`
	Accounts []Row      `json:"accounts"`
	// Supplier channel accounts, rendered only on the supplier page.
	SiteChannels     []Row           `json:"site_channels,omitempty"`
	SupplierAccounts []Row           `json:"supplier_accounts,omitempty"`
	Running          bool            `json:"running"`
	Queued           bool            `json:"queued"`
	CurrentID        int64           `json:"current_id"`
	Completed        int             `json:"completed"`
	Total            int             `json:"total"`
	NextRun          time.Time       `json:"next_run"`
	RefreshedAt      time.Time       `json:"refreshed_at"`
	Error            string          `json:"error,omitempty"`
	Dispatch         *DispatchStatus `json:"dispatch,omitempty"`
}
type Service struct {
	siteKeyMu      sync.Mutex
	suppliers      supplierMonitor
	dispatch       *dispatcher
	stops          stopMonitor
	diag           diagLog
	diagHost       pluginv1.HostServiceClient
	registrations  registrationStore
	logMu          sync.Mutex
	historyMu      sync.Mutex
	roundsMu       sync.Mutex
	rounds         map[int64][]SyncRound
	timelines      map[int64][]timelineRun
	who503         who503State
	ctx503         ctx503State
	accountTimers  map[int64]accountTimer
	webStatus      *WebStatus
	manualJobs     map[int64]*ManualJob
	manualRequests map[string]manualSubmission
	manualQueue    []*ManualJob
	manualRunning  int
	accountOwners  map[int64]chan struct{}
	manualRoot     context.Context
	adminVerifyURL string
	adminClient    *http.Client
	pluginv1.UnimplementedTransportPluginServer
	mu             sync.Mutex
	broker         *hcplugin.GRPCBroker
	host           pluginv1.HostServiceClient
	config         Config
	accounts       []Account
	manualAPIKeys  map[int64]Account
	activity       map[int64]*ProbeUse
	histories      map[int64][]Result
	pendingHistory map[int64]uint64
	state          Snapshot
	trigger        chan uint64
	refreshGate    chan struct{}
	directoryError string
	once           sync.Once
	cancel         context.CancelFunc
	generation     uint64
	queued         bool
	pool           *transportPool
	fingerprints   *fingerprintStore
	fpCapture      *fingerprintCaptureStore
	switches       *switchTracker
	oauth          *pluginOAuthStore
	oauthEP        pluginOAuthEndpoints
	probeURL       string

	// sub2api-z built-in mode fields
	builtinMode         bool
	builtinOpts         BuiltinOptions
	builtinConfigRaw    []byte
	builtinLoopsStarted bool
}

func New() *Service {
	return &Service{manualJobs: map[int64]*ManualJob{}, manualRequests: map[string]manualSubmission{}, manualAPIKeys: map[int64]Account{}, accountOwners: map[int64]chan struct{}{}, dispatch: newDispatcher(), config: DefaultConfig(), histories: map[int64][]Result{}, pendingHistory: map[int64]uint64{}, rounds: map[int64][]SyncRound{}, timelines: map[int64][]timelineRun{}, activity: map[int64]*ProbeUse{}, trigger: make(chan uint64, 1), refreshGate: make(chan struct{}, 1), pool: newTransportPool(), fingerprints: newFingerprintStore(), fpCapture: newFingerprintCaptureStore(), switches: newSwitchTracker(), oauth: newPluginOAuthStore(), oauthEP: defaultPluginOAuthEndpoints(), probeURL: "https://chatgpt.com/backend-api/codex/responses"}
}

func (s *Service) fingerprintConfig() FingerprintConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.config.effectiveFingerprint()
}

func (s *Service) hostClient() pluginv1.HostServiceClient {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.host
}

func (s *Service) SetHostBroker(b *hcplugin.GRPCBroker) { s.broker = b }
func (s *Service) GetInfo(context.Context, *pluginv1.GetInfoRequest) (*pluginv1.GetInfoResponse, error) {
	return &pluginv1.GetInfoResponse{PluginId: ID, PluginVersion: Version, ProtocolVersion: 1, TransportApiVersion: 1, Capabilities: []string{capability}}, nil
}
func (s *Service) InitHostServices(ctx context.Context, r *pluginv1.InitHostServicesRequest) (*pluginv1.InitHostServicesResponse, error) {
	if s.broker == nil || r.HostServiceApiVersion < 2 {
		return &pluginv1.InitHostServicesResponse{Message: "需要支持账号目录 v2 的宿主"}, nil
	}
	conn, err := s.broker.Dial(r.HostServiceId)
	if err != nil {
		return nil, errors.New("无法连接宿主服务")
	}
	s.mu.Lock()
	if s.host != nil {
		s.mu.Unlock()
		conn.Close()
		return &pluginv1.InitHostServicesResponse{Ready: true}, nil
	}
	s.host = pluginv1.NewHostServiceClient(conn)
	host := s.host
	s.mu.Unlock()
	s.diag.mu.Lock()
	s.diagHost = host
	s.diag.mu.Unlock()
	s.once.Do(func() {
		go s.startDiag(host)
		go s.loop()
		go s.directoryLoop()
		go s.dispatchLoop()
		go s.who503Loop()
		go s.supplierLoop()
	})
	return &pluginv1.InitHostServicesResponse{Ready: true}, nil
}
func (s *Service) ValidateConfig(_ context.Context, r *pluginv1.ValidateConfigRequest) (*pluginv1.ValidateConfigResponse, error) {
	c, err := parseConfig(r.ConfigJson)
	if err != nil {
		return &pluginv1.ValidateConfigResponse{Message: err.Error()}, nil
	}
	data, _ := json.Marshal(c)
	return &pluginv1.ValidateConfigResponse{Valid: true, NormalizedConfigJson: data}, nil
}
func (s *Service) ApplyConfig(_ context.Context, r *pluginv1.ApplyConfigRequest) (*pluginv1.ApplyConfigResponse, error) {
	c, err := parseConfig(r.ConfigJson)
	if err != nil {
		return &pluginv1.ApplyConfigResponse{Message: err.Error()}, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// Naming and dispatch preferences do not affect batch probes or deadlines;
	// dispatch parameters take effect on the next engine tick.
	s.updateSuppliersLocked(c)
	s.config.Suppliers = c.Suppliers
	s.config.SupplierMix = c.SupplierMix // read by the next routing pass
	s.config.Naming = c.Naming
	s.config.PlanModels = c.PlanModels // page-side tool; never restarts checks
	s.config.PlanMappings = c.PlanMappings
	s.config.PlanPriority = c.PlanPriority
	s.config.PriorityManualIDs = c.PriorityManualIDs
	s.config.RenewalOffIDs = c.RenewalOffIDs   // display only
	s.config.AccountRegions = c.AccountRegions // display only
	s.config.RegionOptions = c.RegionOptions   // display only
	s.config.AccountHealthyGroups = c.AccountHealthyGroups
	if old, next := s.config.Dispatch, c.Dispatch; old != nil && next != nil && (old.CountOther503 != next.CountOther503 || old.CountOverloaded503 != next.CountOverloaded503) {
		// A changed filter starts a fresh decision window, while display totals remain.
		for id := range s.dispatch.hits {
			s.dispatch.clearHits(id)
		}
		s.dispatch.chain = map[int64]bool{}
		s.dispatch.trips = map[int64]time.Time{}
	}
	s.updateStopCodesLocked(s.config.Dispatch, c.Dispatch)
	wasStatus := s.config.statusMode()
	s.config.Dispatch = c.Dispatch
	s.config.Context503 = c.Context503
	s.config.Timeline = c.Timeline     // display only
	s.config.QuotaStats = c.QuotaStats // header display only
	s.config.Profit = c.Profit         // profit view only
	s.config.ModelOrder = c.ModelOrder // display only
	s.config.AddAccount = c.AddAccount // page defaults only
	oldFP := s.config.Fingerprint
	s.config.Fingerprint = c.Fingerprint
	if !reflect.DeepEqual(oldFP, c.Fingerprint) && s.pool != nil {
		// Evict stale pooled connections when TLS/platform overrides change.
		if c.Fingerprint != nil {
			for idStr := range c.Fingerprint.Accounts {
				if id, parseErr := strconv.ParseInt(idStr, 10, 64); parseErr == nil && id > 0 {
					s.pool.evictAccount(id)
				}
			}
		}
		if oldFP != nil {
			for idStr := range oldFP.Accounts {
				if id, parseErr := strconv.ParseInt(idStr, 10, 64); parseErr == nil && id > 0 {
					s.pool.evictAccount(id)
				}
			}
		}
	}
	s.config.ManualTest = c.ManualTest
	s.pumpManualLocked()
	if !reflect.DeepEqual(c, s.config) {
		s.config = c
		for id, h := range s.histories {
			if c.linkHistory(h) {
				s.pendingHistory[id]++
			}
		}
		s.generation++
		s.queued = false
		select {
		case <-s.trigger:
		default:
		}
		if s.cancel != nil {
			s.cancel()
		}
		s.syncAccountTimersLocked(time.Now())
	}
	// The dispatch mode decides whether statuses pick policies and whether
	// manual accounts keep their scheduled checks.
	if s.stampChannelsLocked() || wasStatus != s.config.statusMode() {
		s.syncAccountTimersLocked(time.Now())
	}
	return &pluginv1.ApplyConfigResponse{Applied: true}, nil
}
func (s *Service) TestConfig(_ context.Context, _ *pluginv1.TestConfigRequest) (*pluginv1.TestConfigResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.host == nil {
		return &pluginv1.TestConfigResponse{Message: "宿主账号目录尚未连接"}, nil
	}
	if err := s.config.ready(); err != nil {
		return &pluginv1.TestConfigResponse{Message: err.Error()}, nil
	}
	if s.state.Running || s.queued {
		return &pluginv1.TestConfigResponse{Message: "已有测试任务正在执行，请等待结束后再试"}, nil
	}
	s.queued = true
	s.trigger <- s.generation
	return &pluginv1.TestConfigResponse{Success: true, Message: "测试已排队，请保持插件启用；结果会自动刷新"}, nil
}

// An unclassified installation can still inspect its schedulable OAuth pool.
// Once channels are configured, unknown or ambiguous memberships are not normal.
func (s *Service) poolEligibleLocked(a Account) bool {
	if s.stops.held[a.ID] != nil || s.directoryError != "" || a.ID <= 0 || a.Supplier != nil || a.isAPIKey() || !a.Schedulable || (a.ScheduleEnabled != nil && !*a.ScheduleEnabled) {
		return false
	}
	if !s.config.statusMode() && (s.config.Naming == nil || len(s.config.Naming.Channels) == 0) {
		return true
	}
	code, ok := s.channelLocked(a)
	return ok && code == channelNormal
}

// rowLocked builds one account row; supplier channel accounts use the same shape.
func (s *Service) rowLocked(a Account, now time.Time, budget *int) Row {
	row := Row{Account: a, LastProbeUse: s.latestProbeUseLocked(a.ID), Selected: s.config.selected(a), Tests: []Assessment{}, Dispatch: s.dispatchViewLocked(a, now), RegisteredAt: s.registeredAtLocked(a), Timeline: s.timelineViewLocked(a.ID, timelineRowSegments)}
	row.PoolEligible = s.poolEligibleLocked(a)
	if timer, ok := s.accountTimers[a.ID]; ok {
		row.NextRun = &timer.at
	}
	visible := s.config.testsFor(a.ID, a.owners()...)
	seen := map[string]bool{}
	suites := map[string]bool{}
	shown := map[string]bool{} // suites already shown; one row per question
	for _, t := range visible {
		seen[t.ID] = true
		shown[historyKey(t)] = true
		shown[s.config.suiteID(t)] = true
	}
	for _, r := range s.histories[a.ID] {
		suites[r.historyGroup()] = true
	}
	for _, t := range s.config.manualTestsFor(a.ID, a.owners()...) {
		id, legacy := historyKey(t), s.config.suiteID(t)
		if !seen[t.ID] && ((!shown[id] && suites[id]) || (!shown[legacy] && suites[legacy])) {
			visible = append(visible, t)
			seen[t.ID] = true
			shown[id] = true
			shown[legacy] = true
		}
	}
	for _, test := range visible {
		assessment := Assessment{ID: test.ID, Name: test.Name, History: []string{}}
		suite, legacy := historyKey(test), s.config.suiteID(test)
		rows := s.histories[a.ID]
		// Old answer versions may each contain 30 entries. Count only the
		// displayed window and keep answers, timestamps and statuses aligned.
		start, n := len(rows), 0
		for start > 0 && n < 30 {
			start--
			if rows[start].matchesHistory(suite, legacy) {
				n++
			}
		}
		for _, r := range rows[start:] {
			if !r.matchesHistory(suite, legacy) {
				continue
			}
			// The detail endpoint uses the group key from the snapshot.
			r.Suite, r.HistoryKey = r.historyGroup(), ""
			assessment.History = append(assessment.History, r.Status)
			assessment.Times = append(assessment.Times, r.At.Unix())
			*budget -= len(r.Answer) + len(r.Message) + len(r.Detail) + len(r.ResponsePreview) + len(r.Model) + 128
			if *budget >= 0 {
				assessment.Details = append(assessment.Details, r)
			}
			if r.Status == "pass" || r.Status == "wrong" {
				assessment.Answered++
			}
			if r.Status == "pass" {
				assessment.Passed++
			}
			copy := r
			assessment.Last = &copy
		}
		if len(assessment.Details) != len(assessment.History) {
			assessment.Details = nil
		}
		row.Tests = append(row.Tests, assessment)
	}
	return row
}

func (s *Service) Health(context.Context, *pluginv1.HealthRequest) (*pluginv1.HealthResponse, error) {
	waitStart := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if d := time.Since(waitStart); d >= time.Second {
		go s.noteHealthWait(d) // logDiag takes only the diag lock; never block Health on it
	}
	state := s.state
	state.Web = s.webStatus
	state.Queued = s.queued
	if s.directoryError != "" {
		state.Error = s.directoryError
	}
	now := time.Now()
	state.Dispatch = s.dispatchStatusLocked(now)
	state.Accounts = make([]Row, 0, len(s.accounts))
	detailsBudget := 512 * 1024 // Keep the frequently polled snapshot bounded.
	for _, a := range s.accounts {
		state.Accounts = append(state.Accounts, s.rowLocked(a, now, &detailsBudget))
	}
	for _, a := range s.suppliers.accounts {
		state.SupplierAccounts = append(state.SupplierAccounts, s.rowLocked(a, now, &detailsBudget))
	}
	for _, a := range s.config.siteAccounts() {
		state.SiteChannels = append(state.SiteChannels, s.rowLocked(a, now, &detailsBudget))
	}
	if s.host == nil {
		state.Error = "宿主账号目录未连接；正常转发仍可用"
	}
	data, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	// Stay below the host's default 4 MiB gRPC receive limit on large directories.
	if len(data) > 3*1024*1024 {
		state.Compact = true
		for _, rows := range [][]Row{state.Accounts, state.SupplierAccounts, state.SiteChannels} {
			for i := range rows {
				if tl := rows[i].Timeline; tl != nil && len(tl.Segments) > 1 {
					copy := *tl
					copy.Segments = tl.Segments[:1] // current segment; the dialog loads the rest
					rows[i].Timeline = &copy
				}
				for j := range rows[i].Tests {
					a := &rows[i].Tests[j]
					a.Details = nil
					if last := a.Last; last != nil {
						last.Answer = ""
						last.Detail = ""
						last.ResponsePreview = ""
						last.Message = ""
					}
				}
			}
		}
		data, err = json.Marshal(state)
		if err != nil {
			return nil, err
		}
	}
	if len(data) > 3*1024*1024 {
		for _, rows := range [][]Row{state.Accounts, state.SupplierAccounts, state.SiteChannels} {
			for i := range rows {
				for j := range rows[i].Tests {
					rows[i].Tests[j].History = nil
					rows[i].Tests[j].Times = nil // parallel to History, unusable on its own
				}
			}
		}
		data, err = json.Marshal(state)
		if err != nil {
			return nil, err
		}
	}
	// Pathological directories (many group memberships) must still fit gRPC.
	if len(data) > 3*1024*1024 {
		state.SupplierAccounts = nil
		data, err = json.Marshal(state)
		if err != nil {
			return nil, err
		}
	}
	for len(data) > 3*1024*1024 && len(state.Accounts) > 0 {
		state.Accounts = state.Accounts[:len(state.Accounts)*3/4]
		state.Error = "目录数据过大，暂只显示部分账号；检测任务仍按完整目录执行"
		data, err = json.Marshal(state)
		if err != nil {
			return nil, err
		}
	}
	return &pluginv1.HealthResponse{Healthy: true, Message: "账号答题检测", StatusJson: string(data)}, nil
}

func (s *Service) loop() {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case generation := <-s.trigger:
			func() { defer s.guard("批量检测", nil); s.runBatchRequest(false, &generation) }()
		case <-ticker.C:
			s.mu.Lock()
			due := s.config.Enabled && !s.state.NextRun.IsZero() && !time.Now().Before(s.state.NextRun)
			s.mu.Unlock()
			if due {
				func() { defer s.guard("定时检测", nil); s.runBatchRequest(true, nil) }()
			}
		}
	}
}

// Directory refresh remains live during long batches, and failures retry at the
// same bounded cadence instead of every scheduler tick.
func (s *Service) directoryLoop() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	s.mu.Lock()
	host := s.host
	s.mu.Unlock()
	if host != nil {
		s.loadStops(host)
		s.loadRegistrations(host)
		s.loadDispatchEvents(host)
	}
	refresh := func() { defer s.guard("账号目录刷新", nil); s.refresh(context.Background()) }
	refresh()
	for range ticker.C {
		refresh()
	}
}

func (s *Service) refresh(parent context.Context) bool {
	select {
	case s.refreshGate <- struct{}{}:
		defer func() { <-s.refreshGate }()
	case <-parent.Done():
		return false
	}
	if parent.Err() != nil {
		return false
	}
	s.mu.Lock()
	host := s.host
	s.mu.Unlock()
	if host == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	resp, err := host.ListAccounts(ctx, &pluginv1.ListAccountsRequest{Platform: "openai", AccountType: "oauth"})
	if err != nil {
		if parent.Err() != nil {
			return false
		}
		s.setDirectoryError("读取账号失败，将在下一轮重试")
		return false
	}
	if len(resp.Accounts) > maxAccounts {
		s.setDirectoryError("当前版本最多支持 1000 个可见账号，已停止检测")
		return false
	}
	accounts := []Account{}
	seen := map[int64]bool{}
	for _, a := range resp.Accounts {
		if a == nil || a.Id <= 0 || seen[a.Id] || a.Platform != "openai" || a.AccountType != "oauth" || a.Status != "active" || a.IsShadow {
			continue
		}
		seen[a.Id] = true
		var meta struct {
			GroupIDs    []int64
			Schedulable *bool
			LastUsedAt  json.RawMessage
		}
		if err := json.Unmarshal(a.MetadataJson, &meta); err != nil {
			s.setDirectoryError("账号分组元数据无效，已停止本轮检测")
			return false
		}
		var lastUsedAt *time.Time
		// Missing or invalid display metadata must not stop account monitoring.
		if err := json.Unmarshal(meta.LastUsedAt, &lastUsedAt); err != nil || (lastUsedAt != nil && lastUsedAt.IsZero()) {
			lastUsedAt = nil
		}
		nowRefresh := time.Now()
		qExhausted, qMsg := quotaExhaustedForProbe(a.MetadataJson, nowRefresh)
		accounts = append(accounts, Account{ID: a.Id, Name: clip(a.Name, 120), GroupIDs: meta.GroupIDs, Schedulable: a.Schedulable, ScheduleEnabled: meta.Schedulable, manualPauseOnly: meta.Schedulable != nil && !*meta.Schedulable && manualPauseOnly(a.MetadataJson, nowRefresh), probeAllowed: dispatchProbeAllowed(a.MetadataJson, nowRefresh), quotaExhausted: qExhausted, quotaExhaustedMsg: qMsg, LastUsedAt: lastUsedAt})
		if !s.loadAccountData(ctx, host, a.Id, meta.GroupIDs) {
			return false
		}
	}
	s.mu.Lock()
	supplied := s.supplierAccountsLocked()
	siteChannels := s.config.siteAccounts()
	adminKey := ""
	if s.config.Dispatch != nil {
		adminKey = s.config.Dispatch.AdminKey
	}
	manualAPIKeys := make([]Account, 0, len(s.manualAPIKeys))
	for _, a := range s.manualAPIKeys {
		manualAPIKeys = append(manualAPIKeys, a)
	}
	s.mu.Unlock()
	supplierIDs := map[int64]bool{}
	for _, a := range supplied {
		supplierIDs[a.ID] = true
	}
	if adminKey != "" {
		exclude := map[int64]bool{}
		for id := range seen {
			exclude[id] = true
		}
		for id := range supplierIDs {
			exclude[id] = true
		}
		if apiKeyAccs, apiErr := s.adminAPIKeyAccounts(ctx, adminKey, exclude); apiErr == nil {
			for _, a := range apiKeyAccs {
				if seen[a.ID] || supplierIDs[a.ID] {
					continue
				}
				seen[a.ID] = true
				accounts = append(accounts, a)
				if !s.loadAccountData(ctx, host, a.ID, a.GroupIDs) {
					return false
				}
			}
		}
	} else {
		for _, a := range manualAPIKeys {
			if seen[a.ID] || supplierIDs[a.ID] {
				continue
			}
			seen[a.ID] = true
			accounts = append(accounts, a)
			if !s.loadAccountData(ctx, host, a.ID, a.GroupIDs) {
				return false
			}
		}
	}
	sort.Slice(accounts, func(i, j int) bool { return accounts[i].ID < accounts[j].ID })
	for _, ch := range siteChannels {
		seen[ch.ID] = true
		if !s.loadAccountData(ctx, host, ch.ID, nil) {
			return false
		}
	}
	for _, a := range supplied {
		if seen[a.ID] {
			continue
		}
		seen[a.ID] = true
		if !s.loadAccountData(ctx, host, a.ID, a.GroupIDs) {
			return false
		}
	}
	s.mu.Lock()
	s.accounts = accounts
	s.reconcileStopsLocked(accounts)
	s.suppliers.accounts = slices.DeleteFunc(supplied, func(a Account) bool {
		return slices.ContainsFunc(accounts, func(b Account) bool { return b.ID == a.ID })
	})
	s.stampChannelsLocked() // before the timers: the status picks the policy
	s.syncAccountTimersLocked(time.Now())
	s.state.RefreshedAt = time.Now()
	s.directoryError = ""
	for id := range s.histories {
		if !seen[id] && !s.state.Running && s.accountOwners[id] == nil {
			delete(s.histories, id)
			s.historySavedLocked(id)
			delete(s.activity, id)
			delete(s.rounds, id)
			delete(s.timelines, id)
		}
	}
	s.mu.Unlock()
	s.flushHistoryLinks(ctx, host)
	return true
}

// loadAccountData reads the stored history, rounds and timeline of an account once.
func (s *Service) loadAccountData(ctx context.Context, host pluginv1.HostServiceClient, id int64, groups []int64) bool {
	s.mu.Lock()
	_, loaded := s.histories[id]
	s.mu.Unlock()
	if !loaded {
		v, err := host.KVGet(ctx, &pluginv1.KVGetRequest{Namespace: "history", Key: strconv.FormatInt(id, 10)})
		if err != nil {
			s.setDirectoryError("读取检测历史失败，已停止本轮检测")
			return false
		}
		history := []Result{}
		if v.Found && json.Unmarshal(v.Value, &history) != nil {
			s.setDirectoryError("检测历史损坏，请检查插件存储")
			return false
		}
		if len(history) > historyLimit {
			history = history[len(history)-historyLimit:]
		}
		s.mu.Lock()
		if _, exists := s.histories[id]; !exists {
			if s.config.linkHistory(history) {
				s.pendingHistory[id]++
			}
			s.histories[id] = history
		}
		s.mu.Unlock()
	}
	s.loadProbeUse(ctx, host, id)
	s.loadRounds(ctx, host, id)
	s.loadTimeline(ctx, host, id, groups)
	return true
}

func (s *Service) runBatch() { s.runBatchRequest(false, nil) }

func (s *Service) runBatchRequest(automatic bool, requestedGeneration *uint64) {
	s.mu.Lock()
	// A token consumed concurrently with ApplyConfig must not start an obsolete job.
	if requestedGeneration != nil && (*requestedGeneration != s.generation || !s.queued) {
		s.mu.Unlock()
		return
	}
	if s.state.Running || (automatic && (s.queued || !s.config.Enabled || s.state.NextRun.IsZero() || time.Now().Before(s.state.NextRun))) {
		s.mu.Unlock()
		return
	}
	c := s.config
	generation := s.generation
	var dueID int64
	var dueTimer accountTimer
	if automatic {
		for id, timer := range s.accountTimers {
			if timer.at.Equal(s.state.NextRun) {
				dueID = id
				dueTimer = timer
				break
			}
		}
		if dueID == 0 {
			s.mu.Unlock()
			return
		}
	}
	batchTests := func(a Account) []TestCase { return c.batchTestsFor(automatic, a.ID, a.owners()...) }
	s.queued = false
	select {
	case <-s.trigger:
	default:
	}
	if err := c.ready(); err != nil {
		s.state.Error = err.Error()
		s.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.state.Running = true
	s.state.Completed = 0
	s.state.Total = 0
	s.state.Error = ""
	s.mu.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		defer s.mu.Unlock()
		s.cancel = nil
		s.state.Running = false
		s.state.CurrentID = 0
		if current, ok := s.accountTimers[dueID]; automatic && s.generation == generation && ok && current == dueTimer {
			now := time.Now()
			current.at = current.next(now)
			s.accountTimers[dueID] = current
			s.spaceTimersLocked(now)
		}
	}()
	if !s.refresh(ctx) {
		return
	}
	s.mu.Lock()
	selected := []Account{}
	// Supplier channels are tested on their own timers, never in a full run.
	pool := s.accounts
	if automatic {
		pool = s.monitoredLocked()
	}
	for _, a := range pool {
		if c.selected(a) {
			if automatic && (a.ID != dueID || s.accountTimers[a.ID] != dueTimer) {
				continue
			}
			selected = append(selected, a)
		}
	}
	s.state.Total = 0
	for _, a := range selected {
		s.state.Total += len(batchTests(a))
	}
	host := s.host
	s.mu.Unlock()
	if len(selected) == 0 {
		if !automatic {
			s.setError("当前范围内没有可测试账号")
		}
		return
	}
	for _, a := range selected {
		if !s.acquireAccount(ctx, a.ID) {
			return
		}
		aborted := false
		func() {
			defer s.releaseAccount(a.ID)
			plannedCount := len(batchTests(a))
			s.mu.Lock()
			current, exists := s.currentAccountLocked(a.ID)
			if exists {
				a = current
			} else {
				a.Schedulable = false
			}
			if automatic && (!exists || s.accountTimers[a.ID] != dueTimer) {
				s.state.Total -= plannedCount
				s.mu.Unlock()
				return
			}
			s.state.Total += len(batchTests(a)) - plannedCount
			if s.directoryError != "" {
				s.mu.Unlock()
				s.setError("账号目录暂不可用，已停止本轮检测")
				aborted = true
				return
			}
			s.mu.Unlock()
			if exists && !c.selected(a) {
				a.Schedulable = false
			} else if exists && c.statusMode() && a.manualPauseOnly {
				// Status mode: the switch only says whether the account serves
				// customers, so a switched-off account is still checked. Rate
				// limits, cooldowns and expiry keep it skipped as before.
				a.Schedulable = true
			}

			ac := c.accountConfig(a.ID, a.owners()...)
			source := "intelligence"
			if automatic {
				source = "scheduled"
			}
			for attempt := 1; ; attempt++ {
				round := s.newDispatchRun(a.ID, source)
				for _, test := range batchTests(a) {
					if ctx.Err() != nil {
						return
					}
					s.mu.Lock()
					held := s.stops.held[a.ID] != nil
					s.state.CurrentID = a.ID
					s.mu.Unlock()
					r := Result{At: time.Now().UTC(), Model: c.forTest(test).Model, Reasoning: c.forTest(test).Reasoning, Suite: c.suiteID(test), HistoryKey: historyKey(test), Status: "skipped", Message: "账号限流、暂停或不可调度"}
					if held {
						r.Message = "已按状态码停调，等待人工处理"
					} else if a.quotaExhausted {
						r.Message = a.quotaExhaustedMsg
					} else if a.Schedulable {
						if ac.forTest(test).Model == "" {
							r.Status = "error"
							r.Message = "请填写策略模型"
						} else {
							r = s.probe(ctx, host, a, ac, test)
						}
					}
					if r.Status == "limited" {
						a.Schedulable = false
					}
					if ctx.Err() != nil {
						return
					}
					if !s.recordDetection(ctx, host, a.ID, test.Name, source, r) {
						aborted = true
						return
					}
					round.add(test, r)
					s.mu.Lock()
					s.state.Completed++
					s.mu.Unlock()
					// Space requests; never overlap probes, even after a missed interval.
					select {
					case <-ctx.Done():
						return
					case <-time.After(time.Second):
					}
				}
				round.finish()
				if !s.supplierRetest(a, round, attempt) {
					return
				}
				s.mu.Lock()
				s.state.Total += len(batchTests(a))
				s.mu.Unlock()
			}
		}()
		if aborted || ctx.Err() != nil {
			return
		}
	}
}

func (s *Service) persistResult(ctx context.Context, host pluginv1.HostServiceClient, accountID int64, r Result) bool {
	// Batch, manual and dispatch probes may finish concurrently.
	s.historyMu.Lock()
	defer s.historyMu.Unlock()
	r.Answer = clip(r.Answer, 512)
	r.Detail = sanitizeDetail(r.Detail)
	r.ResponsePreview = sanitizeDetail(r.ResponsePreview)
	s.mu.Lock()
	revision := s.pendingHistory[accountID]
	history := append(append([]Result{}, s.histories[accountID]...), r)
	// Keep at most 30 records per question version, and 60 per account.
	counts := map[string]int{}
	keep := make([]Result, 0, len(history))
	for i := len(history) - 1; i >= 0; i-- {
		group := history[i].historyGroup()
		counts[group]++
		if counts[group] <= 30 {
			keep = append(keep, history[i])
		}
	}
	for i, j := 0, len(keep)-1; i < j; i, j = i+1, j-1 {
		keep[i], keep[j] = keep[j], keep[i]
	}
	history = keep
	if len(history) > historyLimit {
		history = history[len(history)-historyLimit:]
	}
	s.mu.Unlock()
	// Keep full diagnostics for the latest 12 failures/results; verdict history stays intact.
	for i := 0; i < len(history)-12; i++ {
		history[i].Detail = ""
		history[i].ResponsePreview = ""
	}
	data, _ := json.Marshal(history)
	for i := 0; len(data) > logValueBudget && i < len(history); i++ {
		history[i].Detail = ""
		history[i].ResponsePreview = ""
		data, _ = json.Marshal(history)
	}
	persistCtx, pc := context.WithTimeout(ctx, 10*time.Second)
	_, err := host.KVSet(persistCtx, &pluginv1.KVSetRequest{Namespace: "history", Key: strconv.FormatInt(accountID, 10), Value: data})
	pc()
	if err != nil {
		s.setError("保存检测历史失败，已停止本轮检测")
		return false
	}
	s.mu.Lock()
	// ApplyConfig may have established additional links during the KV write.
	if revision == s.pendingHistory[accountID] {
		s.historySavedLocked(accountID)
	} else {
		s.config.linkHistory(history)
	}
	s.histories[accountID] = history
	s.mu.Unlock()
	return true
}

func (s *Service) currentAccountLocked(id int64) (Account, bool) {
	for _, a := range s.monitoredLocked() {
		if a.ID == id {
			return a, true
		}
	}
	return Account{}, false
}
func (s *Service) setDirectoryError(message string) {
	s.mu.Lock()
	s.directoryError = message
	s.mu.Unlock()
}
func (s *Service) setError(message string) { s.mu.Lock(); s.state.Error = message; s.mu.Unlock() }
func clip(s string, limit int) string {
	r := []rune(s)
	if len(r) > limit {
		return string(r[:limit]) + "…"
	}
	return s
}
func httpMessage(code int) string { return fmt.Sprintf("上游 HTTP %d", code) }
