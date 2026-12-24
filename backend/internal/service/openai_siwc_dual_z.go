package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
)

// sub2api-z: OpenAI OAuth 同账号双授权（OA 仅用于查 5h/7d 额度与套餐 + SIWC 专职打全部推理与探针请求）。
//
// 凭据布局（零新表、零 SQL 迁移、完全兼容既有纯 OA 与纯 SIWC 账号）：
//   - 标准键（access_token / refresh_token / id_token / expires_at / client_id / plan_type / subscription_expires_at / chatgpt_account_id）：
//     在双授权账号上始终存放普通 Codex OAuth (OA) 凭据，开启 SIWC 后**绝不用于打推理请求**，仅用于 /wham/usage 查额度与重置券；
//   - 独立 SIWC 键（siwc_access_token / siwc_refresh_token / siwc_id_token / siwc_expires_at / siwc_client_id / siwc_device_id / siwc_subject / siwc_scope / siwc_earliest_refresh_at）：
//     始终存放 SIWC 凭据；对于历史单授权纯 SIWC 账号（未填 siwc_access_token），GetSIWC* 自动兼容回落到顶层键；
//   - auth_mode="siwc" 为通道开关：开启后所有推理/WS/测试/探针 100% 走 SIWC，关闭后一键切回 OA 且两边凭据均完整保留。

const (
	siwcAccessTokenCredKey        = "siwc_access_token"
	siwcRefreshTokenCredKey       = "siwc_refresh_token"
	siwcIDTokenCredKey            = "siwc_id_token"
	siwcExpiresAtCredKey          = "siwc_expires_at"
	siwcClientIDCredKey           = "siwc_client_id"
	siwcDeviceIDDualCredKey       = "siwc_device_id"
	siwcScopeDualCredKey          = "siwc_scope"
	siwcEarliestRefreshDualKey    = "siwc_earliest_refresh_at"
	siwcLastRefreshCredKey        = "siwc_last_refresh"
	siwcEligibilityCredKey        = "siwc_eligibility"
	siwcEligibilityErrorCredKey   = "siwc_eligibility_error"
	siwcCheckedAtCredKey          = "siwc_checked_at"
	siwcAgentNameCredKey          = "siwc_agent_name"
	openAIOAQuotaTokenCachePrefix = "openai:account:oa:"

	// SIWC 资格验证状态：授权后默认待验证，手动验证通过（200）才可启用，403 明确标红。
	SIWCEligibilityUnverified = "unverified"
	SIWCEligibilityVerified   = "verified"
	SIWCEligibilityIneligible = "ineligible"
)

// GetSIWCEligibility 返回该账号 SIWC 验证状态（unverified / verified / ineligible，未绑定返回空串）。
func (a *Account) GetSIWCEligibility() string {
	if a == nil || !a.HasOpenAISIWCCredentials() {
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(a.GetCredential(siwcEligibilityCredKey))) {
	case SIWCEligibilityVerified:
		return SIWCEligibilityVerified
	case SIWCEligibilityIneligible:
		return SIWCEligibilityIneligible
	case SIWCEligibilityUnverified:
		return SIWCEligibilityUnverified
	default:
		return SIWCEligibilityUnverified
	}
}

// GetSIWCEligibilityError 返回最近一次 SIWC 验证/运行期 403 错误详情。
func (a *Account) GetSIWCEligibilityError() string {
	if a == nil || !a.HasOpenAISIWCCredentials() {
		return ""
	}
	return strings.TrimSpace(a.GetCredential(siwcEligibilityErrorCredKey))
}

// GetSIWCCheckedAt 返回最近一次 SIWC 验证时间（RFC3339）。
func (a *Account) GetSIWCCheckedAt() string {
	if a == nil || !a.HasOpenAISIWCCredentials() {
		return ""
	}
	return strings.TrimSpace(a.GetCredential(siwcCheckedAtCredKey))
}

// GetSIWCAgentName 返回该账号 SIWC 注册应用标识（默认 OpenClaw，与授权页 agent_name_hint 保持一致）。
func (a *Account) GetSIWCAgentName() string {
	if a != nil {
		if name := strings.TrimSpace(a.GetCredential(siwcAgentNameCredKey)); name != "" {
			return name
		}
	}
	return openai.SIWCAgentNameHint
}

// OpenAIOAQuotaTokenCacheKey 返回双授权账号 OA 查额度专用缓存键（与 SIWC 推理缓存键完全隔离）。
func OpenAIOAQuotaTokenCacheKey(account *Account) string {
	return openAIOAQuotaTokenCachePrefix + strconv.FormatInt(account.ID, 10)
}

func (a *Account) hasDedicatedSIWCCreds() bool {
	if a == nil || !a.IsOpenAIOAuth() {
		return false
	}
	return strings.TrimSpace(a.GetCredential(siwcAccessTokenCredKey)) != "" ||
		strings.TrimSpace(a.GetCredential(siwcRefreshTokenCredKey)) != ""
}

// HasOpenAISIWCCredentials 报告该 OpenAI OAuth 账号是否绑定了 SIWC 凭据（含双授权与纯 SIWC）。
func (a *Account) HasOpenAISIWCCredentials() bool {
	if a == nil || !a.IsOpenAIOAuth() {
		return false
	}
	if a.hasDedicatedSIWCCreds() {
		return true
	}
	return a.IsOpenAISIWC() &&
		(strings.TrimSpace(a.GetCredential("access_token")) != "" ||
			strings.TrimSpace(a.GetCredential("refresh_token")) != "")
}

