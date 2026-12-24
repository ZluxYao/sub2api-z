//go:build unit

package service

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type stubStrictRPMCache struct {
	mu     sync.Mutex
	counts map[int64]int
}

func newStubStrictRPMCache() *stubStrictRPMCache {
	return &stubStrictRPMCache{counts: make(map[int64]int)}
}

func (c *stubStrictRPMCache) GetRPM(_ context.Context, accountID int64) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.counts[accountID], nil
}

func (c *stubStrictRPMCache) GetRPMBatch(_ context.Context, accountIDs []int64) (map[int64]int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make(map[int64]int, len(accountIDs))
	for _, id := range accountIDs {
		out[id] = c.counts[id]
	}
	return out, nil
}

func (c *stubStrictRPMCache) IncrementRPM(_ context.Context, accountID int64) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.counts[accountID]++
	return c.counts[accountID], nil
}

func (c *stubStrictRPMCache) TryAcquireRPM(_ context.Context, accountID int64, limit int) (bool, int, time.Time, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if limit > 0 && c.counts[accountID] >= limit {
		return false, c.counts[accountID], time.Now().Add(time.Minute), nil
	}
	c.counts[accountID]++
	return true, c.counts[accountID], time.Now().Add(time.Minute), nil
}

type stubSessionLimitCache struct {
	SessionLimitCache
	mu       sync.Mutex
	sessions map[int64]map[string]time.Time
}

func newStubSessionLimitCache() *stubSessionLimitCache {
	return &stubSessionLimitCache{sessions: make(map[int64]map[string]time.Time)}
}

func (c *stubSessionLimitCache) RegisterSession(_ context.Context, accountID int64, sessionUUID string, maxSessions int, _ time.Duration) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	m := c.sessions[accountID]
	if m == nil {
		m = make(map[string]time.Time)
		c.sessions[accountID] = m
	}
	if _, exists := m[sessionUUID]; exists {
		m[sessionUUID] = time.Now()
		return true, nil
	}
	if maxSessions > 0 && len(m) >= maxSessions {
		return false, nil
	}
	m[sessionUUID] = time.Now()
	return true, nil
}

func (c *stubSessionLimitCache) RefreshSession(_ context.Context, accountID int64, sessionUUID string, _ time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if m := c.sessions[accountID]; m != nil {
		if _, exists := m[sessionUUID]; exists {
			m[sessionUUID] = time.Now()
		}
	}
	return nil
}

func (c *stubSessionLimitCache) UnregisterSession(_ context.Context, accountID int64, sessionUUID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if m := c.sessions[accountID]; m != nil {
		delete(m, sessionUUID)
	}
	return nil
}

func (c *stubSessionLimitCache) GetActiveSessionCount(_ context.Context, accountID int64) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.sessions[accountID]), nil
}

func (c *stubSessionLimitCache) GetActiveSessionCountBatch(_ context.Context, accountIDs []int64, _ map[int64]time.Duration) (map[int64]int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make(map[int64]int, len(accountIDs))
	for _, id := range accountIDs {
		out[id] = len(c.sessions[id])
	}
	return out, nil
}

func (c *stubSessionLimitCache) IsSessionActive(_ context.Context, accountID int64, sessionUUID string) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	m := c.sessions[accountID]
	if m == nil {
		return false, nil
	}
	_, ok := m[sessionUUID]
	return ok, nil
}

func (c *stubSessionLimitCache) SetSessionIdleTimeout(_ context.Context, _ int64, _ time.Duration) error {
	return nil
}

