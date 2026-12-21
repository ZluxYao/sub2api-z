//go:build unit

package service

import (
	"bytes"
	"context"
	"io"
	"maps"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/stretchr/testify/require"
)

type openAI401RecoveryAccountRepoStub struct {
	AccountRepository
	mu      sync.Mutex
	account *Account
}

func (r *openAI401RecoveryAccountRepoStub) cloneLocked() *Account {
	if r.account == nil {
		return nil
	}
	cp := *r.account
	cp.Credentials = maps.Clone(r.account.Credentials)
	return &cp
}

func (r *openAI401RecoveryAccountRepoStub) GetByID(_ context.Context, id int64) (*Account, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.account == nil || r.account.ID != id {
		return nil, nil
	}
	return r.cloneLocked(), nil
}

func (r *openAI401RecoveryAccountRepoStub) UpdateCredentials(_ context.Context, id int64, credentials map[string]any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.account != nil && r.account.ID == id {
		r.account.Credentials = maps.Clone(credentials)
	}
	return nil
}

func (r *openAI401RecoveryAccountRepoStub) UpdateOpenAIOAuthCredentialsIfUnchanged(
	_ context.Context,
	id int64,
	expectedCredentials map[string]any,
	expectedProxyID *int64,
	credentials map[string]any,
) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.account == nil || r.account.ID != id {
		return false, nil
	}
	if !reflect.DeepEqual(r.account.Credentials, expectedCredentials) || !reflect.DeepEqual(r.account.ProxyID, expectedProxyID) {
		return false, nil
	}
	r.account.Credentials = maps.Clone(credentials)
	return true, nil
}

type openAI401RecoveryExecutorStub struct {
	refreshCalls atomic.Int32
	refreshFn    func(ctx context.Context, account *Account) (map[string]any, error)
}

func (e *openAI401RecoveryExecutorStub) CanRefresh(account *Account) bool {
	return account != nil && account.Platform == PlatformOpenAI && account.Type == AccountTypeOAuth
}

func (e *openAI401RecoveryExecutorStub) NeedsRefresh(_ *Account, _ time.Duration) bool {
	return false
}

func (e *openAI401RecoveryExecutorStub) Refresh(ctx context.Context, account *Account) (map[string]any, error) {
	e.refreshCalls.Add(1)
	return e.refreshFn(ctx, account)
}

func (e *openAI401RecoveryExecutorStub) CacheKey(account *Account) string {
	return OpenAITokenCacheKey(account)
}

type openAI401RecoveryUpstreamStub struct {
	HTTPUpstream
	mu     sync.Mutex
	tokens []string
	bodies []string
	doFn   func(req *http.Request) (*http.Response, error)
}

func (u *openAI401RecoveryUpstreamStub) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	bodyBytes, _ := io.ReadAll(req.Body)
	u.mu.Lock()
	u.tokens = append(u.tokens, req.Header.Get("Authorization"))
	u.bodies = append(u.bodies, string(bodyBytes))
	u.mu.Unlock()
	return u.doFn(req)
}

func (u *openAI401RecoveryUpstreamStub) DoWithTLS(req *http.Request, proxyURL string, accountID int64, concurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(req, proxyURL, accountID, concurrency)
}

type openAIRecoveryUpstream struct {
	HTTPUpstream
	do func(req *http.Request, proxyURL string, accountID int64, concurrency int) (*http.Response, error)
}

func (u *openAIRecoveryUpstream) Do(req *http.Request, proxyURL string, accountID int64, concurrency int) (*http.Response, error) {
	return u.do(req, proxyURL, accountID, concurrency)
}

func (u *openAIRecoveryUpstream) DoWithTLS(req *http.Request, proxyURL string, accountID int64, concurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.do(req, proxyURL, accountID, concurrency)
}

type openAIRecoveryFixtureExecutor struct {
	calls   atomic.Int32
	refresh func(ctx context.Context, latest *Account) (map[string]any, error)
}

func (e *openAIRecoveryFixtureExecutor) CanRefresh(account *Account) bool {
	return account != nil && account.Platform == PlatformOpenAI && account.Type == AccountTypeOAuth
}

func (e *openAIRecoveryFixtureExecutor) NeedsRefresh(_ *Account, _ time.Duration) bool {
	return false
}

func (e *openAIRecoveryFixtureExecutor) Refresh(ctx context.Context, latest *Account) (map[string]any, error) {
	e.calls.Add(1)
	return e.refresh(ctx, latest)
}

func (e *openAIRecoveryFixtureExecutor) CacheKey(account *Account) string {
	return OpenAITokenCacheKey(account)
}