// HasOpenAIOACredentials 报告该 OpenAI OAuth 账号是否绑定了普通 Codex OAuth (OA) 凭据（用于查额度/套餐或 OA 通道）。
func (a *Account) HasOpenAIOACredentials() bool {
	if a == nil || !a.IsOpenAIOAuth() {
		return false
	}
	// 纯 SIWC 账号的顶层 access_token 实际是 SIWC 令牌，不能当 OA 凭据用
	if a.IsOpenAISIWC() && !a.hasDedicatedSIWCCreds() {
		return false
	}
	return strings.TrimSpace(a.GetCredential("access_token")) != "" ||
		strings.TrimSpace(a.GetCredential("refresh_token")) != ""
}

// IsOpenAIDualAuth 报告该账号是否同时绑定了 OA 与 SIWC 双授权。
func (a *Account) IsOpenAIDualAuth() bool {
	return a.HasOpenAIOACredentials() && a.HasOpenAISIWCCredentials()
}

// GetSIWCAccessToken 返回 SIWC 推理访问令牌（优先独立 siwc_access_token，兼容纯 SIWC 顶层键）。
func (a *Account) GetSIWCAccessToken() string {
	if a == nil || !a.IsOpenAIOAuth() {
		return ""
	}
	if tok := strings.TrimSpace(a.GetCredential(siwcAccessTokenCredKey)); tok != "" {
		return tok
	}
	if a.IsOpenAISIWC() && !a.hasDedicatedSIWCCreds() {
		return strings.TrimSpace(a.GetCredential("access_token"))
	}
	return ""
}

// GetSIWCRefreshToken 返回 SIWC 刷新令牌。
func (a *Account) GetSIWCRefreshToken() string {
	if a == nil || !a.IsOpenAIOAuth() {
		return ""
	}
	if tok := strings.TrimSpace(a.GetCredential(siwcRefreshTokenCredKey)); tok != "" {
		return tok
	}
	if a.IsOpenAISIWC() && !a.hasDedicatedSIWCCreds() {
		return strings.TrimSpace(a.GetCredential("refresh_token"))
	}
	return ""
}

// GetSIWCIDToken 返回 SIWC OIDC ID Token。
func (a *Account) GetSIWCIDToken() string {
	if a == nil || !a.IsOpenAIOAuth() {
		return ""
	}
	if tok := strings.TrimSpace(a.GetCredential(siwcIDTokenCredKey)); tok != "" {
		return tok
	}
	if a.IsOpenAISIWC() && !a.hasDedicatedSIWCCreds() {
		return strings.TrimSpace(a.GetCredential("id_token"))
	}
	return ""
}

// GetSIWCClientID 返回 SIWC 动态签发的 client_id。
func (a *Account) GetSIWCClientID() string {
	if a == nil || !a.IsOpenAIOAuth() {
		return ""
	}
	if cid := strings.TrimSpace(a.GetCredential(siwcClientIDCredKey)); cid != "" {
		return cid
	}
	if a.IsOpenAISIWC() && !a.hasDedicatedSIWCCreds() {
		return strings.TrimSpace(a.GetCredential("client_id"))
	}
	return ""
}

// GetSIWCDeviceID 返回 SIWC host/device UUID。
func (a *Account) GetSIWCDeviceID() string {
	if a == nil || !a.IsOpenAIOAuth() {
		return ""
	}
	if did := strings.TrimSpace(a.GetCredential(siwcDeviceIDDualCredKey)); did != "" {
		return did
	}
	return strings.TrimSpace(a.GetCredential(siwcDeviceIDCredentialKey))
}

// GetSIWCScope 返回 SIWC 授权 scope。
func (a *Account) GetSIWCScope() string {
	if a == nil || !a.IsOpenAIOAuth() {
		return ""
	}
	if sc := strings.TrimSpace(a.GetCredential(siwcScopeDualCredKey)); sc != "" {
		return sc
	}
	return strings.TrimSpace(a.GetCredential(siwcScopeCredentialKey))
}

// GetSIWCExpiresAt 返回 SIWC access_token 的过期时间。
func (a *Account) GetSIWCExpiresAt() *time.Time {
	if a == nil || !a.IsOpenAIOAuth() {
		return nil
	}
	if ts := a.GetCredentialAsTime(siwcExpiresAtCredKey); ts != nil {
		return ts
	}
	if a.IsOpenAISIWC() && !a.hasDedicatedSIWCCreds() {
		return a.GetCredentialAsTime("expires_at")
	}
	return nil
}

// GetOpenAIOAAccessToken 返回普通 OA（Codex）access_token，供额度查询与 OA 通道使用。
func (a *Account) GetOpenAIOAAccessToken() string {
	if !a.HasOpenAIOACredentials() {
		return ""
	}
	return strings.TrimSpace(a.GetCredential("access_token"))
}

// GetOpenAIOARefreshToken 返回普通 OA（Codex）refresh_token。
func (a *Account) GetOpenAIOARefreshToken() string {
	if !a.HasOpenAIOACredentials() {
		return ""
	}
	return strings.TrimSpace(a.GetCredential("refresh_token"))
}

