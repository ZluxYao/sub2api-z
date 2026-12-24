package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/builtinmonitor"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/util/urlvalidator"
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
			opts.DoNativeAPIKeyProbe = s.doNativeAPIKeyProbe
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
	now := time.Now()
	probeSessionID := newCodexProbeUUIDv7(now)
	probeTurnID := newCodexProbeUUIDv7(now)
	payload := map[string]any{
		"model":        upstreamModel,
		"stream":       true,
		"store":        false,
		"instructions": instr,
		"input": []any{
			map[string]any{
				"type": "message",
				"role": "user",
				"content": []any{
					map[string]any{"type": "input_text", "text": prompt},
				},
			},
		},
		"prompt_cache_key": probeSessionID,
	}
	if effort := strings.TrimSpace(reasoning); effort != "" {
		payload["reasoning"] = map[string]any{"effort": effort}
	}

	// sub2api-z: 内置探针完全对齐官方 Codex CLI HTTP /responses 形态：
	// 执行非原生请求合成（将 base instructions 与探针指令下沉到 input developer message）、
	// 注入一致的 UUIDv7 session/thread/window/turn-metadata 与账号级 installation_id、
	// 移除 HTTP 非法的 OpenAI-Beta 头，并按 Rust serde 序与 HashMap 抖动序列化。
	codexOAuth := isCodexOAuthAccount(account)
	synthesized := false
	if codexOAuth && s.openAIGateway != nil && s.openAIGateway.codexFullSynthesisEnabled() {
		deviceProfile, _ := codexDeviceProfileForRequest(account)
		wireVersion := CodexCanonicalClientVersion()
		wireProfile, _ := resolveCodexWireProfile(wireVersion, codexWireProfileModeAuto)
		synthOpts := codexSynthOptions{
			WireProfile:    wireProfile,
			WireVersion:    wireVersion,
			Device:         deviceProfile,
			TurnID:         probeTurnID,
			TurnStartedMs:  now.UnixMilli(),
			Now:            now,
			Strict:         s.openAIGateway.cfg != nil && s.openAIGateway.cfg.Gateway.CodexWire.Strict,
			OfficialClient: false,
		}
		if result, synthErr := synthesizeCodexOAuthRequest(payload, account, upstreamModel, synthOpts); synthErr == nil && result.Modified {
			synthesized = true
		}
	}
	bodyBytes, err := marshalOpenAIUpstreamJSON(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal probe payload: %w", err)
	}

	var req *http.Request
	// sub2api-z: SIWC OAuth 账号走官方 /v1/responses + SIWC 协议清洗体 + 白名单出站头（不走 Codex 伪装）
	if account.IsOpenAISIWC() {
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, openAISIWCResponsesEndpoint, bytes.NewReader(bodyBytes))
		if err != nil {
			return nil, fmt.Errorf("create SIWC probe request: %w", err)
		}
		if _, siwcErr := prepareOpenAISIWCHTTPRequest(req, nil, account, bodyBytes, authToken); siwcErr != nil {
			return nil, siwcErr
		}
		req = req.WithContext(WithHTTPUpstreamProfile(req.Context(), HTTPUpstreamProfileOpenAI))
	} else {
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, chatgptCodexAPIURL, bytes.NewReader(bodyBytes))
		if err != nil {
			return nil, fmt.Errorf("create probe request: %w", err)
		}
		setProbeRequestBody(req, bodyBytes)
		req = req.WithContext(WithHTTPUpstreamProfile(req.Context(), HTTPUpstreamProfileOpenAI))
		req.Host = "chatgpt.com"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+authToken)
		req.Header.Set("Accept", "text/event-stream")
		req.Header.Set("session-id", probeSessionID)
		req.Header.Set("thread-id", probeSessionID)
		req.Header.Set("x-client-request-id", probeSessionID)
		req.Header.Set("x-codex-window-id", probeSessionID+":0")

		canonical := resolveCodexOutboundIdentity("")
		req.Header.Set("originator", canonical.originator)
		if customUA := strings.TrimSpace(account.GetOpenAIUserAgent()); customUA != "" {
			req.Header.Set("user-agent", customUA)
		} else {
			req.Header.Set("user-agent", canonical.userAgent)
		}
		setOpenAIChatGPTAccountHeaders(req.Header, account)
		applyCodexFingerprintConvergenceHeaders(nil, account, req.Header)
		applyCodexDeviceWireProfile(nil, account, req.Header, false)
		overrideUA := account.GetOpenAIUserAgent()
		if s.openAIGateway != nil {
			overrideUA = s.openAIGateway.codexIdentityOverrideUA(account)
		}
		enforceCodexIdentityHeadersWithUA(req.Header, overrideUA)
		account.ApplyHeaderOverrides(req.Context(), req.Header)
		applyOpenAICodexBetaFeatures(nil, account, req.Header)
		setOpenAICodexRoutingHintFromBody(req.Header, account, bodyBytes)

		if codexOAuth {
			if updated, metaErr := applyCodexRequestMetadata(req, bodyBytes, account, false); metaErr == nil {
				bodyBytes = updated
			}
			if updated, wireErr := applyCodexHTTPWireMetadata(req, bodyBytes, account); wireErr == nil {
				bodyBytes = updated
			}
			if synthesized {
				if reordered, changed := reorderCodexRequestTopLevelJSON(bodyBytes); changed {
					bodyBytes = reordered
					setProbeRequestBody(req, bodyBytes)
				}
			}
			if s.openAIGateway == nil || s.openAIGateway.codexMapOrderJitterEnabled() {
				if reordered, changed := reorderCodexClientMetadataJSON(bodyBytes); changed {
					bodyBytes = reordered
					setProbeRequestBody(req, bodyBytes)
				}
			}
			copyCodexResponseExclusions(nil, account, req.Header)
			projectCodexOutboundHeaders(req.Header, false)
		}
	}

	proxyURL, proxyErr := resolveOpenAIBoundProxyURL(ctx, account, nil)
	if proxyErr != nil {
		return nil, proxyErr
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

// sub2api-z: 独立 OpenAI API Key 账号进程内原生探针：直接复用账号 Key、上游地址、模型映射、代理与
// Header 覆写，真实发送题库 prompt、探针 instructions 与策略 reasoning.effort（如 xhigh），
// 避免借道 /admin/accounts/:id/test 丢失 reasoning 或被 Responses 测试载荷覆盖为 "hi"。
func (s *BuiltinAccountMonitorService) doNativeAPIKeyProbe(
	ctx context.Context,
	accountID int64,
	model, reasoning, instructions, prompt string,
) (*http.Response, error) {
	if s.accountRepo == nil {
		return nil, fmt.Errorf("账号仓库不可用")
	}
	account, err := s.accountRepo.GetByID(ctx, accountID)
	if err != nil || account == nil || account.Platform != PlatformOpenAI || account.Type != AccountTypeAPIKey {
		return nil, fmt.Errorf("账号凭据不可用")
	}
	credentialAccount := account
	if account.IsCredentialShadow() {
		resolved, rErr := resolveCredentialAccount(ctx, s.accountRepo, account)
		if rErr != nil || resolved == nil {
			return nil, fmt.Errorf("账号凭据不可用")
		}
		credentialAccount = resolved
	}
	authToken := strings.TrimSpace(credentialAccount.GetOpenAIProtocolAPIKey())
	if authToken == "" {
		return nil, fmt.Errorf("账号凭据不可用")
	}
	// Chat Completions-only API Key accounts are handled by /admin/accounts/:id/test
	// (which already passes prompt to /v1/chat/completions and adapts the SSE format).
	if !openai_compat.ShouldUseResponsesAPI(account.Extra) {
		return nil, builtinmonitor.ErrFallbackAdminAccountTest
	}

	baseURL := strings.TrimSpace(credentialAccount.GetOpenAIBaseURL())
	if baseURL == "" {
		baseURL = "https://api.openai.com"
	}
	normalizedBaseURL, urlErr := s.validateProbeBaseURL(baseURL)
	if urlErr != nil {
		return nil, fmt.Errorf("上游地址无效: %w", urlErr)
	}
	apiURL := buildOpenAIResponsesURLForPlatform(credentialAccount.Platform, normalizedBaseURL)

	testModelID := strings.TrimSpace(model)
	if testModelID == "" {
		testModelID = openai.DefaultTestModel
	}
	testModelID = account.GetMappedModel(testModelID)

	payload := map[string]any{
		"model":  testModelID,
		"stream": true,
		"store":  false,
		"input": []any{
			map[string]any{
				"type": "message",
				"role": "user",
				"content": []any{
					map[string]any{"type": "input_text", "text": prompt},
				},
			},
		},
	}
	if instr := strings.TrimSpace(instructions); instr != "" {
		payload["instructions"] = instr
	}
	if effort := strings.TrimSpace(reasoning); effort != "" {
		payload["reasoning"] = map[string]any{"effort": effort}
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal probe payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, fmt.Errorf("create probe request: %w", err)
	}
	setProbeRequestBody(req, bodyBytes)
	req = req.WithContext(WithHTTPUpstreamProfile(req.Context(), HTTPUpstreamProfileOpenAI))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Authorization", "Bearer "+authToken)
	// 不伪造 codex-tui UA/originator，避免上游也是 sub2api/sub2api-z 时将其误判为官方 Codex CLI 而跳过非原生请求合成。
	if !isOfficialOpenAIModelsBaseURL(apiURL) {
		req.Header.Set("OpenAI-Beta", "responses=experimental")
	}
	credentialAccount.ApplyHeaderOverrides(req.Context(), req.Header)

	proxyURL := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxyURL = account.Proxy.URL()
	}

	var resp *http.Response
	if s.openAIGateway != nil {
		resp, err = s.openAIGateway.doOpenAIHTTPTransport(req, proxyURL, account, credentialAccount)
	} else if s.httpUpstream != nil {
		resp, err = s.httpUpstream.Do(req, proxyURL, account.ID, account.Concurrency)
	} else {
		return nil, fmt.Errorf("HTTP upstream unavailable")
	}
	if err != nil {
		msg := strings.ReplaceAll(err.Error(), authToken, "***")
		return nil, fmt.Errorf("%s", msg)
	}
	return resp, nil
}

