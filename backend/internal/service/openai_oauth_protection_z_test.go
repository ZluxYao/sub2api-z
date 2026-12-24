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

	"github.com/Wei-Shaw/sub2api/internal/config"
	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type stubStrictRPMCache struct {
	mu          sync.Mutex
	counts      map[int64]int
	getRPMCalls int
	batchErr    error
}

func newStubStrictRPMCache() *stubStrictRPMCache {
	return &stubStrictRPMCache{counts: make(map[int64]int)}
}

func (c *stubStrictRPMCache) GetRPM(_ context.Context, accountID int64) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.getRPMCalls++
	return c.counts[accountID], nil
}

func (c *stubStrictRPMCache) GetRPMBatch(_ context.Context, accountIDs []int64) (map[int64]int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.batchErr != nil {
		return nil, c.batchErr
	}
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
	mu                   sync.Mutex
	sessions             map[int64]map[string]time.Time
	isSessionActiveCalls int
	statusBatchCalls     int
	statusBatchErr       error
	lastIsActiveTimeout  time.Duration
}

func newStubSessionLimitCache() *stubSessionLimitCache {
	return &stubSessionLimitCache{sessions: make(map[int64]map[string]time.Time)}
}

func (c *stubSessionLimitCache) activeSessionsLocked(accountID int64, idleTimeout time.Duration) map[string]time.Time {
	m := c.sessions[accountID]
	if m == nil {
		return nil
	}
	if idleTimeout <= 0 {
		return m
	}
	cutoff := time.Now().Add(-idleTimeout)
	for sid, ts := range m {
		if !ts.After(cutoff) {
			delete(m, sid)
		}
	}
	return m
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
	return c.IsSessionActiveWithTimeout(context.Background(), accountID, sessionUUID, 5*time.Minute)
}

func (c *stubSessionLimitCache) IsSessionActiveWithTimeout(_ context.Context, accountID int64, sessionUUID string, idleTimeout time.Duration) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.isSessionActiveCalls++
	c.lastIsActiveTimeout = idleTimeout
	m := c.activeSessionsLocked(accountID, idleTimeout)
	if m == nil {
		return false, nil
	}
	_, ok := m[sessionUUID]
	return ok, nil
}

func (c *stubSessionLimitCache) GetActiveSessionStatusBatch(_ context.Context, accountIDs []int64, idleTimeouts map[int64]time.Duration, sessionUUID string) (map[int64]int, map[int64]bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.statusBatchCalls++
	if c.statusBatchErr != nil {
		return nil, nil, c.statusBatchErr
	}
	counts := make(map[int64]int, len(accountIDs))
	active := make(map[int64]bool, len(accountIDs))
	for _, id := range accountIDs {
		timeout := idleTimeouts[id]
		m := c.activeSessionsLocked(id, timeout)
		counts[id] = len(m)
		if sessionUUID != "" && m != nil {
			if _, ok := m[sessionUUID]; ok {
				active[id] = true
			}
		}
	}
	return counts, active, nil
}

func (c *stubSessionLimitCache) TouchSession(_ context.Context, accountID int64, sessionUUID string, idleTimeout time.Duration) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	m := c.activeSessionsLocked(accountID, idleTimeout)
	if m == nil {
		m = make(map[string]time.Time)
		c.sessions[accountID] = m
	}
	_, existed := m[sessionUUID]
	m[sessionUUID] = time.Now()
	return !existed, nil
}

func (c *stubSessionLimitCache) SetSessionIdleTimeout(_ context.Context, _ int64, _ time.Duration) error {
	return nil
}

