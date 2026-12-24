package service

import (
	"context"
	"crypto/subtle"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
)

// sub2api-z: Sign in with ChatGPT (SIWC) 账号识别、授权回调校验、JWKS 认证编排与刷新节流。
const (
	OpenAIAuthModeSIWC           = "siwc"
	OpenAIAuthFlowSIWC           = openai.OAuthFlowSIWC
	siwcMaxCallbackURLLength     = 16 << 10
	siwcSubjectCredentialKey     = "siwc_subject"
	siwcDeviceIDCredentialKey    = "device_id"
	siwcScopeCredentialKey       = "scope"
	siwcEarliestRefreshCredKey   = "earliest_refresh_at"
)

// OpenAISIWCOAuthClient is an optional extension implemented by the OpenAI OAuth HTTP repository
// for SIWC token exchange and refresh with JWKS signature verification.
type OpenAISIWCOAuthClient interface {
	ExchangeSIWCCode(ctx context.Context, code, codeVerifier, redirectURI, proxyURL, clientID, expectedNonce string) (*openai.TokenResponse, *openai.SIWCIdentity, error)
	RefreshSIWCToken(ctx context.Context, refreshToken, proxyURL, clientID string) (*openai.TokenResponse, *openai.SIWCIdentity, error)
}

// IsOpenAISIWC reports whether this account is an OpenAI OAuth account authenticated via SIWC.
func (a *Account) IsOpenAISIWC() bool {
	if a == nil || !a.IsOpenAIOAuth() {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(a.GetCredential(openAIAuthModeCredentialKey)), OpenAIAuthModeSIWC)
}

// SIWCEarliestRefreshAt returns the earliest unix timestamp OpenAI permits refreshing this SIWC grant.
func (a *Account) SIWCEarliestRefreshAt() int64 {
	if a == nil || a.Credentials == nil {
		return 0
	}
	if ts := openai.ParseSIWCEarliestRefreshAt(a.Credentials[siwcEarliestRefreshDualKey]); ts > 0 {
		return ts
	}
	return openai.ParseSIWCEarliestRefreshAt(a.Credentials[siwcEarliestRefreshCredKey])
}

// siwcShouldDeferRefresh returns true when OpenAI specified earliest_refresh_at in the future
// and the current SIWC access_token is still unexpired (matches open-webui-chatgpt-siwc).
func siwcShouldDeferRefresh(account *Account, now time.Time) bool {
	if !account.IsOpenAISIWC() {
		return false
	}
	earliest := account.SIWCEarliestRefreshAt()
	if earliest <= 0 || now.Unix() >= earliest {
		return false
	}
	if expiresAt := account.GetSIWCExpiresAt(); expiresAt != nil && expiresAt.After(now) {
		return true
	}
	return false
}

// GenerateAuthURLWithFlow generates either a standard Codex OAuth URL or a SIWC authorization URL.
// When flow == "siwc" and existingAccount is a SIWC account, it reuses its host/device ID, issued
// client_id, id_token_hint, and email login_hint.
func (s *OpenAIOAuthService) GenerateAuthURLWithFlow(
	ctx context.Context,
	proxyID *int64,
	redirectURI, platform, flow string,
	existingAccount *Account,
) (*OpenAIAuthURLResult, error) {
	if !strings.EqualFold(strings.TrimSpace(flow), OpenAIAuthFlowSIWC) {
		return s.GenerateAuthURL(ctx, proxyID, redirectURI, platform)
	}

	state, err := openai.GenerateState()
	if err != nil {
		return nil, infraerrors.Newf(http.StatusInternalServerError, "OPENAI_OAUTH_STATE_FAILED", "failed to generate state: %v", err)
	}
	codeVerifier, err := openai.GenerateCodeVerifier()
	if err != nil {
		return nil, infraerrors.Newf(http.StatusInternalServerError, "OPENAI_OAUTH_VERIFIER_FAILED", "failed to generate code verifier: %v", err)
	}
	nonce, err := openai.GenerateSIWCNonce()
	if err != nil {
		return nil, infraerrors.Newf(http.StatusInternalServerError, "OPENAI_SIWC_NONCE_FAILED", "failed to generate nonce: %v", err)
	}
	sessionID, err := openai.GenerateSessionID()
	if err != nil {
		return nil, infraerrors.Newf(http.StatusInternalServerError, "OPENAI_OAUTH_SESSION_FAILED", "failed to generate session ID: %v", err)
	}

	var proxyURL string
	if proxyID != nil {
		proxy, err := s.proxyRepo.GetByID(ctx, *proxyID)
		if err != nil {
			return nil, infraerrors.Newf(http.StatusBadRequest, "OPENAI_OAUTH_PROXY_NOT_FOUND", "proxy not found: %v", err)
		}
		if proxy != nil {
			proxyURL = proxy.URL()
		}
	}

	if strings.TrimSpace(redirectURI) == "" {
		redirectURI = openai.SIWCRedirectURI
	}

	deviceID := openai.GenerateSIWCHostID()
	existingClientID := ""
	idTokenHint := ""
	loginHint := ""
	if existingAccount != nil && existingAccount.HasOpenAISIWCCredentials() {
		if savedDevice := existingAccount.GetSIWCDeviceID(); savedDevice != "" {
			deviceID = strings.TrimPrefix(strings.ToLower(savedDevice), "urn:uuid:")
		}
		if savedClient := existingAccount.GetSIWCClientID(); savedClient != "" && savedClient != openai.SIWCDynamicClientID {
			existingClientID = savedClient
		}
		idTokenHint = existingAccount.GetSIWCIDToken()
		loginHint = strings.TrimSpace(existingAccount.GetCredential("email"))
	} else if existingAccount != nil {
		loginHint = strings.TrimSpace(existingAccount.GetCredential("email"))
	}

	session := &openai.OAuthSession{
		State:        state,
		CodeVerifier: codeVerifier,
		ClientID:     existingClientID,
		RedirectURI:  redirectURI,
		ProxyURL:     proxyURL,
		CreatedAt:    time.Now(),
		Flow:         OpenAIAuthFlowSIWC,
		Nonce:        nonce,
		DeviceID:     deviceID,
	}
	s.sessionStore.Set(sessionID, session)

	authURL := openai.BuildSIWCAuthorizationURL(
		state,
		nonce,
		deviceID,
		openai.GenerateCodeChallenge(codeVerifier),
		redirectURI,
		existingClientID,
		idTokenHint,
		loginHint,
	)
	return &OpenAIAuthURLResult{
		AuthURL:   authURL,
		SessionID: sessionID,
	}, nil
}

