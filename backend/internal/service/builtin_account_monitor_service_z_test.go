package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/builtinmonitor"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
	"github.com/stretchr/testify/require"
)

func TestBuiltinAccountMonitorHandlerAndLifecycleSync(t *testing.T) {
	repo := &stubMonitorRepo{states: map[int64]AccountMonitorAccountState{}}
	lcRepo := newStubAccountLifecycleRepo()
	lcSvc := NewAccountLifecycleService(lcRepo, nil)
	lcSvc.Start()
	defer lcSvc.Stop()

	svc := NewBuiltinAccountMonitorService(repo, nil, lcSvc, nil, nil, nil, &config.Config{})

	// 1. Static UI HTML is served at /account-monitor/ with SAMEORIGIN framing allowed,
	//    and legacy plugin-only tabs (fingerprint / context503 / diag) are hidden.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/account-monitor/", nil)
	svc.Handler().ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "SAMEORIGIN", rec.Header().Get("X-Frame-Options"))
	require.Contains(t, rec.Body.String(), "账号检测")
	require.Contains(t, rec.Body.String(), `id="tab-fingerprint"`)
	require.Contains(t, rec.Body.String(), `data-tab="fingerprint" hidden`)
	require.Contains(t, rec.Body.String(), `data-tab="context503" hidden`)

	// 1b. Auto-dispatch config validates cleanly WITHOUT requiring manual admin_key.
	vResp, err := svc.engine.ValidateConfig(context.Background(), &pluginv1.ValidateConfigRequest{
		ConfigJson: []byte(`{"dispatch":{"enabled":true,"mode":"status","admin_key":"","stop_codes":[401,403]}}`),
	})
	require.NoError(t, err)
	require.True(t, vResp.GetValid(), "expected zero-key auto-dispatch config to be valid, got: %s", vResp.GetMessage())

	// 2. Built-in standalone.js and defaults.js are served cleanly.
	recJS := httptest.NewRecorder()
	svc.Handler().ServeHTTP(recJS, httptest.NewRequest(http.MethodGet, "/account-monitor/assets/standalone.js", nil))
	require.Equal(t, http.StatusOK, recJS.Code)
	require.Contains(t, recJS.Body.String(), `"/config"`)
	require.Contains(t, recJS.Body.String(), `"/status"`)

	recDef := httptest.NewRecorder()
	svc.Handler().ServeHTTP(recDef, httptest.NewRequest(http.MethodGet, "/account-monitor/assets/defaults.js", nil))
	require.Equal(t, http.StatusOK, recDef.Code)
	require.Contains(t, recDef.Body.String(), "window.MONITOR_DEFAULTS")

	// 3. Round recorded syncs into account_monitor_runs, account_monitor_account_state, and lifecycle events.
	now := time.Now().UTC().Truncate(time.Second)
	svc.handleRoundRecorded(101, builtinmonitor.SyncRound{
		At:     now,
		Result: MonitorRoundDegraded,
		Source: "schedule",
	}, []builtinmonitor.Result{
		{At: now, Status: "wrong", Model: "gpt-5.4", HTTPStatus: 200, DurationMS: 650, Answer: "False"},
	}, "gpt-5.4")

	require.Len(t, repo.runs, 1)
	require.Equal(t, int64(101), repo.runs[0].AccountID)
	require.Equal(t, MonitorRoundDegraded, repo.runs[0].RoundResult)
	require.Equal(t, AccountMonitorStatusDegraded, repo.states[101].MonitorStatus)

	require.Eventually(t, func() bool {
		evs, _, _ := lcRepo.ListEvents(context.Background(), 101, LifecycleEventDegradationChanged, 1, 10)
		return len(evs) == 1
	}, 2*time.Second, 20*time.Millisecond)
}

type apiKeyProbeStubRepo struct {
	AccountRepository
	accounts map[int64]*Account
}

func (r *apiKeyProbeStubRepo) GetByID(_ context.Context, id int64) (*Account, error) {
	return r.accounts[id], nil
}

type apiKeyProbeCaptureUpstream struct {
	lastReq   *http.Request
	lastBody  []byte
	lastProxy string
}