// GetOpenAIOAExpiresAt 返回普通 OA（Codex）过期时间。
func (a *Account) GetOpenAIOAExpiresAt() *time.Time {
	if !a.HasOpenAIOACredentials() {
		return nil
	}
	return a.GetCredentialAsTime("expires_at")
}

// GetOpenAIActiveExpiresAt 返回当前生效通道（SIWC 开启时为 SIWC，否则为 OA）的过期时间。
func (a *Account) GetOpenAIActiveExpiresAt() *time.Time {
	if a == nil {
		return nil
	}
	if a.IsOpenAISIWC() {
		return a.GetSIWCExpiresAt()
	}
	return a.GetCredentialAsTime("expires_at")
}

func cloneCredentialsMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in)+12)
	for k, v := range in {
		out[k] = v
	}
	return out
}

func credStr(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	s, _ := m[key].(string)
	return strings.TrimSpace(s)
}

func formatExpiresAtValue(raw any) string {
	switch v := raw.(type) {
	case string:
		return strings.TrimSpace(v)
	case int64:
		if v > 0 {
			return time.Unix(v, 0).Format(time.RFC3339)
		}
	case float64:
		if v > 0 {
			return time.Unix(int64(v), 0).Format(time.RFC3339)
		}
	}
	return ""
}

// migrateLegacyPureSIWCInPlace 把历史纯 SIWC 账号顶层令牌迁移到独立 siwc_* 键，避免后续绑定 OA 时覆盖丢失。
func migrateLegacyPureSIWCInPlace(creds map[string]any) {
	if creds == nil {
		return
	}
	if !strings.EqualFold(credStr(creds, openAIAuthModeCredentialKey), OpenAIAuthModeSIWC) {
		return
	}
	if credStr(creds, siwcAccessTokenCredKey) != "" || credStr(creds, siwcRefreshTokenCredKey) != "" {
		return
	}
	copyIfSet := func(src, dst string) {
		if v, ok := creds[src]; ok && v != nil {
			if s, isStr := v.(string); !isStr || strings.TrimSpace(s) != "" {
				creds[dst] = v
			}
		}
	}
	copyIfSet("access_token", siwcAccessTokenCredKey)
	copyIfSet("refresh_token", siwcRefreshTokenCredKey)
	copyIfSet("id_token", siwcIDTokenCredKey)
	copyIfSet("expires_at", siwcExpiresAtCredKey)
	copyIfSet("client_id", siwcClientIDCredKey)
	copyIfSet(siwcDeviceIDCredentialKey, siwcDeviceIDDualCredKey)
	copyIfSet(siwcScopeCredentialKey, siwcScopeDualCredKey)
	copyIfSet(siwcEarliestRefreshCredKey, siwcEarliestRefreshDualKey)
	copyIfSet("last_refresh", siwcLastRefreshCredKey)
}

// BuildSIWCDualCredentials 将新换取的 SIWC 凭据合并入账号既有 credentials，完整保留 OA 凭据与配置。
func BuildSIWCDualCredentials(existing, incoming map[string]any, activate bool) map[string]any {
	out := cloneCredentialsMap(existing)
	migrateLegacyPureSIWCInPlace(out)

	if tok := credStr(incoming, "access_token"); tok != "" {
		out[siwcAccessTokenCredKey] = tok
	} else if tok := credStr(incoming, siwcAccessTokenCredKey); tok != "" {
		out[siwcAccessTokenCredKey] = tok
	}
	if rt := credStr(incoming, "refresh_token"); rt != "" {
		out[siwcRefreshTokenCredKey] = rt
	} else if rt := credStr(incoming, siwcRefreshTokenCredKey); rt != "" {
		out[siwcRefreshTokenCredKey] = rt
	}
	if idt := credStr(incoming, "id_token"); idt != "" {
		out[siwcIDTokenCredKey] = idt
	} else if idt := credStr(incoming, siwcIDTokenCredKey); idt != "" {
		out[siwcIDTokenCredKey] = idt
	}
	if exp := formatExpiresAtValue(incoming["expires_at"]); exp != "" {
		out[siwcExpiresAtCredKey] = exp
	} else if exp := formatExpiresAtValue(incoming[siwcExpiresAtCredKey]); exp != "" {
		out[siwcExpiresAtCredKey] = exp
	}
	if cid := credStr(incoming, "client_id"); cid != "" {
		out[siwcClientIDCredKey] = cid
	} else if cid := credStr(incoming, siwcClientIDCredKey); cid != "" {
		out[siwcClientIDCredKey] = cid
	}
	if did := credStr(incoming, siwcDeviceIDCredentialKey); did != "" {
		out[siwcDeviceIDDualCredKey] = did
		out[siwcDeviceIDCredentialKey] = did
	} else if did := credStr(incoming, siwcDeviceIDDualCredKey); did != "" {
		out[siwcDeviceIDDualCredKey] = did
		out[siwcDeviceIDCredentialKey] = did
	}
	if sub := credStr(incoming, siwcSubjectCredentialKey); sub != "" {
		out[siwcSubjectCredentialKey] = sub
	}
	if sc := credStr(incoming, siwcScopeCredentialKey); sc != "" {
		out[siwcScopeDualCredKey] = sc
		out[siwcScopeCredentialKey] = sc
	} else if sc := credStr(incoming, siwcScopeDualCredKey); sc != "" {
		out[siwcScopeDualCredKey] = sc
		out[siwcScopeCredentialKey] = sc
	}
	if er := openai.ParseSIWCEarliestRefreshAt(incoming[siwcEarliestRefreshCredKey]); er > 0 {
		s := strconv.FormatInt(er, 10)
		out[siwcEarliestRefreshDualKey] = s
		out[siwcEarliestRefreshCredKey] = s
	} else if er := openai.ParseSIWCEarliestRefreshAt(incoming[siwcEarliestRefreshDualKey]); er > 0 {
		s := strconv.FormatInt(er, 10)
		out[siwcEarliestRefreshDualKey] = s
		out[siwcEarliestRefreshCredKey] = s
	}
	if lr := credStr(incoming, "last_refresh"); lr != "" {
		out[siwcLastRefreshCredKey] = lr
	}
	if an := credStr(incoming, siwcAgentNameCredKey); an != "" {
		out[siwcAgentNameCredKey] = an
	} else if credStr(out, siwcAgentNameCredKey) == "" {
		out[siwcAgentNameCredKey] = openai.SIWCAgentNameHint
	}

	// 新绑定 SIWC 凭据默认置为待验证（若 incoming 显式携带 siwc_eligibility 则保留，如刷新路径）
	if el := credStr(incoming, siwcEligibilityCredKey); el != "" {
		out[siwcEligibilityCredKey] = el
	} else {
		out[siwcEligibilityCredKey] = SIWCEligibilityUnverified
		delete(out, siwcEligibilityErrorCredKey)
		delete(out, siwcCheckedAtCredKey)
	}

	// 仅在原账号缺失元数据时补全（避免覆盖 OA 已拿到的精准 plan_type / subscription_expires_at / chatgpt_account_id）
	for _, metaKey := range []string{"email", "chatgpt_account_id", "chatgpt_user_id", "organization_id", "plan_type"} {
		if credStr(out, metaKey) == "" {
			if val := credStr(incoming, metaKey); val != "" {
				out[metaKey] = val
			}
		}
	}

	if activate {
		out[openAIAuthModeCredentialKey] = OpenAIAuthModeSIWC
	} else if credStr(out, openAIAuthModeCredentialKey) == OpenAIAuthModeSIWC && credStr(out, "access_token") != "" {
		// 明确要求暂不启用且账号存在 OA 凭据时，保持 OA 为当前通道，等手动验证后再启用 SIWC
		delete(out, openAIAuthModeCredentialKey)
	}
	return out
}

