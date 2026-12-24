package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// sub2api-z: OpenAI OAuth 保号铁闸与可视化阈值解析
//
// 目标：将单个 OpenAI OAuth / SetupToken 账号压在接近真人的安全流量形态内，
// 防止高并发或高频工具循环把个人订阅号打死/降智：
//  1. 按套餐自动兜底推荐阈值（支持全局总开关、全局自定义预设，及单账号手动覆盖或显式设 0 关闭；0 = 无上限）：
//     - Pro 500 (promax/pro500):        推荐并发 6、活跃会话 8 (5m)、RPM 60 (80% 软水线 48)
//     - Pro (pro/prolite/pro100/pro200): 推荐并发 4、活跃会话 5 (5m)、RPM 40 (80% 软水线 32)
//     - Team / Business / Enterprise:   默认无上限（0/0/0，不限流，仅实时观测并发、活跃会话与 RPM）
//     - Plus / Go / Free / 默认:        推荐并发 1、活跃会话 2 (5m)、RPM 20 (80% 软水线 16)
//  2. 活跃会话软隔离 (max_sessions)：老会话及其共享同一 session-id 的 Codex 子代理始终放行；
//     新会话优先分流给未满活跃会话且未达 80% RPM 软水线的清爽账号；全池满员时自动按最少活跃会话/最低 RPM 平滑溢出，绝不误报 503。
//  3. 本地严格 RPM (base_rpm)：80% 软水线优先留给粘性老会话，100% 硬停在选号与 HTTP/WS 发包前原子拦截。
//  4. 分组禁子代理 (block_subagents)：按协议元数据识别 Codex multi-agent 请求，高危分组一键拦截。
//  5. 跨号加密推理净化：含 encrypted_content 时抑制质量逃逸；被迫切号时发包前主动剥离旧号密文。

const (
	OpenAIOAuthProtectionSourcePreset         = "preset"
	OpenAIOAuthProtectionSourceManual         = "manual"
	OpenAIOAuthProtectionSourceDisabled       = "disabled"
	OpenAIOAuthProtectionSourceBurst          = "burst"
	OpenAIOAuthProtectionSourceGlobalDisabled = "global_disabled"

	openAIOAuthDefaultSessionIdleMinutes  = 5
	openAIOAuthDefaultRPMSoftRatioPercent = 80
	// openAIOAuthBurstConcurrencyThreshold 账号并发达到此阈值且未手动指定会话/RPM 时自动识别为速刷号免限。
	openAIOAuthBurstConcurrencyThreshold = 20

	openAIOAuthPresetPro500Concurrency = 6
	openAIOAuthPresetPro500MaxSessions = 8
	openAIOAuthPresetPro500BaseRPM     = 60
	openAIOAuthPresetProConcurrency    = 4
	openAIOAuthPresetProMaxSessions    = 5
	openAIOAuthPresetProBaseRPM        = 40
	openAIOAuthPresetTeamConcurrency   = 0
	openAIOAuthPresetTeamMaxSessions   = 0
	openAIOAuthPresetTeamBaseRPM       = 0
	openAIOAuthPresetPlusConcurrency   = 1
	openAIOAuthPresetPlusMaxSessions   = 2
	openAIOAuthPresetPlusBaseRPM       = 20
)

var (
	// ErrOpenAIOAuthRPMExhausted 表示 OpenAI OAuth 账号达到本分钟严格 RPM 上限。
	ErrOpenAIOAuthRPMExhausted = errors.New("openai oauth rpm limit reached")
	// ErrOpenAIOAuthSessionLimitReached 表示 OpenAI OAuth 账号达到活跃会话上限。
	ErrOpenAIOAuthSessionLimitReached = errors.New("openai oauth active session limit reached")
)

// OpenAIOAuthProtection 描述 OpenAI OAuth 账号当前实际生效的保号阈值与来源。
type OpenAIOAuthProtection struct {
	Enabled                   bool   `json:"enabled"`
	GlobalEnabled             bool   `json:"global_enabled"`
	PlanTier                  string `json:"plan_tier"`
	RecommendedConcurrency    int    `json:"recommended_concurrency"`
	MaxSessions               int    `json:"max_sessions"`
	MaxSessionsSource         string `json:"max_sessions_source"`
	SessionIdleTimeoutMinutes int    `json:"session_idle_timeout_minutes"`
	BaseRPM                   int    `json:"base_rpm"`
	BaseRPMSource             string `json:"base_rpm_source"`
	RPMSoftLimit              int    `json:"rpm_soft_limit"`
}

