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

type handlerTestMonitorRepo struct {
	cfg       service.AccountMonitorConfig
	questions []service.AccountMonitorQuestion
	policies  []service.AccountMonitorPolicy
	states    map[int64]service.AccountMonitorAccountState
}

func (r *handlerTestMonitorRepo) GetConfig(context.Context, string) (*service.AccountMonitorConfig, error) {
	cp := r.cfg
	return &cp, nil
}
func (r *handlerTestMonitorRepo) SaveConfig(_ context.Context, cfg *service.AccountMonitorConfig) (*service.AccountMonitorConfig, error) {
	r.cfg = *cfg
	cp := r.cfg
	return &cp, nil
}
func (r *handlerTestMonitorRepo) ListQuestions(context.Context) ([]service.AccountMonitorQuestion, error) {
	return r.questions, nil
}
func (r *handlerTestMonitorRepo) CreateQuestion(_ context.Context, q *service.AccountMonitorQuestion) (*service.AccountMonitorQuestion, error) {
	q.ID = int64(len(r.questions) + 1)
	r.questions = append(r.questions, *q)
	return q, nil
}
func (r *handlerTestMonitorRepo) UpdateQuestion(_ context.Context, q *service.AccountMonitorQuestion) (*service.AccountMonitorQuestion, error) {
	return q, nil
}
func (r *handlerTestMonitorRepo) DeleteQuestion(_ context.Context, id int64) error { return nil }
func (r *handlerTestMonitorRepo) ReorderQuestions(context.Context, []int64) error { return nil }
func (r *handlerTestMonitorRepo) ListPolicies(context.Context) ([]service.AccountMonitorPolicy, error) {
	return r.policies, nil
}
func (r *handlerTestMonitorRepo) CreatePolicy(_ context.Context, p *service.AccountMonitorPolicy) (*service.AccountMonitorPolicy, error) {
	p.ID = int64(len(r.policies) + 1)
	r.policies = append(r.policies, *p)
	return p, nil
}
func (r *handlerTestMonitorRepo) UpdatePolicy(_ context.Context, p *service.AccountMonitorPolicy) (*service.AccountMonitorPolicy, error) {
	return p, nil
}
func (r *handlerTestMonitorRepo) DeletePolicy(context.Context, int64) error { return nil }
func (r *handlerTestMonitorRepo) ListAccountStates(context.Context) (map[int64]service.AccountMonitorAccountState, error) {
	return r.states, nil
}
func (r *handlerTestMonitorRepo) GetAccountState(_ context.Context, id int64) (*service.AccountMonitorAccountState, error) {
	if st, ok := r.states[id]; ok {
		return &st, nil
	}
	return &service.AccountMonitorAccountState{AccountID: id, HealthyGroupIDs: []int64{}, AutoDispatchEnabled: true}, nil
}
func (r *handlerTestMonitorRepo) UpsertAccountState(_ context.Context, st *service.AccountMonitorAccountState) error {
	r.states[st.AccountID] = *st
	return nil
}
func (r *handlerTestMonitorRepo) InsertRun(context.Context, *service.AccountMonitorRun) error { return nil }
func (r *handlerTestMonitorRepo) ListRecentRunsByAccounts(context.Context, []int64, int) (map[int64][]service.AccountMonitorRun, error) {
	return map[int64][]service.AccountMonitorRun{}, nil
}
func (r *handlerTestMonitorRepo) ListRunsForAccount(context.Context, int64, int) ([]service.AccountMonitorRun, error) {
	return []service.AccountMonitorRun{}, nil
}
func (r *handlerTestMonitorRepo) InsertDispatchLog(context.Context, *service.AccountMonitorDispatchLog) error {
	return nil
}
func (r *handlerTestMonitorRepo) ListDispatchLogs(context.Context, int64, int) ([]service.AccountMonitorDispatchLog, error) {
	return []service.AccountMonitorDispatchLog{}, nil
}
func (r *handlerTestMonitorRepo) ListMonitorableAccounts(context.Context, string) ([]service.MonitorLiveAccount, error) {
	return []service.MonitorLiveAccount{}, nil
}
func (r *handlerTestMonitorRepo) ListPlatformGroups(context.Context, string) ([]service.AccountMonitorGroupOption, error) {
	return []service.AccountMonitorGroupOption{}, nil
}
func (r *handlerTestMonitorRepo) CountRecent503ByAccount(context.Context, time.Time) (map[int64]int64, error) {
	return map[int64]int64{}, nil
}
func (r *handlerTestMonitorRepo) LoadBuiltinConfigEncrypted(context.Context, string) (string, bool, error) {
	return "", false, nil
}
func (r *handlerTestMonitorRepo) SaveBuiltinConfigEncrypted(context.Context, string, string) error {
	return nil
}

func TestAccountMonitorHandlerEndpoints(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &handlerTestMonitorRepo{
		cfg: service.AccountMonitorConfig{
			Platform:     service.MonitorPlatformOpenAI,
			DispatchMode: service.MonitorDispatchShadow,
		},
		questions: []service.AccountMonitorQuestion{
			{ID: 1, Name: "tibo探针", Prompt: "tibo", ExpectedAnswer: "True", MatchMode: service.MonitorMatchContains, Role: service.MonitorRoleJudge, Enabled: true},
		},
		policies: []service.AccountMonitorPolicy{
			{ID: 1, Name: "默认策略", Model: "gpt-5.4", QuestionIDs: []int64{1}},
		},
		states: map[int64]service.AccountMonitorAccountState{},
	}
	svc := service.NewAccountMonitorService(repo, nil, nil, nil)
	h := NewAccountMonitorHandler(svc)

	router := gin.New()
	grp := router.Group("/api/v1/admin/account-monitor")
	grp.GET("/dashboard", h.GetDashboard)
	grp.PUT("/config", h.SaveConfig)
	grp.DELETE("/questions/:id", h.DeleteQuestion)
	grp.POST("/questions/import", h.ImportQuestions)

	// 1. Dashboard
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/admin/account-monitor/dashboard", nil))
	require.Equal(t, http.StatusOK, w.Code)

	// 2. SaveConfig rejects same mild & degraded group
	body, _ := json.Marshal(map[string]any{
		"platform":               "openai",
		"dispatch_mode":          "shadow",
		"mild_degraded_group_id": 5,
		"degraded_group_id":      5,
	})
	w = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/account-monitor/config", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusBadRequest, w.Code)

	// 3. Delete bound question without force_unbind returns 409 with bound_names
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/api/v1/admin/account-monitor/questions/1", nil))
	require.Equal(t, http.StatusConflict, w.Code)
	require.Contains(t, w.Body.String(), "默认策略")

	// 4. Import questions JSON
	impBody, _ := json.Marshal(map[string]any{
		"questions": []map[string]any{
			{
				"name":            "Ciallo 暗号",
				"prompt":          "ciallo",
				"expected_answer": "(∠・ω< )",
				"match_mode":      "contains",
				"role":            "observe",
				"enabled":         true,
			},
		},
	})
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/admin/account-monitor/questions/import", bytes.NewReader(impBody))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
}