func TestResolveOpenAIOAuthProtection_PresetsManualAndDisabled(t *testing.T) {
	t.Cleanup(func() { SetOpenAIOAuthProtectionGlobalConfig(DefaultOpenAIOAuthProtectionGlobalConfig()) })
	SetOpenAIOAuthProtectionGlobalConfig(DefaultOpenAIOAuthProtectionGlobalConfig())

	pro500Acc := &Account{
		ID:          100,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Credentials: map[string]any{"plan_type": "promax"},
	}
	pro500Prot := ResolveOpenAIOAuthProtection(pro500Acc)
	require.True(t, pro500Prot.Enabled)
	require.True(t, pro500Prot.GlobalEnabled)
	require.Equal(t, "pro500", pro500Prot.PlanTier)
	require.Equal(t, 6, pro500Prot.RecommendedConcurrency)
	require.Equal(t, 8, pro500Prot.MaxSessions)
	require.Equal(t, OpenAIOAuthProtectionSourcePreset, pro500Prot.MaxSessionsSource)
	require.Equal(t, 5, pro500Prot.SessionIdleTimeoutMinutes)
	require.Equal(t, 60, pro500Prot.BaseRPM)
	require.Equal(t, 48, pro500Prot.RPMSoftLimit)
	require.Equal(t, OpenAIOAuthProtectionSourcePreset, pro500Prot.BaseRPMSource)

	pro500ByName := &Account{
		ID:       101,
		Name:     "01-Pro 500-alice",
		Platform: PlatformOpenAI,
		Type:     AccountTypeOAuth,
	}
	require.Equal(t, "pro500", ResolveOpenAIOAuthPlanTier(pro500ByName))

	proAcc := &Account{
		ID:          1,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Credentials: map[string]any{"plan_type": "pro"},
	}
	proProt := ResolveOpenAIOAuthProtection(proAcc)
	require.True(t, proProt.Enabled)
	require.True(t, proProt.GlobalEnabled)
	require.Equal(t, "pro", proProt.PlanTier)
	require.Equal(t, 4, proProt.RecommendedConcurrency)
	require.Equal(t, 5, proProt.MaxSessions)
	require.Equal(t, OpenAIOAuthProtectionSourcePreset, proProt.MaxSessionsSource)
	require.Equal(t, 5, proProt.SessionIdleTimeoutMinutes)
	require.Equal(t, 40, proProt.BaseRPM)
	require.Equal(t, 32, proProt.RPMSoftLimit)
	require.Equal(t, OpenAIOAuthProtectionSourcePreset, proProt.BaseRPMSource)

	teamAcc := &Account{
		ID:          2,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Credentials: map[string]any{"plan_type": "team"},
	}
	teamProt := ResolveOpenAIOAuthProtection(teamAcc)
	require.Equal(t, "team", teamProt.PlanTier)
	require.Equal(t, 0, teamProt.RecommendedConcurrency)
	require.Equal(t, 0, teamProt.MaxSessions)
	require.Equal(t, 0, teamProt.BaseRPM)
	require.Equal(t, 0, teamProt.RPMSoftLimit)
	require.Equal(t, OpenAIOAuthProtectionSourcePreset, teamProt.MaxSessionsSource)
	require.Equal(t, OpenAIOAuthProtectionSourcePreset, teamProt.BaseRPMSource)

	plusAcc := &Account{
		ID:          3,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Credentials: map[string]any{"plan_type": "plus"},
	}
	plusProt := ResolveOpenAIOAuthProtection(plusAcc)
	require.Equal(t, "plus", plusProt.PlanTier)
	require.Equal(t, 1, plusProt.RecommendedConcurrency)
	require.Equal(t, 2, plusProt.MaxSessions)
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

type stubProtectionSettingRepo struct {
	SettingRepository
	values map[string]string
}

func (r *stubProtectionSettingRepo) GetValue(_ context.Context, key string) (string, error) {
	if v, ok := r.values[key]; ok {
		return v, nil
	}
	return "", ErrSettingNotFound
}

func (r *stubProtectionSettingRepo) Set(_ context.Context, key, value string) error {
	if r.values == nil {
		r.values = make(map[string]string)
	}
	r.values[key] = value
	return nil
}

func TestOpenAIOAuthProtection_GlobalToggleCustomPresetsAndPersistence(t *testing.T) {
	t.Cleanup(func() { SetOpenAIOAuthProtectionGlobalConfig(DefaultOpenAIOAuthProtectionGlobalConfig()) })

	repo := &stubProtectionSettingRepo{}
	svc := NewSettingService(repo, &config.Config{})

	pro500Manual := &Account{
		ID:          201,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Concurrency: 25,
		Credentials: map[string]any{"plan_type": "promax"},
		Extra:       map[string]any{"max_sessions": 4, "base_rpm": 30},
	}
	proPreset := &Account{
		ID:          202,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Concurrency: 25,
		Credentials: map[string]any{"plan_type": "pro"},
	}

	// 1. Custom global presets + disabling auto-burst (threshold=0) + custom ratio 90%
	custom := DefaultOpenAIOAuthProtectionGlobalConfig()
	custom.Enabled = true
	custom.SessionIdleTimeoutMinutes = 8
	custom.RPMSoftRatioPercent = 90
	custom.BurstConcurrencyThreshold = 0
	custom.Pro = OpenAIOAuthProtectionTierPreset{RecommendedConcurrency: 4, MaxSessions: 7, BaseRPM: 50}
	custom.Pro500 = OpenAIOAuthProtectionTierPreset{RecommendedConcurrency: 6, MaxSessions: 10, BaseRPM: 80}

	saved, err := svc.UpdateOpenAIOAuthProtectionConfig(context.Background(), custom)
	require.NoError(t, err)
	require.True(t, saved.Enabled)
	require.Equal(t, 0, saved.BurstConcurrencyThreshold)

	p := ResolveOpenAIOAuthProtection(proPreset)
	require.True(t, p.GlobalEnabled)
	require.Equal(t, 7, p.MaxSessions)
	require.Equal(t, 8, p.SessionIdleTimeoutMinutes)
	require.Equal(t, 50, p.BaseRPM)
	require.Equal(t, 45, p.RPMSoftLimit) // 90% of 50
	require.Equal(t, OpenAIOAuthProtectionSourcePreset, p.MaxSessionsSource)

	// 2. Global master toggle OFF bypasses both preset and manual accounts immediately
	custom.Enabled = false
	saved, err = svc.UpdateOpenAIOAuthProtectionConfig(context.Background(), custom)
	require.NoError(t, err)
	require.False(t, saved.Enabled)

	for _, acc := range []*Account{proPreset, pro500Manual} {
		off := ResolveOpenAIOAuthProtection(acc)
		require.True(t, off.Enabled)
		require.False(t, off.GlobalEnabled)
		require.Equal(t, 0, off.MaxSessions)
		require.Equal(t, 0, off.BaseRPM)
		require.Equal(t, 0, off.RPMSoftLimit)
		require.Equal(t, OpenAIOAuthProtectionSourceGlobalDisabled, off.MaxSessionsSource)
		require.Equal(t, OpenAIOAuthProtectionSourceGlobalDisabled, off.BaseRPMSource)
	}

	// 3. Reloading from DB restores exact persisted settings, and toggling ON restores limits
	SetOpenAIOAuthProtectionGlobalConfig(DefaultOpenAIOAuthProtectionGlobalConfig())
	loaded, err := svc.GetOpenAIOAuthProtectionConfig(context.Background())
	require.NoError(t, err)
	require.False(t, loaded.Enabled)
	require.Equal(t, 10, loaded.Pro500.MaxSessions)

	loaded.Enabled = true
	_, err = svc.UpdateOpenAIOAuthProtectionConfig(context.Background(), *loaded)
	require.NoError(t, err)
	onManual := ResolveOpenAIOAuthProtection(pro500Manual)
	require.True(t, onManual.GlobalEnabled)
	require.Equal(t, 4, onManual.MaxSessions)
	require.Equal(t, 30, onManual.BaseRPM)
	require.Equal(t, OpenAIOAuthProtectionSourceManual, onManual.MaxSessionsSource)

	// 4. Observe-only tracking works for Team unlimited, global-OFF, and OpenAI API Key accounts without ever blocking
	sessCache := newStubSessionLimitCache()
	rpmCache := newStubStrictRPMCache()
	gw := &OpenAIGatewayService{}
	gw.SetProtectionCaches(sessCache, rpmCache)

	teamUnlimited := &Account{ID: 301, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Credentials: map[string]any{"plan_type": "team"}}
	apiKeyAcc := &Account{ID: 302, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
	ctx := context.Background()

	for _, acc := range []*Account{teamUnlimited, apiKeyAcc} {
		allowed, newly := gw.RegisterOpenAIOAuthSession(ctx, acc, "obs-sess-1")
		require.True(t, allowed)
		require.True(t, newly)
		allowed, newly = gw.RegisterOpenAIOAuthSession(ctx, acc, "obs-sess-2")
		require.True(t, allowed)
		require.True(t, newly)
		require.NoError(t, gw.TryAcquireOpenAIOAuthRPMForSend(ctx, acc))
		require.NoError(t, gw.TryAcquireOpenAIOAuthRPMForSend(ctx, acc))

		cnt, err := sessCache.GetActiveSessionCount(ctx, acc.ID)
		require.NoError(t, err)
		require.Equal(t, 2, cnt)
		rpm, err := rpmCache.GetRPM(ctx, acc.ID)
		require.NoError(t, err)
		require.Equal(t, 2, rpm)
	}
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
		Credentials: map[string]any{"plan_type": "plus"},
		Extra:       map[string]any{"max_sessions": 1},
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

	// Second distinct session is marked soft-full by scheduler check, while TouchSession allows spillover registration
	require.False(t, svc.isOpenAIOAuthSessionLimitAllowed(ctx, plusAcc, "sess-beta"))
	allowed, newly = svc.RegisterOpenAIOAuthSession(ctx, plusAcc, "sess-beta")
	require.True(t, allowed)
	require.True(t, newly)

	// Rollback frees the newly registered spillover session without touching sess-alpha
	svc.UnregisterOpenAIOAuthSession(ctx, plusAcc, "sess-beta")
	require.True(t, svc.isOpenAIOAuthSessionLimitAllowed(ctx, plusAcc, "sess-alpha"))
	require.False(t, svc.isOpenAIOAuthSessionLimitAllowed(ctx, plusAcc, "sess-beta"))

	// Unregistering sess-alpha makes the account clean again for sess-beta
	svc.UnregisterOpenAIOAuthSession(ctx, plusAcc, "sess-alpha")
	require.True(t, svc.isOpenAIOAuthSessionLimitAllowed(ctx, plusAcc, "sess-beta"))
	allowed, newly = svc.RegisterOpenAIOAuthSession(ctx, plusAcc, "sess-beta")
	require.True(t, allowed)
	require.True(t, newly)
}

func TestOpenAIOAuthSession_CustomIdleTimeoutAndZeroSerialRedisCallsAfterPrefetch(t *testing.T) {
	sessCache := newStubSessionLimitCache()
	svc := &OpenAIGatewayService{}
	svc.SetProtectionCaches(sessCache, nil)

	acc1 := Account{
		ID:          101,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Credentials: map[string]any{"plan_type": "plus"},
		Extra:       map[string]any{"max_sessions": 1, "session_idle_timeout_minutes": 15},
	}
	acc2 := Account{
		ID:          102,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Credentials: map[string]any{"plan_type": "plus"},
		Extra:       map[string]any{"max_sessions": 1, "session_idle_timeout_minutes": 15},
	}
	// Put an 8-minute-old session on acc1: past 5m default, still active under acc1's 15m custom window!
	sessCache.sessions[101] = map[string]time.Time{
		"sess-old-sticky": time.Now().Add(-8 * time.Minute),
	}

	// Unprefetched Layer-1 check must honor 15m custom timeout (no 5m vs 15m self-lockout!)
	require.True(t, svc.isOpenAIOAuthSessionLimitAllowed(context.Background(), &acc1, "sess-old-sticky"))
	require.Equal(t, 15*time.Minute, sessCache.lastIsActiveTimeout)

	// Prefetch once for both accounts: subsequent per-account checks MUST make ZERO extra IsSessionActive calls
	beforeCalls := sessCache.isSessionActiveCalls
	prefCtx := svc.withOpenAIOAuthProtectionPrefetch(context.Background(), []Account{acc1, acc2}, "sess-old-sticky")
	require.Equal(t, 1, sessCache.statusBatchCalls)
	require.True(t, svc.isOpenAIOAuthSessionLimitAllowed(prefCtx, &acc1, "sess-old-sticky"))
	require.True(t, svc.isOpenAIOAuthSessionLimitAllowed(prefCtx, &acc2, "sess-old-sticky"))
	require.Equal(t, beforeCalls, sessCache.isSessionActiveCalls, "prefetched checks must not issue per-account Redis calls")
}

func TestOpenAIOAuthScheduler_SoftSpilloverPrevents503WhenAllSessionsFullOrSoftRPM(t *testing.T) {
	ctx := context.Background()
	groupID := int64(77)
	accounts := []Account{
		{
			ID:          7701,
			Platform:    PlatformOpenAI,
			Type:        AccountTypeOAuth,
			Status:      StatusActive,
			Schedulable: true,
			Concurrency: 1,
			Priority:    1,
			Credentials: map[string]any{"plan_type": "plus"}, // max_sessions=1, base_rpm=20 (soft=16)
		},
		{
			ID:          7702,
			Platform:    PlatformOpenAI,
			Type:        AccountTypeOAuth,
			Status:      StatusActive,
			Schedulable: true,
			Concurrency: 1,
			Priority:    1,
			Credentials: map[string]any{"plan_type": "plus"},
		},
	}

	cfg := &config.Config{}
	cfg.Gateway.Scheduling.LoadBatchEnabled = true
	sessCache := newStubSessionLimitCache()
	rpmCache := newStubStrictRPMCache()
	svc := &OpenAIGatewayService{
		accountRepo:        schedulerTestOpenAIAccountRepo{accounts: accounts},
		cache:              &schedulerTestGatewayCache{},
		cfg:                cfg,
		concurrencyService: NewConcurrencyService(schedulerTestConcurrencyCache{}),
	}
	svc.SetProtectionCaches(sessCache, rpmCache)

	// Case 1: acc 7701 has 1/1 active session, acc 7702 is clean (0/1) -> strictly picks 7702
	_, _ = svc.RegisterOpenAIOAuthSession(ctx, &accounts[0], "sess-a")
	sel, _, err := svc.SelectAccountWithScheduler(ctx, &groupID, "", "sess-new-1", "gpt-5.4", nil, OpenAIUpstreamTransportAny, false)
	require.NoError(t, err)
	require.NotNil(t, sel)
	require.Equal(t, int64(7702), sel.Account.ID)

	// Case 2: ALL accounts are session-full (7701 has 2/1, 7702 has 1/1), concurrency idle -> MUST NOT 503!
	// Smoothly spills over and prefers 7702 (fewer active sessions).
	_, _ = svc.RegisterOpenAIOAuthSession(ctx, &accounts[0], "sess-b")
	_, _ = svc.RegisterOpenAIOAuthSession(ctx, &accounts[1], "sess-c")
	sel, _, err = svc.SelectAccountWithScheduler(ctx, &groupID, "", "sess-new-2", "gpt-5.4", nil, OpenAIUpstreamTransportAny, false)
	require.NoError(t, err, "full max_sessions pool must smoothly spill over instead of returning ErrNoAvailableAccounts/503")
	require.NotNil(t, sel)
	require.Equal(t, int64(7702), sel.Account.ID)

	// Case 3: ALL accounts at 80% RPM soft watermark (16/20, below 20 hard cap) -> MUST NOT 503!
	rpmCache.counts[7701] = 18
	rpmCache.counts[7702] = 16
	sel, _, err = svc.SelectAccountWithScheduler(ctx, &groupID, "", "sess-new-3", "gpt-5.4", nil, OpenAIUpstreamTransportAny, false)
	require.NoError(t, err, "soft RPM watermark must smoothly spill over instead of 503")
	require.NotNil(t, sel)
	require.Equal(t, int64(7702), sel.Account.ID)

	// Case 4: ALL accounts at 100% hard RPM cap (20/20) -> hard blocked with oauth_rpm_limited reason
	rpmCache.counts[7701] = 20
	rpmCache.counts[7702] = 20
	_, _, err = svc.SelectAccountWithScheduler(ctx, &groupID, "", "sess-new-4", "gpt-5.4", nil, OpenAIUpstreamTransportAny, false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "oauth_rpm_limited=2")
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

func TestOpenAIOAuthLegacyScheduler_ImmediateSoftSpilloverWhenCleanPoolBusyAndDeterministicOrder(t *testing.T) {
	ctx := context.Background()
	groupID := int64(88)
	accounts := []Account{
		{
			ID:          8801,
			Platform:    PlatformOpenAI,
			Type:        AccountTypeOAuth,
			Status:      StatusActive,
			Schedulable: true,
			Concurrency: 1,
			Priority:    1,
			Credentials: map[string]any{"plan_type": "plus"}, // clean: 0 sessions, busy 1/1
		},
		{
			ID:          8802,
			Platform:    PlatformOpenAI,
			Type:        AccountTypeOAuth,
			Status:      StatusActive,
			Schedulable: true,
			Concurrency: 1,
			Priority:    1,
			Credentials: map[string]any{"plan_type": "plus"}, // softSpillover: 2/1 sessions, idle 0/1
		},
		{
			ID:          8803,
			Platform:    PlatformOpenAI,
			Type:        AccountTypeOAuth,
			Status:      StatusActive,
			Schedulable: true,
			Concurrency: 1,
			Priority:    1,
			Credentials: map[string]any{"plan_type": "plus"}, // softSpillover: 1/1 session, idle 0/1
		},
	}

	cfg := &config.Config{}
	cfg.Gateway.Scheduling.LoadBatchEnabled = true
	sessCache := newStubSessionLimitCache()
	rpmCache := newStubStrictRPMCache()
	concCache := schedulerTestConcurrencyCache{
		loadMap: map[int64]*AccountLoadInfo{
			8801: {AccountID: 8801, CurrentConcurrency: 1, LoadRate: 100},
			8802: {AccountID: 8802, CurrentConcurrency: 0, LoadRate: 0},
			8803: {AccountID: 8803, CurrentConcurrency: 0, LoadRate: 0},
		},
		acquireResults: map[int64]bool{
			8801: false,
			8802: true,
			8803: true,
		},
	}
	svc := &OpenAIGatewayService{
		accountRepo:        schedulerTestOpenAIAccountRepo{accounts: accounts},
		cache:              &schedulerTestGatewayCache{},
		cfg:                cfg,
		concurrencyService: NewConcurrencyService(concCache),
	}
	svc.SetProtectionCaches(sessCache, rpmCache)

	// 8801 is clean (0 sessions) but full concurrency (1/1); 8802 has 2 sessions, 8803 has 1 session.
	_, _ = svc.RegisterOpenAIOAuthSession(ctx, &accounts[1], "sess-x1")
	_, _ = svc.RegisterOpenAIOAuthSession(ctx, &accounts[1], "sess-x2")
	_, _ = svc.RegisterOpenAIOAuthSession(ctx, &accounts[2], "sess-y1")

	// Default Legacy scheduler MUST immediately spill over to 8803 (NOT return WaitPlan on busy 8801),
	// and across 25 runs with LastUsedAt==nil MUST deterministically pick 8803 (fewer sessions) over 8802.
	for i := 0; i < 25; i++ {
		sel, _, err := svc.SelectAccountWithScheduler(ctx, &groupID, "", "sess-new", "gpt-5.4", nil, OpenAIUpstreamTransportAny, false)
		require.NoError(t, err)
		require.NotNil(t, sel)
		require.True(t, sel.Acquired, "must acquire idle softSpillover account immediately instead of blocking on WaitPlan")
		require.Nil(t, sel.WaitPlan)
		require.Equal(t, int64(8803), sel.Account.ID, "shuffle must preserve fewer active sessions ordering")
	}

	// Equal active sessions (1 each), lower RPM must deterministically win across 25 runs
	_ = sessCache.UnregisterSession(ctx, 8802, "sess-x2")
	rpmCache.counts[8802] = 17
	rpmCache.counts[8803] = 10
	for i := 0; i < 25; i++ {
		sel, _, err := svc.SelectAccountWithScheduler(ctx, &groupID, "", "sess-new-rpm", "gpt-5.4", nil, OpenAIUpstreamTransportAny, false)
		require.NoError(t, err)
		require.NotNil(t, sel)
		require.True(t, sel.Acquired)
		require.Equal(t, int64(8803), sel.Account.ID, "shuffle must preserve lower RPM ordering")
	}
}

func TestOpenAIOAuthPrefetchFailure_FailOpenWithoutSerialRedisStorm(t *testing.T) {
	sessCache := newStubSessionLimitCache()
	sessCache.statusBatchErr = errors.New("NOSCRIPT No matching script")
	rpmCache := newStubStrictRPMCache()
	rpmCache.batchErr = errors.New("redis timeout")

	svc := &OpenAIGatewayService{}
	svc.SetProtectionCaches(sessCache, rpmCache)

	accounts := []Account{
		{ID: 9901, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Credentials: map[string]any{"plan_type": "plus"}},
		{ID: 9902, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Credentials: map[string]any{"plan_type": "plus"}},
		{ID: 9903, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Credentials: map[string]any{"plan_type": "plus"}},
	}

	prefCtx := svc.withOpenAIOAuthProtectionPrefetch(context.Background(), accounts, "sess-1")
	for i := range accounts {
		require.True(t, svc.isOpenAIOAuthSessionLimitAllowed(prefCtx, &accounts[i], "sess-1"))
		ok, _ := svc.isOpenAIOAuthRPMSchedulable(prefCtx, &accounts[i], false)
		require.True(t, ok)
	}
	require.Equal(t, 0, sessCache.isSessionActiveCalls, "failed session batch prefetch must fail-open with zero per-account Redis calls")
	require.Equal(t, 0, rpmCache.getRPMCalls, "failed RPM batch prefetch must fail-open with zero per-account Redis calls")
}

func TestOpenAIOAuthSticky_ReturningSessionPreservedAndEncryptedReasoningSuppressesConcurrencyEscape(t *testing.T) {
	ctx := context.Background()
	groupID := int64(91)
	accounts := []Account{
		{
			ID:          9101,
			Platform:    PlatformOpenAI,
			Type:        AccountTypeOAuth,
			Status:      StatusActive,
			Schedulable: true,
			Concurrency: 1,
			Priority:    1,
			GroupIDs:    []int64{groupID},
			Credentials: map[string]any{"plan_type": "plus"},
		},
		{
			ID:          9102,
			Platform:    PlatformOpenAI,
			Type:        AccountTypeOAuth,
			Status:      StatusActive,
			Schedulable: true,
			Concurrency: 1,
			Priority:    1,
			GroupIDs:    []int64{groupID},
			Credentials: map[string]any{"plan_type": "plus"},
		},
	}

	cfg := &config.Config{}
	cfg.Gateway.Scheduling.LoadBatchEnabled = true
	cfg.Gateway.Scheduling.StickySessionMaxWaiting = 3
	cfg.Gateway.Scheduling.StickySessionWaitTimeout = 10 * time.Second
	cfg.Gateway.OpenAIScheduler.StickyEscapeEnabled = true

	gwCache := &schedulerTestGatewayCache{sessionBindings: map[string]int64{
		"openai:sess-returning": 9101,
	}}
	sessCache := newStubSessionLimitCache()
	rpmCache := newStubStrictRPMCache()

	// 1) Returning sticky session whose 5m active window expired while another session spilled onto 9101:
	//    must stay on idle sticky account 9101 instead of unnecessarily switching to 9102.
	svcIdle := &OpenAIGatewayService{
		accountRepo:        schedulerTestOpenAIAccountRepo{accounts: accounts},
		cache:              gwCache,
		cfg:                cfg,
		concurrencyService: NewConcurrencyService(schedulerTestConcurrencyCache{}),
	}
	svcIdle.SetProtectionCaches(sessCache, rpmCache)
	_, _ = svcIdle.RegisterOpenAIOAuthSession(ctx, &accounts[0], "sess-other-spillover")

	sel, _, err := svcIdle.SelectAccountWithScheduler(ctx, &groupID, "", "sess-returning", "gpt-5.4", nil, OpenAIUpstreamTransportAny, false)
	require.NoError(t, err)
	require.NotNil(t, sel)
	require.Equal(t, int64(9101), sel.Account.ID, "returning sticky session must stay on its own idle sticky account")

	// 2) Advanced scheduler: sticky account 9101 is concurrency-full (1/1).
	//    - Without encrypted_content: concurrency_full triggers sticky escape to idle 9102.
	//    - With encrypted_content: concurrency_full escape is suppressed -> returns WaitPlan on 9101.
	concBusy := schedulerTestConcurrencyCache{
		loadMap: map[int64]*AccountLoadInfo{
			9101: {AccountID: 9101, CurrentConcurrency: 1, LoadRate: 100},
			9102: {AccountID: 9102, CurrentConcurrency: 0, LoadRate: 0},
		},
		acquireResults: map[int64]bool{
			9101: false,
			9102: true,
		},
	}
	svcAdv := &OpenAIGatewayService{
		accountRepo:        schedulerTestOpenAIAccountRepo{accounts: accounts},
		cache:              gwCache,
		cfg:                cfg,
		concurrencyService: NewConcurrencyService(concBusy),
	}
	svcAdv.SetProtectionCaches(sessCache, rpmCache)
	advScheduler := newDefaultOpenAIAccountScheduler(svcAdv, newOpenAIAccountRuntimeStats())

	req := OpenAIAccountScheduleRequest{
		GroupID:        &groupID,
		Platform:       PlatformOpenAI,
		SessionHash:    "sess-returning",
		RequestedModel: "gpt-5.4",
	}

	selEscaped, _, err := advScheduler.Select(ctx, req)
	require.NoError(t, err)
	require.NotNil(t, selEscaped)
	require.Equal(t, int64(9102), selEscaped.Account.ID, "without encrypted_content, busy sticky escapes to idle 9102")

	selHeld, _, err := advScheduler.Select(WithOpenAIEncryptedReasoningContext(ctx, true), req)
	require.NoError(t, err)
	require.NotNil(t, selHeld)
	require.Equal(t, int64(9101), selHeld.Account.ID, "with encrypted_content, busy sticky must hold WaitPlan on 9101 instead of immediate escape")
	require.NotNil(t, selHeld.WaitPlan)
	require.Equal(t, int64(9101), selHeld.WaitPlan.AccountID)
}

func TestOpenAIOAuthRPMExhausted_TransportErrorReturns429FailoverWithoutOpsError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)

	svc := &OpenAIGatewayService{}
	acc := &Account{ID: 9201, Name: "plus-1", Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	err := svc.handleOpenAIUpstreamTransportError(context.Background(), c, acc, errors.Join(ErrOpenAIOAuthRPMExhausted, errors.New("account=9201 rpm=20/20")), true)

	var failoverErr *UpstreamFailoverError
	require.ErrorAs(t, err, &failoverErr)
	require.Equal(t, http.StatusTooManyRequests, failoverErr.StatusCode)
	require.Equal(t, http.StatusTooManyRequests, failoverErr.ClientStatusCode)
	_, hasOpsErr := c.Get(OpsUpstreamErrorMessageKey)
	require.False(t, hasOpsErr, "local RPM hard cap must not record a fake upstream transport error")
}

func TestOpenAIOAuthRPMHardLimit_PreviousResponseLayerSkipsWithoutDeletingBinding(t *testing.T) {
	ctx := context.Background()
	groupID := int64(77)
	accounts := []Account{
		{
			ID:          9301,
			Name:        "plus-pinned",
			Platform:    PlatformOpenAI,
			Type:        AccountTypeOAuth,
			Status:      StatusActive,
			Schedulable: true,
			Concurrency: 1,
			Priority:    1,
			GroupIDs:    []int64{groupID},
			Credentials: map[string]any{"plan_type": "plus"},
			Extra:       map[string]any{"responses_websockets_v2_enabled": true, "openai_ws_mode": "ctx_pool"},
		},
		{
			ID:          9302,
			Name:        "plus-healthy",
			Platform:    PlatformOpenAI,
			Type:        AccountTypeOAuth,
			Status:      StatusActive,
			Schedulable: true,
			Concurrency: 1,
			Priority:    1,
			GroupIDs:    []int64{groupID},
			Credentials: map[string]any{"plan_type": "plus"},
			Extra:       map[string]any{"responses_websockets_v2_enabled": true, "openai_ws_mode": "ctx_pool"},
		},
	}

	cfg := &config.Config{}
	cfg.Gateway.Scheduling.LoadBatchEnabled = true
	cfg.Gateway.OpenAIWS.Enabled = true
	cfg.Gateway.OpenAIWS.OAuthEnabled = true
	cfg.Gateway.OpenAIWS.ResponsesWebsocketsV2 = true

	rpmCache := newStubStrictRPMCache()
	rpmCache.counts[9301] = 20 // 100% of Plus BaseRPM (20)

	svc := &OpenAIGatewayService{
		accountRepo:        schedulerTestOpenAIAccountRepo{accounts: accounts},
		cfg:                cfg,
		concurrencyService: NewConcurrencyService(schedulerTestConcurrencyCache{}),
	}
	svc.SetProtectionCaches(newStubSessionLimitCache(), rpmCache)
	store := svc.getOpenAIWSStateStore()
	require.NoError(t, store.BindResponseAccount(ctx, groupID, "resp_rpm_hard_1", 9301, time.Hour))

	// At 100% RPM: previous_response_id layer skips 9301 without deleting the binding, falling through to healthy 9302.
	sel, decision, err := svc.SelectAccountWithScheduler(ctx, &groupID, "resp_rpm_hard_1", "sess-prev-1", "gpt-5.4", nil, OpenAIUpstreamTransportAny, false)
	require.NoError(t, err)
	require.NotNil(t, sel)
	require.Equal(t, int64(9302), sel.Account.ID)
	require.False(t, decision.StickyPreviousHit)

	// Binding must still exist so once RPM window resets, 9301 can be reused again.
	boundID, err := store.GetResponseAccount(ctx, groupID, "resp_rpm_hard_1")
	require.NoError(t, err)
	require.Equal(t, int64(9301), boundID, "transient 100% RPM skip must preserve previous_response_id binding")

	rpmCache.counts[9301] = 5
	selRecovered, decisionRecovered, err := svc.SelectAccountWithScheduler(ctx, &groupID, "resp_rpm_hard_1", "sess-prev-1", "gpt-5.4", nil, OpenAIUpstreamTransportAny, false)
	require.NoError(t, err)
	require.NotNil(t, selRecovered)
	require.Equal(t, int64(9301), selRecovered.Account.ID)
	require.True(t, decisionRecovered.StickyPreviousHit)
}

type flakyRecheckOpenAIAccountRepo struct {
	schedulerTestOpenAIAccountRepo
	getByIDOverride map[int64]*Account
}

func (r flakyRecheckOpenAIAccountRepo) GetByID(ctx context.Context, id int64) (*Account, error) {
	if acc, ok := r.getByIDOverride[id]; ok {
		return acc, nil
	}
	return r.schedulerTestOpenAIAccountRepo.GetByID(ctx, id)
}

func TestOpenAIOAuthLegacyScheduler_Layer3FallsBackToSoftSpilloverWhenCleanPoolInvalidated(t *testing.T) {
	ctx := context.Background()
	groupID := int64(88)
	cleanAcc := Account{
		ID:          9401,
		Name:        "plus-clean-stale",
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Status:      StatusActive,
		Schedulable: true,
		Concurrency: 1,
		Priority:    1,
		GroupIDs:    []int64{groupID},
		Credentials: map[string]any{"plan_type": "plus"},
	}
	spillAcc := Account{
		ID:          9402,
		Name:        "plus-spill-busy",
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Status:      StatusActive,
		Schedulable: true,
		Concurrency: 1,
		Priority:    1,
		GroupIDs:    []int64{groupID},
		Credentials: map[string]any{"plan_type": "plus"},
	}

	// Mark cleanAcc as rate-limited in DB (simulating snapshot stale vs DB recheck), while both accounts are concurrency-full.
	limitedClean := cleanAcc
	future := time.Now().Add(5 * time.Minute)
	limitedClean.RateLimitResetAt = &future

	repo := flakyRecheckOpenAIAccountRepo{
		schedulerTestOpenAIAccountRepo: schedulerTestOpenAIAccountRepo{accounts: []Account{cleanAcc, spillAcc}},
		getByIDOverride: map[int64]*Account{
			cleanAcc.ID: &limitedClean,
		},
	}

	cfg := &config.Config{}
	cfg.Gateway.Scheduling.LoadBatchEnabled = true
	cfg.Gateway.Scheduling.FallbackWaitTimeout = 10 * time.Second
	cfg.Gateway.Scheduling.FallbackMaxWaiting = 5

	concCache := schedulerTestConcurrencyCache{
		loadMap: map[int64]*AccountLoadInfo{
			cleanAcc.ID: {AccountID: cleanAcc.ID, CurrentConcurrency: 1, LoadRate: 100},
			spillAcc.ID: {AccountID: spillAcc.ID, CurrentConcurrency: 1, LoadRate: 100},
		},
		acquireResults: map[int64]bool{
			cleanAcc.ID: false,
			spillAcc.ID: false,
		},
	}
	sessCache := newStubSessionLimitCache()
	rpmCache := newStubStrictRPMCache()
	svc := &OpenAIGatewayService{
		accountRepo:        repo,
		cfg:                cfg,
		concurrencyService: NewConcurrencyService(concCache),
		schedulerSnapshot:  &SchedulerSnapshotService{accountRepo: repo},
	}
	svc.SetProtectionCaches(sessCache, rpmCache)
	// Make spillAcc full on active sessions (1/1) so it lands in softSpillover while cleanAcc stays in candidates.
	_, _ = svc.RegisterOpenAIOAuthSession(ctx, &spillAcc, "sess-existing-on-9402")

	sel, err := svc.SelectAccountWithLoadAwareness(ctx, &groupID, "sess-new-layer3", "gpt-5.4", nil)
	require.NoError(t, err)
	require.NotNil(t, sel)
	require.Equal(t, spillAcc.ID, sel.Account.ID, "when clean pool candidates fail DB recheck in Layer 3, must fall back to softSpillover WaitPlan")
	require.NotNil(t, sel.WaitPlan)
	require.Equal(t, spillAcc.ID, sel.WaitPlan.AccountID)
}

func TestOpenAIOAuthRPMExhausted_WSHTTPBridgeReturns429And1013InsteadOf502(t *testing.T) {
	rpmCache := newStubStrictRPMCache()
	rpmCache.counts[9501] = 20 // 100% of Plus BaseRPM (20)

	svc := &OpenAIGatewayService{httpUpstream: &httpUpstreamRecorder{}}
	svc.SetProtectionCaches(newStubSessionLimitCache(), rpmCache)
	account := &Account{
		ID:          9501,
		Name:        "plus-ws-bridge",
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Concurrency: 1,
		Credentials: map[string]any{"plan_type": "plus"},
	}

	// turn == 1: returns 429 failover error so handler switches accounts.
	var turn1Written [][]byte
	_, err := svc.proxyOpenAIWSHTTPBridgeTurn(
		context.Background(), nil, account, "token",
		[]byte(`{"type":"response.create","model":"gpt-5.4","input":"hi"}`),
		64, "gpt-5.4", "", "", "", "cache-id", 1,
		nil,
		func(msg []byte) error {
			turn1Written = append(turn1Written, append([]byte(nil), msg...))
			return nil
		},
	)
	var failoverErr *UpstreamFailoverError
	require.ErrorAs(t, err, &failoverErr)
	require.Equal(t, http.StatusTooManyRequests, failoverErr.StatusCode)
	require.Empty(t, turn1Written)

	// turn == 2: writes 429 client error event and returns 1013 StatusTryAgainLater close error (not 502).
	var turn2Written [][]byte
	_, err = svc.proxyOpenAIWSHTTPBridgeTurn(
		context.Background(), nil, account, "token",
		[]byte(`{"type":"response.create","model":"gpt-5.4","input":"next"}`),
		64, "gpt-5.4", "", "", "", "cache-id", 2,
		nil,
		func(msg []byte) error {
			turn2Written = append(turn2Written, append([]byte(nil), msg...))
			return nil
		},
	)
	var closeErr *OpenAIWSClientCloseError
	require.ErrorAs(t, err, &closeErr)
	require.Equal(t, coderws.StatusTryAgainLater, closeErr.statusCode)
	require.Len(t, turn2Written, 1)
	require.Contains(t, string(turn2Written[0]), `"status":429`)
	require.NotContains(t, string(turn2Written[0]), `"status":502`)
}