// IsOpenAIOAuthProtectionEligible 判断账号是否适用 OpenAI OAuth 保号铁闸。
func (a *Account) IsOpenAIOAuthProtectionEligible() bool {
	return a != nil && a.IsOpenAIOAuthLike() && !a.IsShadow()
}

// ResolveOpenAIOAuthPlanTier 提取并规范化 OpenAI OAuth 账号的套餐等级（pro500 / pro / team / plus / free）。
func ResolveOpenAIOAuthPlanTier(account *Account) string {
	if account == nil {
		return "plus"
	}
	candidates := []string{
		account.GetCredential("plan_type"),
		account.GetExtraString("chatgpt_plan_type"),
		account.GetExtraString("plan_type"),
		account.GetExtraString("subscription_plan"),
	}
	for _, raw := range candidates {
		if tier := normalizeOpenAIOAuthProtectionTier(raw); tier != "" {
			return tier
		}
	}
	if tier := normalizeOpenAIOAuthProtectionTierFromName(account.Name); tier != "" {
		return tier
	}
	return "plus"
}

func isPro500Token(s string) bool {
	compact := strings.NewReplacer(" ", "", "_", "", "-", "").Replace(s)
	return strings.Contains(compact, "promax") || strings.Contains(compact, "pro500")
}

func normalizeOpenAIOAuthProtectionTier(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
	switch {
	case isPro500Token(s):
		return "pro500"
	case strings.Contains(s, "pro"):
		return "pro"
	case strings.Contains(s, "team") || strings.Contains(s, "business") || strings.Contains(s, "enterprise") || strings.Contains(s, "edu"):
		return "team"
	case strings.Contains(s, "plus"):
		return "plus"
	case strings.Contains(s, "free") || s == "go" || strings.HasPrefix(s, "go_") || strings.HasPrefix(s, "go-"):
		return "free"
	default:
		return ""
	}
}

func normalizeOpenAIOAuthProtectionTierFromName(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	if s == "" {
		return ""
	}
	switch {
	case isPro500Token(s) || (strings.Contains(s, "pro") && strings.Contains(s, "500")):
		return "pro500"
	case strings.Contains(s, "pro"):
		return "pro"
	case strings.Contains(s, "team"):
		return "team"
	case strings.Contains(s, "plus"):
		return "plus"
	case strings.Contains(s, "free"):
		return "free"
	default:
		return ""
	}
}

func calcOpenAIOAuthRPMSoftLimit(baseRPM, softRatioPercent int) int {
	if baseRPM <= 0 {
		return 0
	}
	if baseRPM == 1 {
		return 1
	}
	if softRatioPercent < 50 || softRatioPercent > 95 {
		softRatioPercent = openAIOAuthDefaultRPMSoftRatioPercent
	}
	soft := int(math.Ceil(float64(baseRPM) * (float64(softRatioPercent) / 100.0)))
	if soft >= baseRPM {
		soft = baseRPM - 1
	}
	if soft < 1 {
		soft = 1
	}
	return soft
}

