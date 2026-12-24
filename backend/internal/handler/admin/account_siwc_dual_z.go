package admin

import (
	"log/slog"
	"strconv"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// ManageSIWCBindingRequest 管理 OpenAI OAuth 账号的双授权（OA 查额度 + SIWC 打请求）绑定与通道切换。
type ManageSIWCBindingRequest struct {
	Action      string         `json:"action" binding:"required,oneof=bind_siwc bind_oa set_mode unbind_siwc"`
	Mode        string         `json:"mode"`        // action=set_mode 时可选 "siwc" | "codex"
	Activate    *bool          `json:"activate"`    // action=bind_siwc 时是否立即启用 SIWC 打请求（默认 true）
	Credentials map[string]any `json:"credentials"` // bind_siwc / bind_oa 时由 /admin/openai/exchange-code 返回的凭据
	Extra       map[string]any `json:"extra"`
}

// ManageSIWCBinding 原子绑定/解绑 SIWC 或 OA 凭据并切换推理通道（开启 SIWC 后 OA 仅查额度，停止 OA 打任何推理请求）。
// POST /api/v1/admin/accounts/:id/siwc-binding
func (h *AccountHandler) ManageSIWCBinding(c *gin.Context) {
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "Invalid account ID")
		return
	}
	var req ManageSIWCBindingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}

	ctx := c.Request.Context()
	existing, err := h.adminService.GetAccount(ctx, accountID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if !existing.IsOpenAIOAuth() || existing.IsShadow() {
		response.ErrorFrom(c, infraerrors.BadRequest("NOT_OPENAI_OAUTH", "dual OA/SIWC binding is only supported on primary OpenAI OAuth accounts"))
		return
	}

	var nextCreds map[string]any
	switch req.Action {
	case "bind_siwc":
		if len(req.Credentials) == 0 {
			response.BadRequest(c, "SIWC credentials are required")
			return
		}
		activate := true
		if req.Activate != nil {
			activate = *req.Activate
		}
		nextCreds = service.BuildSIWCDualCredentials(existing.Credentials, req.Credentials, activate)
	case "bind_oa":
		if len(req.Credentials) == 0 {
			response.BadRequest(c, "OA credentials are required")
			return
		}
		// 保持当前 SIWC 开启状态（如果账号当前在用 SIWC，绑定 OA 仅补齐查额度能力，绝不切回 OA 打请求）
		keepSIWC := existing.IsOpenAISIWC()
		nextCreds = service.BuildOADualCredentials(existing.Credentials, req.Credentials, keepSIWC)
	case "set_mode":
		mode := strings.ToLower(strings.TrimSpace(req.Mode))
		nextCreds = make(map[string]any, len(existing.Credentials)+1)
		for k, v := range existing.Credentials {
			nextCreds[k] = v
		}
		switch mode {
		case "siwc":
			if !existing.HasOpenAISIWCCredentials() {
				response.BadRequest(c, "请先为该账号绑定 SIWC 授权，再开启 SIWC 打请求")
				return
			}
			nextCreds["auth_mode"] = service.OpenAIAuthModeSIWC
		case "codex", "oa", "":
			if !existing.HasOpenAIOACredentials() {
				response.BadRequest(c, "该账号尚未绑定普通 OA 授权，请先绑定 OA 授权后再切换")
				return
			}
			delete(nextCreds, "auth_mode")
		default:
			response.BadRequest(c, "Invalid mode: expected siwc or codex")
			return
		}
	case "unbind_siwc":
		if !existing.HasOpenAIOACredentials() {
			response.BadRequest(c, "纯 SIWC 账号未绑定普通 OA，无法直接解绑 SIWC；请先绑定 OA 授权")
			return
		}
		nextCreds = make(map[string]any, len(existing.Credentials))
		for k, v := range existing.Credentials {
			switch k {
			case "auth_mode", "siwc_access_token", "siwc_refresh_token", "siwc_id_token", "siwc_expires_at",
				"siwc_client_id", "siwc_device_id", "siwc_subject", "siwc_scope", "siwc_earliest_refresh_at", "siwc_last_refresh":
				continue
			default:
				nextCreds[k] = v
			}
		}
	}

	nextCreds = service.SanitizeStoredCredentials(existing.Platform, nextCreds)
	updatedAccount, err := h.adminService.UpdateAccount(ctx, accountID, &service.UpdateAccountInput{
		Type:        existing.Type,
		Credentials: nextCreds,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if len(req.Extra) > 0 {
		if extraErr := h.adminService.UpdateAccountExtra(ctx, accountID, req.Extra); extraErr != nil {
			slog.Warn("siwc_binding.update_extra_failed", "account_id", accountID, "err", extraErr)
		}
	}
	if req.Action == "bind_siwc" || req.Action == "bind_oa" || req.Action == "set_mode" {
		if cleared, clearErr := h.adminService.ClearAccountError(ctx, accountID); clearErr == nil && cleared != nil {
			updatedAccount = cleared
		}
	}
	if h.tokenCacheInvalidator != nil {
		if invErr := h.tokenCacheInvalidator.InvalidateToken(ctx, updatedAccount); invErr != nil {
			slog.Warn("siwc_binding.invalidate_token_failed", "account_id", accountID, "err", invErr)
		}
	}
	response.Success(c, h.buildAccountResponseWithRuntime(ctx, updatedAccount))
}
