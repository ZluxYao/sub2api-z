package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/builtinmonitor"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
)

// sub2api-z: 原生内置版 account-monitor 宿主桥接服务。
// 直接进程内复用原插件完整引擎、原版 UI 与既有 Redis KV，并自动把实时/历史降智状态同步给账号生命周期模块。

type BuiltinAccountMonitorService struct {
	engine           *builtinmonitor.Service
	repo             AccountMonitorRepository
	pluginManager    *PluginManager
	lifecycleService *AccountLifecycleService
	settingService      *SettingService
	userService         *UserService
	authService         *AuthService
	accountRepo         AccountRepository
	httpUpstream        HTTPUpstream
	openAIGateway       *OpenAIGatewayService
	openAITokenProvider *OpenAITokenProvider
	cfg                 *config.Config

	ctx         context.Context
	cancel      context.CancelFunc
	startOnce   sync.Once
	stopOnce    sync.Once
	jwtMu       sync.Mutex
	cachedJWT   string
	cachedJWTAt time.Time
}

func NewBuiltinAccountMonitorService(
	repo AccountMonitorRepository,
	pluginManager *PluginManager,
	lifecycleService *AccountLifecycleService,
	settingService *SettingService,
	userService *UserService,
	authService *AuthService,
	cfg *config.Config,
) *BuiltinAccountMonitorService {
	ctx, cancel := context.WithCancel(context.Background())
	return &BuiltinAccountMonitorService{
		engine:           builtinmonitor.New(),
		repo:             repo,
		pluginManager:    pluginManager,
		lifecycleService: lifecycleService,
		settingService:   settingService,
		userService:      userService,
		authService:      authService,
		cfg:              cfg,
		ctx:              ctx,
		cancel:           cancel,
	}
}

// SetNativeOAuthTransport attaches sub2api-z's native codexwire + Linux Codex CLI transport
// so built-in OAuth probes share identical TLS/UA/installation_id/proxy with business traffic.
func (s *BuiltinAccountMonitorService) SetNativeOAuthTransport(
	accountRepo AccountRepository,
	httpUpstream HTTPUpstream,
	openAIGateway *OpenAIGatewayService,
	openAITokenProvider *OpenAITokenProvider,
) {
	if s == nil {
		return
	}
	s.accountRepo = accountRepo
	s.httpUpstream = httpUpstream
	s.openAIGateway = openAIGateway
	s.openAITokenProvider = openAITokenProvider
}

func (s *BuiltinAccountMonitorService) Start() {
	if s == nil || s.engine == nil || s.pluginManager == nil {
		return
	}
	s.startOnce.Do(func() {
		hostClient := s.pluginManager.NewBuiltinMonitorHostClient(builtinmonitor.ID)
		port := 8080
		if s.cfg != nil && s.cfg.Server.Port > 0 {
			port = s.cfg.Server.Port
		}
		adminBaseURL := fmt.Sprintf("http://127.0.0.1:%d/api/v1", port)

		opts := builtinmonitor.BuiltinOptions{
			LoadConfig:             s.loadOrSeedConfig,
			SaveConfig:             s.saveConfig,
			IsLegacyPluginActive:   s.isLegacyPluginActive,
			ResolveAdminCredential: s.resolveAdminCredential,
			OnRoundRecorded:        s.handleRoundRecorded,
			OnStateSynced:          s.handleStateSynced,
		}
		if s.accountRepo != nil && (s.openAIGateway != nil || s.httpUpstream != nil) {
			opts.DoNativeOAuthProbe = s.doNativeOAuthProbe
		}
		if err := s.engine.StartBuiltin(s.ctx, hostClient, adminBaseURL, opts); err != nil {
			slog.Warn("failed to start builtin account monitor", "error", err)
		}
	})
}

func (s *BuiltinAccountMonitorService) Stop() {
	if s == nil {
		return
	}
	s.stopOnce.Do(func() {
		s.cancel()
		if s.engine != nil {
			s.engine.StopBuiltin()
		}
	})
}

// Handler returns the HTTP handler serving /account-monitor/ and /account-monitor/api/*.
func (s *BuiltinAccountMonitorService) Handler() http.Handler {
	if s == nil || s.engine == nil {
		return http.NotFoundHandler()
	}
	return s.engine.Handler()
}