// BuildSIWCDualCredentialsFromTokenInfo 用于刷新场景把最新 SIWC TokenInfo 写入独立 siwc_* 键而不触碰 OA 键，
// 同时完整保留既有 SIWC 验证状态（verified/ineligible）与 agent_name。
func BuildSIWCDualCredentialsFromTokenInfo(existing map[string]any, tokenInfo *OpenAITokenInfo) map[string]any {
	if tokenInfo == nil {
		return cloneCredentialsMap(existing)
	}
	incoming := map[string]any{
		"access_token":  tokenInfo.AccessToken,
		"refresh_token": tokenInfo.RefreshToken,
		"id_token":      tokenInfo.IDToken,
		"client_id":     tokenInfo.ClientID,
		"email":         tokenInfo.Email,
		"plan_type":     tokenInfo.PlanType,
	}
	if el := credStr(existing, siwcEligibilityCredKey); el != "" {
		incoming[siwcEligibilityCredKey] = el
	}
	if an := credStr(existing, siwcAgentNameCredKey); an != "" {
		incoming[siwcAgentNameCredKey] = an
	}
	if tokenInfo.ExpiresAt > 0 {
		incoming["expires_at"] = time.Unix(tokenInfo.ExpiresAt, 0).Format(time.RFC3339)
	}
	if !tokenInfo.refreshedAt.IsZero() {
		incoming["last_refresh"] = tokenInfo.refreshedAt.Format(time.RFC3339Nano)
	}
	if tokenInfo.DeviceID != "" {
		incoming[siwcDeviceIDCredentialKey] = tokenInfo.DeviceID
	}
	if tokenInfo.SIWCSubject != "" {
		incoming[siwcSubjectCredentialKey] = tokenInfo.SIWCSubject
	}
	if tokenInfo.Scope != "" {
		incoming[siwcScopeCredentialKey] = tokenInfo.Scope
	}
	if tokenInfo.EarliestRefreshAt > 0 {
		incoming[siwcEarliestRefreshCredKey] = strconv.FormatInt(tokenInfo.EarliestRefreshAt, 10)
	}
	keepActive := strings.EqualFold(credStr(existing, openAIAuthModeCredentialKey), OpenAIAuthModeSIWC)
	return BuildSIWCDualCredentials(existing, incoming, keepActive)
}

