package admin

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// sub2api-z: 原生账号智商监控与健康分组三规则调度管理面处理器。

type AccountMonitorHandler struct {
	monitorService *service.AccountMonitorService
}

func NewAccountMonitorHandler(monitorService *service.AccountMonitorService) *AccountMonitorHandler {
	return &AccountMonitorHandler{monitorService: monitorService}
}

// GetDashboard handles GET /api/v1/admin/account-monitor/dashboard
func (h *AccountMonitorHandler) GetDashboard(c *gin.Context) {
	if h == nil || h.monitorService == nil {
		response.Error(c, http.StatusServiceUnavailable, "Account monitor service unavailable")
		return
	}
	platform := c.DefaultQuery("platform", service.MonitorPlatformOpenAI)
	data, err := h.monitorService.GetDashboard(c.Request.Context(), platform)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, data)
}

// SaveConfig handles PUT /api/v1/admin/account-monitor/config
func (h *AccountMonitorHandler) SaveConfig(c *gin.Context) {
	var cfg service.AccountMonitorConfig
	if err := c.ShouldBindJSON(&cfg); err != nil {
		response.BadRequest(c, "Invalid config payload: "+err.Error())
		return
	}
	saved, err := h.monitorService.SaveConfig(c.Request.Context(), &cfg)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, saved)
}

// ListQuestions handles GET /api/v1/admin/account-monitor/questions
func (h *AccountMonitorHandler) ListQuestions(c *gin.Context) {
	items, err := h.monitorService.ListQuestions(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, items)
}

// CreateQuestion handles POST /api/v1/admin/account-monitor/questions
func (h *AccountMonitorHandler) CreateQuestion(c *gin.Context) {
	var q service.AccountMonitorQuestion
	if err := c.ShouldBindJSON(&q); err != nil {
		response.BadRequest(c, "Invalid question payload: "+err.Error())
		return
	}
	created, err := h.monitorService.CreateQuestion(c.Request.Context(), &q)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, created)
}

// UpdateQuestion handles PUT /api/v1/admin/account-monitor/questions/:id
func (h *AccountMonitorHandler) UpdateQuestion(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid question ID")
		return
	}
	var q service.AccountMonitorQuestion
	if err := c.ShouldBindJSON(&q); err != nil {
		response.BadRequest(c, "Invalid question payload: "+err.Error())
		return
	}
	q.ID = id
	updated, err := h.monitorService.UpdateQuestion(c.Request.Context(), &q)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, updated)
}

// DeleteQuestion handles DELETE /api/v1/admin/account-monitor/questions/:id?force_unbind=true
func (h *AccountMonitorHandler) DeleteQuestion(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid question ID")
		return
	}
	forceUnbind := c.Query("force_unbind") == "true"
	if err := h.monitorService.DeleteQuestion(c.Request.Context(), id, forceUnbind); err != nil {
		var conflict *service.MonitorDeleteConflictError
		if errors.As(err, &conflict) {
			c.JSON(http.StatusConflict, gin.H{
				"code":        http.StatusConflict,
				"message":     conflict.Error(),
				"bound_names": conflict.BoundNames,
			})
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"deleted": true})
}

type reorderQuestionsRequest struct {
	IDs []int64 `json:"ids"`
}

// ReorderQuestions handles POST /api/v1/admin/account-monitor/questions/reorder
func (h *AccountMonitorHandler) ReorderQuestions(c *gin.Context) {
	var req reorderQuestionsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid reorder payload: "+err.Error())
		return
	}
	if err := h.monitorService.ReorderQuestions(c.Request.Context(), req.IDs); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"reordered": true})
}

type importQuestionsRequest struct {
	Questions  []service.AccountMonitorQuestion `json:"questions"`
	ReplaceAll bool                             `json:"replace_all"`
}

// ImportQuestions handles POST /api/v1/admin/account-monitor/questions/import
func (h *AccountMonitorHandler) ImportQuestions(c *gin.Context) {
	var req importQuestionsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid import payload: "+err.Error())
		return
	}
	created, err := h.monitorService.ImportQuestions(c.Request.Context(), req.Questions, req.ReplaceAll)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, gin.H{"imported": len(created), "questions": created})
}

// ListPolicies handles GET /api/v1/admin/account-monitor/policies
func (h *AccountMonitorHandler) ListPolicies(c *gin.Context) {
	items, err := h.monitorService.ListPolicies(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, items)
}

// CreatePolicy handles POST /api/v1/admin/account-monitor/policies
func (h *AccountMonitorHandler) CreatePolicy(c *gin.Context) {
	var p service.AccountMonitorPolicy
	if err := c.ShouldBindJSON(&p); err != nil {
		response.BadRequest(c, "Invalid policy payload: "+err.Error())
		return
	}
	created, err := h.monitorService.CreatePolicy(c.Request.Context(), &p)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, created)
}

// UpdatePolicy handles PUT /api/v1/admin/account-monitor/policies/:id
func (h *AccountMonitorHandler) UpdatePolicy(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid policy ID")
		return
	}
	var p service.AccountMonitorPolicy
	if err := c.ShouldBindJSON(&p); err != nil {
		response.BadRequest(c, "Invalid policy payload: "+err.Error())
		return
	}
	p.ID = id
	updated, err := h.monitorService.UpdatePolicy(c.Request.Context(), &p)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, updated)
}