func (u *apiKeyProbeCaptureUpstream) Do(req *http.Request, proxyURL string, _ int64, _ int) (*http.Response, error) {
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

func (u *apiKeyProbeCaptureUpstream) DoWithTLS(req *http.Request, proxyURL string, accountID int64, accountConcurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(req, proxyURL, accountID, accountConcurrency)
}

func TestBuiltinAccountMonitorNativeAPIKeyProbe(t *testing.T) {
	proxyID := int64(11)
	responsesAcc := &Account{
		ID:       219,
		Name:     "000 https://ztoken.app",
		Platform: PlatformOpenAI,
		Type:     AccountTypeAPIKey,
		Status:   StatusActive,
		ProxyID:  &proxyID,
		Proxy:    &Proxy{ID: proxyID, Protocol: "http", Host: "proxy.local", Port: 7890, Status: StatusActive},
		Credentials: map[string]any{
			"api_key":  "sk-ztoken-probe-secret",
			"base_url": "https://ztoken.app",
			"model_mapping": map[string]any{
				"gpt-6.3-astra": "gpt-5.3-codex",
			},
		},
	}
	ccOnlyAcc := &Account{
		ID:       220,
		Name:     "cc-only-apikey",
		Platform: PlatformOpenAI,
		Type:     AccountTypeAPIKey,
		Status:   StatusActive,
		Credentials: map[string]any{
			"api_key":  "sk-cc-only",
			"base_url": "https://cc-only.example.com",
		},
		Extra: map[string]any{
			openai_compat.ExtraKeyResponsesSupported: false,
		},
	}

	upstream := &apiKeyProbeCaptureUpstream{}
	repo := &apiKeyProbeStubRepo{accounts: map[int64]*Account{
		responsesAcc.ID: responsesAcc,
		ccOnlyAcc.ID:    ccOnlyAcc,
	}}
	svc := &BuiltinAccountMonitorService{
		accountRepo:  repo,
		httpUpstream: upstream,
		cfg:          &config.Config{},
	}

	resp, err := svc.doNativeAPIKeyProbe(
		context.Background(),
		responsesAcc.ID,
		"gpt-6.3-astra",
		"xhigh",
		"Answer the user's test question. Follow the requested answer format exactly.",
		"tibo探针真实题目",
	)
	require.NoError(t, err)
	require.NotNil(t, resp)
	_ = resp.Body.Close()

	require.NotNil(t, upstream.lastReq)
	require.Equal(t, "https://ztoken.app/v1/responses", upstream.lastReq.URL.String())
	require.Equal(t, "http://proxy.local:7890", upstream.lastProxy)
	require.Equal(t, "Bearer sk-ztoken-probe-secret", upstream.lastReq.Header.Get("Authorization"))
	require.Equal(t, "responses=experimental", upstream.lastReq.Header.Get("OpenAI-Beta"))
	require.Empty(t, upstream.lastReq.Header.Get("originator"), "must not forge Codex CLI originator for upstream sub2api relay")
	require.Empty(t, upstream.lastReq.Header.Get("user-agent"), "must not forge Codex CLI user-agent for upstream sub2api relay")

	var body map[string]any
	require.NoError(t, json.Unmarshal(upstream.lastBody, &body))
	require.Equal(t, "gpt-5.3-codex", body["model"])
	require.Equal(t, true, body["stream"])
	require.Equal(t, false, body["store"])
	require.Equal(t, "Answer the user's test question. Follow the requested answer format exactly.", body["instructions"])
	reasoning, ok := body["reasoning"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "xhigh", reasoning["effort"])
	inputs, ok := body["input"].([]any)
	require.True(t, ok)
	require.Len(t, inputs, 1)
	msg := inputs[0].(map[string]any)
	content := msg["content"].([]any)[0].(map[string]any)
	require.Equal(t, "tibo探针真实题目", content["text"])

	// Chat Completions-only account falls back cleanly to /admin/accounts/:id/test.
	_, fallbackErr := svc.doNativeAPIKeyProbe(context.Background(), ccOnlyAcc.ID, "gpt-5.4", "high", "instr", "prompt")
	require.ErrorIs(t, fallbackErr, builtinmonitor.ErrFallbackAdminAccountTest)
}

func TestCreateOpenAITestPayloadWithPrompt(t *testing.T) {
	defaultPayload := createOpenAITestPayload("gpt-5.3-codex", false)
	defaultInput := defaultPayload["input"].([]map[string]any)[0]["content"].([]map[string]any)[0]["text"]
	require.Equal(t, "hi", defaultInput)
	require.Equal(t, openai.DefaultInstructions, defaultPayload["instructions"])

	customAPIKeyPayload := createOpenAITestPayloadWithPrompt("gpt-5.3-codex", false, "custom-probe-question")
	customInput := customAPIKeyPayload["input"].([]map[string]any)[0]["content"].([]map[string]any)[0]["text"]
	require.Equal(t, "custom-probe-question", customInput)
	require.NotEqual(t, openai.DefaultInstructions, customAPIKeyPayload["instructions"])

	customOAuthPayload := createOpenAITestPayloadWithPrompt("gpt-5.3-codex", true, "oauth-question")
	require.Equal(t, false, customOAuthPayload["store"])
	require.Equal(t, "oauth-question", customOAuthPayload["input"].([]map[string]any)[0]["content"].([]map[string]any)[0]["text"])
}
