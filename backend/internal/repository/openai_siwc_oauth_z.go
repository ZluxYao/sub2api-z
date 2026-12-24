package repository

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
)

// sub2api-z: SIWC 专用 OAuth 兑换与刷新客户端。
// 1. 绕过 Codex CLI 设备 TLS 伪装与 originator 头，按公开应用身份发请求；
// 2. 在消费 Rotating Refresh Token / Authorization Code 前先通过同一代理拉取 OpenAI JWKS，
//    避免网络抖动导致新 RT 已换出但无法验签从而白白作废旧 RT；
// 3. 对返回的 ID Token 执行完整加密签名校验（RS256/PS256/ES256 + iss/aud/exp/sub/nonce）。

func (s *openaiOAuthService) ExchangeSIWCCode(
	ctx context.Context,
	code, codeVerifier, redirectURI, proxyURL, clientID, expectedNonce string,
) (*openai.TokenResponse, *openai.SIWCIdentity, error) {
	if strings.TrimSpace(redirectURI) == "" {
		redirectURI = openai.SIWCRedirectURI
	}
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {strings.TrimSpace(clientID)},
		"code":          {strings.TrimSpace(code)},
		"code_verifier": {codeVerifier},
		"redirect_uri":  {redirectURI},
		"resource":      {openai.SIWCResource},
	}
	return s.requestSIWCToken(ctx, form, proxyURL, expectedNonce)
}

func (s *openaiOAuthService) RefreshSIWCToken(
	ctx context.Context,
	refreshToken, proxyURL, clientID string,
) (*openai.TokenResponse, *openai.SIWCIdentity, error) {
	form := url.Values{
		"grant_type":    {"refresh_token"},
		"client_id":     {strings.TrimSpace(clientID)},
		"refresh_token": {strings.TrimSpace(refreshToken)},
		"resource":      {openai.SIWCResource},
	}
	return s.requestSIWCToken(ctx, form, proxyURL, "")
}

func (s *openaiOAuthService) requestSIWCToken(
	ctx context.Context,
	form url.Values,
	proxyURL, expectedNonce string,
) (*openai.TokenResponse, *openai.SIWCIdentity, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	clientID := strings.TrimSpace(form.Get("client_id"))
	if clientID == "" || clientID == openai.SIWCDynamicClientID {
		return nil, nil, infraerrors.BadRequest("OPENAI_SIWC_CLIENT_ID_REQUIRED", "SIWC requires the issued client_id")
	}

	// SIWC 使用常规 HTTP 客户端（不走 Codex CLI 设备指纹与 originator 伪装）
	client, err := getSharedReqClient(reqClientOptions{
		ProxyURL: proxyURL,
		Timeout:  60 * time.Second,
	})
	if err != nil {
		return nil, nil, infraerrors.New(http.StatusBadGateway, "OPENAI_OAUTH_CLIENT_INIT_FAILED", "create OpenAI SIWC HTTP client failed")
	}

	jwksURL := strings.TrimSpace(s.siwcJWKSURL)
	if jwksURL == "" {
		jwksURL = openai.SIWCJWKSURL
	}
	// 先通过同一代理拉取 JWKS，再消费一次性授权码 / Rotating Refresh Token，防止验签前白烧 RT
	jwksResp, jwksErr := client.R().
		SetContext(ctx).
		SetHeader("User-Agent", openai.SIWCAgentNameHint).
		SetHeader("Accept", "application/json").
		Get(jwksURL)
	if jwksErr != nil || jwksResp == nil || !jwksResp.IsSuccessState() {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, nil, ctxErr
		}
		if shouldReturnOpenAINoProxyHint(ctx, proxyURL, jwksErr) {
			return nil, nil, newOpenAINoProxyHintError(jwksErr)
		}
		return nil, nil, infraerrors.New(http.StatusBadGateway, "OPENAI_SIWC_JWKS_UNAVAILABLE", "OpenAI signing keys unavailable; credentials retained")
	}

	tokenURL := strings.TrimSpace(s.siwcTokenURL)
	if tokenURL == "" {
		tokenURL = openai.SIWCTokenURL
	}
	var token openai.TokenResponse
	resp, err := client.R().
		SetContext(ctx).
		SetHeader("User-Agent", openai.SIWCAgentNameHint).
		SetHeader("Accept", "application/json").
		SetFormDataFromValues(form).
		SetSuccessResult(&token).
		Post(tokenURL)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, nil, ctxErr
		}
		if shouldReturnOpenAINoProxyHint(ctx, proxyURL, err) {
			return nil, nil, newOpenAINoProxyHintError(err)
		}
		return nil, nil, infraerrors.New(http.StatusBadGateway, "OPENAI_OAUTH_REQUEST_FAILED", "SIWC token request failed")
	}
	if !resp.IsSuccessState() {
		return nil, nil, infraerrors.Newf(http.StatusBadGateway, "OPENAI_SIWC_TOKEN_FAILED", "SIWC token request failed: status %d", resp.StatusCode)
	}

	grantType := form.Get("grant_type")
	if err := openai.ValidateSIWCTokenResponse(&token, grantType); err != nil {
		return nil, nil, infraerrors.New(http.StatusBadGateway, "OPENAI_SIWC_GRANT_INVALID", err.Error())
	}

	var identity *openai.SIWCIdentity
	if strings.TrimSpace(token.IDToken) != "" {
		identity, err = openai.VerifySIWCIDToken(token.IDToken, clientID, expectedNonce, jwksResp.Bytes())
		if err != nil {
			return nil, nil, infraerrors.New(http.StatusBadGateway, "OPENAI_SIWC_ID_TOKEN_INVALID", err.Error())
		}
	} else if grantType == "authorization_code" {
		return nil, nil, infraerrors.New(http.StatusBadGateway, "OPENAI_SIWC_ID_TOKEN_INVALID", "SIWC identity token is missing")
	}

	return &token, identity, nil
}