// BuildOADualCredentials 将普通 Codex OA 凭据绑定/更新到账号顶层键；若账号已有 SIWC，先迁移/保留 siwc_* 且按需保持 SIWC 为推理通道。
func BuildOADualCredentials(existing, incoming map[string]any, keepSIWCActive bool) map[string]any {
	out := cloneCredentialsMap(existing)
	migrateLegacyPureSIWCInPlace(out)

	if tok := credStr(incoming, "access_token"); tok != "" {
		out["access_token"] = tok
	}
	if rt := credStr(incoming, "refresh_token"); rt != "" {
		out["refresh_token"] = rt
	}
	if idt := credStr(incoming, "id_token"); idt != "" {
		out["id_token"] = idt
	}
	if exp := formatExpiresAtValue(incoming["expires_at"]); exp != "" {
		out["expires_at"] = exp
	}
	if cid := credStr(incoming, "client_id"); cid != "" {
		out["client_id"] = cid
	}
	if lr := credStr(incoming, "last_refresh"); lr != "" {
		out["last_refresh"] = lr
	}
	for _, metaKey := range []string{"email", "chatgpt_account_id", "chatgpt_user_id", "organization_id", "plan_type", "subscription_expires_at"} {
		if val := credStr(incoming, metaKey); val != "" {
			out[metaKey] = val
		}
	}

	if keepSIWCActive && (credStr(out, siwcAccessTokenCredKey) != "" || credStr(out, siwcRefreshTokenCredKey) != "") {
		out[openAIAuthModeCredentialKey] = OpenAIAuthModeSIWC
	} else if !keepSIWCActive {
		delete(out, openAIAuthModeCredentialKey)
	}
	return out
}

// GetOAAccessTokenForQuota 专供 OpenAIQuotaService（/wham/usage、重置券）获取普通 OA access_token。
// - 普通 OA 账号：直接复用标准 GetAccessToken；
// - 纯 SIWC 账号（未绑定 OA）：明确返回 400 提示绑定 OA，绝不拿 SIWC token 去撞 chatgpt.com；
// - 双授权账号（SIWC 开启 + 已绑定 OA）：使用 OA 独立缓存与按需刷新，不触碰 SIWC 推理凭据，OA 失效时不封禁正在服务的 SIWC 账号。
func (p *OpenAITokenProvider) GetOAAccessTokenForQuota(ctx context.Context, account *Account) (string, error) {
	if account == nil {
		return "", errors.New("account is nil")
	}
	if !account.IsOpenAISIWC() {
		return p.GetAccessToken(ctx, account)
	}
	if !account.HasOpenAIOACredentials() {
		return "", infraerrors.New(http.StatusBadRequest, "OPENAI_QUOTA_SIWC_NO_OA", "SIWC single-auth account cannot query 5h/7d quota; bind a standard OpenAI OAuth (OA) credential on this account to view quota")
	}

	cacheKey := OpenAIOAQuotaTokenCacheKey(account)
	if p != nil && p.tokenCache != nil {
		if token, err := p.tokenCache.GetAccessToken(ctx, cacheKey); err == nil && strings.TrimSpace(token) != "" {
			return token, nil
		}
	}

	oaToken := account.GetOpenAIOAAccessToken()
	oaExpires := account.GetOpenAIOAExpiresAt()
	needsRefresh := oaToken == "" || oaExpires == nil || time.Until(*oaExpires) <= openAITokenRefreshSkew
	if needsRefresh && p != nil && p.openAIOAuthService != nil && account.GetOpenAIOARefreshToken() != "" {
		refreshedCreds, tokenInfo, err := p.openAIOAuthService.RefreshOACredentialsForDualAccount(ctx, account)
		if err != nil {
			slog.Warn("openai_dual_auth_oa_quota_refresh_failed",
				"account_id", account.ID,
				"error", err,
			)
			// 如果旧 OA access_token 尚未过期，允许继续尝试本次查额度；否则返回明确错误且绝不禁用 SIWC 账号
			if oaToken == "" || (oaExpires != nil && !time.Now().Before(*oaExpires)) {
				return "", err
			}
		} else if tokenInfo != nil && strings.TrimSpace(tokenInfo.AccessToken) != "" {
			oaToken = strings.TrimSpace(tokenInfo.AccessToken)
			if tokenInfo.ExpiresAt > 0 {
				t := time.Unix(tokenInfo.ExpiresAt, 0)
				oaExpires = &t
			}
			if p.accountRepo != nil && refreshedCreds != nil {
				bgCtx := context.WithoutCancel(ctx)
				if latest, getErr := p.accountRepo.GetByID(bgCtx, account.ID); getErr == nil && latest != nil {
					latest.Credentials = BuildOADualCredentials(latest.Credentials, refreshedCreds, latest.IsOpenAISIWC())
					if err := p.accountRepo.Update(bgCtx, latest); err != nil {
						slog.Warn("openai_dual_auth_oa_quota_persist_failed", "account_id", account.ID, "error", err)
					} else {
						account.Credentials = latest.Credentials
					}
				} else if getErr != nil {
					slog.Warn("openai_dual_auth_oa_quota_persist_get_failed", "account_id", account.ID, "error", getErr)
				}
			}
		}
	}

	if oaToken == "" {
		return "", infraerrors.New(http.StatusBadGateway, "OPENAI_QUOTA_OA_TOKEN_MISSING", "OA access_token is unavailable; reauthorize OA on this account")
	}
	if p != nil && p.tokenCache != nil {
		ttl := 15 * time.Minute
		if oaExpires != nil {
			until := time.Until(*oaExpires)
			if until > openAITokenCacheSkew {
				ttl = until - openAITokenCacheSkew
			} else if until > 0 {
				ttl = until
			} else {
				ttl = time.Minute
			}
		}
		_ = p.tokenCache.SetAccessToken(ctx, cacheKey, oaToken, ttl)
	}
	return oaToken, nil
}

