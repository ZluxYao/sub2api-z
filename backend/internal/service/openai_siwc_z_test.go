package service

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type stubSIWCOAuthClient struct {
	exchangeCalls int
	refreshCalls  int
	exchangeToken *openai.TokenResponse
	exchangeID    *openai.SIWCIdentity
	refreshToken  *openai.TokenResponse
	refreshID     *openai.SIWCIdentity
	lastClientID  string
	lastNonce     string
}

func (s *stubSIWCOAuthClient) ExchangeCode(ctx context.Context, code, codeVerifier, redirectURI, proxyURL, clientID string) (*openai.TokenResponse, error) {
	return nil, nil
}
func (s *stubSIWCOAuthClient) RefreshToken(ctx context.Context, refreshToken, proxyURL string) (*openai.TokenResponse, error) {
	return nil, nil
}
func (s *stubSIWCOAuthClient) RefreshTokenWithClientID(ctx context.Context, refreshToken, proxyURL, clientID string) (*openai.TokenResponse, error) {
	return nil, nil
}
func (s *stubSIWCOAuthClient) ExchangeSIWCCode(ctx context.Context, code, codeVerifier, redirectURI, proxyURL, clientID, expectedNonce string) (*openai.TokenResponse, *openai.SIWCIdentity, error) {
	s.exchangeCalls++
	s.lastClientID = clientID
	s.lastNonce = expectedNonce
	return s.exchangeToken, s.exchangeID, nil
}
func (s *stubSIWCOAuthClient) RefreshSIWCToken(ctx context.Context, refreshToken, proxyURL, clientID string) (*openai.TokenResponse, *openai.SIWCIdentity, error) {
	s.refreshCalls++
	s.lastClientID = clientID
	return s.refreshToken, s.refreshID, nil
}

func newTestSIWCAccount() *Account {
	return &Account{
		ID:          7001,
		Name:        "siwc-test-account",
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Concurrency: 2,
		Credentials: map[string]any{
			"auth_mode":     OpenAIAuthModeSIWC,
			"access_token":  "siwc-at-token",
			"refresh_token": "siwc-rt-token",
			"client_id":     "oaiapp_issued_7001",
			"device_id":     "11111111-2222-4333-8444-555555555555",
			"scope":         openai.SIWCScope,
			"siwc_subject":  "sub-7001",
			"email":         "siwc@example.com",
			"expires_at":    time.Now().Add(30 * time.Minute).Format(time.RFC3339),
		},
	}
}

func TestSIWCAccountPredicatesIsolateFromCodexProtocol(t *testing.T) {
	siwcAcc := newTestSIWCAccount()
	require.True(t, siwcAcc.IsOpenAISIWC())
	require.True(t, siwcAcc.IsOpenAIOAuth())
	require.True(t, siwcAcc.IsOpenAIOAuthLike())
	require.False(t, siwcAcc.UsesOpenAICodexProtocol())
	require.False(t, isCodexOAuthAccount(siwcAcc))
	require.False(t, codexBusinessHTTPAccount(siwcAcc))

	codexAcc := &Account{
		ID:       7002,
		Platform: PlatformOpenAI,
		Type:     AccountTypeOAuth,
		Credentials: map[string]any{
			"access_token": "codex-at",
		},
	}
	require.False(t, codexAcc.IsOpenAISIWC())
	require.True(t, codexAcc.UsesOpenAICodexProtocol())
	require.True(t, isCodexOAuthAccount(codexAcc))
}