func (s *BuiltinAccountMonitorService) validateProbeBaseURL(raw string) (string, error) {
	if s.cfg != nil && s.cfg.Security.URLAllowlist.Enabled {
		return urlvalidator.ValidateHTTPSURL(raw, urlvalidator.ValidationOptions{
			AllowedHosts:     s.cfg.Security.URLAllowlist.UpstreamHosts,
			RequireAllowlist: true,
			AllowPrivate:     s.cfg.Security.URLAllowlist.AllowPrivateHosts,
		})
	}
	allowInsecureHTTP := s.cfg != nil && s.cfg.Security.URLAllowlist.AllowInsecureHTTP
	return urlvalidator.ValidateURLFormat(raw, allowInsecureHTTP)
}

func setProbeRequestBody(req *http.Request, body []byte) {
	if req == nil {
		return
	}
	if req.Body != nil {
		_ = req.Body.Close()
	}
	req.Body = io.NopCloser(bytes.NewReader(body))
	req.ContentLength = int64(len(body))
	req.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(body)), nil
	}
}

func newCodexProbeUUIDv7(now time.Time) string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	ms := uint64(now.UnixMilli())
	var ts [8]byte
	binary.BigEndian.PutUint64(ts[:], ms)
	copy(b[0:6], ts[2:8])
	b[6] = (b[6] & 0x0f) | 0x70 // version 7
	b[8] = (b[8] & 0x3f) | 0x80 // RFC 9562 variant 10
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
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

