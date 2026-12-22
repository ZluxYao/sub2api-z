//go:build unit

package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/pkg/proxyurl"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/gin-gonic/gin"
	"github.com/imroc/req/v3"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestOpenAIPrivacyService_UsesCodexUAAndDropsBrowserHeaders(t *testing.T) {
	var captured []*http.Request
	factory := func(string) (*req.Client, error) {
		c := req.C().SetTimeout(5 * time.Second)
		c.GetTransport().WrapRoundTripFunc(func(_ http.RoundTripper) req.HttpRoundTripFunc {
			return func(r *http.Request) (*http.Response, error) {
				captured = append(captured, r.Clone(r.Context()))
				body := `{"accounts":{"org1":{"account":{"account_id":"acct_1","plan_type":"plus","is_default":true},"entitlement":{"expires_at":"2027-01-01T00:00:00Z"}}}}`
				if strings.Contains(r.URL.Path, "subscriptions") {
					body = `{"plan_type":"plus","active_until":"2027-01-01T00:00:00Z","will_renew":true,"id":"sub_1"}`
				} else if strings.Contains(r.URL.Path, "account_user_setting") {
					body = `{"ok":true}`
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(body)),
					Request:    r,
				}, nil
			}
		})
		return c, nil
	}

	accountUA := "codex-tui/0.166.0 (Ubuntu 26.4.0; x86_64) xterm-256color (codex-tui; 0.166.0)"
	ctx := openai.WithCodexClientUserAgent(context.Background(), accountUA)

	info := fetchChatGPTAccountInfo(ctx, factory, "tok", "", "org1")
	require.NotNil(t, info)
	require.Equal(t, "plus", info.PlanType)

	expires := fetchChatGPTSubscriptionExpiresAt(ctx, factory, "tok", "", "acct_1")
	require.Equal(t, "2027-01-01T00:00:00Z", expires)

	mode := disableOpenAITraining(ctx, factory, "tok", "")
	require.Equal(t, PrivacyModeTrainingOff, mode)

	require.Len(t, captured, 3)
	for _, r := range captured {
		require.Equal(t, accountUA, r.Header.Get("User-Agent"), "must use Codex CLI UA rather than req/v3 default")
		require.NotContains(t, strings.ToLower(r.Header.Get("User-Agent")), "req/v3")
		require.Empty(t, r.Header.Get("Origin"))
		require.Empty(t, r.Header.Get("Referer"))
		require.Empty(t, r.Header.Get("sec-fetch-mode"))
		require.Empty(t, r.Header.Get("sec-fetch-site"))
		require.Empty(t, r.Header.Get("sec-fetch-dest"))
	}

	// Fallback without ctx UA must still emit canonical Codex UA, never empty/req/v3.
	require.Contains(t, resolveCodexPrivacyUserAgent(context.Background()), "codex-tui/")
}

func TestOpenAIOAuthService_EnrichRefreshThrottle24h(t *testing.T) {
	var calls atomic.Int32
	factory := func(string) (*req.Client, error) {
		c := req.C().SetTimeout(5 * time.Second)
		c.GetTransport().WrapRoundTripFunc(func(_ http.RoundTripper) req.HttpRoundTripFunc {
			return func(r *http.Request) (*http.Response, error) {
				calls.Add(1)
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(`{"accounts":{}}`)),
					Request:    r,
				}, nil
			}
		})
		return c, nil
	}

	svc := &OpenAIOAuthService{privacyClientFactory: factory}
	tokenInfo := &OpenAITokenInfo{
		AccessToken:      "tok",
		ChatGPTAccountID: "acct-throttle",
		ChatGPTUserID:    "user-throttle",
		PlanType:         "plus",
	}

	// First refresh runs enrichment and records timestamp.
	svc.enrichTokenInfoForRefresh(context.Background(), tokenInfo, "")
	firstCalls := calls.Load()
	require.Greater(t, firstCalls, int32(0))

	// Immediate second refresh for the same account within 24h is throttled.
	svc.enrichTokenInfoForRefresh(context.Background(), tokenInfo, "")
	require.Equal(t, firstCalls, calls.Load(), "second refresh within 24h should skip redundant backend-api calls")

	// Missing PlanType bypasses throttle so plan info is still recovered.
	noPlan := &OpenAITokenInfo{
		AccessToken:      "tok",
		ChatGPTAccountID: "acct-throttle",
		ChatGPTUserID:    "user-throttle",
	}
	svc.enrichTokenInfoForRefresh(context.Background(), noPlan, "")
	require.Greater(t, calls.Load(), firstCalls)
}