// RefreshOACredentialsForDualAccount 仅为双授权账号刷新普通 OA（Codex）令牌与套餐/到期元数据，
// 完整保留 siwc_* 推理凭据与 auth_mode="siwc"。
func (s *OpenAIOAuthService) RefreshOACredentialsForDualAccount(ctx context.Context, account *Account) (map[string]any, *OpenAITokenInfo, error) {
	if s == nil || account == nil || !account.HasOpenAIOACredentials() {
		return nil, nil, infraerrors.BadRequest("OPENAI_OA_CREDENTIALS_MISSING", "no OA credentials bound on this account")
	}
	proxyURL, proxyErr := resolveOpenAIBoundProxyURL(ctx, account, s.proxyRepo)
	if proxyErr != nil {
		return nil, nil, proxyErr
	}
	refreshToken := account.GetOpenAIOARefreshToken()
	if refreshToken == "" {
		return nil, nil, infraerrors.BadRequest("OPENAI_OAUTH_NO_REFRESH_TOKEN", "no OA refresh token available")
	}
	oaCtx := openai.WithCodexAuthAccount(ctx, account.ID)
	if profile, ok := resolveCodexDeviceProfile(account); ok {
		oaCtx = openai.WithCodexClientUserAgent(oaCtx, profile.UserAgent)
	}
	clientID := strings.TrimSpace(account.GetCredential("client_id"))
	tokenInfo, err := s.RefreshTokenWithClientID(oaCtx, refreshToken, proxyURL, clientID)
	if err != nil {
		return nil, nil, err
	}
	oaCreds := s.BuildAccountCredentials(tokenInfo)
	merged := BuildOADualCredentials(account.Credentials, oaCreds, account.IsOpenAISIWC())
	return merged, tokenInfo, nil
}

// ApplySIWCEligibilityResult 更新账号 SIWC 资格验证状态、错误信息与检查时间，不触碰任何令牌。
func ApplySIWCEligibilityResult(existing map[string]any, eligibility, errMsg string, checkedAt time.Time) map[string]any {
	out := cloneCredentialsMap(existing)
	if eligibility != "" {
		out[siwcEligibilityCredKey] = eligibility
	}
	if strings.TrimSpace(errMsg) != "" {
		out[siwcEligibilityErrorCredKey] = strings.TrimSpace(errMsg)
	} else {
		delete(out, siwcEligibilityErrorCredKey)
	}
	if !checkedAt.IsZero() {
		out[siwcCheckedAtCredKey] = checkedAt.UTC().Format(time.RFC3339)
	}
	return out
}

// SIWCVerifyResult 表示一次手动 SIWC 可用性/资格探测结果。
type SIWCVerifyResult struct {
	Verified    bool   `json:"verified"`
	Eligibility string `json:"eligibility"`
	StatusCode  int    `json:"status_code"`
	Model       string `json:"model,omitempty"`
	Error       string `json:"error,omitempty"`
	CheckedAt   string `json:"checked_at"`
}

var (
	siwcVerifyModelsEndpoint    = openai.SIWCResource + "/models"
	siwcVerifyResponsesEndpoint = openai.SIWCResponsesURL
)

func isSIWCResponsesCandidateModel(id string) bool {
	m := strings.ToLower(strings.TrimSpace(id))
	if m == "" {
		return false
	}
	for _, blocked := range []string{
		"image", "dall-e", "whisper", "tts", "audio", "realtime",
		"embedding", "moderation", "transcribe", "sora", "babbage", "davinci",
	} {
		if strings.Contains(m, blocked) {
			return false
		}
	}
	return strings.HasPrefix(m, "gpt-") || strings.HasPrefix(m, "o1") || strings.HasPrefix(m, "o3") || strings.HasPrefix(m, "o4") || strings.HasPrefix(m, "codex")
}

func isSIWCModelNotFoundError(statusCode int, body []byte) bool {
	if statusCode != http.StatusBadRequest && statusCode != http.StatusNotFound {
		return false
	}
	lower := strings.ToLower(string(body))
	return strings.Contains(lower, "model_not_found") ||
		strings.Contains(lower, "is not supported") ||
		strings.Contains(lower, "does not exist")
}

func appendUniqueModels(dst []string, items ...string) []string {
	seen := make(map[string]struct{}, len(dst)+len(items))
	for _, v := range dst {
		seen[strings.ToLower(v)] = struct{}{}
	}
	for _, raw := range items {
		m := strings.TrimSpace(raw)
		if m == "" || !isSIWCResponsesCandidateModel(m) {
			continue
		}
		key := strings.ToLower(m)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		dst = append(dst, m)
	}
	return dst
}

func collectAccountFallbackSIWCModels(account *Account) []string {
	var models []string
	if account != nil {
		if rawList, ok := account.Extra["openai_oauth_supported_models"].([]any); ok {
			for _, item := range rawList {
				if s, ok := item.(string); ok {
					models = appendUniqueModels(models, s)
				}
			}
		} else if rawStrs, ok := account.Extra["openai_oauth_supported_models"].([]string); ok {
			models = appendUniqueModels(models, rawStrs...)
		}
		if mapping := account.GetModelMapping(); len(mapping) > 0 {
			for _, target := range mapping {
				models = appendUniqueModels(models, target)
			}
		}
	}
	return appendUniqueModels(models, "gpt-6.3-astra", "gpt-6.2-sol", "gpt-6.1-sol", openai.DefaultTestModel)
}