// ResolveOpenAIOAuthProtection 解析 OpenAI OAuth 账号实际生效的活跃会话上限与 RPM 阈值。
// 优先级：
// 0. 全局保号护栏总开关关闭时，立即全局放开（MaxSessions=0, BaseRPM=0, source=global_disabled），保留原配置；
// 1. 显式在 extra 中配置 >0 走 manual；
// 2. 显式配置 <=0（含 0）走 disabled；
// 3. 未配置该键且账号并发 >= 全局速刷阈值（默认 20，0 = 关闭）自动识别为 burst 免限，不误限速刷窗口；
// 4. 其余未配置账号按套餐自动应用全局保号预设（preset）。
func ResolveOpenAIOAuthProtection(account *Account) OpenAIOAuthProtection {
	if !account.IsOpenAIOAuthProtectionEligible() {
		return OpenAIOAuthProtection{}
	}
	cfg := GetOpenAIOAuthProtectionGlobalConfig()
	tier := ResolveOpenAIOAuthPlanTier(account)
	preset := cfg.PresetForTier(tier)
	if !cfg.Enabled {
		return OpenAIOAuthProtection{
			Enabled:                   true,
			GlobalEnabled:             false,
			PlanTier:                  tier,
			RecommendedConcurrency:    preset.RecommendedConcurrency,
			MaxSessions:               0,
			MaxSessionsSource:         OpenAIOAuthProtectionSourceGlobalDisabled,
			SessionIdleTimeoutMinutes: cfg.SessionIdleTimeoutMinutes,
			BaseRPM:                   0,
			BaseRPMSource:             OpenAIOAuthProtectionSourceGlobalDisabled,
			RPMSoftLimit:              0,
		}
	}

	isBurst := cfg.BurstConcurrencyThreshold > 0 && account.Concurrency >= cfg.BurstConcurrencyThreshold

	out := OpenAIOAuthProtection{
		Enabled:                   true,
		GlobalEnabled:             true,
		PlanTier:                  tier,
		RecommendedConcurrency:    preset.RecommendedConcurrency,
		MaxSessions:               preset.MaxSessions,
		MaxSessionsSource:         OpenAIOAuthProtectionSourcePreset,
		SessionIdleTimeoutMinutes: cfg.SessionIdleTimeoutMinutes,
		BaseRPM:                   preset.BaseRPM,
		BaseRPMSource:             OpenAIOAuthProtectionSourcePreset,
	}
	if isBurst {
		out.MaxSessions = 0
		out.MaxSessionsSource = OpenAIOAuthProtectionSourceBurst
		out.BaseRPM = 0
		out.BaseRPMSource = OpenAIOAuthProtectionSourceBurst
	}

	if account.Extra != nil {
		if raw, exists := account.Extra["max_sessions"]; exists && raw != nil {
			val := parseExtraInt(raw)
			if val > 0 {
				out.MaxSessions = val
				out.MaxSessionsSource = OpenAIOAuthProtectionSourceManual
			} else {
				out.MaxSessions = 0
				out.MaxSessionsSource = OpenAIOAuthProtectionSourceDisabled
			}
		}
		if raw, exists := account.Extra["session_idle_timeout_minutes"]; exists && raw != nil {
			if val := parseExtraInt(raw); val > 0 {
				out.SessionIdleTimeoutMinutes = val
			}
		}
		if raw, exists := account.Extra["base_rpm"]; exists && raw != nil {
			val := parseExtraInt(raw)
			if val > 0 {
				out.BaseRPM = val
				out.BaseRPMSource = OpenAIOAuthProtectionSourceManual
			} else {
				out.BaseRPM = 0
				out.BaseRPMSource = OpenAIOAuthProtectionSourceDisabled
			}
		}
	}

	out.RPMSoftLimit = calcOpenAIOAuthRPMSoftLimit(out.BaseRPM, cfg.RPMSoftRatioPercent)
	return out
}

// GetEffectiveOpenAIMaxSessions 返回 OpenAI OAuth 实际生效的最大活跃会话数（0 = 关闭）。
func (a *Account) GetEffectiveOpenAIMaxSessions() int {
	return ResolveOpenAIOAuthProtection(a).MaxSessions
}

// GetEffectiveOpenAISessionIdleTimeoutMinutes 返回 OpenAI OAuth 实际生效的会话空闲窗口（分钟）。
func (a *Account) GetEffectiveOpenAISessionIdleTimeoutMinutes() int {
	p := ResolveOpenAIOAuthProtection(a)
	if p.SessionIdleTimeoutMinutes > 0 {
		return p.SessionIdleTimeoutMinutes
	}
	return openAIOAuthDefaultSessionIdleMinutes
}

// GetEffectiveOpenAIBaseRPM 返回 OpenAI OAuth 实际生效的 RPM 硬上限（0 = 关闭）。
func (a *Account) GetEffectiveOpenAIBaseRPM() int {
	return ResolveOpenAIOAuthProtection(a).BaseRPM
}

// ============================================
// 请求上下文：RPM 预取、活跃会话预取、RPM 预留与加密推理标记
// ============================================

type openAIOAuthRPMPrefetchKey struct{}
type openAIOAuthRPMPrefetchFailedKey struct{}
type openAIOAuthSessionPrefetchKey struct{}
type openAIOAuthSessionActivePrefetchKey struct{}
type openAIOAuthSessionPrefetchFailedKey struct{}
type openAIOAuthRPMReservationKey struct{}
type openAIOAuthEncryptedReasoningKey struct{}
type openAIOAuthCrossAccountSwitchKey struct{}

type openAIOAuthRPMReservation struct {
	accountID int64
	claimed   atomic.Bool
}

// WithOpenAIEncryptedReasoningContext 在请求上下文中标记请求体包含加密推理项（encrypted_content）。
func WithOpenAIEncryptedReasoningContext(ctx context.Context, hasEncrypted bool) context.Context {
	if ctx == nil || !hasEncrypted {
		return ctx
	}
	return context.WithValue(ctx, openAIOAuthEncryptedReasoningKey{}, true)
}

func openAIContextHasEncryptedReasoning(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(openAIOAuthEncryptedReasoningKey{}).(bool)
	return v
}