func TestSIWCOAuthFlow_AtomicConsumeAndRefreshDeferAndSubjectPinning(t *testing.T) {
	stub := &stubSIWCOAuthClient{
		exchangeToken: &openai.TokenResponse{
			AccessToken:       "siwc-at-1",
			RefreshToken:      "siwc-rt-1",
			IDToken:           "signed-id-token",
			TokenType:         "Bearer",
			ExpiresIn:         3600,
			Scope:             openai.SIWCScope,
			EarliestRefreshAt: time.Now().Add(20 * time.Minute).Unix(),
		},
		exchangeID: &openai.SIWCIdentity{
			Email: "siwc@example.com",
		},
	}
	stub.exchangeID.Subject = "sub-7001"

	svc := NewOpenAIOAuthService(nil, stub)
	defer svc.Stop()

	authRes, err := svc.GenerateAuthURLWithFlow(context.Background(), nil, "", PlatformOpenAI, OpenAIAuthFlowSIWC, nil)
	require.NoError(t, err)
	parsedURL, err := url.Parse(authRes.AuthURL)
	require.NoError(t, err)
	state := parsedURL.Query().Get("state")
	require.NotEmpty(t, state)
	require.Equal(t, openai.SIWCDynamicClientID, parsedURL.Query().Get("client_id"))

	// Bare code without issued client_id must be rejected without consuming session
	_, err = svc.ExchangeCode(context.Background(), &OpenAIExchangeCodeInput{
		SessionID: authRes.SessionID,
		Code:      "bare-code-only",
		State:     state,
	})
	require.Error(t, err)

	// Full callback URL succeeds
	callbackURL := "http://127.0.0.1:1455/auth/callback?code=auth-code-ok&state=" + state + "&client_id=oaiapp_issued_7001"
	tokenInfo, err := svc.ExchangeCode(context.Background(), &OpenAIExchangeCodeInput{
		SessionID: authRes.SessionID,
		Code:      callbackURL,
	})
	require.NoError(t, err)
	require.Equal(t, 1, stub.exchangeCalls)
	require.Equal(t, "oaiapp_issued_7001", stub.lastClientID)
	require.Equal(t, OpenAIAuthModeSIWC, tokenInfo.AuthMode)
	require.Equal(t, "sub-7001", tokenInfo.SIWCSubject)
	require.Greater(t, tokenInfo.EarliestRefreshAt, int64(0))

	// Replay must fail (session atomically consumed before exchange)
	_, err = svc.ExchangeCode(context.Background(), &OpenAIExchangeCodeInput{
		SessionID: authRes.SessionID,
		Code:      callbackURL,
	})
	require.Error(t, err)

	// BuildAccountCredentials persists all SIWC metadata
	creds := svc.BuildAccountCredentials(tokenInfo)
	require.Equal(t, OpenAIAuthModeSIWC, creds["auth_mode"])
	require.Equal(t, "oaiapp_issued_7001", creds["client_id"])
	require.Equal(t, "sub-7001", creds["siwc_subject"])
	require.NotEmpty(t, creds["device_id"])
	require.NotEmpty(t, creds["earliest_refresh_at"])

	// Refresh deferred when earliest_refresh_at is in the future and AT is unexpired
	acc := newTestSIWCAccount()
	acc.Credentials["earliest_refresh_at"] = strconv.FormatInt(time.Now().Add(15*time.Minute).Unix(), 10)
	refresher := NewOpenAITokenRefresher(svc, nil)
	require.False(t, refresher.NeedsRefresh(acc, 60*time.Minute))

	deferredInfo, err := svc.RefreshAccountToken(context.Background(), acc)
	require.NoError(t, err)
	require.Equal(t, 0, stub.refreshCalls)
	require.Equal(t, "siwc-at-token", deferredInfo.AccessToken)

	// Once earliest_refresh_at passed, refresh runs and pins subject
	acc.Credentials["earliest_refresh_at"] = strconv.FormatInt(time.Now().Add(-1*time.Minute).Unix(), 10)
	stub.refreshToken = &openai.TokenResponse{
		AccessToken:  "siwc-at-2",
		RefreshToken: "siwc-rt-2",
		IDToken:      "new-id-token",
		ExpiresIn:    3600,
		Scope:        openai.SIWCScope,
	}
	stub.refreshID = &openai.SIWCIdentity{Email: "siwc@example.com"}
	stub.refreshID.Subject = "different-subject"
	_, err = svc.RefreshAccountToken(context.Background(), acc)
	require.Error(t, err)
	require.Contains(t, err.Error(), "does not match")

	stub.refreshID.Subject = "sub-7001"
	refreshedInfo, err := svc.RefreshAccountToken(context.Background(), acc)
	require.NoError(t, err)
	require.Equal(t, "siwc-at-2", refreshedInfo.AccessToken)
	require.Equal(t, "siwc-rt-2", refreshedInfo.RefreshToken)
}