type probeCaptureUpstream struct {
	lastReq   *http.Request
	lastBody  []byte
	lastProxy string
}

func (u *probeCaptureUpstream) Do(req *http.Request, proxyURL string, _ int64, _ int) (*http.Response, error) {
	u.lastReq = req.Clone(req.Context())
	u.lastProxy = proxyURL
	if req.Body != nil {
		u.lastBody, _ = io.ReadAll(req.Body)
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
		Body:       io.NopCloser(strings.NewReader("data: [DONE]\n\n")),
		Request:    req,
	}, nil
}

func (u *probeCaptureUpstream) DoWithTLS(req *http.Request, proxyURL string, accountID int64, accountConcurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(req, proxyURL, accountID, accountConcurrency)
}

type probeStubAccountRepo struct {
	AccountRepository
	accounts map[int64]*Account
}

func (r *probeStubAccountRepo) GetByID(_ context.Context, id int64) (*Account, error) {
	return r.accounts[id], nil
}

func (r *probeStubAccountRepo) UpdateExtra(_ context.Context, _ int64, _ map[string]any) error {
	return nil
}

func TestBuiltinMonitorNativeOAuthProbe_MatchesCodexHTTPWireShape(t *testing.T) {
	trueVal := true
	cfg := &config.Config{}
	cfg.Gateway.CodexFullSynthesis = &trueVal
	cfg.Gateway.CodexWire.MapOrderJitter = &trueVal

	proxyID := int64(7)
	account := &Account{
		ID:       99,
		Name:     "probe-oauth",
		Platform: PlatformOpenAI,
		Type:     AccountTypeOAuth,
		Status:   StatusActive,
		ProxyID:  &proxyID,
		Proxy:    &Proxy{ID: proxyID, Protocol: "http", Host: "proxy.example.com", Port: 8080, Status: StatusActive},
		Credentials: map[string]any{
			"access_token":       "probe-access-token",
			"chatgpt_account_id": "acct-probe-1",
		},
		Extra: map[string]any{
			"codex_fingerprint_mode": "full",
			"codex_fingerprint_seed": "11111111-2222-4333-8444-555555555555",
		},
	}

	upstream := &probeCaptureUpstream{}
	repo := &probeStubAccountRepo{accounts: map[int64]*Account{account.ID: account}}
	svc := &BuiltinAccountMonitorService{
		accountRepo:  repo,
		httpUpstream: upstream,
	}

	resp, err := svc.doNativeOAuthProbe(context.Background(), account.ID, "gpt-5.5", "low", "Answer briefly", "Reply OK")
	require.NoError(t, err)
	require.NotNil(t, resp)
	_ = resp.Body.Close()

	require.NotNil(t, upstream.lastReq)
	require.Equal(t, "http://proxy.example.com:8080", upstream.lastProxy)

	h := upstream.lastReq.Header
	require.Empty(t, h.Get("OpenAI-Beta"), "HTTP /responses must never send WS-only OpenAI-Beta")
	require.Empty(t, h.Get("session_id"), "HTTP /responses must strip legacy underscore session_id")
	require.Empty(t, h.Get("x-codex-installation-id"), "HTTP /responses header must strip x-codex-installation-id")
	require.NotEmpty(t, h.Get("session-id"))
	require.Equal(t, h.Get("session-id"), h.Get("thread-id"))
	require.Equal(t, h.Get("session-id"), h.Get("x-client-request-id"))
	require.Equal(t, h.Get("session-id")+":0", h.Get("x-codex-window-id"))
	require.NotEmpty(t, h.Get("x-codex-turn-metadata"))
	require.NotEmpty(t, h.Get("x-codex-beta-features"))
	require.Contains(t, h.Get("user-agent"), "codex-tui/")

	var body map[string]any
	require.NoError(t, json.Unmarshal(upstream.lastBody, &body))
	cm, ok := body["client_metadata"].(map[string]any)
	require.True(t, ok, "probe body must include client_metadata")
	require.NotEmpty(t, cm["x-codex-installation-id"], "probe client_metadata must carry stable account installation_id")
	require.Equal(t, h.Get("session-id"), body["prompt_cache_key"])

	// Bound disabled proxy must fail closed before touching upstream.
	badProxyAccount := *account
	badProxyAccount.ID = 100
	badProxyAccount.Proxy = &Proxy{ID: proxyID, Protocol: "http", Host: "proxy.example.com", Port: 8080, Status: StatusDisabled}
	repo.accounts[badProxyAccount.ID] = &badProxyAccount
	svc.openAIGateway = &OpenAIGatewayService{cfg: cfg, httpUpstream: upstream}
	_, err = svc.doNativeOAuthProbe(context.Background(), badProxyAccount.ID, "gpt-5.5", "low", "Answer briefly", "Reply OK")
	require.ErrorIs(t, err, ErrOpenAIBoundProxyUnavailable, "disabled bound proxy must fail closed")
}