// ComputePoolQuotaSummary replicates builtinmonitor's quota-stats.js + concurrency.js
// normal-channel 7-day quota calculation in Go so WeCom daily reports match the header bar 1:1.
func (s *BuiltinAccountMonitorService) ComputePoolQuotaSummary(ctx context.Context) *WeComPoolQuotaSummary {
	if s == nil || s.engine == nil || s.accountRepo == nil {
		return nil
	}
	snap := s.engine.ExportQuotaConfigSnapshot()
	if !snap.Configured {
		return nil
	}
	accounts, err := s.accountRepo.ListByPlatform(ctx, PlatformOpenAI)
	if err != nil || len(accounts) == 0 {
		return nil
	}

	// Read ops advanced settings defaults (openai_account_quota_auto_pause) matching standalone.js.
	var defaultThresh5h, defaultThresh7d float64
	hasDefaults := false
	if s.settingService != nil && s.settingService.settingRepo != nil {
		if raw, err := s.settingService.settingRepo.GetValue(ctx, SettingKeyOpsAdvancedSettings); err == nil && strings.TrimSpace(raw) != "" {
			var parsed struct {
				OpenAIAutoPause *struct {
					DefaultThreshold5h float64 `json:"default_threshold_5h"`
					DefaultThreshold7d float64 `json:"default_threshold_7d"`
				} `json:"openai_account_quota_auto_pause"`
			}
			if json.Unmarshal([]byte(raw), &parsed) == nil && parsed.OpenAIAutoPause != nil {
				defaultThresh5h = parsed.OpenAIAutoPause.DefaultThreshold5h
				defaultThresh7d = parsed.OpenAIAutoPause.DefaultThreshold7d
				hasDefaults = true
			}
		}
	}

	now := time.Now().UTC()
	type candidate struct {
		acc   Account
		tier  string
		used  float64
		limit float64
		avail bool
	}
	normalCandidates := make([]candidate, 0, len(accounts))
	normalIDs := make([]int64, 0, len(accounts))
	for i := range accounts {
		a := accounts[i]
		if a.Platform != PlatformOpenAI || a.Type != AccountTypeOAuth || a.IsShadow() {
			continue
		}
		ch := resolveMonitorQuotaChannel(snap, &a)
		if ch != "0" {
			continue
		}
		tier := ExtractAccountLifecyclePlan(&a)
		used7d := monitorCodexUtilization(a.Extra, "7d", now)
		used5h := monitorCodexUtilization(a.Extra, "5h", now)
		limit7d := monitorSevenDayLimit(a.Extra, hasDefaults, defaultThresh7d)
		avail := monitorAccountAvailable(&a, used5h, used7d, hasDefaults, defaultThresh5h, defaultThresh7d, now)
		normalCandidates = append(normalCandidates, candidate{
			acc:   a,
			tier:  tier,
			used:  used7d,
			limit: limit7d,
			avail: avail,
		})
		normalIDs = append(normalIDs, a.ID)
	}

	// Optional 7-day rolling cost estimate when quota_stats.estimate is enabled.
	sevenDayCost := map[int64]float64{}
	if snap.Estimate && len(normalIDs) > 0 && s.lifecycleService != nil && s.lifecycleService.usageLogRepo != nil {
		if batchReader, ok := s.lifecycleService.usageLogRepo.(interface {
			GetAccountWindowStatsBatch(ctx context.Context, accountIDs []int64, startTime time.Time) (map[int64]*usagestats.AccountStats, error)
		}); ok {
			if statsMap, err := batchReader.GetAccountWindowStatsBatch(ctx, normalIDs, now.Add(-7*24*time.Hour)); err == nil {
				for id, st := range statsMap {
					if st != nil && st.Cost > 0 {
						sevenDayCost[id] = st.Cost
					}
				}
			}
		}
	}

	out := &WeComPoolQuotaSummary{
		UseLimit:           snap.UseLimit,
		NormalChannelTotal: len(normalCandidates),
	}
	for _, c := range normalCandidates {
		capUSD := snap.PlanQuota[c.tier]
		if snap.Estimate && c.used > 0.03 {
			if cost := sevenDayCost[c.acc.ID]; cost > 0 {
				capUSD = cost / c.used
			}
		}
		if capUSD <= 0 {
			continue
		}
		out.PricedCount++
		out.MaxUnlimited += capUSD
		usedClamped := math.Min(1, math.Max(0, c.used))
		ceiling := 1.0
		if snap.UseLimit {
			if !c.avail {
				ceiling = 0
			} else {
				ceiling = math.Min(1, math.Max(0, c.limit))
			}
		}
		out.RemainingLimited += capUSD * math.Max(0, ceiling-usedClamped)
		out.RemainingUnlimited += capUSD * math.Max(0, 1-usedClamped)
		limFactor := 1.0
		if snap.UseLimit && c.limit > 0 {
			limFactor = math.Min(1, c.limit)
		}
		out.MaxLimited += capUSD * limFactor
	}
	if out.PricedCount == 0 {
		return nil
	}
	return out
}