// WithOpenAICrossAccountSwitchContext 标记本次转发已发生跨账号切换，供发送前主动净化旧号密文。
func WithOpenAICrossAccountSwitchContext(ctx context.Context, switched bool) context.Context {
	if ctx == nil || !switched {
		return ctx
	}
	return context.WithValue(ctx, openAIOAuthCrossAccountSwitchKey{}, true)
}

func openAIContextIsCrossAccountSwitch(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(openAIOAuthCrossAccountSwitchKey{}).(bool)
	return v
}

// SetProtectionCaches 为 OpenAIGatewayService 注入账号级活跃会话缓存与 RPM 缓存。
func (s *OpenAIGatewayService) SetProtectionCaches(sessionLimitCache SessionLimitCache, rpmCache RPMCache) {
	if s == nil {
		return
	}
	s.sessionLimitCache = sessionLimitCache
	s.rpmCache = rpmCache
}

func (s *OpenAIGatewayService) withOpenAIOAuthProtectionPrefetch(ctx context.Context, accounts []Account, sessionHash string) context.Context {
	if s == nil || len(accounts) == 0 {
		return ctx
	}
	if ctx == nil {
		ctx = context.Background()
	}

	if s.rpmCache != nil {
		rpmIDs := make([]int64, 0, len(accounts))
		for i := range accounts {
			if ResolveOpenAIOAuthProtection(&accounts[i]).BaseRPM > 0 {
				rpmIDs = append(rpmIDs, accounts[i].ID)
			}
		}
		if len(rpmIDs) > 0 {
			if counts, err := s.rpmCache.GetRPMBatch(ctx, rpmIDs); err == nil && counts != nil {
				ctx = context.WithValue(ctx, openAIOAuthRPMPrefetchKey{}, counts)
			} else if err != nil {
				slog.Warn("openai_oauth_rpm_prefetch_failed_failopen",
					"accounts", len(rpmIDs),
					"error", err,
				)
				ctx = context.WithValue(ctx, openAIOAuthRPMPrefetchFailedKey{}, true)
			}
		}
	}

	if s.sessionLimitCache != nil {
		sessIDs := make([]int64, 0, len(accounts))
		timeouts := make(map[int64]time.Duration, len(accounts))
		for i := range accounts {
			p := ResolveOpenAIOAuthProtection(&accounts[i])
			if p.MaxSessions > 0 {
				sessIDs = append(sessIDs, accounts[i].ID)
				timeouts[accounts[i].ID] = time.Duration(p.SessionIdleTimeoutMinutes) * time.Minute
			}
		}
		if len(sessIDs) > 0 {
			trimmedSession := strings.TrimSpace(sessionHash)
			if ext, ok := s.sessionLimitCache.(OpenAISessionActivityCache); ok {
				if counts, active, err := ext.GetActiveSessionStatusBatch(ctx, sessIDs, timeouts, trimmedSession); err == nil && len(counts) > 0 {
					ctx = context.WithValue(ctx, openAIOAuthSessionPrefetchKey{}, counts)
					if active != nil {
						ctx = context.WithValue(ctx, openAIOAuthSessionActivePrefetchKey{}, active)
					}
				} else if err != nil {
					slog.Warn("openai_oauth_session_prefetch_failed_failopen",
						"accounts", len(sessIDs),
						"error", err,
					)
					ctx = context.WithValue(ctx, openAIOAuthSessionPrefetchFailedKey{}, true)
				}
			} else if counts, err := s.sessionLimitCache.GetActiveSessionCountBatch(ctx, sessIDs, timeouts); err == nil && len(counts) > 0 {
				ctx = context.WithValue(ctx, openAIOAuthSessionPrefetchKey{}, counts)
			} else if err != nil {
				slog.Warn("openai_oauth_session_prefetch_failed_failopen",
					"accounts", len(sessIDs),
					"error", err,
				)
				ctx = context.WithValue(ctx, openAIOAuthSessionPrefetchFailedKey{}, true)
			}
		}
	}

	return ctx
}

func (s *OpenAIGatewayService) currentOpenAIOAuthRPM(ctx context.Context, account *Account) (int, bool) {
	if s == nil || s.rpmCache == nil || account == nil {
		return 0, false
	}
	if ctx != nil {
		if failed, _ := ctx.Value(openAIOAuthRPMPrefetchFailedKey{}).(bool); failed {
			return 0, false
		}
		if prefetched, ok := ctx.Value(openAIOAuthRPMPrefetchKey{}).(map[int64]int); ok {
			if count, exists := prefetched[account.ID]; exists {
				return count, true
			}
		}
	}
	count, err := s.rpmCache.GetRPM(ctx, account.ID)
	if err != nil {
		return 0, false
	}
	return count, true
}

