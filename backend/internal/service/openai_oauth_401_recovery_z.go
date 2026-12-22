package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
)

// sub2api-z: OpenAI OAuth 请求期 HTTP 401 单飞恢复。
// 命中可重放的 HTTP 401（排除模型权限类 401）时：
//  1. 先从 DB 重读最新持久化 token，若已被并发/后台刷新且归属同一 OAuth owner，直接清缓存并重放一次；
//  2. 若 DB 仍是旧 token 或重放后仍 401，通过 OAuthRefreshAPI.RefreshIfNeeded 单飞互斥刷新一次并重放；
//  3. 刷新后重放仍 401 则立刻终止恢复，把真实上游 401 交回既有错误处理/failover 链路，绝不循环刷 token。

const openAI401PeekMaxBytes = 64 << 10

// SetAccountLifecycleService attaches optional lifecycle tracking to OpenAIGatewayService.
func (s *OpenAIGatewayService) SetAccountLifecycleService(lifecycle *AccountLifecycleService) {
	if s != nil {
		s.lifecycleService = lifecycle
	}
}

func canRecoverOpenAIOAuth(account *Account) bool {
	return account != nil &&
		account.IsOpenAIOAuth() &&
		!account.IsOpenAIPersonalAccessToken() &&
		!account.IsOpenAIAgentIdentity() &&
		!strings.HasPrefix(strings.TrimSpace(account.GetOpenAIAccessToken()), "at-") &&
		strings.TrimSpace(account.GetOpenAIRefreshToken()) != ""
}

type openAIUnauthorizedRefreshExecutor struct {
	OAuthRefreshExecutor
	rejectedToken string
	accountID     string
	owner         openAIOAuthOwner
}

func (e *openAIUnauthorizedRefreshExecutor) CanRefresh(account *Account) bool {
	return canRecoverOpenAIOAuth(account) &&
		e.OAuthRefreshExecutor.CanRefresh(account) &&
		account.GetCredential("chatgpt_account_id") == e.accountID &&
		openAIOAuthOwnerForAccount(account) == e.owner
}

func (e *openAIUnauthorizedRefreshExecutor) NeedsRefresh(account *Account, _ time.Duration) bool {
	// 并发请求可能已经在锁内完成 token 轮换；只要 DB 里的 access_token 已不同于被拒旧 token，
	// 就直接复用新 token，绝不重复消费刚轮换好的 refresh_token。
	return account.GetOpenAIAccessToken() == e.rejectedToken
}

// RefreshAfterUnauthorized 在请求期命中 401 时最多触发一次受锁保护的 OAuth token 刷新。
// 它复用 OAuthRefreshAPI 的进程内锁 + Redis 分布式锁 + DB 重读二次检查，保证多并发 401
// 不会同时打爆 /oauth/token 或产生 refresh_token 竞争。
func (p *OpenAITokenProvider) RefreshAfterUnauthorized(ctx context.Context, account *Account, rejectedAccessToken string) (string, error) {
	if p == nil || p.refreshAPI == nil || p.executor == nil || !canRecoverOpenAIOAuth(account) || strings.TrimSpace(rejectedAccessToken) == "" {
		return "", errors.New("OpenAI OAuth unauthorized recovery is unavailable")
	}
	executor := &openAIUnauthorizedRefreshExecutor{
		OAuthRefreshExecutor: p.executor,
		rejectedToken:        rejectedAccessToken,
		accountID:            account.GetCredential("chatgpt_account_id"),
		owner:                openAIOAuthOwnerForAccount(account),
	}
	ctx = openai.WithCodexRefreshReason(ctx, "unauthorized_recovery")
	result, err := p.refreshAPI.RefreshIfNeeded(withOAuthRefreshRequestPath(ctx), account, executor, 0)
	if err != nil {
		return "", err
	}
	if result == nil || result.LockHeld || result.Account == nil {
		return "", errors.New("OpenAI OAuth refresh is already in progress")
	}
	if !sameOpenAIOAuthOwner(account, result.Account) {
		return "", errors.New("OpenAI OAuth credential owner changed")
	}
	if !result.Account.IsActive() {
		return "", errors.New("OpenAI OAuth account is not active")
	}
	token := strings.TrimSpace(result.Account.GetOpenAIAccessToken())
	if token == "" {
		return "", errors.New("OpenAI OAuth refresh returned no access token")
	}
	if p.tokenCache != nil {
		_ = p.tokenCache.DeleteAccessToken(ctx, OpenAITokenCacheKey(result.Account))
	}
	return token, nil
}

