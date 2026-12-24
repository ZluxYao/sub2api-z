package admin

import (
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// resolveAccountSessionIdleTimeoutForObserve 返回用于观测账号活跃会话数的空闲窗口。
// 覆盖 Anthropic OAuth、OpenAI OAuth（含无上限与全局关闭）及所有 API Key 账号。
func resolveAccountSessionIdleTimeoutForObserve(account *service.Account) time.Duration {
	if account != nil {
		if account.IsAnthropicOAuthOrSetupToken() {
			if m := account.GetSessionIdleTimeoutMinutes(); m > 0 {
				return time.Duration(m) * time.Minute
			}
		} else if account.IsOpenAIOAuthProtectionEligible() {
			if p := service.ResolveOpenAIOAuthProtection(account); p.SessionIdleTimeoutMinutes > 0 {
				return time.Duration(p.SessionIdleTimeoutMinutes) * time.Minute
			}
		}
	}
	if m := service.GetOpenAIOAuthProtectionGlobalConfig().SessionIdleTimeoutMinutes; m > 0 {
		return time.Duration(m) * time.Minute
	}
	return 5 * time.Minute
}

// GetOpenAIOAuthProtectionConfig 获取全局 OpenAI OAuth 保号护栏配置
// GET /api/v1/admin/settings/openai-oauth-protection
func (h *SettingHandler) GetOpenAIOAuthProtectionConfig(c *gin.Context) {
	cfg, err := h.settingService.GetOpenAIOAuthProtectionConfig(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, cfg)
}

// UpdateOpenAIOAuthProtectionConfig 更新全局 OpenAI OAuth 保号护栏配置（支持总开关与四档套餐默认阈值）
// PUT /api/v1/admin/settings/openai-oauth-protection
func (h *SettingHandler) UpdateOpenAIOAuthProtectionConfig(c *gin.Context) {
	// 以最新持久化配置为底绑定，避免客户端只传部分字段（如仅切换 enabled）时把其他字段置零覆盖。
	base, err := h.settingService.GetOpenAIOAuthProtectionConfig(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	req := *base
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	updated, err := h.settingService.UpdateOpenAIOAuthProtectionConfig(c.Request.Context(), req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, updated)
}
