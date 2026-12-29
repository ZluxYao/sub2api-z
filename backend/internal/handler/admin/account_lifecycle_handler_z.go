package admin

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// sub2api-z: 账号生命周期管理与历史复盘管理面处理器。

type AccountLifecycleHandler struct {
	lifecycleService *service.AccountLifecycleService
}

func NewAccountLifecycleHandler(lifecycleService *service.AccountLifecycleService) *AccountLifecycleHandler {
	return &AccountLifecycleHandler{
		lifecycleService: lifecycleService,
	}
}

// List handles GET /api/v1/admin/account-lifecycle
func (h *AccountLifecycleHandler) List(c *gin.Context) {
	if h == nil || h.lifecycleService == nil {
		response.Error(c, http.StatusServiceUnavailable, "Account lifecycle service unavailable")
		return
	}

	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	startDate, endDate, err := parseLifecycleDateBounds(c.Query("start_date"), c.Query("end_date"))
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}

	filter := service.AccountLifecycleListFilter{
		Stage:         c.DefaultQuery("stage", service.LifecycleStagePaidActive),
		Range:         c.DefaultQuery("range", service.LifecycleRangeAll),
		StartDate:     startDate,
		EndDate:       endDate,
		Platform:      c.Query("platform"),
		AccountType:   c.Query("type"),
		Status:        c.Query("status"),
		MonitorStatus: c.Query("monitor_status"),
		ArchiveReason: c.Query("archive_reason"),
		SourceBatch:   c.Query("source_batch"),
		Search:        c.Query("search"),
		SortBy:        c.Query("sort_by"),
		SortOrder:     c.Query("sort_order"),
		Page:          page,
		PageSize:      pageSize,
	}

	result, err := h.lifecycleService.ListAccounts(c.Request.Context(), filter)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

// GetDetail handles GET /api/v1/admin/account-lifecycle/:id
func (h *AccountLifecycleHandler) GetDetail(c *gin.Context) {
	if h == nil || h.lifecycleService == nil {
		response.Error(c, http.StatusServiceUnavailable, "Account lifecycle service unavailable")
		return
	}
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || accountID <= 0 {
		response.BadRequest(c, "Invalid account ID")
		return
	}
	startDate, endDate, err := parseLifecycleDateBounds(c.Query("start_date"), c.Query("end_date"))
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	eventLimit, _ := strconv.Atoi(c.DefaultQuery("event_limit", "50"))
	rangeKey := c.DefaultQuery("range", service.LifecycleRangeAll)

	detail, err := h.lifecycleService.GetDetail(c.Request.Context(), accountID, rangeKey, startDate, endDate, eventLimit)
	if err != nil {
		if errors.Is(err, service.ErrAccountNotFound) {
			response.NotFound(c, "Account lifecycle profile not found")
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, detail)
}

// ListEvents handles GET /api/v1/admin/account-lifecycle/:id/events
func (h *AccountLifecycleHandler) ListEvents(c *gin.Context) {
	if h == nil || h.lifecycleService == nil {
		response.Error(c, http.StatusServiceUnavailable, "Account lifecycle service unavailable")
		return
	}
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || accountID <= 0 {
		response.BadRequest(c, "Invalid account ID")
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "30"))
	eventType := c.Query("event_type")

	items, total, err := h.lifecycleService.ListEvents(c.Request.Context(), accountID, eventType, page, pageSize)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Paginated(c, items, total, page, pageSize)
}

type updateLifecyclePlanStageRequest struct {
	Plan   string `json:"plan"`
	At     string `json:"at"`
	Note   string `json:"note"`
	Source string `json:"source"`
}

type updateAccountLifecycleProfileRequest struct {
	ArchiveReason       *string                           `json:"archive_reason"`
	ReviewNotes         *string                           `json:"review_notes"`
	RegisteredAt        *string                           `json:"registered_at"`
	ClearRegisteredAt   bool                              `json:"clear_registered_at"`
	UpgradeStatus       *string                           `json:"upgrade_status"`
	SourceBatch         *string                           `json:"source_batch"`
	MonthlyCost         *float64                          `json:"monthly_cost"`
	ClearMonthlyCost    bool                              `json:"clear_monthly_cost"`
	MonthlyCostCurrency *string                           `json:"monthly_cost_currency"`
	AccountEmail        *string                           `json:"account_email"`
	PlanHistory         *[]updateLifecyclePlanStageRequest `json:"plan_history"`
}