// ParseSIWCCallback accepts either a full loopback callback URL in input.Code or explicit
// code/state/client_id fields, strictly validating redirect URI, duplicate params, state,
// consent errors, and the dynamically issued client_id.
func ParseSIWCCallback(input *OpenAIExchangeCodeInput, session *openai.OAuthSession) (string, string, error) {
	if input == nil || session == nil {
		return "", "", infraerrors.BadRequest("OPENAI_SIWC_CALLBACK_INVALID", "invalid SIWC callback")
	}
	code := strings.TrimSpace(input.Code)
	state := strings.TrimSpace(input.State)
	clientID := strings.TrimSpace(input.ClientID)

	if len(code) > siwcMaxCallbackURLLength {
		return "", "", infraerrors.BadRequest("OPENAI_SIWC_CALLBACK_INVALID", "SIWC callback URL is too long")
	}
	if input.RedirectURI != "" && input.RedirectURI != session.RedirectURI {
		return "", "", infraerrors.BadRequest("OPENAI_SIWC_CALLBACK_INVALID", "SIWC redirect_uri does not match the authorization session")
	}

	if strings.Contains(code, "://") {
		callback, err := url.Parse(code)
		expected, expectedErr := url.Parse(session.RedirectURI)
		if err != nil || expectedErr != nil ||
			callback.User != nil || callback.Fragment != "" || callback.Opaque != "" || callback.RawPath != "" ||
			callback.Scheme != expected.Scheme || !strings.EqualFold(callback.Host, expected.Host) || callback.Path != expected.Path {
			return "", "", infraerrors.BadRequest("OPENAI_SIWC_CALLBACK_INVALID", "SIWC callback URL does not match the authorization session")
		}
		values, err := url.ParseQuery(callback.RawQuery)
		if err != nil {
			return "", "", infraerrors.BadRequest("OPENAI_SIWC_CALLBACK_INVALID", "invalid SIWC callback query")
		}
		for _, key := range []string{"code", "state", "client_id", "error"} {
			if len(values[key]) > 1 {
				return "", "", infraerrors.BadRequest("OPENAI_SIWC_CALLBACK_INVALID", "duplicate SIWC callback parameter")
			}
		}
		if values.Get("error") != "" {
			return "", "", infraerrors.BadRequest("OPENAI_SIWC_ACCESS_DENIED", "SIWC authorization was declined or requires user interaction")
		}
		callbackState := strings.TrimSpace(values.Get("state"))
		callbackClientID := strings.TrimSpace(values.Get("client_id"))
		if (state != "" && callbackState != "" && state != callbackState) ||
			(clientID != "" && callbackClientID != "" && clientID != callbackClientID) {
			return "", "", infraerrors.BadRequest("OPENAI_SIWC_CALLBACK_INVALID", "SIWC callback fields disagree")
		}
		code = strings.TrimSpace(values.Get("code"))
		if callbackState != "" {
			state = callbackState
		}
		if callbackClientID != "" {
			clientID = callbackClientID
		}
	}

	if state == "" || subtle.ConstantTimeCompare([]byte(state), []byte(session.State)) != 1 {
		return "", "", infraerrors.BadRequest("OPENAI_OAUTH_INVALID_STATE", "invalid oauth state")
	}
	if code == "" {
		return "", "", infraerrors.BadRequest("OPENAI_SIWC_CODE_REQUIRED", "SIWC authorization code is required")
	}
	if session.ClientID != "" {
		if clientID != "" && clientID != session.ClientID {
			return "", "", infraerrors.BadRequest("OPENAI_SIWC_CLIENT_MISMATCH", "SIWC issued client_id changed")
		}
		clientID = session.ClientID
	}
	if clientID == "" || clientID == openai.SIWCDynamicClientID {
		return "", "", infraerrors.BadRequest("OPENAI_SIWC_CLIENT_ID_REQUIRED", "paste the complete SIWC callback URL including client_id")
	}
	return code, clientID, nil
}