func TestOpenAIBoundProxyGuard_FailClosed(t *testing.T) {
	proxyID := int64(42)
	past := time.Now().Add(-time.Hour)
	future := time.Now().Add(time.Hour)

	cases := []struct {
		name      string
		proxy     *Proxy
		wantBlock bool
	}{
		{name: "missing_proxy", proxy: nil, wantBlock: true},
		{name: "disabled_proxy", proxy: &Proxy{ID: proxyID, Protocol: "http", Host: "p.example", Port: 8080, Status: StatusDisabled}, wantBlock: true},
		{name: "expired_proxy", proxy: &Proxy{ID: proxyID, Protocol: "http", Host: "p.example", Port: 8080, Status: StatusActive, ExpiresAt: &past}, wantBlock: true},
		{name: "direct_fallback_mode", proxy: &Proxy{ID: proxyID, Protocol: "http", Host: "p.example", Port: 8080, Status: StatusActive, FallbackMode: FallbackModeDirect}, wantBlock: true},
		{name: "valid_active_proxy", proxy: &Proxy{ID: proxyID, Protocol: "socks5", Host: "p.example", Port: 1080, Status: StatusActive, ExpiresAt: &future}, wantBlock: false},
		{name: "valid_backup_proxy", proxy: &Proxy{ID: 999, Protocol: "http", Host: "backup.example", Port: 8080, Status: StatusActive}, wantBlock: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			acct := &Account{
				ID:       10,
				Platform: PlatformOpenAI,
				Type:     AccountTypeOAuth,
				ProxyID:  &proxyID,
				Proxy:    tc.proxy,
			}
			gotURL := acct.BoundOpenAIProxyURL()
			if tc.wantBlock {
				require.Equal(t, blockedOpenAIBoundProxyURL, gotURL)
				_, _, parseErr := proxyurl.Parse(gotURL)
				require.Error(t, parseErr, "blocked sentinel URL must be rejected by proxyurl.Parse")

				_, resolveErr := resolveOpenAIBoundProxyURL(context.Background(), acct, nil)
				require.ErrorIs(t, resolveErr, ErrOpenAIBoundProxyUnavailable)
			} else {
				require.NotEqual(t, blockedOpenAIBoundProxyURL, gotURL)
				require.NotEmpty(t, gotURL)
				resolved, resolveErr := resolveOpenAIBoundProxyURL(context.Background(), acct, nil)
				require.NoError(t, resolveErr)
				require.Equal(t, gotURL, resolved)
			}
		})
	}

	// Unbound account still allows direct egress.
	directAcct := &Account{ID: 11, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	require.Empty(t, directAcct.BoundOpenAIProxyURL())
	resolved, err := resolveOpenAIBoundProxyURL(context.Background(), directAcct, nil)
	require.NoError(t, err)
	require.Empty(t, resolved)
}

