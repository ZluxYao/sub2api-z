package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type handlerTestLifecycleRepo struct {
	syncState map[string]string
	profile   *service.AccountLifecycleProfile
}

func (r *handlerTestLifecycleRepo) SyncProfilesFromAccounts(context.Context) error { return nil }
func (r *handlerTestLifecycleRepo) RollupDailyStats(context.Context, *time.Time, bool) error {
	return nil
}
func (r *handlerTestLifecycleRepo) GetSyncState(_ context.Context, key string) (string, error) {
	return r.syncState[key], nil
}
func (r *handlerTestLifecycleRepo) SetSyncState(_ context.Context, key, value string) error {
	r.syncState[key] = value
	return nil
}
func (r *handlerTestLifecycleRepo) CaptureAccountSnapshot(context.Context, int64, bool, string) error {
	return nil
}
func (r *handlerTestLifecycleRepo) InsertEvent(context.Context, *service.AccountLifecycleEvent) error {
	return nil
}
func (r *handlerTestLifecycleRepo) ListAccounts(_ context.Context, filter service.AccountLifecycleListFilter) (*service.AccountLifecycleListResponse, error) {
	return &service.AccountLifecycleListResponse{
		Items:    []service.AccountLifecycleListItem{},
		Total:    0,
		Page:     filter.Page,
		PageSize: filter.PageSize,
		Range:    filter.Range,
	}, nil
}
func (r *handlerTestLifecycleRepo) GetDetail(_ context.Context, accountID int64, rangeKey string, _, _ *time.Time, _ int) (*service.AccountLifecycleDetailResponse, error) {
	if accountID == 999 {
		return nil, service.ErrAccountNotFound
	}
	return &service.AccountLifecycleDetailResponse{
		Profile: service.AccountLifecycleProfile{AccountID: accountID, AccountName: "acct-1"},
		Range:   rangeKey,
	}, nil
}
func (r *handlerTestLifecycleRepo) ListEvents(context.Context, int64, string, int, int) ([]service.AccountLifecycleEvent, int64, error) {
	return []service.AccountLifecycleEvent{}, 0, nil
}
func (r *handlerTestLifecycleRepo) UpdateProfile(_ context.Context, accountID int64, input *service.UpdateAccountLifecycleProfileInput) (*service.AccountLifecycleProfile, error) {
	p := &service.AccountLifecycleProfile{AccountID: accountID}
	if input.ArchiveReason != nil {
		p.ArchiveReason = *input.ArchiveReason
	}
	if input.RegisteredAt != nil {
		p.RegisteredAt = input.RegisteredAt
	}
	r.profile = p
	return p, nil
}
func (r *handlerTestLifecycleRepo) GetRecentAccountErrorCounts(context.Context, int64, time.Time) (int64, int64, error) {
	return 0, 0, nil
}
func (r *handlerTestLifecycleRepo) SyncDegradationTimeline(context.Context, int64, []service.AccountLifecycleDegradationSegment) error {
	return nil
}
func (r *handlerTestLifecycleRepo) GetWeComDailyReportData(_ context.Context, reportDate time.Time, expiringDays, upgradeStreakDays int) (*service.WeComDailyReportData, error) {
	return &service.WeComDailyReportData{
		ReportDate:        reportDate.Format("2006-01-02"),
		PlanCounts:        map[string]int64{},
		ExpiringDays:      expiringDays,
		UpgradeStreakDays: upgradeStreakDays,
	}, nil
}
func (r *handlerTestLifecycleRepo) GetPanoramaData(_ context.Context, days int) (*service.AccountLifecyclePanoramaData, error) {
	return service.BuildPanoramaData(nil, nil, days, time.Now().UTC()), nil
}
func (r *handlerTestLifecycleRepo) ExportMigrationAccounts(_ context.Context, filter service.LifecycleMigrationExportFilter) ([]service.LifecycleMigratedAccount, error) {
	email := "demo@example.com"
	return []service.LifecycleMigratedAccount{
		{
			LegacyID:            "21",
			Email:               &email,
			AccountName:         "demo-acct",
			Platform:            filter.Platform,
			Stage:               service.LifecycleStageArchived,
			ArchiveReason:       service.ArchiveReasonManual,
			MonthlyCostCurrency: "CNY",
			PlanHistory:         []service.LifecycleMigrationPlanStep{},
			Segments:            []service.LifecycleMigrationSegment{},
			MigratedUSD:         66.5,
			TimelineRuns:        []any{},
			Bars:                map[string][]any{},
			BarNames:            map[string]string{},
			Events:              []service.LifecycleMigrationEvent{},
		},
	}, nil
}

func TestAccountLifecycleHandlerEndpoints(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &handlerTestLifecycleRepo{syncState: map[string]string{"last_synced_at": time.Now().UTC().Format(time.RFC3339)}}
	svc := service.NewAccountLifecycleService(repo, nil)
	h := NewAccountLifecycleHandler(svc)

	router := gin.New()
	grp := router.Group("/api/v1/admin/account-lifecycle")
	grp.GET("", h.List)
	grp.POST("/sync", h.TriggerSync)
	grp.GET("/:id", h.GetDetail)
	grp.GET("/:id/events", h.ListEvents)
	grp.PATCH("/:id/profile", h.UpdateProfile)
	grp.GET("/export-migration", h.ExportMigration)

	// 1. List active accounts
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/account-lifecycle?stage=active&range=30d", nil)
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)

	// 2. Invalid date format returns 400
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/admin/account-lifecycle?range=custom&start_date=bad", nil)
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusBadRequest, w.Code)

	// 3. GetDetail 404
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/admin/account-lifecycle/999", nil)
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusNotFound, w.Code)

	// 4. UpdateProfile valid
	body, _ := json.Marshal(map[string]any{
		"archive_reason": "banned_403",
		"registered_at":  "2026-10-01",
	})
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPatch, "/api/v1/admin/account-lifecycle/12/profile", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	require.NotNil(t, repo.profile)
	require.Equal(t, service.ArchiveReasonBanned403, repo.profile.ArchiveReason)
	require.NotNil(t, repo.profile.RegisteredAt)

	// 5. TriggerSync
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/admin/account-lifecycle/sync", bytes.NewReader([]byte(`{"full_backfill":true}`)))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)

	// 6. ExportMigration
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/admin/account-lifecycle/export-migration?scope=archived&platform=openai", nil)
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Header().Get("Content-Disposition"), "sub2api-lifecycle-migration-archived-")
	var exported service.LifecycleMigrationBundle
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &exported))
	require.Equal(t, service.LifecycleMigrationFormat, exported.Format)
	require.Equal(t, uint32(service.LifecycleMigrationVersion), exported.Version)
	require.Equal(t, service.LifecycleStageArchived, exported.Scope)
	require.Len(t, exported.Accounts, 1)
	require.Equal(t, "21", exported.Accounts[0].LegacyID)
}