func (s *OpenAIOAuthService) exchangeSIWCCode(ctx context.Context, input *OpenAIExchangeCodeInput, session *openai.OAuthSession) (*OpenAITokenInfo, error) {
	code, clientID, err := ParseSIWCCallback(input, session)
	if err != nil {
		return nil, err
	}
	siwcClient, ok := s.oauthClient.(OpenAISIWCOAuthClient)
	if !ok {
		return nil, infraerrors.New(http.StatusServiceUnavailable, "OPENAI_SIWC_UNAVAILABLE", "SIWC OAuth client is unavailable")
	}

	proxyURL := session.ProxyURL
	if input.ProxyID != nil {
		proxy, err := s.proxyRepo.GetByID(ctx, *input.ProxyID)
		if err != nil {
			return nil, infraerrors.Newf(http.StatusBadRequest, "OPENAI_OAUTH_PROXY_NOT_FOUND", "proxy not found: %v", err)
		}
		if proxy != nil {
			proxyURL = proxy.URL()
		}
	}

	// Atomically consume the session BEFORE calling OpenAI token endpoint (matches ranxi2001).
	consumed, valid := s.sessionStore.Take(input.SessionID)
	if !valid || consumed == nil || subtle.ConstantTimeCompare([]byte(consumed.State), []byte(session.State)) != 1 {
		return nil, infraerrors.Conflict("OPENAI_SIWC_SESSION_CONSUMED", "SIWC authorization session was already used")
	}

	tokenResp, identity, err := siwcClient.ExchangeSIWCCode(
		ctx,
		code,
		consumed.CodeVerifier,
		consumed.RedirectURI,
		proxyURL,
		clientID,
		consumed.Nonce,
	)
	if err != nil {
		return nil, err
	}

	return buildSIWCTokenInfo(tokenResp, identity, clientID, consumed.DeviceID, ""), nil
}

// RefreshSIWCAccountToken 显式刷新账号的 SIWC 令牌（即使当前处于 OA 备用模式也强制走 SIWC 刷新，不碰 OA）。
func (s *OpenAIOAuthService) RefreshSIWCAccountToken(ctx context.Context, account *Account) (*OpenAITokenInfo, error) {
	if s == nil || account == nil {
		return nil, infraerrors.BadRequest("INVALID_ACCOUNT", "account is nil")
	}
	proxyURL, err := resolveOpenAIBoundProxyURL(ctx, account, s.proxyRepo)
	if err != nil {
		return nil, err
	}
	return s.refreshSIWCAccountToken(ctx, account, proxyURL)
}