func TestCodexRefreshReasonAndWSWireHooks(t *testing.T) {
	now := time.Now()
	makeJWT := func(exp int64) string {
		header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256"}`))
		payload, _ := json.Marshal(map[string]any{"exp": exp})
		return header + "." + base64.RawURLEncoding.EncodeToString(payload) + ".sig"
	}

	expiringAcct := &Account{
		Platform: PlatformOpenAI,
		Type:     AccountTypeOAuth,
		Credentials: map[string]any{
			"access_token": makeJWT(now.Add(2 * time.Minute).Unix()),
		},
	}
	require.Equal(t, "proactive_expiry", codexRefreshReasonForAccount(expiringAcct, now))

	freshAcct := &Account{
		Platform: PlatformOpenAI,
		Type:     AccountTypeOAuth,
		Credentials: map[string]any{
			"access_token": makeJWT(now.Add(2 * time.Hour).Unix()),
		},
	}
	require.Equal(t, "forced", codexRefreshReasonForAccount(freshAcct, now))

	oldRefreshAcct := &Account{
		Platform: PlatformOpenAI,
		Type:     AccountTypeOAuth,
		Credentials: map[string]any{
			"access_token": "opaque-token",
			"last_refresh": now.Add(-9 * 24 * time.Hour).Format(time.RFC3339),
		},
	}
	require.Equal(t, "scheduled", codexRefreshReasonForAccount(oldRefreshAcct, now))

	// Verify WS create payload lowers top-level instructions into input[0] developer message.
	gw := &OpenAIGatewayService{}
	oauthAcct := &Account{ID: 20, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	wsPayload := gw.buildOpenAIWSCreatePayload(map[string]any{
		"model":        "gpt-5.5",
		"instructions": "You are a helpful assistant.",
		"input": []any{
			map[string]any{"type": "message", "role": "user", "content": "hi"},
		},
	}, oauthAcct)
	_, hasTopInstructions := wsPayload["instructions"]
	require.False(t, hasTopInstructions, "WS payload must lower top-level instructions into input[0]")
	inputSlice, ok := wsPayload["input"].([]any)
	require.True(t, ok)
	require.Len(t, inputSlice, 2)
	rawFirst, ok := inputSlice[0].(json.RawMessage)
	require.True(t, ok)
	require.Contains(t, string(rawFirst), `"model.base_instructions"`)
	require.Contains(t, string(rawFirst), `"role":"developer"`)

	// Verify WS headers keep Codex optional headers and never downgrade OAuth to V1 beta.
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(nil))
	c.Request.Header.Set("x-openai-subagent", "review")
	c.Request.Header.Set("x-codex-parent-thread-id", "0195a000-0000-7000-8000-000000000001")
	c.Request.Header.Set("Accept-Language", "zh-CN")
	oauthAcct.Credentials = map[string]any{"chatgpt_account_id": "acct_ws_1"}

	headers, _, err := gw.buildOpenAIWSHeaders(
		context.Background(),
		c,
		oauthAcct,
		"tok",
		OpenAIWSProtocolDecision{Transport: OpenAIUpstreamTransportResponsesWebsocket},
		true,
		"ts_token_1",
		"",
		"pk_1",
		"gpt-5.5",
		"",
	)
	require.NoError(t, err)
	require.Equal(t, openAIWSBetaV2Value, headers.Get("OpenAI-Beta"), "Codex OAuth lane must never downgrade to WS v1 beta")
	require.Equal(t, "review", headers.Get("x-openai-subagent"))
	require.NotEmpty(t, headers.Get("x-codex-parent-thread-id"))
	require.Empty(t, headers.Get("Accept-Language"))
}