func TestSIWCBodyNormalizationHTTPAndWS(t *testing.T) {
	raw := []byte(`{
		"model": "gpt-5.4",
		"stream": false,
		"store": true,
		"temperature": 0.7,
		"top_p": 0.9,
		"max_output_tokens": 1024,
		"previous_response_id": "resp_prev_1",
		"metadata": {"k":"v"},
		"user": "u-1",
		"stream_id": "s-1",
		"reasoning_effort": "high",
		"instructions": "   ",
		"input": [
			{"type":"message","role":"system","content":"sys"},
			{"type":"configuration_update","reasoning":{"effort":"xhigh"}},
			{"type":"message","role":"user","content":"hello"}
		],
		"tools": [
			{"type":"function","name":"get_weather"},
			{"type":"namespace","name":"crm","tools":[{"type":"function","name":"lookup"}]},
			{"type":"web_search"}
		]
	}`)

	// HTTP: strips previous_response_id + unsupported fields, forces stream=true & store=false,
	// turns system->developer, hoists reasoning effort, keeps flat function tools intact and backfills missing descriptions.
	httpBody, err := normalizeOpenAISIWCBody(raw, false)
	require.NoError(t, err)
	require.True(t, gjson.GetBytes(httpBody, "stream").Bool())
	require.False(t, gjson.GetBytes(httpBody, "store").Bool())
	require.False(t, gjson.GetBytes(httpBody, "previous_response_id").Exists())
	require.False(t, gjson.GetBytes(httpBody, "temperature").Exists())
	require.False(t, gjson.GetBytes(httpBody, "top_p").Exists())
	require.False(t, gjson.GetBytes(httpBody, "max_output_tokens").Exists())
	require.False(t, gjson.GetBytes(httpBody, "metadata").Exists())
	require.False(t, gjson.GetBytes(httpBody, "instructions").Exists())
	require.Equal(t, "xhigh", gjson.GetBytes(httpBody, "reasoning.effort").String())
	require.Equal(t, 2, len(gjson.GetBytes(httpBody, "input").Array()))
	require.Equal(t, "developer", gjson.GetBytes(httpBody, "input.0.role").String())
	require.Equal(t, "function", gjson.GetBytes(httpBody, "tools.0.type").String())
	require.Equal(t, "get_weather", gjson.GetBytes(httpBody, "tools.0.name").String())
	require.Equal(t, "get_weather", gjson.GetBytes(httpBody, "tools.0.description").String())
	require.Equal(t, "namespace", gjson.GetBytes(httpBody, "tools.1.type").String())
	require.Equal(t, "crm", gjson.GetBytes(httpBody, "tools.1.name").String())
	require.NotEmpty(t, gjson.GetBytes(httpBody, "tools.1.description").String())
	require.Equal(t, "lookup", gjson.GetBytes(httpBody, "tools.1.tools.0.description").String())
	require.Equal(t, "web_search", gjson.GetBytes(httpBody, "tools.2.type").String())

	// WS: preserves previous_response_id for Prompt Cache, removes stream/stream_id, sets store=false.
	wsBody, err := normalizeOpenAISIWCBody(raw, true)
	require.NoError(t, err)
	require.Equal(t, "resp_prev_1", gjson.GetBytes(wsBody, "previous_response_id").String())
	require.False(t, gjson.GetBytes(wsBody, "stream").Exists())
	require.False(t, gjson.GetBytes(wsBody, "stream_id").Exists())
	require.False(t, gjson.GetBytes(wsBody, "store").Bool())

	// Unsupported hosted tool is rejected locally
	badTool := []byte(`{"model":"gpt-5.4","input":"hi","tools":[{"type":"code_interpreter"}]}`)
	_, err = normalizeOpenAISIWCBody(badTool, false)
	require.Error(t, err)
}