func (s *BuiltinAccountMonitorService) isLegacyPluginActive(ctx context.Context) bool {
	if s.pluginManager == nil {
		return false
	}
	return s.pluginManager.IsPluginActiveByKey(ctx, builtinmonitor.ID)
}

func (s *BuiltinAccountMonitorService) resolveAdminCredential(ctx context.Context) string {
	// 1. Prefer existing host Admin API Key if configured.
	if s.settingService != nil {
		if k, err := s.settingService.GetAdminAPIKey(ctx); err == nil && k != "" {
			return k
		}
	}
	// 2. Otherwise mint a short-lived in-memory admin JWT for loopback calls (zero manual key required).
	if s.userService == nil || s.authService == nil {
		return ""
	}
	s.jwtMu.Lock()
	if s.cachedJWT != "" && time.Since(s.cachedJWTAt) < 10*time.Minute {
		tok := s.cachedJWT
		s.jwtMu.Unlock()
		return "Bearer " + tok
	}
	s.jwtMu.Unlock()

	admin, err := s.userService.GetFirstAdmin(ctx)
	if err != nil || admin == nil {
		return ""
	}
	tok, err := s.authService.GenerateToken(ctx, admin)
	if err != nil || tok == "" {
		return ""
	}
	s.jwtMu.Lock()
	s.cachedJWT = tok
	s.cachedJWTAt = time.Now()
	s.jwtMu.Unlock()
	return "Bearer " + tok
}

func (s *BuiltinAccountMonitorService) doNativeOAuthProbe(
	ctx context.Context,
	accountID int64,
	model, reasoning, instructions, prompt string,
) (*http.Response, error) {
	if s.accountRepo == nil {
		return nil, fmt.Errorf("账号仓库不可用")
	}
	account, err := s.accountRepo.GetByID(ctx, accountID)
	if err != nil || account == nil || account.Platform != PlatformOpenAI || !account.IsOAuth() {
		return nil, fmt.Errorf("账号凭据不可用")
	}
	authToken := ""
	if s.openAITokenProvider != nil {
		if tok, tokErr := s.openAITokenProvider.GetAccessToken(ctx, account); tokErr == nil && strings.TrimSpace(tok) != "" {
			authToken = strings.TrimSpace(tok)
		}
	}
	if authToken == "" {
		authToken = strings.TrimSpace(account.GetOpenAIAccessToken())
	}
	if authToken == "" {
		return nil, fmt.Errorf("账号凭据不可用")
	}

	testModelID := strings.TrimSpace(model)
	if testModelID == "" {
		testModelID = openai.DefaultTestModel
	}
	testModelID = account.GetMappedModel(testModelID)
	upstreamModel := normalizeOpenAIModelForUpstream(account, testModelID)

	instr := strings.TrimSpace(instructions)
	if instr == "" {
		instr = openai.DefaultInstructions
	}
	payload := map[string]any{
		"model":        upstreamModel,
		"stream":       true,
		"store":        false,
		"instructions": instr,
		"input": []map[string]any{
			{
				"role": "user",
				"content": []map[string]any{
					{"type": "input_text", "text": prompt},
				},
			},
		},
	}
	if effort := strings.TrimSpace(reasoning); effort != "" {
		payload["reasoning"] = map[string]any{"effort": effort}
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal probe payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, chatgptCodexAPIURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, fmt.Errorf("create probe request: %w", err)
	}
	req.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(bodyBytes)), nil
	}
	req = req.WithContext(WithHTTPUpstreamProfile(req.Context(), HTTPUpstreamProfileOpenAI))
	req.Host = "chatgpt.com"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+authToken)
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("OpenAI-Beta", "responses=experimental")

	canonical := resolveCodexOutboundIdentity("")
	req.Header.Set("Originator", canonical.originator)
	if customUA := strings.TrimSpace(account.GetOpenAIUserAgent()); customUA != "" {
		req.Header.Set("User-Agent", customUA)
	} else {
		req.Header.Set("User-Agent", canonical.userAgent)
	}
	setOpenAIChatGPTAccountHeaders(req.Header, account)
	enforceCodexIdentityHeadersWithUA(req.Header, account.GetOpenAIUserAgent())
	account.ApplyHeaderOverrides(req.Context(), req.Header)

	proxyURL := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxyURL = account.Proxy.URL()
	}

	var resp *http.Response
	if s.openAIGateway != nil {
		resp, err = s.openAIGateway.doOpenAIHTTPTransport(req, proxyURL, account, account)
	} else if s.httpUpstream != nil {
		resp, err = s.httpUpstream.Do(req, proxyURL, account.ID, account.Concurrency)
	} else {
		return nil, fmt.Errorf("HTTP upstream unavailable")
	}
	if err != nil {
		return nil, err
	}
	// Passively refresh OpenAI Codex quota snapshot headers from probe response.
	if updates, uErr := extractOpenAICodexProbeUpdates(resp); uErr == nil && len(updates) > 0 {
		_ = s.accountRepo.UpdateExtra(ctx, account.ID, updates)
	}
	return resp, nil
}