func TestForwardOpenAIWSV2_CodexOAuthRelocatesTurnStateAndLaneMetadata(t *testing.T) {
	gin.SetMode(gin.TestMode)

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	c.Request.Header.Set("User-Agent", "codex-tui/0.166.0 (Ubuntu 26.4.0; x86_64) xterm-256color (codex-tui; 0.166.0)")
	c.Request.Header.Set("originator", "codex-tui")
	c.Request.Header.Set(openAIWSTurnStateHeader, "ts_wire_state_1")

	cfg := &config.Config{}
	cfg.Gateway.OpenAIWS.Enabled = true
	cfg.Gateway.OpenAIWS.OAuthEnabled = true
	cfg.Gateway.OpenAIWS.ResponsesWebsocketsV2 = true
	cfg.Gateway.OpenAIWS.ExactFidelityEnabled = true
	cfg.Gateway.OpenAIWS.MaxConnsPerAccount = 1
	cfg.Gateway.OpenAIWS.MaxIdlePerAccount = 1
	cfg.Gateway.OpenAIWS.QueueLimitPerConn = 8
	cfg.Gateway.OpenAIWS.DialTimeoutSeconds = 3
	cfg.Gateway.OpenAIWS.ReadTimeoutSeconds = 5
	cfg.Gateway.OpenAIWS.WriteTimeoutSeconds = 3

	captureConn := &openAIWSCaptureConn{
		events: [][]byte{
			[]byte(`{"type":"response.completed","response":{"id":"resp_ws_codex_1","model":"gpt-5.5","status":"completed","usage":{"input_tokens":1,"output_tokens":1}}}`),
		},
	}
	captureDialer := &openAIWSCaptureDialer{conn: captureConn}
	pool := newOpenAIWSConnPool(cfg)
	pool.setClientDialerForTest(captureDialer)

	svc := &OpenAIGatewayService{
		cfg:              cfg,
		httpUpstream:     &httpUpstreamRecorder{},
		cache:            &stubGatewayCache{},
		openaiWSResolver: NewOpenAIWSProtocolResolver(cfg),
		toolCorrector:    NewCodexToolCorrector(),
		openaiWSPool:     pool,
	}
	account := &Account{
		ID:          7001,
		Name:        "codex-oauth-ws",
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Status:      StatusActive,
		Schedulable: true,
		Concurrency: 1,
		Credentials: map[string]any{
			"access_token":       "ws-oauth-token",
			"chatgpt_account_id": "acct_ws_codex",
		},
		Extra: map[string]any{
			"responses_websockets_v2_enabled": true,
			"codex_fingerprint_mode":          "full",
			"codex_fingerprint_seed":          "22222222-3333-4444-8555-666666666666",
		},
	}

	rawBody := []byte(`{"model":"gpt-5.5","stream":true,"instructions":"Be concise.","input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}]}`)
	var reqBody map[string]any
	require.NoError(t, json.Unmarshal(rawBody, &reqBody))

	res, err := svc.forwardOpenAIWSV2(
		context.Background(),
		c,
		account,
		reqBody,
		rawBody,
		"",
		"",
		"ws-oauth-token",
		OpenAIWSProtocolDecision{Transport: OpenAIUpstreamTransportResponsesWebsocketV2},
		true,
		true,
		"gpt-5.5",
		"gpt-5.5",
		time.Now(),
		1,
		"",
		nil,
	)
	require.NoError(t, err)
	require.NotNil(t, res)

	// Handshake headers must NOT carry x-codex-turn-state (relocated to frame client_metadata).
	require.Empty(t, captureDialer.lastHeaders.Get(openAIWSTurnStateHeader), "x-codex-turn-state must be relocated off WS handshake headers")
	require.Equal(t, openAIWSBetaV2Value, captureDialer.lastHeaders.Get("OpenAI-Beta"))
	require.Empty(t, captureDialer.lastHeaders.Get("session_id"))

	// Outgoing WS create frame must carry relocated x-codex-turn-state, ws stream start ms,
	// prompt_cache_key, and lowered instructions (no top-level instructions).
	_, hasInstructions := captureConn.lastWrite["instructions"]
	require.False(t, hasInstructions, "WS create frame must not have top-level instructions")
	require.NotEmpty(t, captureConn.lastWrite["prompt_cache_key"])

	cm, ok := captureConn.lastWrite["client_metadata"].(map[string]any)
	require.True(t, ok, "WS create frame must carry client_metadata")
	require.Equal(t, "ts_wire_state_1", cm[openAIWSTurnStateHeader])
	require.NotEmpty(t, cm["x-codex-ws-stream-request-start-ms"])
	require.NotEmpty(t, cm["x-codex-installation-id"])
}