func TestSIWCGatewayHTTPAndWSBoundariesAndEligibility(t *testing.T) {
	gin.SetMode(gin.TestMode)
	acc := newTestSIWCAccount()
	gw := &OpenAIGatewayService{}

	// HTTP request routing + strict whitelist headers
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader([]byte(`{"model":"gpt-5.4","input":"hi"}`)))
	c.Request.Header.Set("ChatGPT-Account-Id", "leak-acct")
	c.Request.Header.Set("Originator", "codex_cli_rs")
	c.Request.Header.Set("Cookie", "secret=1")
	c.Request.Header.Set("X-Codex-Turn-State", "leak-state")
	c.Request.Header.Set("Session-Id", "sess-123")

	req, err := gw.buildUpstreamRequest(context.Background(), c, acc, []byte(`{"model":"gpt-5.4","input":"hi","temperature":0.5}`), "siwc-at-token", true, "pk", true)
	require.NoError(t, err)
	require.Equal(t, openai.SIWCResponsesURL, req.URL.String())
	require.Empty(t, req.Host)
	require.Equal(t, "Bearer siwc-at-token", req.Header.Get("Authorization"))
	require.Equal(t, "text/event-stream", req.Header.Get("Accept"))
	require.Contains(t, req.Header.Get("User-Agent"), "OpenClaw (")
	require.NotEmpty(t, req.Header.Get("X-Client-Request-Id"))
	require.NotEmpty(t, req.Header.Get("session_id"))
	require.Empty(t, req.Header.Get("ChatGPT-Account-Id"))
	require.Empty(t, req.Header.Get("Originator"))
	require.Empty(t, req.Header.Get("Cookie"))
	require.Empty(t, req.Header.Get("X-Codex-Turn-State"))
	require.Empty(t, req.Header.Get("OpenAI-Beta"))

	// Compact subpath is rejected for SIWC
	cCompact, _ := gin.CreateTestContext(httptest.NewRecorder())
	cCompact.Request = httptest.NewRequest(http.MethodPost, "/v1/responses/compact", nil)
	_, err = gw.buildUpstreamRequest(context.Background(), cCompact, acc, []byte(`{"model":"gpt-5.4","input":"hi"}`), "siwc-at-token", false, "", false)
	require.Error(t, err)

	// WS URL + whitelist headers + store disabled + internal event filtering
	wsURL, err := gw.buildOpenAIResponsesWSURL(acc)
	require.NoError(t, err)
	require.Equal(t, "wss://api.openai.com/v1/responses", wsURL)
	require.True(t, gw.isOpenAIWSStoreDisabledInRequest(map[string]any{"store": true}, acc))

	wsHeaders, _, err := gw.buildOpenAIWSHeaders(context.Background(), c, acc, "siwc-at-token", OpenAIWSProtocolDecision{}, true, "ts", "tm", "pk", "gpt-5.4", "")
	require.NoError(t, err)
	require.Equal(t, "Bearer siwc-at-token", wsHeaders.Get("Authorization"))
	require.Empty(t, wsHeaders.Get("Originator"))
	require.Empty(t, wsHeaders.Get("ChatGPT-Account-Id"))
	require.Empty(t, wsHeaders.Get("OpenAI-Beta"))

	wsPayload := gw.buildOpenAIWSCreatePayload(map[string]any{
		"model":                "gpt-5.4",
		"stream":               true,
		"stream_id":            "bad",
		"background":           true,
		"previous_response_id": "resp_1",
		"input":                "hi",
	}, acc)
	require.Equal(t, "response.create", wsPayload["type"])
	require.Equal(t, "resp_1", wsPayload["previous_response_id"])
	require.Equal(t, false, wsPayload["store"])
	_, hasStream := wsPayload["stream"]
	_, hasStreamID := wsPayload["stream_id"]
	require.False(t, hasStream)
	require.False(t, hasStreamID)

	require.True(t, isOpenAISIWCInternalWSEvent("response.metadata"))
	require.True(t, isOpenAISIWCInternalWSEvent("codex.response.metadata"))
	require.True(t, isOpenAISIWCInternalWSEvent("responsesapi.websocket_timing"))
	require.False(t, isOpenAISIWCInternalWSEvent("response.output_text.delta"))

	// Recover empty WS response.output from response.output_item.done
	doneItems := newResponsesStreamOutputItems()
	doneItems.Observe([]byte(`{"type":"response.output_item.done","output_index":0,"item":{"id":"msg_1","type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}}`))
	recovered := recoverEmptyWSResponseOutput([]byte(`{"id":"resp_1","status":"completed","output":[]}`), doneItems)
	require.Equal(t, "msg_1", gjson.GetBytes(recovered, "output.0.id").String())

	// Terminal eligibility 403 detection
	require.True(t, isOpenAISIWCEligibilityRejection(acc, http.StatusForbidden, []byte(`{"error":{"code":"subscription_sharing_user_not_eligible","message":"private"}}`)))
	require.True(t, isOpenAISIWCEligibilityRejection(acc, http.StatusBadGateway, []byte(`{"error":{"upstream_error":{"code":"subscription_sharing_user_not_eligible"}}}`)))
	require.True(t, isOpenAISIWCEligibilityRejection(acc, http.StatusForbidden, []byte(`{"error":{"message":"User is not eligible for subscription sharing."}}`)))
	require.False(t, isOpenAISIWCEligibilityRejection(acc, http.StatusForbidden, []byte(`<html>Cloudflare</html>`)))
	require.False(t, isOpenAISIWCEligibilityRejection(acc, http.StatusBadRequest, []byte(`{"error":{"code":"subscription_sharing_user_not_eligible"}}`)))

	rec := httptest.NewRecorder()
	cErr, _ := gin.CreateTestContext(rec)
	cErr.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	err = writeOpenAISIWCEligibilityRejection(cErr, acc, &http.Response{StatusCode: http.StatusForbidden, Header: http.Header{"X-Request-Id": {"req-1"}}})
	require.ErrorContains(t, err, siwcNotEligibleCode)
	require.Equal(t, http.StatusBadGateway, rec.Code)
	var bodyObj map[string]map[string]string
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &bodyObj))
	require.Equal(t, siwcNotEligibleCode, bodyObj["error"]["code"])
}

