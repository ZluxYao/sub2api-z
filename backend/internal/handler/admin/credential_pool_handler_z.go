package admin

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// sub2api-z: 凭据管理与候补号池（管理员 API + 内部本地 Worker 协议接口）。

type CredentialPoolHandler struct {
	svc *service.CredentialPoolService
}

func NewCredentialPoolHandler(svc *service.CredentialPoolService) *CredentialPoolHandler {
	return &CredentialPoolHandler{svc: svc}
}

func (h *CredentialPoolHandler) GetOverview(c *gin.Context) {
	if h == nil || h.svc == nil {
		response.Error(c, http.StatusServiceUnavailable, "Credential pool service unavailable")
		return
	}
	ov, err := h.svc.GetOverview(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, ov)
}

func (h *CredentialPoolHandler) GetSettings(c *gin.Context) {
	if h == nil || h.svc == nil {
		response.Error(c, http.StatusServiceUnavailable, "Credential pool service unavailable")
		return
	}
	s, err := h.svc.GetSettings(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, s)
}

func (h *CredentialPoolHandler) UpdateSettings(c *gin.Context) {
	if h == nil || h.svc == nil {
		response.Error(c, http.StatusServiceUnavailable, "Credential pool service unavailable")
		return
	}
	var req service.UpdateCredentialPoolSettingsInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request body")
		return
	}
	s, err := h.svc.UpdateSettings(c.Request.Context(), req)
	if err != nil {
		if errors.Is(err, service.ErrCredentialPoolInvalidInput) {
			response.BadRequest(c, err.Error())
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, s)
}

func (h *CredentialPoolHandler) ResumeAutoReplenish(c *gin.Context) {
	if h == nil || h.svc == nil {
		response.Error(c, http.StatusServiceUnavailable, "Credential pool service unavailable")
		return
	}
	s, err := h.svc.ResumeAutoReplenish(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, s)
}

func (h *CredentialPoolHandler) RunCycle(c *gin.Context) {
	if h == nil || h.svc == nil {
		response.Error(c, http.StatusServiceUnavailable, "Credential pool service unavailable")
		return
	}
	summary, err := h.svc.RunCycle(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, summary)
}

func (h *CredentialPoolHandler) EnsureWorker(c *gin.Context) {
	if h == nil || h.svc == nil {
		response.Error(c, http.StatusServiceUnavailable, "Credential pool service unavailable")
		return
	}
	status := h.svc.EnsureWorker()
	response.Success(c, status)
}

func (h *CredentialPoolHandler) ListItems(c *gin.Context) {
	if h == nil || h.svc == nil {
		response.Error(c, http.StatusServiceUnavailable, "Credential pool service unavailable")
		return
	}
	status := c.DefaultQuery("status", "all")
	search := c.Query("search")
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "200"))
	items, err := h.svc.ListItems(c.Request.Context(), status, search, limit)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"items": items})
}

func (h *CredentialPoolHandler) BatchImport(c *gin.Context) {
	if h == nil || h.svc == nil {
		response.Error(c, http.StatusServiceUnavailable, "Credential pool service unavailable")
		return
	}
	var req service.BatchImportCredentialsInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request body")
		return
	}
	res, err := h.svc.BatchImportCredentials(c.Request.Context(), req)
	if err != nil {
		if errors.Is(err, service.ErrCredentialPoolInvalidInput) {
			response.BadRequest(c, err.Error())
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, res)
}

func (h *CredentialPoolHandler) BindStandbyAccounts(c *gin.Context) {
	if h == nil || h.svc == nil {
		response.Error(c, http.StatusServiceUnavailable, "Credential pool service unavailable")
		return
	}
	var req service.BindStandbyAccountsInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request body")
		return
	}
	res, err := h.svc.BindStandbyAccounts(c.Request.Context(), req)
	if err != nil {
		if errors.Is(err, service.ErrCredentialPoolInvalidInput) {
			response.BadRequest(c, err.Error())
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, res)
}