// discoverSIWCVerifyModels 通过 SIWC 自身的 GET /v1/models 实时发现该账号可用模型（零硬编码过期模型）。
// 若 /v1/models 直接返回 403，则立即返回 ineligibleResult 无需再打 /v1/responses。
func (s *AccountTestService) discoverSIWCVerifyModels(
	ctx context.Context,
	account *Account,
	siwcToken, proxyURL string,
) (models []string, ineligibleErr string, ineligibleStatus int) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, siwcVerifyModelsEndpoint, nil)
	if err != nil {
		return collectAccountFallbackSIWCModels(account), "", 0
	}
	req = req.WithContext(WithHTTPUpstreamProfile(req.Context(), HTTPUpstreamProfileOpenAI))
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(siwcToken))
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", siwcUserAgent(account))

	resp, err := s.httpUpstream.Do(req, proxyURL, account.ID, account.Concurrency)
	if err != nil {
		return collectAccountFallbackSIWCModels(account), "", 0
	}
	defer func() { _ = resp.Body.Close() }()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if resp.StatusCode == http.StatusForbidden || isOpenAISIWCEligibilityRejectionBody(resp.StatusCode, body) {
		return nil, extractSIWCErrorSummary(resp.StatusCode, body), resp.StatusCode
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		var payload struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if json.Unmarshal(body, &payload) == nil {
			var preferred, others []string
			for _, item := range payload.Data {
				id := strings.TrimSpace(item.ID)
				if !isSIWCResponsesCandidateModel(id) {
					continue
				}
				lower := strings.ToLower(id)
				if strings.Contains(lower, "mini") || strings.Contains(lower, "nano") || strings.Contains(lower, "astra") || strings.Contains(lower, "sol") {
					preferred = append(preferred, id)
				} else {
					others = append(others, id)
				}
			}
			models = appendUniqueModels(models, preferred...)
			models = appendUniqueModels(models, others...)
		}
	}
	models = appendUniqueModels(models, collectAccountFallbackSIWCModels(account)...)
	return models, "", 0
}