func TestOpenAIDualAuthCredentialSeparationAndMigration(t *testing.T) {
	oaExp := time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)
	siwcExp := time.Now().Add(6 * time.Hour).UTC().Format(time.RFC3339)

	// 1) Start from standard OA account, bind SIWC (activate=true) -> dual auth with SIWC active.
	existingOA := map[string]any{
		"access_token":            "oa-at-1",
		"refresh_token":           "oa-rt-1",
		"id_token":                "oa-id-1",
		"expires_at":              oaExp,
		"client_id":               openai.ClientID,
		"chatgpt_account_id":      "acct-oa-1",
		"plan_type":               "pro",
		"subscription_expires_at": "2027-01-01T00:00:00Z",
	}
	incomingSIWC := map[string]any{
		"access_token":        "siwc-at-1",
		"refresh_token":       "siwc-rt-1",
		"id_token":            "siwc-id-1",
		"expires_at":          siwcExp,
		"client_id":           "app_siwc_1",
		"device_id":           "dev-siwc-1",
		"scope":               openai.SIWCScope,
		"siwc_subject":        "user-sub-1",
		"earliest_refresh_at": strconv.FormatInt(time.Now().Add(4*time.Hour).Unix(), 10),
		"auth_mode":           OpenAIAuthModeSIWC,
		"plan_type":           "plus", // should NOT overwrite existing OA plan_type
	}

	merged := BuildSIWCDualCredentials(existingOA, incomingSIWC, true)
	acc := &Account{
		ID:          77,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Credentials: merged,
	}

	require.True(t, acc.IsOpenAISIWC())
	require.True(t, acc.HasOpenAIOACredentials())
	require.True(t, acc.HasOpenAISIWCCredentials())
	require.True(t, acc.IsOpenAIDualAuth())
	require.False(t, acc.UsesOpenAICodexProtocol())

	// Strict token separation: active inference token is SIWC, OA token is isolated for quota only.
	require.Equal(t, "siwc-at-1", acc.GetOpenAIAccessToken())
	require.Equal(t, "siwc-rt-1", acc.GetOpenAIRefreshToken())
	require.Equal(t, "siwc-at-1", acc.GetSIWCAccessToken())
	require.Equal(t, "app_siwc_1", acc.GetSIWCClientID())
	require.Equal(t, "oa-at-1", acc.GetOpenAIOAAccessToken())
	require.Equal(t, "oa-rt-1", acc.GetOpenAIOARefreshToken())
	require.Equal(t, "pro", acc.GetCredential("plan_type"))
	require.Equal(t, "2027-01-01T00:00:00Z", acc.GetCredential("subscription_expires_at"))

	// Cache keys are completely isolated between SIWC inference, OA inference, and OA quota.
	siwcKey := OpenAITokenCacheKey(acc)
	oaQuotaKey := OpenAIOAQuotaTokenCacheKey(acc)
	require.Equal(t, "openai:account:77:siwc", siwcKey)
	require.Equal(t, "openai:account:oa:77", oaQuotaKey)
	require.NotEqual(t, siwcKey, oaQuotaKey)

	// Switching auth_mode off falls back to OA while keeping SIWC credentials intact.
	delete(acc.Credentials, openAIAuthModeCredentialKey)
	require.False(t, acc.IsOpenAISIWC())
	require.True(t, acc.IsOpenAIDualAuth())
	require.Equal(t, "oa-at-1", acc.GetOpenAIAccessToken())
	require.Equal(t, "siwc-at-1", acc.GetSIWCAccessToken())
	require.Equal(t, "openai:account:77", OpenAITokenCacheKey(acc))

	// 2) Legacy pure-SIWC account (top-level tokens) binds OA -> auto-migrates SIWC to siwc_* and stays on SIWC!
	legacyPureSIWC := map[string]any{
		"access_token":  "legacy-siwc-at",
		"refresh_token": "legacy-siwc-rt",
		"expires_at":    siwcExp,
		"client_id":     "app_legacy_siwc",
		"auth_mode":     OpenAIAuthModeSIWC,
	}
	legacyAcc := &Account{ID: 78, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Credentials: legacyPureSIWC}
	require.True(t, legacyAcc.IsOpenAISIWC())
	require.True(t, legacyAcc.HasOpenAISIWCCredentials())
	require.False(t, legacyAcc.HasOpenAIOACredentials())

	migrated := BuildOADualCredentials(legacyPureSIWC, map[string]any{
		"access_token":       "new-oa-at",
		"refresh_token":      "new-oa-rt",
		"expires_at":         oaExp,
		"chatgpt_account_id": "acct-oa-78",
		"plan_type":          "team",
	}, true)
	migratedAcc := &Account{ID: 78, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Credentials: migrated}
	require.True(t, migratedAcc.IsOpenAISIWC())
	require.True(t, migratedAcc.IsOpenAIDualAuth())
	require.Equal(t, "legacy-siwc-at", migratedAcc.GetOpenAIAccessToken())
	require.Equal(t, "legacy-siwc-rt", migratedAcc.GetSIWCRefreshToken())
	require.Equal(t, "app_legacy_siwc", migratedAcc.GetSIWCClientID())
	require.Equal(t, "new-oa-at", migratedAcc.GetOpenAIOAAccessToken())
	require.Equal(t, "team", migratedAcc.GetCredential("plan_type"))
}