func TestCodexTurnStatePayloadGuardAndWSNativeRelocation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc := &OpenAIGatewayService{cfg: &config.Config{}}

	accountA := &Account{
		ID:       8101,
		Platform: PlatformOpenAI,
		Type:     AccountTypeOAuth,
		Credentials: map[string]any{
			"chatgpt_account_id": "acct_turn_a",
			"chatgpt_user_id":    "user_turn_a",
		},
	}
	accountB := &Account{
		ID:       8102,
		Platform: PlatformOpenAI,
		Type:     AccountTypeOAuth,
		Credentials: map[string]any{
			"chatgpt_account_id": "acct_turn_b",
			"chatgpt_user_id":    "user_turn_b",
		},
	}

	makeCtx := func() *gin.Context {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
		c.Request.Header.Set("session-id", "0195a000-0000-7000-8000-000000008101")
		c.Request.Header.Set("User-Agent", "codex-tui/0.166.0 (Ubuntu 26.4.0; x86_64) xterm-256color (codex-tui; 0.166.0)")
		c.Request.Header.Set("originator", "codex-tui")
		return c
	}

	// Record provenance: "ts_from_a" was minted by accountA.
	ctxA := makeCtx()
	svc.noteOpenAICodexTurnStateProvenance(ctxA, accountA, "ts_from_a")

	// 1. WS native turn-state helper: injects for same account, strips when switched to accountB,
	//    and preserves an explicitly empty turn-state value.
	baseFrame := []byte(`{"type":"response.create","model":"gpt-5.5","input":[{"type":"message","role":"user","content":"hi"}]}`)
	sameOut, err := svc.applyOpenAIWSNativeTurnStateForAccount(makeCtx(), accountA, baseFrame, "ts_from_a")
	require.NoError(t, err)
	require.Equal(t, "ts_from_a", gjson.GetBytes(sameOut, "client_metadata."+openAIWSTurnStateHeader).String())

	crossOut, err := svc.applyOpenAIWSNativeTurnStateForAccount(makeCtx(), accountB, sameOut, "ts_from_a")
	require.NoError(t, err)
	require.False(t, gjson.GetBytes(crossOut, "client_metadata."+openAIWSTurnStateHeader).Exists(), "cross-account client_metadata turn-state must be stripped")

	explicitEmptyFrame := []byte(`{"type":"response.create","client_metadata":{"x-codex-turn-state":""}}`)
	preservedEmpty, err := svc.applyOpenAIWSNativeTurnStateForAccount(makeCtx(), accountA, explicitEmptyFrame, "ts_from_a")
	require.NoError(t, err)
	require.True(t, gjson.GetBytes(preservedEmpty, "client_metadata."+openAIWSTurnStateHeader).Exists())
	require.Empty(t, gjson.GetBytes(preservedEmpty, "client_metadata."+openAIWSTurnStateHeader).String())

	// 2. HTTP forward (buildUpstreamRequest) strips cross-account client_metadata turn-state.
	bodyWithState := []byte(`{"model":"gpt-5.5","stream":true,"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}],"client_metadata":{"x-codex-turn-state":"ts_from_a"}}`)
	reqB, err := svc.buildUpstreamRequest(context.Background(), makeCtx(), accountB, bodyWithState, "tok-b", false, "sess-b", true)
	require.NoError(t, err)
	gotBodyB, err := io.ReadAll(reqB.Body)
	require.NoError(t, err)
	require.False(t, gjson.GetBytes(gotBodyB, "client_metadata."+openAIWSTurnStateHeader).Exists(), "HTTP forward must strip cross-account client_metadata turn-state")

	reqA, err := svc.buildUpstreamRequest(context.Background(), makeCtx(), accountA, bodyWithState, "tok-a", false, "sess-a", true)
	require.NoError(t, err)
	gotBodyA, err := io.ReadAll(reqA.Body)
	require.NoError(t, err)
	require.Equal(t, "ts_from_a", gjson.GetBytes(gotBodyA, "client_metadata."+openAIWSTurnStateHeader).String(), "HTTP forward must keep same-account client_metadata turn-state")

	// 3. HTTP passthrough (buildUpstreamRequestOpenAIPassthrough) strips cross-account client_metadata turn-state.
	ptReqB, err := svc.buildUpstreamRequestOpenAIPassthrough(context.Background(), makeCtx(), accountB, bodyWithState, "tok-b")
	require.NoError(t, err)
	gotPTBodyB, err := io.ReadAll(ptReqB.Body)
	require.NoError(t, err)
	require.False(t, gjson.GetBytes(gotPTBodyB, "client_metadata."+openAIWSTurnStateHeader).Exists(), "HTTP passthrough must strip cross-account client_metadata turn-state")
}