// isOpenAIHTTPUnauthorizedForRecovery 检查上游 401 是否属于可尝试 token 恢复的认证失败。
// 会安全预读最多 64KiB 响应体并无损还原 resp.Body，避免把模型权限类 401（如 model_not_found）
// 误判成 token 失效。
func isOpenAIHTTPUnauthorizedForRecovery(resp *http.Response) bool {
	if resp == nil || resp.StatusCode != http.StatusUnauthorized {
		return false
	}
	if resp.Body == nil {
		return true
	}
	original := resp.Body
	peeked, err := io.ReadAll(io.LimitReader(original, openAI401PeekMaxBytes+1))
	resp.Body = struct {
		io.Reader
		io.Closer
	}{
		Reader: io.MultiReader(bytes.NewReader(peeked), original),
		Closer: original,
	}
	if err != nil {
		return false
	}
	return !isOpenAIModelPermission401(peeked)
}

func isOpenAIModelPermission401(body []byte) bool {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return false
	}
	var payload struct {
		Error struct {
			Code  string `json:"code"`
			Param string `json:"param"`
			Type  string `json:"type"`
		} `json:"error"`
	}
	if err := json.Unmarshal(trimmed, &payload); err != nil {
		return false
	}
	code := strings.ToLower(strings.TrimSpace(payload.Error.Code))
	param := strings.ToLower(strings.TrimSpace(payload.Error.Param))
	if param == "model" {
		return true
	}
	switch code {
	case "model_not_found", "unsupported_model", "model_not_supported":
		return true
	}
	return false
}

// reloadOpenAIOAuthTokenFromDB 在触发远端刷新前先查 DB：如果另一并发请求或后台任务已经
// 轮换出更新的 access_token 且账号仍活跃、归属同一 OAuth owner，则清理缓存并返回最新账号快照。
func (s *OpenAIGatewayService) reloadOpenAIOAuthTokenFromDB(ctx context.Context, account *Account, rejectedToken string) (*Account, string, bool) {
	p := s.openAITokenProvider
	if p == nil || p.accountRepo == nil || !canRecoverOpenAIOAuth(account) || ctx.Err() != nil {
		return nil, "", false
	}
	latest, err := p.accountRepo.GetByID(ctx, account.ID)
	if err != nil || latest == nil || !latest.IsActive() || !sameOpenAIOAuthOwner(account, latest) || !canRecoverOpenAIOAuth(latest) {
		return nil, "", false
	}
	if p.tokenCache != nil {
		_ = p.tokenCache.DeleteAccessToken(ctx, OpenAITokenCacheKey(latest))
	}
	latestToken := strings.TrimSpace(latest.GetOpenAIAccessToken())
	if latestToken == "" || latestToken == rejectedToken {
		return latest, latestToken, false
	}
	return latest, latestToken, true
}

func cloneOpenAIReplayRequest(base *http.Request, baseHeaders http.Header, getBody func() (io.ReadCloser, error), bearerToken string) (*http.Request, error) {
	retry := base.Clone(base.Context())
	retry.Header = baseHeaders.Clone()
	retry.Header.Set("Authorization", "Bearer "+bearerToken)
	if getBody != nil {
		body, err := getBody()
		if err != nil {
			return nil, err
		}
		retry.Body = body
		retry.GetBody = getBody
	}
	return retry, nil
}

