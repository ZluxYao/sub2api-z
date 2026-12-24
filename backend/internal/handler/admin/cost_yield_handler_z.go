package admin

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// sub2api-z: 成本与产出管理面处理器。

type CostYieldHandler struct {
	costYieldService *service.CostYieldService
}

func NewCostYieldHandler(costYieldService *service.CostYieldService) *CostYieldHandler {
	return &CostYieldHandler{costYieldService: costYieldService}
}

// GetOverview handles GET /api/v1/admin/cost-yield/overview
func (h *CostYieldHandler) GetOverview(c *gin.Context) {
	if h == nil || h.costYieldService == nil {
		response.Error(c, http.StatusServiceUnavailable, "Cost & yield service unavailable")
		return
	}
	month := c.Query("month")
	startDate := c.Query("start_date")
	endDate := c.Query("end_date")
	allTime := c.Query("all_time") == "true" || c.Query("all_time") == "1"
	scope := c.DefaultQuery("scope", service.CostYieldScopeAll)
	var targetID int64
	if rawID := c.Query("target_id"); rawID != "" {
		parsed, err := strconv.ParseInt(rawID, 10, 64)
		if err != nil || parsed <= 0 {
			response.BadRequest(c, "Invalid target_id")
			return
		}
		targetID = parsed
	}

	overview, err := h.costYieldService.GetOverview(c.Request.Context(), month, startDate, endDate, allTime, scope, targetID)
	if err != nil {
		if errors.Is(err, service.ErrCostYieldInvalidInput) {
			response.BadRequest(c, err.Error())
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, overview)
}

// SearchTargets handles GET /api/v1/admin/cost-yield/targets
func (h *CostYieldHandler) SearchTargets(c *gin.Context) {
	if h == nil || h.costYieldService == nil {
		response.Error(c, http.StatusServiceUnavailable, "Cost & yield service unavailable")
		return
	}
	targetType := c.DefaultQuery("type", service.CostYieldScopeUser)
	q := c.Query("q")
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))

	items, err := h.costYieldService.SearchTargets(c.Request.Context(), targetType, q, limit)
	if err != nil {
		if errors.Is(err, service.ErrCostYieldInvalidInput) {
			response.BadRequest(c, err.Error())
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"items": items})
}

type updateCostYieldSettingsRequest struct {
	DefaultUSDToCNY    *float64 `json:"default_usd_to_cny"`
	DefaultDiscountZhe *float64 `json:"default_discount_zhe"`
}

// UpdateSettings handles PUT /api/v1/admin/cost-yield/settings
func (h *CostYieldHandler) UpdateSettings(c *gin.Context) {
	if h == nil || h.costYieldService == nil {
		response.Error(c, http.StatusServiceUnavailable, "Cost & yield service unavailable")
		return
	}
	var req updateCostYieldSettingsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request body")
		return
	}
	settings, err := h.costYieldService.UpdateSettings(c.Request.Context(), req.DefaultUSDToCNY, req.DefaultDiscountZhe)
	if err != nil {
		if errors.Is(err, service.ErrCostYieldInvalidInput) {
			response.BadRequest(c, err.Error())
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, settings)
}

// CreateEntry handles POST /api/v1/admin/cost-yield/entries
func (h *CostYieldHandler) CreateEntry(c *gin.Context) {
	if h == nil || h.costYieldService == nil {
		response.Error(c, http.StatusServiceUnavailable, "Cost & yield service unavailable")
		return
	}
	var req service.SaveCostLedgerEntryInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request body")
		return
	}
	entry, err := h.costYieldService.CreateEntry(c.Request.Context(), req)
	if err != nil {
		if errors.Is(err, service.ErrCostYieldInvalidInput) {
			response.BadRequest(c, err.Error())
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, entry)
}

// UpdateEntry handles PUT /api/v1/admin/cost-yield/entries/:id
func (h *CostYieldHandler) UpdateEntry(c *gin.Context) {
	if h == nil || h.costYieldService == nil {
		response.Error(c, http.StatusServiceUnavailable, "Cost & yield service unavailable")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid entry ID")
		return
	}
	var req service.SaveCostLedgerEntryInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request body")
		return
	}
	entry, err := h.costYieldService.UpdateEntry(c.Request.Context(), id, req)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrCostYieldInvalidInput):
			response.BadRequest(c, err.Error())
		case errors.Is(err, service.ErrCostEntryNotFound):
			response.NotFound(c, "Cost entry not found")
		default:
			response.ErrorFrom(c, err)
		}
		return
	}
	response.Success(c, entry)
}

// DeleteEntry handles DELETE /api/v1/admin/cost-yield/entries/:id
func (h *CostYieldHandler) DeleteEntry(c *gin.Context) {
	if h == nil || h.costYieldService == nil {
		response.Error(c, http.StatusServiceUnavailable, "Cost & yield service unavailable")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid entry ID")
		return
	}
	if err := h.costYieldService.DeleteEntry(c.Request.Context(), id); err != nil {
		if errors.Is(err, service.ErrCostEntryNotFound) {
			response.NotFound(c, "Cost entry not found")
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"deleted": true, "id": id})
}