func (s *BuiltinAccountMonitorService) loadOrSeedConfig(ctx context.Context) ([]byte, error) {
	if s.repo != nil {
		cipher, found, err := s.repo.LoadBuiltinConfigEncrypted(ctx, builtinmonitor.ID)
		if err == nil && found && cipher != "" {
			plain, decErr := s.pluginManager.DecryptBuiltinConfig(cipher)
			if decErr == nil && len(plain) > 0 {
				return plain, nil
			}
		}
	}
	// First boot: automatically seed from existing installed local.account-monitor plugin config (read-only).
	if s.pluginManager != nil {
		_, _, legacyRaw, found, err := s.pluginManager.GetLegacyPluginInstallation(ctx, builtinmonitor.ID)
		if err == nil && found && len(legacyRaw) > 0 {
			_ = s.saveConfig(ctx, legacyRaw)
			return legacyRaw, nil
		}
	}
	return nil, nil
}

func (s *BuiltinAccountMonitorService) saveConfig(ctx context.Context, raw []byte) error {
	if s.repo == nil {
		return nil
	}
	cipher, err := s.pluginManager.EncryptBuiltinConfig(raw)
	if err != nil {
		return err
	}
	return s.repo.SaveBuiltinConfigEncrypted(ctx, builtinmonitor.ID, cipher)
}

func (s *BuiltinAccountMonitorService) handleRoundRecorded(accountID int64, round builtinmonitor.SyncRound, results []builtinmonitor.Result, model string) {
	if s == nil || s.repo == nil || accountID <= 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	qResults := make([]AccountMonitorQuestionResult, 0, len(results))
	var totalDur int
	httpStatus := 0
	for _, r := range results {
		totalDur += int(r.DurationMS)
		if r.HTTPStatus > 0 {
			httpStatus = r.HTTPStatus
		}
		qResults = append(qResults, AccountMonitorQuestionResult{
			QuestionName:    "内置检测题",
			Role:            MonitorRoleJudge,
			Passed:          r.Status == "pass",
			AnswerText:      r.Answer,
			HTTPStatus:      r.HTTPStatus,
			DurationMs:      int(r.DurationMS),
			Error:           r.Message,
			ResponsePreview: r.ResponsePreview,
		})
	}
	run := AccountMonitorRun{
		AccountID:       accountID,
		TriggerSource:   "builtin_" + round.Source,
		Model:           model,
		RoundResult:     round.Result,
		DurationMs:      totalDur,
		HTTPStatus:      httpStatus,
		QuestionResults: qResults,
		CreatedAt:       round.At.UTC(),
	}
	_ = s.repo.InsertRun(ctx, &run)

	// Update account state & record lifecycle degradation event when status changes.
	st, err := s.repo.GetAccountState(ctx, accountID)
	if err != nil || st == nil {
		st = &AccountMonitorAccountState{
			AccountID:           accountID,
			HealthyGroupIDs:     []int64{},
			AutoDispatchEnabled: true,
			MonitorStatus:       AccountMonitorStatusUnknown,
		}
	}
	prevStatus := st.MonitorStatus
	at := round.At.UTC()
	st.LastCheckedAt = &at
	st.LastRoundResult = round.Result
	if round.Result == MonitorRoundDegraded {
		st.MonitorStatus = AccountMonitorStatusDegraded
		st.StreakSince = nil
	} else if round.Result == MonitorRoundNormal || round.Result == MonitorRoundWobble {
		st.MonitorStatus = AccountMonitorStatusNormal
		if st.StreakSince == nil {
			st.StreakSince = &at
		}
	}
	_ = s.repo.UpsertAccountState(ctx, st)

	if s.lifecycleService != nil && prevStatus != st.MonitorStatus && st.MonitorStatus != AccountMonitorStatusUnknown {
		sev := LifecycleSeverityInfo
		if st.MonitorStatus == AccountMonitorStatusDegraded {
			sev = LifecycleSeverityError
		} else if st.MonitorStatus == AccountMonitorStatusMildDegraded {
			sev = LifecycleSeverityWarning
		} else if st.MonitorStatus == AccountMonitorStatusNormal {
			sev = LifecycleSeveritySuccess
		}
		s.lifecycleService.RecordEventAt(
			accountID,
			LifecycleEventDegradationChanged,
			sev,
			LifecycleSourceMonitor,
			fmt.Sprintf("智商状态变更：%s → %s", prevStatus, st.MonitorStatus),
			fmt.Sprintf("检测结果：%s（模型：%s）", round.Result, model),
			map[string]any{
				"from_status":  prevStatus,
				"to_status":    st.MonitorStatus,
				"round_result": round.Result,
				"model":        model,
			},
			at,
		)
	}
}