func (s *OpenAIOAuthService) refreshSIWCAccountToken(ctx context.Context, account *Account, proxyURL string) (*OpenAITokenInfo, error) {
	clientID := account.GetSIWCClientID()
	refreshToken := account.GetSIWCRefreshToken()
	if clientID == "" || clientID == openai.SIWCDynamicClientID || refreshToken == "" {
		return nil, infraerrors.BadRequest("OPENAI_SIWC_CREDENTIALS_MISSING", "SIWC requires its issued client_id and refresh_token; reauthorize ChatGPT")
	}

	// Honor earliest_refresh_at when access_token is still valid.
	if siwcShouldDeferRefresh(account, time.Now()) {
		info := &OpenAITokenInfo{
			AccessToken:       account.GetSIWCAccessToken(),
			RefreshToken:      refreshToken,
			IDToken:           account.GetSIWCIDToken(),
			ClientID:          clientID,
			AuthMode:          OpenAIAuthModeSIWC,
			Scope:             account.GetSIWCScope(),
			DeviceID:          account.GetSIWCDeviceID(),
			SIWCSubject:       strings.TrimSpace(account.GetCredential(siwcSubjectCredentialKey)),
			EarliestRefreshAt: account.SIWCEarliestRefreshAt(),
			Email:             account.GetCredential("email"),
		}
		if expiresAt := account.GetSIWCExpiresAt(); expiresAt != nil {
			info.ExpiresAt = expiresAt.Unix()
			info.ExpiresIn = int64(time.Until(*expiresAt).Seconds())
		}
		return info, nil
	}

	siwcClient, ok := s.oauthClient.(OpenAISIWCOAuthClient)
	if !ok {
		return nil, infraerrors.New(http.StatusServiceUnavailable, "OPENAI_SIWC_UNAVAILABLE", "SIWC OAuth client is unavailable")
	}

	tokenResp, identity, err := siwcClient.RefreshSIWCToken(ctx, refreshToken, proxyURL, clientID)
	if err != nil {
		return nil, err
	}

	savedSubject := strings.TrimSpace(account.GetCredential(siwcSubjectCredentialKey))
	if identity != nil && savedSubject != "" && strings.TrimSpace(identity.Subject) != savedSubject {
		return nil, infraerrors.New(http.StatusConflict, "OPENAI_SIWC_SUBJECT_MISMATCH", "SIWC refreshed identity does not match the saved ChatGPT account")
	}

	info := buildSIWCTokenInfo(
		tokenResp,
		identity,
		clientID,
		account.GetSIWCDeviceID(),
		savedSubject,
	)
	info.refreshedAt = time.Now().UTC()
	if info.Scope == "" {
		info.Scope = account.GetSIWCScope()
	}
	if info.Email == "" {
		info.Email = strings.TrimSpace(account.GetCredential("email"))
	}
	return info, nil
}

func buildSIWCTokenInfo(
	tokenResp *openai.TokenResponse,
	identity *openai.SIWCIdentity,
	clientID, deviceID, fallbackSubject string,
) *OpenAITokenInfo {
	info := &OpenAITokenInfo{
		AccessToken:       tokenResp.AccessToken,
		RefreshToken:      tokenResp.RefreshToken,
		IDToken:           tokenResp.IDToken,
		ExpiresIn:         tokenResp.ExpiresIn,
		ExpiresAt:         time.Now().Unix() + tokenResp.ExpiresIn,
		ClientID:          strings.TrimSpace(clientID),
		AuthMode:          OpenAIAuthModeSIWC,
		Scope:             strings.TrimSpace(tokenResp.Scope),
		DeviceID:          strings.TrimSpace(deviceID),
		SIWCSubject:       strings.TrimSpace(fallbackSubject),
		EarliestRefreshAt: openai.ParseSIWCEarliestRefreshAt(tokenResp.EarliestRefreshAt),
	}
	if identity != nil {
		if sub := strings.TrimSpace(identity.Subject); sub != "" {
			info.SIWCSubject = sub
		}
		if email := strings.TrimSpace(identity.Email); email != "" {
			info.Email = email
		}
	}
	if tokenResp.IDToken != "" {
		if claims, err := openai.ParseIDToken(tokenResp.IDToken); err == nil && claims != nil {
			user := claims.GetUserInfo()
			if info.Email == "" {
				info.Email = user.Email
			}
			if info.SIWCSubject == "" {
				info.SIWCSubject = strings.TrimSpace(claims.Sub)
			}
			info.ChatGPTAccountID = user.ChatGPTAccountID
			info.ChatGPTUserID = user.ChatGPTUserID
			info.OrganizationID = user.OrganizationID
			info.PlanType = user.PlanType
		}
	}
	return info
}

func applySIWCCredentials(tokenInfo *OpenAITokenInfo, creds map[string]any) {
	if tokenInfo == nil || creds == nil || !strings.EqualFold(strings.TrimSpace(tokenInfo.AuthMode), OpenAIAuthModeSIWC) {
		return
	}
	creds[openAIAuthModeCredentialKey] = OpenAIAuthModeSIWC
	if strings.TrimSpace(tokenInfo.Scope) != "" {
		creds[siwcScopeCredentialKey] = strings.TrimSpace(tokenInfo.Scope)
	}
	if strings.TrimSpace(tokenInfo.DeviceID) != "" {
		creds[siwcDeviceIDCredentialKey] = strings.TrimSpace(tokenInfo.DeviceID)
	}
	if strings.TrimSpace(tokenInfo.SIWCSubject) != "" {
		creds[siwcSubjectCredentialKey] = strings.TrimSpace(tokenInfo.SIWCSubject)
	}
	if tokenInfo.EarliestRefreshAt > 0 {
		creds[siwcEarliestRefreshCredKey] = strconv.FormatInt(tokenInfo.EarliestRefreshAt, 10)
	}
}