func extractSIWCErrorSummary(statusCode int, body []byte) string {
	var parsed struct {
		Error struct {
			Code          string `json:"code"`
			Type          string `json:"type"`
			Message       string `json:"message"`
			UpstreamError struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"upstream_error"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &parsed) == nil {
		code := strings.TrimSpace(parsed.Error.Code)
		if code == "" {
			code = strings.TrimSpace(parsed.Error.UpstreamError.Code)
		}
		msg := strings.TrimSpace(parsed.Error.Message)
		if msg == "" {
			msg = strings.TrimSpace(parsed.Error.UpstreamError.Message)
		}
		if code != "" && msg != "" {
			return fmt.Sprintf("HTTP %d (%s): %s", statusCode, code, msg)
		}
		if code != "" {
			return fmt.Sprintf("HTTP %d: %s", statusCode, code)
		}
		if msg != "" {
			return fmt.Sprintf("HTTP %d: %s", statusCode, msg)
		}
	}
	snippet := strings.TrimSpace(string(body))
	if len(snippet) > 180 {
		snippet = snippet[:180] + "..."
	}
	if snippet != "" {
		return fmt.Sprintf("HTTP %d: %s", statusCode, snippet)
	}
	return fmt.Sprintf("HTTP %d", statusCode)
}

// VerifyOpenAISIWC 使用该账号已绑定的 SIWC 令牌先经 GET /v1/models 动态发现该账号当前可用模型，
// 再向官方 https://api.openai.com/v1/responses 发一次极轻量真实验证（直连 httpUpstream 绕过 Codex 插件与 OA 凭据），
// 并将 verified / ineligible(403) 状态持久化回账号。
func (s *AccountTestService) VerifyOpenAISIWC(ctx context.Context, account *Account) (*SIWCVerifyResult, *Account, error) {
	if s == nil || account == nil {
		return nil, account, infraerrors.BadRequest("INVALID_ACCOUNT", "account is nil")
	}
	if s.httpUpstream == nil {
		return nil, account, infraerrors.New(http.StatusInternalServerError, "HTTP_UPSTREAM_UNAVAILABLE", "http upstream is unavailable")
	}
	if !account.IsOpenAIOAuth() || !account.HasOpenAISIWCCredentials() {
		return nil, account, infraerrors.BadRequest("SIWC_NOT_BOUND", "该账号尚未绑定 SIWC 授权")
	}
	siwcToken := account.GetSIWCAccessToken()
	if siwcToken == "" {
		return nil, account, infraerrors.BadRequest("SIWC_TOKEN_MISSING", "SIWC access_token 缺失，请先重新授权 SIWC")
	}

	proxyURL := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxyURL = account.Proxy.URL()
	}

	probeCtx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()

	now := time.Now().UTC()
	candidates, earlyIneligibleErr, earlyStatus := s.discoverSIWCVerifyModels(probeCtx, account, siwcToken, proxyURL)
	if earlyIneligibleErr != "" {
		res := &SIWCVerifyResult{
			Verified:    false,
			Eligibility: SIWCEligibilityIneligible,
			StatusCode:  earlyStatus,
			Error:       earlyIneligibleErr,
			CheckedAt:   now.Format(time.RFC3339),
		}
		updated := s.persistSIWCEligibility(ctx, account, SIWCEligibilityIneligible, earlyIneligibleErr, now)
		return res, updated, nil
	}
	if len(candidates) > 3 {
		candidates = candidates[:3]
	}

	var lastStatus int
	var lastErr string
	var lastModel string
	for idx, modelID := range candidates {
		lastModel = modelID
		probePayload := map[string]any{
			"model":  modelID,
			"input":  []map[string]any{{"role": "user", "content": "Reply with ok."}},
			"stream": true,
			"store":  false,
		}
		rawBody, err := json.Marshal(probePayload)
		if err != nil {
			return nil, account, err
		}

		req, err := http.NewRequestWithContext(probeCtx, http.MethodPost, siwcVerifyResponsesEndpoint, bytes.NewReader(rawBody))
		if err != nil {
			return nil, account, err
		}
		req = req.WithContext(WithHTTPUpstreamProfile(req.Context(), HTTPUpstreamProfileOpenAI))
		if _, err := prepareOpenAISIWCHTTPRequest(req, nil, account, rawBody, siwcToken); err != nil {
			return nil, account, err
		}

		// 直接经 httpUpstream 出站，绝不走 OpenAI OAuth 插件/Codex TLS（即便当前 auth_mode 仍为 OA 备用态）
		resp, reqErr := s.httpUpstream.Do(req, proxyURL, account.ID, account.Concurrency)
		if reqErr != nil {
			lastStatus = 0
			lastErr = reqErr.Error()
			break
		}

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			_, _ = io.CopyN(io.Discard, resp.Body, 4096)
			_ = resp.Body.Close()
			res := &SIWCVerifyResult{
				Verified:    true,
				Eligibility: SIWCEligibilityVerified,
				StatusCode:  resp.StatusCode,
				Model:       modelID,
				CheckedAt:   now.Format(time.RFC3339),
			}
			updated := s.persistSIWCEligibility(ctx, account, SIWCEligibilityVerified, "", now)
			return res, updated, nil
		}

		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 16*1024))
		_ = resp.Body.Close()
		lastStatus = resp.StatusCode
		lastErr = extractSIWCErrorSummary(resp.StatusCode, respBody)

		if resp.StatusCode == http.StatusForbidden || isOpenAISIWCEligibilityRejectionBody(resp.StatusCode, respBody) {
			res := &SIWCVerifyResult{
				Verified:    false,
				Eligibility: SIWCEligibilityIneligible,
				StatusCode:  resp.StatusCode,
				Model:       modelID,
				Error:       lastErr,
				CheckedAt:   now.Format(time.RFC3339),
			}
			updated := s.persistSIWCEligibility(ctx, account, SIWCEligibilityIneligible, lastErr, now)
			return res, updated, nil
		}
		// 仅在模型不支持时尝试下一个候选模型
		if isSIWCModelNotFoundError(resp.StatusCode, respBody) && idx+1 < len(candidates) {
			continue
		}
		break
	}

	nextEligibility := account.GetSIWCEligibility()
	if nextEligibility != SIWCEligibilityVerified {
		nextEligibility = SIWCEligibilityUnverified
	}
	res := &SIWCVerifyResult{
		Verified:    false,
		Eligibility: nextEligibility,
		StatusCode:  lastStatus,
		Model:       lastModel,
		Error:       lastErr,
		CheckedAt:   now.Format(time.RFC3339),
	}
	updated := s.persistSIWCEligibility(ctx, account, nextEligibility, lastErr, now)
	return res, updated, nil
}

func (s *AccountTestService) persistSIWCEligibility(ctx context.Context, account *Account, eligibility, errMsg string, checkedAt time.Time) *Account {
	if s == nil || s.accountRepo == nil || account == nil {
		return account
	}
	bgCtx := context.WithoutCancel(ctx)
	latest, err := s.accountRepo.GetByID(bgCtx, account.ID)
	if err != nil || latest == nil {
		return account
	}
	latest.Credentials = ApplySIWCEligibilityResult(latest.Credentials, eligibility, errMsg, checkedAt)
	if err := s.accountRepo.Update(bgCtx, latest); err != nil {
		slog.Warn("siwc_verify.persist_failed", "account_id", account.ID, "error", err)
		return account
	}
	return latest
}

// recordSIWCIneligibleAsync 在运行期网关命中 403 subscription_sharing_user_not_eligible 时，
// 异步给账号打上 SIWC 403 无资格标识，便于管理面板一眼识别。
func (s *OpenAIGatewayService) recordSIWCIneligibleAsync(account *Account, statusCode int, body []byte) {
	if s == nil || s.accountRepo == nil || account == nil {
		return
	}
	if account.GetSIWCEligibility() == SIWCEligibilityIneligible {
		return
	}
	accountID := account.ID
	summary := extractSIWCErrorSummary(statusCode, body)
	go func() {
		bgCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		latest, err := s.accountRepo.GetByID(bgCtx, accountID)
		if err != nil || latest == nil || !latest.HasOpenAISIWCCredentials() {
			return
		}
		latest.Credentials = ApplySIWCEligibilityResult(latest.Credentials, SIWCEligibilityIneligible, summary, time.Now().UTC())
		if err := s.accountRepo.Update(bgCtx, latest); err != nil {
			slog.Warn("siwc_runtime_ineligible.persist_failed", "account_id", accountID, "error", err)
		}
	}()
}