func newOpenAIRecoveryFixture() (*Account, *openAI401RecoveryAccountRepoStub, *openAIRecoveryFixtureExecutor, *OpenAITokenProvider) {
	account := newTestOpenAI401Account("rejected-access", "rt-initial")
	repo := &openAI401RecoveryAccountRepoStub{account: snapshotOAuthRefreshAccount(account)}
	executor := &openAIRecoveryFixtureExecutor{}
	refreshAPI := NewOAuthRefreshAPI(repo, nil, 0)
	provider := NewOpenAITokenProvider(repo, nil, nil)
	provider.SetRefreshAPI(refreshAPI, executor)
	return account, repo, executor, provider
}

func newTestOpenAI401Account(accessToken, refreshToken string) *Account {
	return &Account{
		ID:       9001,
		Platform: PlatformOpenAI,
		Type:     AccountTypeOAuth,
		Status:   StatusActive,
		Credentials: map[string]any{
			"access_token":       accessToken,
			"refresh_token":      refreshToken,
			"chatgpt_account_id": "ws-test-1",
			"chatgpt_user_id":    "user-test-1",
		},
	}
}

func newTestReplayableOpenAIRequest(t *testing.T, token, body string) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, "https://api.example.test/v1/responses", strings.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	return req
}

func newHTTPResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func newOpenAI401RecoveryTestEnv(dbAccount *Account, executor *openAI401RecoveryExecutorStub, upstream *openAI401RecoveryUpstreamStub) (*OpenAIGatewayService, *openAI401RecoveryAccountRepoStub) {
	repo := &openAI401RecoveryAccountRepoStub{account: dbAccount}
	refreshAPI := NewOAuthRefreshAPI(repo, nil, 0)
	provider := NewOpenAITokenProvider(repo, nil, nil)
	provider.SetRefreshAPI(refreshAPI, executor)
	svc := &OpenAIGatewayService{
		accountRepo:         repo,
		httpUpstream:        upstream,
		openAITokenProvider: provider,
	}
	return svc, repo
}

func TestOpenAI401Recovery_DBReloadRecoversWithoutCallingTokenEndpoint(t *testing.T) {
	staleAccount := newTestOpenAI401Account("tok-old", "rt-1")
	dbAccount := newTestOpenAI401Account("tok-from-db", "rt-2")

	executor := &openAI401RecoveryExecutorStub{
		refreshFn: func(_ context.Context, _ *Account) (map[string]any, error) {
			t.Fatal("must not call token endpoint when DB already holds a newer token")
			return nil, nil
		},
	}
	upstream := &openAI401RecoveryUpstreamStub{
		doFn: func(req *http.Request) (*http.Response, error) {
			if req.Header.Get("Authorization") == "Bearer tok-from-db" {
				return newHTTPResponse(http.StatusOK, `{"id":"resp_ok"}`), nil
			}
			return newHTTPResponse(http.StatusUnauthorized, `{"error":{"code":"invalid_api_key","message":"expired"}}`), nil
		},
	}

	svc, _ := newOpenAI401RecoveryTestEnv(dbAccount, executor, upstream)
	req := newTestReplayableOpenAIRequest(t, "tok-old", `{"model":"gpt-5.4","input":"hi"}`)

	resp, err := svc.doOpenAIUpstream(req, "", staleAccount)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, int32(0), executor.refreshCalls.Load())
	require.Equal(t, []string{"Bearer tok-old", "Bearer tok-from-db"}, upstream.tokens)
	require.Equal(t, []string{`{"model":"gpt-5.4","input":"hi"}`, `{"model":"gpt-5.4","input":"hi"}`}, upstream.bodies)
}

func TestOpenAI401Recovery_SingleflightRefreshRecoversAndDeduplicatesConcurrent401s(t *testing.T) {
	initial := newTestOpenAI401Account("tok-old", "rt-1")
	dbAccount := newTestOpenAI401Account("tok-old", "rt-1")

	executor := &openAI401RecoveryExecutorStub{
		refreshFn: func(_ context.Context, acc *Account) (map[string]any, error) {
			time.Sleep(30 * time.Millisecond)
			creds := maps.Clone(acc.Credentials)
			creds["access_token"] = "tok-refreshed"
			creds["refresh_token"] = "rt-2"
			return creds, nil
		},
	}
	upstream := &openAI401RecoveryUpstreamStub{
		doFn: func(req *http.Request) (*http.Response, error) {
			if req.Header.Get("Authorization") == "Bearer tok-refreshed" {
				return newHTTPResponse(http.StatusOK, `{"id":"resp_ok"}`), nil
			}
			return newHTTPResponse(http.StatusUnauthorized, `{"error":{"message":"token expired"}}`), nil
		},
	}

	svc, _ := newOpenAI401RecoveryTestEnv(dbAccount, executor, upstream)

	const workers = 5
	var wg sync.WaitGroup
	statuses := make([]int, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			req := newTestReplayableOpenAIRequest(t, "tok-old", `{"input":"ping"}`)
			resp, err := svc.doOpenAIUpstream(req, "", initial)
			require.NoError(t, err)
			statuses[idx] = resp.StatusCode
			_ = resp.Body.Close()
		}(i)
	}
	wg.Wait()

	for i := 0; i < workers; i++ {
		require.Equal(t, http.StatusOK, statuses[i])
	}
	require.Equal(t, int32(1), executor.refreshCalls.Load(), "concurrent 401s must share one refresh call")
}