// isOpenAIOAuthRPMHardAllowed 仅检查 100% BaseRPM 硬上限（达到则绝对不超发）。
func (s *OpenAIGatewayService) isOpenAIOAuthRPMHardAllowed(ctx context.Context, account *Account) bool {
	ok, _ := s.isOpenAIOAuthRPMSchedulable(ctx, account, true)
	return ok
}

// isOpenAIOAuthRPMSchedulable 检查账号当前分钟 RPM 是否允许调度。
// - current >= BaseRPM (100%): 硬停，无论新老会话均不可调度；
// - !isStickyHit && current >= RPMSoftLimit (80%): 软水线，新会话优先避让，仅留给粘性老会话（全池满时可平滑溢出）。
func (s *OpenAIGatewayService) isOpenAIOAuthRPMSchedulable(ctx context.Context, account *Account, isStickyHit bool) (bool, float64) {
	if s == nil || s.rpmCache == nil || account == nil {
		return true, 0
	}
	prot := ResolveOpenAIOAuthProtection(account)
	if !prot.Enabled || prot.BaseRPM <= 0 {
		return true, 0
	}
	current, ok := s.currentOpenAIOAuthRPM(ctx, account)
	if !ok {
		return true, 0
	}
	util := float64(current) / float64(prot.BaseRPM)
	if current >= prot.BaseRPM {
		return false, 1.0
	}
	if !isStickyHit && prot.RPMSoftLimit > 0 && current >= prot.RPMSoftLimit {
		return false, util
	}
	return true, util
}

// openAIOAuthRPMUtilization 返回账号当前 RPM 占用率（0..1），用于负载均衡排序避免单号扎堆。
func (s *OpenAIGatewayService) openAIOAuthRPMUtilization(ctx context.Context, account *Account) float64 {
	if s == nil || s.rpmCache == nil || account == nil {
		return 0
	}
	prot := ResolveOpenAIOAuthProtection(account)
	if !prot.Enabled || prot.BaseRPM <= 0 {
		return 0
	}
	current, ok := s.currentOpenAIOAuthRPM(ctx, account)
	if !ok || current <= 0 {
		return 0
	}
	util := float64(current) / float64(prot.BaseRPM)
	if util > 1 {
		util = 1
	}
	return util
}

// TryAcquireOpenAIOAuthRPMForSend 在向 OpenAI 上游实际发包前记录/扣减 1 次 RPM。
// - 当账号启用了严格 BaseRPM (>0) 时：原子检查并扣减，达到 100% 硬上限返回 ErrOpenAIOAuthRPMExhausted，绝不超发伤号；
// - 当账号为无上限（如 Team 默认不限、速刷免限、全局关闭、手动设 0 或 OpenAI API Key）时：仅原子递增 RPM 计数供面板实时观测，永不拦截。
func (s *OpenAIGatewayService) TryAcquireOpenAIOAuthRPMForSend(ctx context.Context, account *Account) error {
	if s == nil || s.rpmCache == nil || account == nil {
		return nil
	}
	if ctx != nil {
		if res, ok := ctx.Value(openAIOAuthRPMReservationKey{}).(*openAIOAuthRPMReservation); ok && res != nil && res.accountID == account.ID {
			if res.claimed.CompareAndSwap(false, true) {
				return nil
			}
		}
	}
	prot := ResolveOpenAIOAuthProtection(account)
	if !prot.Enabled || prot.BaseRPM <= 0 {
		// 纯观测模式：不限流，但仍实时记录当前分钟 RPM 供面板查看
		_, _ = s.rpmCache.IncrementRPM(ctx, account.ID)
		return nil
	}
	if strict, ok := s.rpmCache.(StrictRPMCache); ok {
		allowed, count, _, err := strict.TryAcquireRPM(ctx, account.ID, prot.BaseRPM)
		if err != nil {
			slog.Warn("openai_oauth_rpm_acquire_failed_failopen",
				"account_id", account.ID,
				"base_rpm", prot.BaseRPM,
				"error", err,
			)
			return nil
		}
		if !allowed {
			slog.Info("openai_oauth_rpm_exhausted",
				"account_id", account.ID,
				"current_rpm", count,
				"base_rpm", prot.BaseRPM,
				"plan_tier", prot.PlanTier,
			)
			return fmt.Errorf("%w: account=%d rpm=%d/%d", ErrOpenAIOAuthRPMExhausted, account.ID, count, prot.BaseRPM)
		}
		return nil
	}
	// 非严格缓存回退（主要用于单测桩）
	current, err := s.rpmCache.GetRPM(ctx, account.ID)
	if err == nil && current >= prot.BaseRPM {
		return fmt.Errorf("%w: account=%d rpm=%d/%d", ErrOpenAIOAuthRPMExhausted, account.ID, current, prot.BaseRPM)
	}
	_, _ = s.rpmCache.IncrementRPM(ctx, account.ID)
	return nil
}