func TestOpenAIDualAuthQuotaTokenProviderAndZeroCodexProbe(t *testing.T) {
	// Pure SIWC account cannot query OA quota and must return a clear structured error.
	provider := NewOpenAITokenProvider(nil, nil, nil)
	pureSIWC := newTestSIWCAccount()
	_, err := provider.GetOAAccessTokenForQuota(context.Background(), pureSIWC)
	require.Error(t, err)
	require.ErrorContains(t, err, "SIWC")

	// Dual-auth account (SIWC active) returns OA access token strictly for quota queries.
	oaExp := time.Now().Add(3 * time.Hour).UTC().Format(time.RFC3339)
	dualAcc := &Account{
		ID:       90,
		Platform: PlatformOpenAI,
		Type:     AccountTypeOAuth,
		Credentials: BuildSIWCDualCredentials(
			map[string]any{
				"access_token":  "oa-quota-only-at",
				"refresh_token": "oa-quota-only-rt",
				"expires_at":    oaExp,
			},
			map[string]any{
				"access_token":  "siwc-inference-at",
				"refresh_token": "siwc-inference-rt",
				"expires_at":    oaExp,
				"client_id":     "app_siwc_90",
				"auth_mode":     OpenAIAuthModeSIWC,
			},
			true,
		),
	}
	quotaTok, err := provider.GetOAAccessTokenForQuota(context.Background(), dualAcc)
	require.NoError(t, err)
	require.Equal(t, "oa-quota-only-at", quotaTok)
	require.Equal(t, "siwc-inference-at", dualAcc.GetOpenAIAccessToken())

	// probeOpenAICodexSnapshot must short-circuit with nil, nil for SIWC accounts (zero OA inference probes).
	usageSvc := &AccountUsageService{}
	snap, err := usageSvc.probeOpenAICodexSnapshot(context.Background(), dualAcc)
	require.NoError(t, err)
	require.Nil(t, snap)
}