func TestOpenAI401Recovery_Third401StopsWithoutExtraRefresh(t *testing.T) {
	staleAccount := newTestOpenAI401Account("tok-1", "rt-1")
	dbAccount := newTestOpenAI401Account("tok-2-db", "rt-2")

	executor := &openAI401RecoveryExecutorStub{
		refreshFn: func(_ context.Context, acc *Account) (map[string]any, error) {
			creds := maps.Clone(acc.Credentials)
			creds["access_token"] = "tok-3-refreshed"
			creds["refresh_token"] = "rt-3"
			return creds, nil
		},
	}
	upstream := &openAI401RecoveryUpstreamStub{
		doFn: func(_ *http.Request) (*http.Response, error) {
			return newHTTPResponse(http.StatusUnauthorized, `{"error":{"message":"account revoked"}}`), nil
		},
	}

	svc, _ := newOpenAI401RecoveryTestEnv(dbAccount, executor, upstream)
	req := newTestReplayableOpenAIRequest(t, "tok-1", `{"input":"hi"}`)

	resp, err := svc.doOpenAIUpstream(req, "", staleAccount)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	require.Equal(t, int32(1), executor.refreshCalls.Load())
	require.Equal(t, []string{"Bearer tok-1", "Bearer tok-2-db", "Bearer tok-3-refreshed"}, upstream.tokens)
}

func TestOpenAI401Recovery_NonReplayableBodyReturnsOriginal401WithoutRefresh(t *testing.T) {
	account := newTestOpenAI401Account("tok-old", "rt-1")
	executor := &openAI401RecoveryExecutorStub{
		refreshFn: func(_ context.Context, _ *Account) (map[string]any, error) {
			t.Fatal("must not refresh when request body is not replayable")
			return nil, nil
		},
	}
	upstream := &openAI401RecoveryUpstreamStub{
		doFn: func(_ *http.Request) (*http.Response, error) {
			return newHTTPResponse(http.StatusUnauthorized, `{"error":{"message":"unauthorized"}}`), nil
		},
	}

	svc, _ := newOpenAI401RecoveryTestEnv(account, executor, upstream)
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, "https://api.example.test/v1/responses", io.NopCloser(bytes.NewBufferString(`{"input":"stream"}`)))
	require.NoError(t, err)
	req.GetBody = nil
	req.Header.Set("Authorization", "Bearer tok-old")

	resp, err := svc.doOpenAIUpstream(req, "", account)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	require.Equal(t, int32(0), executor.refreshCalls.Load())
	require.Len(t, upstream.tokens, 1)
}

func TestOpenAI401Recovery_ModelPermission401SkipsRefreshAndPreservesBody(t *testing.T) {
	account := newTestOpenAI401Account("tok-old", "rt-1")
	executor := &openAI401RecoveryExecutorStub{
		refreshFn: func(_ context.Context, _ *Account) (map[string]any, error) {
			t.Fatal("must not refresh on model permission 401")
			return nil, nil
		},
	}
	errBody := `{"error":{"code":"model_not_found","param":"model","message":"no access to model"}}`
	upstream := &openAI401RecoveryUpstreamStub{
		doFn: func(_ *http.Request) (*http.Response, error) {
			return newHTTPResponse(http.StatusUnauthorized, errBody), nil
		},
	}

	svc, _ := newOpenAI401RecoveryTestEnv(account, executor, upstream)
	req := newTestReplayableOpenAIRequest(t, "tok-old", `{"model":"gpt-unknown"}`)

	resp, err := svc.doOpenAIUpstream(req, "", account)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	gotBody, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	require.Equal(t, errBody, string(gotBody))
	require.Equal(t, int32(0), executor.refreshCalls.Load())
	require.Len(t, upstream.tokens, 1)
}