func (s *BuiltinAccountMonitorService) handleStateSynced(snapshots []builtinmonitor.BuiltinLifecycleSnapshot) {
	if s == nil || s.repo == nil || len(snapshots) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	existingStates, _ := s.repo.ListAccountStates(ctx)
	for _, snap := range snapshots {
		if snap.AccountID <= 0 {
			continue
		}
		st := existingStates[snap.AccountID]
		if st.AccountID == 0 {
			st = AccountMonitorAccountState{
				AccountID:           snap.AccountID,
				HealthyGroupIDs:     []int64{},
				AutoDispatchEnabled: true,
				MonitorStatus:       AccountMonitorStatusUnknown,
			}
		}
		if snap.MonitorStatus != "" && snap.MonitorStatus != AccountMonitorStatusUnknown {
			st.MonitorStatus = snap.MonitorStatus
		}
		if snap.LastRoundResult != "" {
			st.LastRoundResult = snap.LastRoundResult
		}
		if snap.LastCheckedAt != nil {
			st.LastCheckedAt = snap.LastCheckedAt
		}
		if snap.StreakSince != nil {
			st.StreakSince = snap.StreakSince
		}
		if snap.Region != "" {
			st.Region = snap.Region
		}
		if len(snap.HealthyGroupIDs) > 0 {
			st.HealthyGroupIDs = append([]int64(nil), snap.HealthyGroupIDs...)
		}
		st.RenewalOff = snap.RenewalOff
		st.StopCode = snap.StopCode
		st.StopReason = snap.StopReason
		st.StoppedAt = snap.StoppedAt
		_ = s.repo.UpsertAccountState(ctx, &st)

		// Sync recent rounds (idempotent within 2s window) so Lifecycle Detail Modal shows IQ bars.
		if len(snap.RecentRounds) > 0 {
			existingRuns, _ := s.repo.ListRunsForAccount(ctx, snap.AccountID, 30)
			for _, rd := range snap.RecentRounds {
				exists := false
				for _, er := range existingRuns {
					diff := er.CreatedAt.Sub(rd.At)
					if diff < 0 {
						diff = -diff
					}
					if diff <= 2*time.Second {
						exists = true
						break
					}
				}
				if exists {
					continue
				}
				run := AccountMonitorRun{
					AccountID:       snap.AccountID,
					TriggerSource:   "builtin_sync",
					RoundResult:     rd.Result,
					QuestionResults: []AccountMonitorQuestionResult{},
					CreatedAt:       rd.At.UTC(),
				}
				if s.repo.InsertRun(ctx, &run) == nil {
					existingRuns = append(existingRuns, run)
				}
			}
		}

		// Sync full normal/degraded timeline segments onto lifecycle profile so list & detail show the complete process.
		if s.lifecycleService != nil && len(snap.TimelineSegments) > 0 {
			lcSegs := make([]AccountLifecycleDegradationSegment, 0, len(snap.TimelineSegments))
			for _, seg := range snap.TimelineSegments {
				lcSegs = append(lcSegs, AccountLifecycleDegradationSegment{
					State:       seg.State,
					Start:       seg.Start.UTC(),
					End:         seg.End,
					Last:        seg.Last.UTC(),
					Rounds:      seg.Rounds,
					Wobble:      seg.Wobble,
					Failures503: seg.Failures503,
				})
			}
			_ = s.lifecycleService.SyncDegradationTimeline(ctx, snap.AccountID, lcSegs)
		}

		// Sync historical normal/degraded transitions once into Account Lifecycle events.
		if s.lifecycleService != nil && (len(snap.TimelineSegments) > 0 || len(snap.DegradedSegments) > 0) {
			existingEvs, _, _ := s.lifecycleService.ListEvents(ctx, snap.AccountID, LifecycleEventDegradationChanged, 1, 20)
			alreadySynced := false
			for _, ev := range existingEvs {
				if ev.Source == "builtin_timeline_sync" || ev.Source == "monitor_import" {
					alreadySynced = true
					break
				}
			}
			if !alreadySynced {
				if len(snap.TimelineSegments) > 0 {
					for i, seg := range snap.TimelineSegments {
						at := seg.Start.UTC()
						if at.IsZero() {
							at = seg.Last.UTC()
						}
						isDeg := seg.State == "degraded"
						sev := LifecycleSeveritySuccess
						title := fmt.Sprintf("正常阶段（共 %d 轮）", seg.Rounds)
						fromSt := AccountMonitorStatusDegraded
						toSt := AccountMonitorStatusNormal
						if isDeg {
							sev = LifecycleSeverityError
							title = fmt.Sprintf("进入降智阶段（共 %d 轮）", seg.Rounds)
							fromSt = AccountMonitorStatusNormal
							toSt = AccountMonitorStatusDegraded
						} else if i == 0 {
							title = fmt.Sprintf("初始正常阶段（共 %d 轮）", seg.Rounds)
							fromSt = AccountMonitorStatusUnknown
						} else {
							title = fmt.Sprintf("恢复正常（共 %d 轮）", seg.Rounds)
						}
						endLabel := "至今"
						if seg.End != nil && !seg.End.IsZero() {
							endLabel = seg.End.Format("2006-01-02 15:04")
						}
						s.lifecycleService.RecordEventAt(
							snap.AccountID,
							LifecycleEventDegradationChanged,
							sev,
							"builtin_timeline_sync",
							title,
							fmt.Sprintf("起止：%s ~ %s；503 折算：%d 轮", seg.Start.Format("2006-01-02 15:04"), endLabel, seg.Failures503),
							map[string]any{
								"from_status":  fromSt,
								"to_status":    toSt,
								"rounds":       seg.Rounds,
								"failures_503": seg.Failures503,
							},
							at,
						)
					}
				} else {
					for _, seg := range snap.DegradedSegments {
						at := seg.Start.UTC()
						if at.IsZero() {
							at = seg.Last.UTC()
						}
						s.lifecycleService.RecordEventAt(
							snap.AccountID,
							LifecycleEventDegradationChanged,
							LifecycleSeverityError,
							"builtin_timeline_sync",
							fmt.Sprintf("历史降智段（共 %d 轮）", seg.Rounds),
							fmt.Sprintf("起止：%s ~ %s；503 折算：%d 轮", seg.Start.Format("2006-01-02 15:04"), seg.Last.Format("2006-01-02 15:04"), seg.Failures503),
							map[string]any{
								"from_status":  AccountMonitorStatusNormal,
								"to_status":    AccountMonitorStatusDegraded,
								"rounds":       seg.Rounds,
								"failures_503": seg.Failures503,
							},
							at,
						)
					}
				}
			}
		}
	}
}