func TestOpenAIDualAuthRefresherAndSensitiveRedaction(t *testing.T) {
	oaExp := time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)
	client := &stubSIWCOAuthClient{
		refreshToken: &openai.TokenResponse{
			AccessToken:  "siwc-at-refreshed",
			RefreshToken: "siwc-rt-refreshed",
			IDToken:      "siwc-id-refreshed",
			ExpiresIn:    3600,
			Scope:        openai.SIWCScope,
		},
		refreshID: &openai.SIWCIdentity{Subject: "sub-refreshed"},
	}
	oauthSvc := NewOpenAIOAuthService(nil, client)
	refresher := NewOpenAITokenRefresher(oauthSvc, nil)

	dualAcc := &Account{
		ID:       91,
		Platform: PlatformOpenAI,
		Type:     AccountTypeOAuth,
		Credentials: BuildSIWCDualCredentials(
			map[string]any{
				"access_token":  "oa-at-untouched",
				"refresh_token": "oa-rt-untouched",
				"expires_at":    oaExp,
				"plan_type":     "pro",
			},
			map[string]any{
				"access_token":  "siwc-at-old",
				"refresh_token": "siwc-rt-old",
				"expires_at":    time.Now().Add(-10 * time.Minute).UTC().Format(time.RFC3339),
				"client_id":     "app_siwc_91",
				"auth_mode":     OpenAIAuthModeSIWC,
			},
			true,
		),
	}

	updatedCreds, err := refresher.Refresh(context.Background(), dualAcc)
	require.NoError(t, err)
	require.Equal(t, 1, client.refreshCalls)
	require.Equal(t, "siwc-at-refreshed", updatedCreds["siwc_access_token"])
	require.Equal(t, "siwc-rt-refreshed", updatedCreds["siwc_refresh_token"])
	require.Equal(t, "oa-at-untouched", updatedCreds["access_token"])
	require.Equal(t, "oa-rt-untouched", updatedCreds["refresh_token"])
	require.Equal(t, "pro", updatedCreds["plan_type"])
	require.Equal(t, OpenAIAuthModeSIWC, updatedCreds["auth_mode"])

	// Sensitive credential keys cover dedicated SIWC secrets so frontend/audit logs never leak them.
	require.True(t, IsSensitiveCredentialKey("siwc_access_token"))
	require.True(t, IsSensitiveCredentialKey("siwc_refresh_token"))
	require.True(t, IsSensitiveCredentialKey("siwc_id_token"))
	preserved := MergePreservingSensitiveCreds(updatedCreds, map[string]any{
		"plan_type": "pro",
	})
	require.Equal(t, "siwc-at-refreshed", preserved["siwc_access_token"])
	require.Equal(t, "siwc-rt-refreshed", preserved["siwc_refresh_token"])
	require.Equal(t, "oa-at-untouched", preserved["access_token"])
}

func TestOpenAISIWCEligibilityLifecycleAndStandbyBind(t *testing.T) {
	oaExp := time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)
	existingOA := map[string]any{
		"access_token":  "oa-at-live",
		"refresh_token": "oa-rt-live",
		"expires_at":    oaExp,
	}
	// Binding SIWC with activate=false keeps OA active and marks SIWC unverified + OpenClaw default agent name.
	standbyCreds := BuildSIWCDualCredentials(existingOA, map[string]any{
		"access_token":  "siwc-at-new",
		"refresh_token": "siwc-rt-new",
		"expires_at":    oaExp,
		"client_id":     "app_siwc_92",
	}, false)
	acc := &Account{ID: 92, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Credentials: standbyCreds}
	require.False(t, acc.IsOpenAISIWC())
	require.True(t, acc.HasOpenAIOACredentials())
	require.True(t, acc.HasOpenAISIWCCredentials())
	require.Equal(t, SIWCEligibilityUnverified, acc.GetSIWCEligibility())
	require.Equal(t, "OpenClaw", acc.GetSIWCAgentName())
	require.Equal(t, "oa-at-live", acc.GetOpenAIAccessToken())
	require.Equal(t, "siwc-at-new", acc.GetSIWCAccessToken())

	// Marking 403 ineligible persists clear status & error without deleting credentials.
	now := time.Now().UTC()
	acc.Credentials = ApplySIWCEligibilityResult(acc.Credentials, SIWCEligibilityIneligible, "HTTP 403 (subscription_sharing_user_not_eligible)", now)
	require.Equal(t, SIWCEligibilityIneligible, acc.GetSIWCEligibility())
	require.Contains(t, acc.GetSIWCEligibilityError(), "403")
	require.NotEmpty(t, acc.GetSIWCCheckedAt())
	require.Equal(t, "siwc-at-new", acc.GetSIWCAccessToken())

	// Marking verified clears error and keeps eligibility across token refresh.
	acc.Credentials = ApplySIWCEligibilityResult(acc.Credentials, SIWCEligibilityVerified, "", now)
	require.Equal(t, SIWCEligibilityVerified, acc.GetSIWCEligibility())
	require.Empty(t, acc.GetSIWCEligibilityError())

	refreshed := BuildSIWCDualCredentialsFromTokenInfo(acc.Credentials, &OpenAITokenInfo{
		AccessToken:  "siwc-at-v2",
		RefreshToken: "siwc-rt-v2",
		ExpiresAt:    time.Now().Add(4 * time.Hour).Unix(),
		ClientID:     "app_siwc_92",
	})
	refreshedAcc := &Account{ID: 92, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Credentials: refreshed}
	require.Equal(t, SIWCEligibilityVerified, refreshedAcc.GetSIWCEligibility())
	require.Equal(t, "OpenClaw", refreshedAcc.GetSIWCAgentName())
	require.False(t, refreshedAcc.IsOpenAISIWC())
}

