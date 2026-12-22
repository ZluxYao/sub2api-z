package builtinmonitor

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type stubAdminRT struct{}

func (stubAdminRT) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(`{"code":0,"data":[]}`)),
		Request:    r,
	}, nil
}

func TestBuiltinModeBlocksLegacyOAuthRoutes(t *testing.T) {
	svc := &Service{
		builtinMode: true,
		adminClient: &http.Client{Transport: stubAdminRT{}},
	}
	req := httptest.NewRequest(http.MethodPost, "/account-monitor/api/oauth/auth-url", nil)
	req.Header.Set("X-Account-Monitor-Authorization", "Bearer test-admin-jwt")
	rec := httptest.NewRecorder()

	svc.webHandler().ServeHTTP(rec, req)
	if rec.Code != http.StatusGone {
		t.Fatalf("expected 410 Gone for legacy oauth route in builtinMode, got %d (%s)", rec.Code, rec.Body.String())
	}
}