// doOpenAIUpstreamWith401Recovery 包裹单次 HTTP 上游发送，为 OpenAI OAuth 请求提供
// 最多「DB 重读重放 1 次 + 单飞刷新重放 1 次」的请求内 401 自愈。
func (s *OpenAIGatewayService) doOpenAIUpstreamWith401Recovery(request *http.Request, proxyURL string, account *Account) (*http.Response, error) {
	if s == nil || request == nil || s.openAITokenProvider == nil || !canRecoverOpenAIOAuth(account) {
		return s.doOpenAIUpstreamOnce(request, proxyURL, account)
	}
	sentAuth := strings.TrimSpace(request.Header.Get("Authorization"))
	rejectedToken, hasBearer := strings.CutPrefix(sentAuth, "Bearer ")
	rejectedToken = strings.TrimSpace(rejectedToken)
	canReplay := hasBearer && rejectedToken != "" &&
		(request.Body == nil || request.Body == http.NoBody || request.GetBody != nil)
	if !canReplay {
		return s.doOpenAIUpstreamOnce(request, proxyURL, account)
	}

	// 在首次发送（可能执行 zstd 压缩改写 Header/Body）之前保存可重放的原始快照。
	origHeaders := request.Header.Clone()
	origGetBody := request.GetBody

	resp, err := s.doOpenAIUpstreamOnce(request, proxyURL, account)
	if err != nil || !isOpenAIHTTPUnauthorizedForRecovery(resp) || request.Context().Err() != nil {
		return resp, err
	}

	currentAccount := account
	// 第 1 步：检查 DB 是否已有并发/后台轮换后的新 access_token；有则直接重放，不打 /oauth/token。
	if latest, latestToken, changed := s.reloadOpenAIOAuthTokenFromDB(request.Context(), currentAccount, rejectedToken); changed {
		retry, cloneErr := cloneOpenAIReplayRequest(request, origHeaders, origGetBody, latestToken)
		if cloneErr == nil {
			if resp.Body != nil {
				_ = resp.Body.Close()
			}
			slog.Info("openai_oauth_401_reloaded_from_db", "account_id", account.ID)
			resp, err = s.doOpenAIUpstreamOnce(retry, proxyURL, account)
			if err != nil || !isOpenAIHTTPUnauthorizedForRecovery(resp) || request.Context().Err() != nil {
				if err == nil && resp != nil && resp.StatusCode < 400 && s.lifecycleService != nil {
					s.lifecycleService.RecordEvent(account.ID, LifecycleEventOAuth401Recovered, LifecycleSeveritySuccess, LifecycleSourceRuntime, "OAuth 401 自愈成功（DB 复用新令牌）", "", nil)
				}
				return resp, err
			}
			currentAccount = latest
			rejectedToken = latestToken
		}
	} else if latest != nil {
		currentAccount = latest
	}

	// 第 2 步：通过 OAuthRefreshAPI 单飞刷新一次（并发 401 共享锁与结果），并最多再重放 1 次。
	refreshCtx := withCodexSourceBuildAuthIdentity(request.Context(), currentAccount, origHeaders)
	newToken, refreshErr := s.openAITokenProvider.RefreshAfterUnauthorized(refreshCtx, currentAccount, rejectedToken)
	if refreshErr != nil {
		slog.Warn("openai_oauth_401_refresh_failed", "account_id", account.ID, "error", refreshErr)
		return resp, nil
	}
	retry, cloneErr := cloneOpenAIReplayRequest(request, origHeaders, origGetBody, newToken)
	if cloneErr != nil {
		return resp, nil
	}
	if resp.Body != nil {
		_ = resp.Body.Close()
	}
	slog.Info("openai_oauth_401_refreshed_and_replaying", "account_id", account.ID)
	replayedResp, replayedErr := s.doOpenAIUpstreamOnce(retry, proxyURL, account)
	if replayedErr == nil && replayedResp != nil && replayedResp.StatusCode < 400 && s.lifecycleService != nil {
		s.lifecycleService.RecordEvent(account.ID, LifecycleEventOAuth401Recovered, LifecycleSeveritySuccess, LifecycleSourceRuntime, "OAuth 401 自愈成功（单飞刷新令牌）", "", nil)
	}
	return replayedResp, replayedErr
}

// recoverOpenAIOAuthHeaders 在 WS 握手等 header 级 401 恢复场景下，复用单飞刷新并保留当前请求身份头。
func (s *OpenAIGatewayService) recoverOpenAIOAuthHeaders(ctx context.Context, account *Account, headers http.Header) (http.Header, *Account, bool) {
	if s == nil || s.openAITokenProvider == nil || !canRecoverOpenAIOAuth(account) {
		return headers, nil, false
	}
	authorization := headers.Get("Authorization")
	rejected, hasBearer := strings.CutPrefix(authorization, "Bearer ")
	rejected = strings.TrimSpace(rejected)
	if !hasBearer || rejected == "" {
		return headers, nil, false
	}
	refreshCtx := withCodexSourceBuildAuthIdentity(ctx, account, headers)
	token, err := s.openAITokenProvider.RefreshAfterUnauthorized(refreshCtx, account, rejected)
	if err != nil {
		return headers, account, false
	}
	updated := headers.Clone()
	updated.Set("Authorization", "Bearer "+token)
	return updated, account, true
}