func resolveMonitorQuotaChannel(snap builtinmonitor.BuiltinQuotaConfigSnapshot, a *Account) string {
	if a == nil {
		return ""
	}
	if snap.StatusMode {
		return snap.StatusChannels[a.ID]
	}
	healthy := snap.AccountHealthyGroups[strconv.FormatInt(a.ID, 10)]
	hasGroup := func(gid int64) bool {
		return gid > 0 && slices.Contains(a.GroupIDs, gid)
	}
	g0, g1, g2 := snap.NamingChannels["0"], snap.NamingChannels["1"], snap.NamingChannels["2"]
	has0, has1, has2 := hasGroup(g0), hasGroup(g1), hasGroup(g2)
	if len(healthy) > 0 {
		if (has1 && has2) || (has1 && has0) || (has2 && has0) {
			return ""
		}
		if has1 {
			return "1"
		}
		if has2 {
			return "2"
		}
		if has0 {
			return "0"
		}
		for _, hid := range healthy {
			if hasGroup(hid) {
				return "0"
			}
		}
		return ""
	}
	matches := 0
	matched := ""
	for code, gid := range snap.NamingChannels {
		if hasGroup(gid) {
			matches++
			matched = code
		}
	}
	if matches == 1 {
		return matched
	}
	return ""
}