func TestResolveOpenAIOAuthProtection_PresetsManualAndDisabled(t *testing.T) {
	proAcc := &Account{
		ID:          1,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Credentials: map[string]any{"plan_type": "pro"},
	}
	proProt := ResolveOpenAIOAuthProtection(proAcc)
	require.True(t, proProt.Enabled)
	require.Equal(t, "pro", proProt.PlanTier)
	require.Equal(t, 3, proProt.RecommendedConcurrency)
	require.Equal(t, 2, proProt.MaxSessions)
	require.Equal(t, OpenAIOAuthProtectionSourcePreset, proProt.MaxSessionsSource)
	require.Equal(t, 15, proProt.SessionIdleTimeoutMinutes)
	require.Equal(t, 35, proProt.BaseRPM)
	require.Equal(t, 28, proProt.RPMSoftLimit)
	require.Equal(t, OpenAIOAuthProtectionSourcePreset, proProt.BaseRPMSource)

	teamAcc := &Account{
		ID:          2,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Credentials: map[string]any{"plan_type": "team"},
	}
	teamProt := ResolveOpenAIOAuthProtection(teamAcc)
	require.Equal(t, "team", teamProt.PlanTier)
	require.Equal(t, 2, teamProt.RecommendedConcurrency)
	require.Equal(t, 2, teamProt.MaxSessions)
	require.Equal(t, 25, teamProt.BaseRPM)
	require.Equal(t, 20, teamProt.RPMSoftLimit)

	plusAcc := &Account{
		ID:          3,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Credentials: map[string]any{"plan_type": "plus"},
	}
	plusProt := ResolveOpenAIOAuthProtection(plusAcc)
	require.Equal(t, "plus", plusProt.PlanTier)
	require.Equal(t, 1, plusProt.RecommendedConcurrency)
	require.Equal(t, 1, plusProt.MaxSessions)
	require.Equal(t, 20, plusProt.BaseRPM)
	require.Equal(t, 16, plusProt.RPMSoftLimit)

	// Manual override
	manualAcc := &Account{
		ID:          4,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Credentials: map[string]any{"plan_type": "plus"},
		Extra: map[string]any{
			"max_sessions":                 3,
			"session_idle_timeout_minutes": 10,
			"base_rpm":                     30,
		},
	}
	manualProt := ResolveOpenAIOAuthProtection(manualAcc)
	require.Equal(t, 3, manualProt.MaxSessions)
	require.Equal(t, OpenAIOAuthProtectionSourceManual, manualProt.MaxSessionsSource)
	require.Equal(t, 10, manualProt.SessionIdleTimeoutMinutes)
	require.Equal(t, 30, manualProt.BaseRPM)
	require.Equal(t, 24, manualProt.RPMSoftLimit)
	require.Equal(t, OpenAIOAuthProtectionSourceManual, manualProt.BaseRPMSource)

	// Explicitly disabled (0) must NOT silently fall back to preset
	disabledAcc := &Account{
		ID:          5,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Credentials: map[string]any{"plan_type": "pro"},
		Extra: map[string]any{
			"max_sessions": 0,
			"base_rpm":     0,
		},
	}
	disabledProt := ResolveOpenAIOAuthProtection(disabledAcc)
	require.True(t, disabledProt.Enabled)
	require.Equal(t, 0, disabledProt.MaxSessions)
	require.Equal(t, OpenAIOAuthProtectionSourceDisabled, disabledProt.MaxSessionsSource)
	require.Equal(t, 0, disabledProt.BaseRPM)
	require.Equal(t, 0, disabledProt.RPMSoftLimit)
	require.Equal(t, OpenAIOAuthProtectionSourceDisabled, disabledProt.BaseRPMSource)

	// High-concurrency Team speed-run account (>= 20 concurrency) automatically bypasses session/RPM caps
	burstTeamAcc := &Account{
		ID:          8,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Concurrency: 50,
		Credentials: map[string]any{"plan_type": "team"},
	}
	burstProt := ResolveOpenAIOAuthProtection(burstTeamAcc)
	require.True(t, burstProt.Enabled)
	require.Equal(t, "team", burstProt.PlanTier)
	require.Equal(t, 0, burstProt.MaxSessions)
	require.Equal(t, OpenAIOAuthProtectionSourceBurst, burstProt.MaxSessionsSource)
	require.Equal(t, 0, burstProt.BaseRPM)
	require.Equal(t, OpenAIOAuthProtectionSourceBurst, burstProt.BaseRPMSource)

	// Explicit manual override still works even on high-concurrency account
	burstManualAcc := &Account{
		ID:          9,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Concurrency: 50,
		Credentials: map[string]any{"plan_type": "team"},
		Extra:       map[string]any{"base_rpm": 120},
	}
	burstManualProt := ResolveOpenAIOAuthProtection(burstManualAcc)
	require.Equal(t, 0, burstManualProt.MaxSessions)
	require.Equal(t, OpenAIOAuthProtectionSourceBurst, burstManualProt.MaxSessionsSource)
	require.Equal(t, 120, burstManualProt.BaseRPM)
	require.Equal(t, OpenAIOAuthProtectionSourceManual, burstManualProt.BaseRPMSource)

	// API Key and Spark Shadow accounts are not eligible
	apiKeyAcc := &Account{ID: 6, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
	require.False(t, ResolveOpenAIOAuthProtection(apiKeyAcc).Enabled)
	parentID := int64(1)
	shadowAcc := &Account{ID: 7, Platform: PlatformOpenAI, Type: AccountTypeOAuth, ParentAccountID: &parentID}
	require.False(t, ResolveOpenAIOAuthProtection(shadowAcc).Enabled)
}

func TestOpenAIOAuthRPM_SoftWatermarkAndStrictHardCap(t *testing.T) {
	rpmCache := newStubStrictRPMCache()
	svc := &OpenAIGatewayService{}
	svc.SetProtectionCaches(nil, rpmCache)

	acc := &Account{
		ID:       10,
		Platform: PlatformOpenAI,
		Type:     AccountTypeOAuth,
		Extra:    map[string]any{"base_rpm": 5}, // soft = 4, hard = 5
	}
	ctx := context.Background()

	for i := 0; i < 4; i++ {
		okNew, _ := svc.isOpenAIOAuthRPMSchedulable(ctx, acc, false)
		require.True(t, okNew)
		require.NoError(t, svc.TryAcquireOpenAIOAuthRPMForSend(ctx, acc))
	}

	// At 4/5 (80% soft watermark): new sessions skip, sticky sessions still allowed
	okNew, _ := svc.isOpenAIOAuthRPMSchedulable(ctx, acc, false)
	require.False(t, okNew)
	okSticky, _ := svc.isOpenAIOAuthRPMSchedulable(ctx, acc, true)
	require.True(t, okSticky)

	// 5th send consumes final slot; reservation avoids double-charging the same attempt
	reservedCtx := WithOpenAIOAuthRPMReservation(ctx, acc)
	require.NoError(t, svc.TryAcquireOpenAIOAuthRPMForSend(reservedCtx, acc)) // consumes reservation
	require.NoError(t, svc.TryAcquireOpenAIOAuthRPMForSend(reservedCtx, acc)) // actually acquires #5

	// At 5/5 (100% hard cap): both sticky and send-time acquire are blocked
	okSticky, _ = svc.isOpenAIOAuthRPMSchedulable(ctx, acc, true)
	require.False(t, okSticky)
	err := svc.TryAcquireOpenAIOAuthRPMForSend(ctx, acc)
	require.True(t, errors.Is(err, ErrOpenAIOAuthRPMExhausted))
}

func TestOpenAIOAuthSessionLimit_SubagentSharesParentAndRollbackReleases(t *testing.T) {
	sessCache := newStubSessionLimitCache()
	svc := &OpenAIGatewayService{}
	svc.SetProtectionCaches(sessCache, nil)

	plusAcc := &Account{
		ID:          11,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Credentials: map[string]any{"plan_type": "plus"}, // max_sessions = 1
	}
	ctx := context.Background()

	// First session registers cleanly
	allowed, newly := svc.RegisterOpenAIOAuthSession(ctx, plusAcc, "sess-alpha")
	require.True(t, allowed)
	require.True(t, newly)

	// Same session (and any Codex subagent sharing session-id -> same sessionHash) always passes
	require.True(t, svc.isOpenAIOAuthSessionLimitAllowed(ctx, plusAcc, "sess-alpha"))
	allowed, newly = svc.RegisterOpenAIOAuthSession(ctx, plusAcc, "sess-alpha")
	require.True(t, allowed)
	require.False(t, newly)

	// Second distinct session is rejected when full
	require.False(t, svc.isOpenAIOAuthSessionLimitAllowed(ctx, plusAcc, "sess-beta"))
	allowed, newly = svc.RegisterOpenAIOAuthSession(ctx, plusAcc, "sess-beta")
	require.False(t, allowed)
	require.False(t, newly)

	// Rollback frees the slot for a new session
	svc.UnregisterOpenAIOAuthSession(ctx, plusAcc, "sess-alpha")
	require.True(t, svc.isOpenAIOAuthSessionLimitAllowed(ctx, plusAcc, "sess-beta"))
	allowed, newly = svc.RegisterOpenAIOAuthSession(ctx, plusAcc, "sess-beta")
	require.True(t, allowed)
	require.True(t, newly)
}

func TestIsCodexSubagentRequest(t *testing.T) {
	gin.SetMode(gin.TestMode)

	makeCtx := func(headers map[string]string) *gin.Context {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		req := httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		c.Request = req
		return c
	}

	// Normal request must NOT be flagged
	require.False(t, IsCodexSubagentRequest(makeCtx(map[string]string{"session-id": "s1"}), []byte(`{"model":"gpt-5.4","input":[{"role":"user","content":"hi"}]}`)))

	// Explicit x-openai-subagent header
	require.True(t, IsCodexSubagentRequest(makeCtx(map[string]string{"x-openai-subagent": "review"}), nil))

	// Explicit x-codex-parent-thread-id header
	require.True(t, IsCodexSubagentRequest(makeCtx(map[string]string{"x-codex-parent-thread-id": "thr-parent"}), nil))

	// WS client_metadata carrying x-openai-subagent
	require.True(t, IsCodexSubagentRequest(makeCtx(nil), []byte(`{"type":"response.create","client_metadata":{"x-openai-subagent":"compact"}}`)))

	// turn-metadata JSON carrying subagent or subagent_kind
	require.True(t, IsCodexSubagentRequest(makeCtx(map[string]string{
		"x-codex-turn-metadata": `{"turn_id":"t1","subagent":"explorer"}`,
	}), nil))
	require.True(t, IsCodexSubagentRequest(makeCtx(map[string]string{
		"x-codex-turn-metadata": `{"turn_id":"t1","subagent_kind":"review"}`,
	}), nil))
}

func TestStripOpenAIEncryptedReasoningForCrossAccount(t *testing.T) {
	raw := []byte(`{
		"model":"gpt-5.4",
		"input":[
			{"type":"message","role":"user","content":"hello"},
			{"type":"reasoning","id":"rs_1","encrypted_content":"enc_only_secret"},
			{"type":"reasoning","id":"rs_2","encrypted_content":"enc_with_summary","summary":[{"type":"summary_text","text":"kept summary"}]}
		]
	}`)
	require.True(t, HasOpenAIEncryptedReasoningInput(raw))

	purified, changed := StripOpenAIEncryptedReasoningForCrossAccount(raw)
	require.True(t, changed)
	require.False(t, HasOpenAIEncryptedReasoningInput(purified))
	require.Contains(t, string(purified), "hello")
	require.Contains(t, string(purified), "kept summary")
	require.NotContains(t, string(purified), "enc_only_secret")
	require.NotContains(t, string(purified), "enc_with_summary")
	require.NotContains(t, string(purified), "rs_2")
}

func TestOpenAICodexTurnStateSeed_FallbackWithoutSessionHeader(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	// Staged scope fallback when upstream relay strips session-id header
	c.Set("codex_http_session_scope", "sess-staged-1\x00thr-1")
	require.Contains(t, openAICodexTurnStateSeed(c), "sess-staged-1")

	// WS payload client_metadata fallback when neither header nor staged scope is set
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	c2.Request = httptest.NewRequest(http.MethodGet, "/v1/responses", nil)
	payload := []byte(`{"type":"response.create","client_metadata":{"session_id":"ws-sess-9","x-codex-turn-state":"ts_old"}}`)
	require.Contains(t, openAICodexTurnStateSeedWithPayload(c2, payload), "ws-sess-9")
}

func TestOpenAIWSStateStore_AccountScopedTurnStateIsolation(t *testing.T) {
	store := NewOpenAIWSStateStore(nil)
	bindOpenAIWSAccountSessionTurnState(store, 1, 100, "sess-1", "turn-state-acc-100", time.Minute)

	// Same account gets cached turn-state
	got, ok := getOpenAIWSAccountSessionTurnState(store, 1, 100, "sess-1")
	require.True(t, ok)
	require.Equal(t, "turn-state-acc-100", got)

	// Different account MUST NOT inherit Account 100's turn-state
	gotOther, okOther := getOpenAIWSAccountSessionTurnState(store, 1, 200, "sess-1")
	require.False(t, okOther)
	require.Empty(t, gotOther)

	// Legacy unscoped reader remains backward-compatible for existing tests
	gotLegacy, okLegacy := store.GetSessionTurnState(1, "sess-1")
	require.True(t, okLegacy)
	require.Equal(t, "turn-state-acc-100", gotLegacy)
}