// WithOpenAIOAuthRPMReservation 标记本次尝试已预扣 RPM，避免首轮双扣。
func WithOpenAIOAuthRPMReservation(ctx context.Context, account *Account) context.Context {
	if ctx == nil || account == nil {
		return ctx
	}
	return context.WithValue(ctx, openAIOAuthRPMReservationKey{}, &openAIOAuthRPMReservation{accountID: account.ID})
}

// NewOpenAIOAuthRPMFailoverError 构造可切换到其他空闲账号的本地 RPM 保护错误。
func NewOpenAIOAuthRPMFailoverError() *UpstreamFailoverError {
	return &UpstreamFailoverError{
		StatusCode:       http.StatusTooManyRequests,
		ClientStatusCode: http.StatusTooManyRequests,
		ClientMessage:    "OpenAI OAuth account RPM protection limit reached, please retry later",
	}
}

// PeekStickySessionAccountID 只读探测当前会话已绑定的粘性账号 ID（不修改缓存 TTL），用于识别跨账号切换。
func (s *OpenAIGatewayService) PeekStickySessionAccountID(ctx context.Context, groupID *int64, sessionHash string) int64 {
	if s == nil || s.cache == nil || strings.TrimSpace(sessionHash) == "" {
		return 0
	}
	id, err := s.getStickySessionAccountID(ctx, groupID, sessionHash)
	if err != nil || id <= 0 {
		return 0
	}
	return id
}

// openAIOAuthActiveSessionCount 返回预取到的账号活跃会话数（未预取或未启用返回 0，零额外 Redis RTT）。
func (s *OpenAIGatewayService) openAIOAuthActiveSessionCount(ctx context.Context, account *Account) int {
	if s == nil || account == nil || ctx == nil {
		return 0
	}
	if prefetched, ok := ctx.Value(openAIOAuthSessionPrefetchKey{}).(map[int64]int); ok {
		return prefetched[account.ID]
	}
	return 0
}

// isOpenAIOAuthSessionLimitAllowed 检查该账号在软隔离下是否仍有空闲会话槽接纳指定 sessionHash。
// 已经活跃在该账号上的会话（含同一 session-id 下的全部 Codex 子代理）永远放行。
// sub2api-z: 优先使用批量预取结果（零额外 Redis RTT），并按账号实际 idleTimeout 检查活跃性，避免 5m/15m 窗口错位。
func (s *OpenAIGatewayService) isOpenAIOAuthSessionLimitAllowed(ctx context.Context, account *Account, sessionHash string) bool {
	if s == nil || s.sessionLimitCache == nil || account == nil {
		return true
	}
	sessionHash = strings.TrimSpace(sessionHash)
	if sessionHash == "" {
		return true
	}
	prot := ResolveOpenAIOAuthProtection(account)
	if !prot.Enabled || prot.MaxSessions <= 0 {
		return true
	}
	idleTimeout := time.Duration(prot.SessionIdleTimeoutMinutes) * time.Minute

	if ctx != nil {
		if failed, _ := ctx.Value(openAIOAuthSessionPrefetchFailedKey{}).(bool); failed {
			return true
		}
		if activeMap, ok := ctx.Value(openAIOAuthSessionActivePrefetchKey{}).(map[int64]bool); ok {
			if activeMap[account.ID] {
				return true
			}
			if prefetched, okCount := ctx.Value(openAIOAuthSessionPrefetchKey{}).(map[int64]int); okCount {
				if count, exists := prefetched[account.ID]; exists {
					return count < prot.MaxSessions
				}
			}
		} else if prefetched, okCount := ctx.Value(openAIOAuthSessionPrefetchKey{}).(map[int64]int); okCount {
			if count, exists := prefetched[account.ID]; exists {
				if count < prot.MaxSessions {
					return true
				}
				// 仅在计数已满且未预取 active 集合时才单次查 Redis，避免对未满账号发多余 RTT
				if active, err := s.isOpenAIOAuthSessionActive(ctx, account.ID, sessionHash, idleTimeout); err == nil && active {
					return true
				}
				return false
			}
		}
	}

	// 未预取路径（如 Layer 1 粘性单账号检查）：按账号真实 idleTimeout 判定
	if active, err := s.isOpenAIOAuthSessionActive(ctx, account.ID, sessionHash, idleTimeout); err == nil && active {
		return true
	}
	counts, err := s.sessionLimitCache.GetActiveSessionCountBatch(ctx, []int64{account.ID}, map[int64]time.Duration{
		account.ID: idleTimeout,
	})
	if err == nil && counts != nil {
		if count, exists := counts[account.ID]; exists {
			return count < prot.MaxSessions
		}
	}
	count, err := s.sessionLimitCache.GetActiveSessionCount(ctx, account.ID)
	if err != nil {
		return true
	}
	return count < prot.MaxSessions
}