func monitorExtraFloat(extra map[string]any, key string) float64 {
	if len(extra) == 0 {
		return 0
	}
	switch v := extra[key].(type) {
	case float64:
		if !math.IsNaN(v) && !math.IsInf(v, 0) {
			return v
		}
	case int:
		return float64(v)
	case int64:
		return float64(v)
	case json.Number:
		if f, err := v.Float64(); err == nil {
			return f
		}
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			return f
		}
	}
	return 0
}

func monitorExtraBool(extra map[string]any, key string) bool {
	if len(extra) == 0 {
		return false
	}
	switch v := extra[key].(type) {
	case bool:
		return v
	case float64:
		return v != 0
	case int:
		return v != 0
	case string:
		switch strings.TrimSpace(strings.ToLower(v)) {
		case "1", "t", "true":
			return true
		}
	}
	return false
}

func monitorExtraTime(extra map[string]any, key string) time.Time {
	if len(extra) == 0 {
		return time.Time{}
	}
	raw, ok := extra[key].(string)
	if !ok || strings.TrimSpace(raw) == "" {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, strings.TrimSpace(raw)); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

func monitorCodexUtilization(extra map[string]any, window string, now time.Time) float64 {
	used := monitorExtraFloat(extra, "codex_"+window+"_used_percent")
	if used <= 0 {
		return 0
	}
	updated := monitorExtraTime(extra, "codex_usage_updated_at")
	reset := monitorExtraTime(extra, "codex_"+window+"_reset_at")
	secs := int64(monitorExtraFloat(extra, "codex_"+window+"_reset_after_seconds"))
	if reset.IsZero() && secs > 0 && !updated.IsZero() {
		reset = updated.Add(time.Duration(secs) * time.Second)
	}
	if !reset.IsZero() && !reset.After(now) {
		return 0
	}
	if reset.IsZero() && !updated.IsZero() && now.Sub(updated) >= 2*time.Hour {
		return 0
	}
	return used / 100.0
}

func monitorClampThresh(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func monitorSevenDayLimit(extra map[string]any, hasDefaults bool, default7d float64) float64 {
	if monitorExtraBool(extra, "auto_pause_7d_disabled") {
		return 1
	}
	if own := monitorClampThresh(monitorExtraFloat(extra, "auto_pause_7d_threshold")); own > 0 {
		return own
	}
	if !hasDefaults {
		return 1
	}
	if def := monitorClampThresh(default7d); def > 0 {
		return def
	}
	return 1
}

func monitorAccountAvailable(a *Account, used5h, used7d float64, hasDefaults bool, default5h, default7d float64, now time.Time) bool {
	if a == nil || a.Status != StatusActive || !a.Schedulable {
		return false
	}
	if a.RateLimitResetAt != nil && a.RateLimitResetAt.After(now) {
		return false
	}
	if a.OverloadUntil != nil && a.OverloadUntil.After(now) {
		return false
	}
	if a.TempUnschedulableUntil != nil && a.TempUnschedulableUntil.After(now) {
		return false
	}
	if a.AutoPauseOnExpired && a.ExpiresAt != nil && !a.ExpiresAt.After(now) {
		return false
	}
	// Check 5h / 7d auto-pause quota thresholds (matching concurrency.js quotaState)
	reached := false
	unknown := false
	for _, w := range []struct {
		name string
		used float64
		def  float64
	}{
		{"5h", used5h, default5h},
		{"7d", used7d, default7d},
	} {
		if w.used <= 0 || monitorExtraBool(a.Extra, "auto_pause_"+w.name+"_disabled") {
			continue
		}
		own := monitorClampThresh(monitorExtraFloat(a.Extra, "auto_pause_"+w.name+"_threshold"))
		if own == 0 && !hasDefaults {
			unknown = true
			continue
		}
		lim := own
		if lim == 0 {
			lim = monitorClampThresh(w.def)
		}
		if lim > 0 && w.used >= lim {
			reached = true
		}
	}
	if monitorExtraBool(a.Extra, "auto_reset_credit_enabled") {
		for _, w := range []struct {
			name string
			used float64
		}{{"5h", used5h}, {"7d", used7d}} {
			raw := monitorExtraFloat(a.Extra, "auto_reset_credit_"+w.name+"_threshold")
			lim := 1.0
			if raw >= 0.001 && raw <= 1 {
				lim = raw
			}
			if w.used >= lim {
				return false
			}
		}
		if credit, ok := a.Extra["codex_auto_reset_credit_state"].(map[string]any); ok {
			checked := monitorExtraTime(credit, "checked_at")
			if st, _ := credit["status"].(string); st == "available" && monitorExtraFloat(credit, "available_count") > 0 && !checked.IsZero() && now.Sub(checked) < 10*time.Minute {
				return true
			}
		}
	}
	return !reached && !unknown
}