// UpdateProfile handles PATCH /api/v1/admin/account-lifecycle/:id/profile
func (h *AccountLifecycleHandler) UpdateProfile(c *gin.Context) {
	if h == nil || h.lifecycleService == nil {
		response.Error(c, http.StatusServiceUnavailable, "Account lifecycle service unavailable")
		return
	}
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || accountID <= 0 {
		response.BadRequest(c, "Invalid account ID")
		return
	}

	var req updateAccountLifecycleProfileRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request payload: "+err.Error())
		return
	}

	input := &service.UpdateAccountLifecycleProfileInput{
		ArchiveReason:       req.ArchiveReason,
		ReviewNotes:         req.ReviewNotes,
		ClearRegisteredAt:   req.ClearRegisteredAt,
		UpgradeStatus:       req.UpgradeStatus,
		SourceBatch:         req.SourceBatch,
		MonthlyCost:         req.MonthlyCost,
		ClearMonthlyCost:    req.ClearMonthlyCost,
		MonthlyCostCurrency: req.MonthlyCostCurrency,
		AccountEmail:        req.AccountEmail,
	}
	if req.PlanHistory != nil {
		input.UpdatePlanHistory = true
		stages := make([]service.AccountLifecyclePlanStage, 0, len(*req.PlanHistory))
		for _, item := range *req.PlanHistory {
			parsedAt, parseErr := parseFlexibleLifecycleTimestamp(strings.TrimSpace(item.At))
			if parseErr != nil {
				response.BadRequest(c, "Invalid plan_history timestamp (expected YYYY-MM-DD or RFC3339)")
				return
			}
			stages = append(stages, service.AccountLifecyclePlanStage{
				Plan:   item.Plan,
				At:     parsedAt,
				Note:   item.Note,
				Source: item.Source,
			})
		}
		input.PlanHistory = stages
	}
	if req.RegisteredAt != nil {
		raw := strings.TrimSpace(*req.RegisteredAt)
		if raw == "" {
			input.ClearRegisteredAt = true
		} else {
			parsed, parseErr := parseFlexibleLifecycleTimestamp(raw)
			if parseErr != nil {
				response.BadRequest(c, "Invalid registered_at format (expected YYYY-MM-DD or RFC3339)")
				return
			}
			input.RegisteredAt = &parsed
		}
	}

	updated, err := h.lifecycleService.UpdateProfile(c.Request.Context(), accountID, input)
	if err != nil {
		if errors.Is(err, service.ErrAccountNotFound) {
			response.NotFound(c, "Account lifecycle profile not found")
			return
		}
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, updated)
}

type triggerLifecycleSyncRequest struct {
	FullBackfill bool `json:"full_backfill"`
}

// TriggerSync handles POST /api/v1/admin/account-lifecycle/sync
func (h *AccountLifecycleHandler) TriggerSync(c *gin.Context) {
	if h == nil || h.lifecycleService == nil {
		response.Error(c, http.StatusServiceUnavailable, "Account lifecycle service unavailable")
		return
	}
	var req triggerLifecycleSyncRequest
	_ = c.ShouldBindJSON(&req)

	res, err := h.lifecycleService.Sync(c.Request.Context(), req.FullBackfill)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, res)
}

// GetWeComReportConfig handles GET /api/v1/admin/account-lifecycle/wecom-report
func (h *AccountLifecycleHandler) GetWeComReportConfig(c *gin.Context) {
	if h == nil || h.lifecycleService == nil {
		response.Error(c, http.StatusServiceUnavailable, "Account lifecycle service unavailable")
		return
	}
	view, err := h.lifecycleService.GetWeComDailyReportConfig(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, view)
}

// UpdateWeComReportConfig handles PUT /api/v1/admin/account-lifecycle/wecom-report
func (h *AccountLifecycleHandler) UpdateWeComReportConfig(c *gin.Context) {
	if h == nil || h.lifecycleService == nil {
		response.Error(c, http.StatusServiceUnavailable, "Account lifecycle service unavailable")
		return
	}
	var req service.UpdateWeComDailyReportInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid WeCom report settings payload")
		return
	}
	view, err := h.lifecycleService.UpdateWeComDailyReportConfig(c.Request.Context(), &req)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, view)
}