// DeletePolicy handles DELETE /api/v1/admin/account-monitor/policies/:id?force_unbind=true
func (h *AccountMonitorHandler) DeletePolicy(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid policy ID")
		return
	}
	forceUnbind := c.Query("force_unbind") == "true"
	if err := h.monitorService.DeletePolicy(c.Request.Context(), id, forceUnbind); err != nil {
		var conflict *service.MonitorDeleteConflictError
		if errors.As(err, &conflict) {
			c.JSON(http.StatusConflict, gin.H{
				"code":        http.StatusConflict,
				"message":     conflict.Error(),
				"bound_names": conflict.BoundNames,
			})
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"deleted": true})
}

// UpdateAccount handles PATCH /api/v1/admin/account-monitor/accounts/:id
func (h *AccountMonitorHandler) UpdateAccount(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid account ID")
		return
	}
	var input service.UpdateAccountMonitorAccountInput
	if err := c.ShouldBindJSON(&input); err != nil {
		response.BadRequest(c, "Invalid account update payload: "+err.Error())
		return
	}
	updated, err := h.monitorService.UpdateAccountState(c.Request.Context(), id, &input)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, updated)
}

// BatchHealthyGroups handles POST /api/v1/admin/account-monitor/accounts/batch-healthy-groups
func (h *AccountMonitorHandler) BatchHealthyGroups(c *gin.Context) {
	var input service.BatchHealthyGroupsInput
	if err := c.ShouldBindJSON(&input); err != nil {
		response.BadRequest(c, "Invalid batch healthy groups payload: "+err.Error())
		return
	}
	res, err := h.monitorService.BatchSetHealthyGroups(c.Request.Context(), &input)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, res)
}

type probeAccountRequest struct {
	PolicyID *int64 `json:"policy_id"`
}

// ProbeAccount handles POST /api/v1/admin/account-monitor/accounts/:id/probe
func (h *AccountMonitorHandler) ProbeAccount(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid account ID")
		return
	}
	var req probeAccountRequest
	_ = c.ShouldBindJSON(&req)
	run, err := h.monitorService.ProbeAccount(c.Request.Context(), id, service.MonitorTriggerManual, req.PolicyID)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, run)
}

type batchProbeAccountsRequest struct {
	AccountIDs []int64 `json:"account_ids"`
}

// BatchProbe handles POST /api/v1/admin/account-monitor/accounts/batch-probe
func (h *AccountMonitorHandler) BatchProbe(c *gin.Context) {
	var req batchProbeAccountsRequest
	if err := c.ShouldBindJSON(&req); err != nil || len(req.AccountIDs) == 0 {
		response.BadRequest(c, "account_ids is required")
		return
	}
	results := h.monitorService.BatchProbeAccounts(c.Request.Context(), req.AccountIDs)
	response.Success(c, gin.H{"results": results})
}

// ResumeAccount handles POST /api/v1/admin/account-monitor/accounts/:id/resume
func (h *AccountMonitorHandler) ResumeAccount(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid account ID")
		return
	}
	st, err := h.monitorService.ResumeStoppedAccount(c.Request.Context(), id)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, st)
}

// ListAccountRuns handles GET /api/v1/admin/account-monitor/accounts/:id/runs
func (h *AccountMonitorHandler) ListAccountRuns(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid account ID")
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "30"))
	items, err := h.monitorService.ListRunsForAccount(c.Request.Context(), id, limit)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, items)
}

// ListDispatchLogs handles GET /api/v1/admin/account-monitor/dispatch-logs
func (h *AccountMonitorHandler) ListDispatchLogs(c *gin.Context) {
	accountID, _ := strconv.ParseInt(c.Query("account_id"), 10, 64)
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "60"))
	items, err := h.monitorService.ListDispatchLogs(c.Request.Context(), accountID, limit)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, items)
}

// PreviewLegacyImport handles GET /api/v1/admin/account-monitor/legacy-plugin/preview
func (h *AccountMonitorHandler) PreviewLegacyImport(c *gin.Context) {
	if h == nil || h.monitorService == nil {
		response.Error(c, http.StatusServiceUnavailable, "Account monitor service unavailable")
		return
	}
	preview, err := h.monitorService.PreviewLegacyPluginImport(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, preview)
}

// ImportFromLegacyPlugin handles POST /api/v1/admin/account-monitor/legacy-plugin/import
func (h *AccountMonitorHandler) ImportFromLegacyPlugin(c *gin.Context) {
	if h == nil || h.monitorService == nil {
		response.Error(c, http.StatusServiceUnavailable, "Account monitor service unavailable")
		return
	}
	var req service.LegacyPluginImportRequest
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&req); err != nil {
			response.BadRequest(c, "Invalid import request: "+err.Error())
			return
		}
	}
	result, err := h.monitorService.ImportFromLegacyPlugin(c.Request.Context(), req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

// ServeBuiltinHTTP serves the native built-in /account-monitor/ UI and /account-monitor/api/* endpoints.
func (h *AccountMonitorHandler) ServeBuiltinHTTP(c *gin.Context) {
	if h == nil || h.monitorService == nil {
		c.AbortWithStatus(http.StatusServiceUnavailable)
		return
	}
	c.Header("X-Frame-Options", "SAMEORIGIN")
	h.monitorService.BuiltinHandler().ServeHTTP(c.Writer, c.Request)
}
