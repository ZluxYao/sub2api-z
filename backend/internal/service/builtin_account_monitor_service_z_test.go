package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/builtinmonitor"
	"github.com/Wei-Shaw/sub2api/internal/config"
	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
	"github.com/stretchr/testify/require"
)

func TestBuiltinAccountMonitorHandlerAndLifecycleSync(t *testing.T) {
	repo := &stubMonitorRepo{states: map[int64]AccountMonitorAccountState{}}
	lcRepo := newStubAccountLifecycleRepo()
	lcSvc := NewAccountLifecycleService(lcRepo, nil)
	lcSvc.Start()
	defer lcSvc.Stop()

	svc := NewBuiltinAccountMonitorService(repo, nil, lcSvc, nil, nil, nil, &config.Config{})

	// 1. Static UI HTML is served at /account-monitor/ with SAMEORIGIN framing allowed,
	//    and legacy plugin-only tabs (fingerprint / context503 / diag) are hidden.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/account-monitor/", nil)
	svc.Handler().ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "SAMEORIGIN", rec.Header().Get("X-Frame-Options"))
	require.Contains(t, rec.Body.String(), "账号检测")
	require.Contains(t, rec.Body.String(), `id="tab-fingerprint"`)
	require.Contains(t, rec.Body.String(), `data-tab="fingerprint" hidden`)
	require.Contains(t, rec.Body.String(), `data-tab="context503" hidden`)

	// 1b. Auto-dispatch config validates cleanly WITHOUT requiring manual admin_key.
	vResp, err := svc.engine.ValidateConfig(context.Background(), &pluginv1.ValidateConfigRequest{
		ConfigJson: []byte(`{"dispatch":{"enabled":true,"mode":"status","admin_key":"","stop_codes":[401,403]}}`),
	})
	require.NoError(t, err)
	require.True(t, vResp.GetValid(), "expected zero-key auto-dispatch config to be valid, got: %s", vResp.GetMessage())

	// 2. Built-in standalone.js and defaults.js are served cleanly.
	recJS := httptest.NewRecorder()
	svc.Handler().ServeHTTP(recJS, httptest.NewRequest(http.MethodGet, "/account-monitor/assets/standalone.js", nil))
	require.Equal(t, http.StatusOK, recJS.Code)
	require.Contains(t, recJS.Body.String(), `"/config"`)
	require.Contains(t, recJS.Body.String(), `"/status"`)

	recDef := httptest.NewRecorder()
	svc.Handler().ServeHTTP(recDef, httptest.NewRequest(http.MethodGet, "/account-monitor/assets/defaults.js", nil))
	require.Equal(t, http.StatusOK, recDef.Code)
	require.Contains(t, recDef.Body.String(), "window.MONITOR_DEFAULTS")

	// 3. Round recorded syncs into account_monitor_runs, account_monitor_account_state, and lifecycle events.
	now := time.Now().UTC().Truncate(time.Second)
	svc.handleRoundRecorded(101, builtinmonitor.SyncRound{
		At:     now,
		Result: MonitorRoundDegraded,
		Source: "schedule",
	}, []builtinmonitor.Result{
		{At: now, Status: "wrong", Model: "gpt-5.4", HTTPStatus: 200, DurationMS: 650, Answer: "False"},
	}, "gpt-5.4")

	require.Len(t, repo.runs, 1)
	require.Equal(t, int64(101), repo.runs[0].AccountID)
	require.Equal(t, MonitorRoundDegraded, repo.runs[0].RoundResult)
	require.Equal(t, AccountMonitorStatusDegraded, repo.states[101].MonitorStatus)

	require.Eventually(t, func() bool {
		evs, _, _ := lcRepo.ListEvents(context.Background(), 101, LifecycleEventDegradationChanged, 1, 10)
		return len(evs) == 1
	}, 2*time.Second, 20*time.Millisecond)
}