type testWeComReportRequest struct {
	WebhookURL        string `json:"webhook_url"`
	ExpiringDays      int    `json:"expiring_days"`
	UpgradeStreakDays int    `json:"upgrade_streak_days"`
	IncludePanorama   *bool  `json:"include_panorama"`
	ReportMode        string `json:"report_mode"`
	CustomTemplate    string `json:"custom_template"`
}

// TestWeComReport handles POST /api/v1/admin/account-lifecycle/wecom-report/test
func (h *AccountLifecycleHandler) TestWeComReport(c *gin.Context) {
	if h == nil || h.lifecycleService == nil {
		response.Error(c, http.StatusServiceUnavailable, "Account lifecycle service unavailable")
		return
	}
	var req testWeComReportRequest
	_ = c.ShouldBindJSON(&req)
	md, err := h.lifecycleService.SendWeComDailyReportNow(c.Request.Context(), req.WebhookURL, req.ExpiringDays, req.UpgradeStreakDays, req.IncludePanorama, req.ReportMode, req.CustomTemplate)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, gin.H{
		"sent":     true,
		"markdown": md,
	})
}

// GetPanorama handles GET /api/v1/admin/account-lifecycle/panorama
func (h *AccountLifecycleHandler) GetPanorama(c *gin.Context) {
	if h == nil || h.lifecycleService == nil {
		response.Error(c, http.StatusServiceUnavailable, "Account lifecycle service unavailable")
		return
	}
	days, _ := strconv.Atoi(c.DefaultQuery("days", "30"))
	data, err := h.lifecycleService.GetPanorama(c.Request.Context(), days)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, data)
}

// GetPanoramaPNG handles GET /api/v1/admin/account-lifecycle/panorama.png
func (h *AccountLifecycleHandler) GetPanoramaPNG(c *gin.Context) {
	if h == nil || h.lifecycleService == nil {
		response.Error(c, http.StatusServiceUnavailable, "Account lifecycle service unavailable")
		return
	}
	days, _ := strconv.Atoi(c.DefaultQuery("days", "30"))
	pngBytes, _, err := h.lifecycleService.RenderPanoramaImage(c.Request.Context(), days)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, "image/png", pngBytes)
}

// ExportMigration handles GET /api/v1/admin/account-lifecycle/export-migration
func (h *AccountLifecycleHandler) ExportMigration(c *gin.Context) {
	if h == nil || h.lifecycleService == nil {
		response.Error(c, http.StatusServiceUnavailable, "Account lifecycle service unavailable")
		return
	}
	filter := service.NormalizeLifecycleMigrationFilter(service.LifecycleMigrationExportFilter{
		Scope:    c.DefaultQuery("scope", service.LifecycleStageAll),
		Platform: c.DefaultQuery("platform", service.PlatformOpenAI),
	})
	bundle, err := h.lifecycleService.ExportMigrationBundle(c.Request.Context(), filter)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	filename := "sub2api-lifecycle-migration-" + filter.Scope + "-" + time.Now().In(timezone.Location()).Format("20060102-150405") + ".json"
	c.Header("Cache-Control", "no-store")
	c.Header("Content-Disposition", `attachment; filename="`+filename+`"`)
	c.JSON(http.StatusOK, bundle)
}

func parseLifecycleDateBounds(startStr, endStr string) (*time.Time, *time.Time, error) {
	startStr = strings.TrimSpace(startStr)
	endStr = strings.TrimSpace(endStr)
	var startPtr, endPtr *time.Time
	if startStr != "" {
		t, err := time.ParseInLocation("2006-01-02", startStr, timezone.Location())
		if err != nil {
			return nil, nil, errors.New("invalid start_date format, expected YYYY-MM-DD")
		}
		startPtr = &t
	}
	if endStr != "" {
		t, err := time.ParseInLocation("2006-01-02", endStr, timezone.Location())
		if err != nil {
			return nil, nil, errors.New("invalid end_date format, expected YYYY-MM-DD")
		}
		endPtr = &t
	}
	return startPtr, endPtr, nil
}

func parseFlexibleLifecycleTimestamp(raw string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t, nil
	}
	if t, err := time.ParseInLocation("2006-01-02", raw, timezone.Location()); err == nil {
		return t, nil
	}
	return time.Time{}, errors.New("invalid timestamp")
}