func (s *OpenAIGatewayService) isOpenAIOAuthSessionActive(ctx context.Context, accountID int64, sessionHash string, idleTimeout time.Duration) (bool, error) {
	if ext, ok := s.sessionLimitCache.(OpenAISessionActivityCache); ok {
		return ext.IsSessionActiveWithTimeout(ctx, accountID, sessionHash, idleTimeout)
	}
	return s.sessionLimitCache.IsSessionActive(ctx, accountID, sessionHash)
}

// RegisterOpenAIOAuthSession 原子登记/续期 OpenAI 账号（含 OAuth、无上限 Team/速刷、全局关闭与 API Key）的活跃会话。
// sub2api-z: 活跃会话采用「软隔离优先 + 满池平滑溢出」策略；即使当前账号不限流（如 Team 无上限、全局关闭或 API Key），
// 也会以默认空闲窗口登记活跃会话，保证管理端与「账号检测」面板可实时观测每个账号的活跃会话数。
// 返回 (allowed, newlyRegistered)：newlyRegistered 为 true 时若本轮发送失败，调用方可安全注销释放槽位。
func (s *OpenAIGatewayService) RegisterOpenAIOAuthSession(ctx context.Context, account *Account, sessionHash string) (bool, bool) {
	if s == nil || s.sessionLimitCache == nil || account == nil {
		return true, false
	}
	sessionHash = strings.TrimSpace(sessionHash)
	if sessionHash == "" {
		return true, false
	}
	idleMinutes := GetOpenAIOAuthProtectionGlobalConfig().SessionIdleTimeoutMinutes
	if idleMinutes <= 0 {
		idleMinutes = openAIOAuthDefaultSessionIdleMinutes
	}
	if account.IsOpenAIOAuthProtectionEligible() {
		if p := ResolveOpenAIOAuthProtection(account); p.SessionIdleTimeoutMinutes > 0 {
			idleMinutes = p.SessionIdleTimeoutMinutes
		}
	} else if account.Extra != nil {
		if raw, exists := account.Extra["session_idle_timeout_minutes"]; exists && raw != nil {
			if v := parseExtraInt(raw); v > 0 {
				idleMinutes = v
			}
		}
	}
	idleTimeout := time.Duration(idleMinutes) * time.Minute
	if ext, ok := s.sessionLimitCache.(OpenAISessionActivityCache); ok {
		newly, err := ext.TouchSession(ctx, account.ID, sessionHash, idleTimeout)
		if err != nil {
			slog.Warn("openai_oauth_session_touch_failed_failopen",
				"account_id", account.ID,
				"error", err,
			)
			return true, false
		}
		return true, newly
	}

	alreadyActive, _ := s.isOpenAIOAuthSessionActive(ctx, account.ID, sessionHash, idleTimeout)
	// 兼容旧版未实现 OpenAISessionActivityCache 的缓存桩：使用大上限保证平滑溢出不误拒
	if _, err := s.sessionLimitCache.RegisterSession(ctx, account.ID, sessionHash, math.MaxInt32, idleTimeout); err != nil {
		slog.Warn("openai_oauth_session_register_failed_failopen",
			"account_id", account.ID,
			"error", err,
		)
		return true, false
	}
	return true, !alreadyActive
}

// UnregisterOpenAIOAuthSession 释放失败请求刚刚占用的新活跃会话槽位。
func (s *OpenAIGatewayService) UnregisterOpenAIOAuthSession(ctx context.Context, account *Account, sessionHash string) {
	if s == nil || s.sessionLimitCache == nil || account == nil {
		return
	}
	sessionHash = strings.TrimSpace(sessionHash)
	if sessionHash == "" {
		return
	}
	bgCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = s.sessionLimitCache.UnregisterSession(bgCtx, account.ID, sessionHash)
}

// ============================================
// 分组禁子代理：识别 Codex multi-agent 请求
// ============================================