type stubDirectHTTPUpstream struct {
	handler func(*http.Request) (*http.Response, error)
}

func (u *stubDirectHTTPUpstream) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	return u.handler(req)
}

func (u *stubDirectHTTPUpstream) DoWithTLS(req *http.Request, _ string, _ int64, _ int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.handler(req)
}

func TestVerifyOpenAISIWC_ModelDiscoveryFallbackAnd403(t *testing.T) {
	var seenModels []string
	var lastAuth string
	var lastUA string
	mode := "fallback_to_second"

	upstream := &stubDirectHTTPUpstream{
		handler: func(r *http.Request) (*http.Response, error) {
			lastAuth = r.Header.Get("Authorization")
			lastUA = r.Header.Get("User-Agent")
			rec := httptest.NewRecorder()
			if r.Method == http.MethodGet && r.URL.Path == "/v1/models" {
				rec.Header().Set("Content-Type", "application/json")
				rec.WriteHeader(http.StatusOK)
				_, _ = rec.WriteString(`{"data":[{"id":"gpt-image-1"},{"id":"gpt-6.2-sol"},{"id":"gpt-6.3-astra"}]}`)
				return rec.Result(), nil
			}
			if r.Method == http.MethodPost && r.URL.Path == "/v1/responses" {
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				m, _ := body["model"].(string)
				seenModels = append(seenModels, m)
				if mode == "403" {
					rec.Header().Set("Content-Type", "application/json")
					rec.WriteHeader(http.StatusForbidden)
					_, _ = rec.WriteString(`{"error":{"code":"subscription_sharing_user_not_eligible","message":"User is not eligible for subscription sharing."}}`)
					return rec.Result(), nil
				}
				if m == "gpt-6.2-sol" {
					rec.Header().Set("Content-Type", "application/json")
					rec.WriteHeader(http.StatusBadRequest)
					_, _ = rec.WriteString(`{"error":{"code":"model_not_found","message":"The 'gpt-6.2-sol' model is not supported."}}`)
					return rec.Result(), nil
				}
				rec.Header().Set("Content-Type", "text/event-stream")
				rec.WriteHeader(http.StatusOK)
				_, _ = rec.WriteString("event: response.completed\ndata: {}\n\n")
				return rec.Result(), nil
			}
			rec.WriteHeader(http.StatusNotFound)
			return rec.Result(), nil
		},
	}

	svc := &AccountTestService{httpUpstream: upstream}
	standbyAcc := &Account{
		ID:       208,
		Platform: PlatformOpenAI,
		Type:     AccountTypeOAuth,
		Credentials: BuildSIWCDualCredentials(
			map[string]any{"access_token": "oa-secret-never-used", "refresh_token": "oa-rt"},
			map[string]any{"access_token": "siwc-verify-at", "refresh_token": "siwc-rt", "client_id": "app_208"},
			false,
		),
	}

	// 1) Discovers models from /v1/models, skips gpt-image-1, retries past 400 model_not_found to gpt-6.3-astra, and strictly uses SIWC token + OpenClaw UA!
	res, _, err := svc.VerifyOpenAISIWC(context.Background(), standbyAcc)
	require.NoError(t, err)
	require.True(t, res.Verified, "expected verified, got err=%s status=%d", res.Error, res.StatusCode)
	require.Equal(t, SIWCEligibilityVerified, res.Eligibility)
	require.Equal(t, "gpt-6.3-astra", res.Model)
	require.Equal(t, []string{"gpt-6.2-sol", "gpt-6.3-astra"}, seenModels)
	require.Equal(t, "Bearer siwc-verify-at", lastAuth)
	require.Contains(t, lastUA, "OpenClaw (")

	// 2) 403 subscription_sharing_user_not_eligible stops immediately and marks ineligible!
	mode = "403"
	seenModels = nil
	res403, _, err := svc.VerifyOpenAISIWC(context.Background(), standbyAcc)
	require.NoError(t, err)
	require.False(t, res403.Verified)
	require.Equal(t, SIWCEligibilityIneligible, res403.Eligibility)
	require.Equal(t, http.StatusForbidden, res403.StatusCode)
	require.Len(t, seenModels, 1)
}