func (h *CredentialPoolHandler) UpdateItem(c *gin.Context) {
	if h == nil || h.svc == nil {
		response.Error(c, http.StatusServiceUnavailable, "Credential pool service unavailable")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid item id")
		return
	}
	var req service.UpdateCredentialItemInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request body")
		return
	}
	item, err := h.svc.UpdateItem(c.Request.Context(), id, req)
	if err != nil {
		if errors.Is(err, service.ErrCredentialPoolInvalidInput) {
			response.BadRequest(c, err.Error())
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, item)
}

func (h *CredentialPoolHandler) DeleteItem(c *gin.Context) {
	if h == nil || h.svc == nil {
		response.Error(c, http.StatusServiceUnavailable, "Credential pool service unavailable")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid item id")
		return
	}
	if err := h.svc.DeleteItem(c.Request.Context(), id); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"deleted": true})
}

func (h *CredentialPoolHandler) PromoteItem(c *gin.Context) {
	if h == nil || h.svc == nil {
		response.Error(c, http.StatusServiceUnavailable, "Credential pool service unavailable")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid item id")
		return
	}
	item, err := h.svc.PromoteItem(c.Request.Context(), id, "manual_login")
	if err != nil {
		if errors.Is(err, service.ErrCredentialPoolInvalidInput) {
			response.BadRequest(c, err.Error())
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, item)
}

func (h *CredentialPoolHandler) KickItem(c *gin.Context) {
	if h == nil || h.svc == nil {
		response.Error(c, http.StatusServiceUnavailable, "Credential pool service unavailable")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid item id")
		return
	}
	var req struct {
		ReplaceNow bool `json:"replace_now"`
	}
	_ = c.ShouldBindJSON(&req)
	summary, err := h.svc.KickItem(c.Request.Context(), id, req.ReplaceNow)
	if err != nil {
		if errors.Is(err, service.ErrCredentialPoolInvalidInput) {
			response.BadRequest(c, err.Error())
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, summary)
}

func (h *CredentialPoolHandler) ListJobs(c *gin.Context) {
	if h == nil || h.svc == nil {
		response.Error(c, http.StatusServiceUnavailable, "Credential pool service unavailable")
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	jobs, err := h.svc.ListJobs(c.Request.Context(), limit)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"items": jobs})
}

func (h *CredentialPoolHandler) ListEvents(c *gin.Context) {
	if h == nil || h.svc == nil {
		response.Error(c, http.StatusServiceUnavailable, "Credential pool service unavailable")
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "80"))
	events, err := h.svc.ListEvents(c.Request.Context(), limit)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"items": events})
}

// Internal Worker Protocol (loopback bearer token authenticated).

func (h *CredentialPoolHandler) checkWorkerAuth(c *gin.Context) bool {
	if h == nil || h.svc == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "service unavailable"})
		return false
	}
	if !h.svc.ValidateWorkerToken(c.GetHeader("Authorization")) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid worker token"})
		return false
	}
	return true
}

func (h *CredentialPoolHandler) WorkerClaim(c *gin.Context) {
	if !h.checkWorkerAuth(c) {
		return
	}
	var req struct {
		WorkerID string `json:"worker_id"`
	}
	_ = c.ShouldBindJSON(&req)
	claimed, err := h.svc.WorkerClaim(c.Request.Context(), req.WorkerID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if claimed == nil {
		c.JSON(http.StatusOK, gin.H{"job": nil})
		return
	}
	c.JSON(http.StatusOK, gin.H{"job": claimed})
}

func (h *CredentialPoolHandler) WorkerProgress(c *gin.Context) {
	if !h.checkWorkerAuth(c) {
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid job id"})
		return
	}
	var req service.WorkerProgressInput
	_ = c.ShouldBindJSON(&req)
	if err := h.svc.WorkerProgress(c.Request.Context(), id, req); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *CredentialPoolHandler) WorkerComplete(c *gin.Context) {
	if !h.checkWorkerAuth(c) {
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid job id"})
		return
	}
	var req service.WorkerCompleteJobInput
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid payload"})
		return
	}
	if err := h.svc.WorkerComplete(c.Request.Context(), id, req); err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *CredentialPoolHandler) WorkerFail(c *gin.Context) {
	if !h.checkWorkerAuth(c) {
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid job id"})
		return
	}
	var req service.WorkerFailJobInput
	_ = c.ShouldBindJSON(&req)
	_ = h.svc.WorkerFail(c.Request.Context(), id, req)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}