// IsCodexSubagentRequest 依据显式客户端协议元数据识别 Codex 子代理请求（不误判普通会话）。
func IsCodexSubagentRequest(c *gin.Context, body []byte) bool {
	if c != nil && c.Request != nil {
		for _, header := range []string{openAISubagentHeader, codexParentThreadIDHeader} {
			for _, value := range c.Request.Header.Values(header) {
				if strings.TrimSpace(value) != "" {
					return true
				}
			}
		}
		for _, metadata := range c.Request.Header.Values(openAIWSTurnMetadataHeader) {
			if isCodexSubagentTurnMetadata(metadata) {
				return true
			}
		}
	}
	if len(body) > 0 {
		for _, view := range []gjson.Result{gjson.ParseBytes(body), openAIRequestPayloadView(body)} {
			metadata := view.Get("client_metadata")
			if !metadata.IsObject() {
				continue
			}
			for _, key := range []string{openAISubagentHeader, codexParentThreadIDHeader, "parent_thread_id"} {
				if value := metadata.Get(key); value.Type == gjson.String && strings.TrimSpace(value.String()) != "" {
					return true
				}
			}
			turn := metadata.Get(gjsonEscapeKey(openAIWSTurnMetadataHeader))
			if (turn.Type == gjson.String || turn.IsObject()) && isCodexSubagentTurnMetadata(turn.String()) {
				return true
			}
		}
	}
	return false
}

func isCodexSubagentTurnMetadata(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	if codexSubagentKindFromMetadata(raw) != "" || codexParentThreadIDFromMetadata(raw) != "" {
		return true
	}
	if gjson.Valid(raw) {
		if v := gjson.Get(raw, "subagent"); v.Type == gjson.String && strings.TrimSpace(v.Str) != "" {
			return true
		}
	}
	return false
}

// ============================================
// 加密推理项检测与跨号主动净化
// ============================================

// HasOpenAIEncryptedReasoningInput 快速检测请求体 input 中是否包含加密推理项（encrypted_content）。
func HasOpenAIEncryptedReasoningInput(body []byte) bool {
	if len(body) == 0 {
		return false
	}
	view := openAIRequestPayloadView(body)
	input := view.Get("input")
	if !input.IsArray() {
		return false
	}
	found := false
	input.ForEach(func(_, item gjson.Result) bool {
		if !item.IsObject() {
			return true
		}
		enc := item.Get("encrypted_content")
		if enc.Type == gjson.String && strings.TrimSpace(enc.Str) != "" {
			found = true
			return false
		}
		return true
	})
	return found
}

// StripOpenAIEncryptedReasoningForCrossAccount 在跨账号切换发包前主动剥离旧账号签发的 encrypted_content，
// 保留明文 summary、消息与工具调用，避免新账号先吃一次上游 400 invalid_encrypted_content 破绽。
func StripOpenAIEncryptedReasoningForCrossAccount(body []byte) ([]byte, bool) {
	if !HasOpenAIEncryptedReasoningInput(body) {
		return body, false
	}
	var decoded map[string]any
	if err := json.Unmarshal(body, &decoded); err != nil || decoded == nil {
		return body, false
	}
	target := decoded
	if respObj, ok := decoded["response"].(map[string]any); ok {
		if t, _ := decoded["type"].(string); strings.HasPrefix(strings.ToLower(strings.TrimSpace(t)), "response.") {
			target = respObj
		}
	}
	changed := stripEncryptedContentFromInputMap(target)
	if !changed {
		return body, false
	}
	rewritten, err := json.Marshal(decoded)
	if err != nil {
		return body, false
	}
	return rewritten, true
}

func stripEncryptedContentFromInputMap(reqBody map[string]any) bool {
	if reqBody == nil {
		return false
	}
	input, ok := reqBody["input"].([]any)
	if !ok || len(input) == 0 {
		return false
	}
	changed := false
	filtered := make([]any, 0, len(input))
	for _, raw := range input {
		item, ok := raw.(map[string]any)
		if !ok {
			filtered = append(filtered, raw)
			continue
		}
		enc, hasEnc := item["encrypted_content"].(string)
		if !hasEnc || strings.TrimSpace(enc) == "" {
			filtered = append(filtered, raw)
			continue
		}
		// 仅保留带有有效明文 summary/content 的项（并删掉加密密文与耦合 id）；纯加密 reasoning 整项剔除。
		delete(item, "encrypted_content")
		changed = true
		itemType, _ := item["type"].(string)
		if itemType == "reasoning" {
			summary, hasSummary := item["summary"].([]any)
			if !hasSummary || len(summary) == 0 {
				continue
			}
			delete(item, "id")
		}
		filtered = append(filtered, item)
	}
	if changed {
		reqBody["input"] = filtered
	}
	return changed
}
