package builtinmonitor

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	codexOAuthClientID     = "app_EMoamEEZ73f0CkXaXp7hrann"
	codexOAuthAuthorizeURL = "https://auth.openai.com/oauth/authorize"
	codexOAuthTokenURL     = "https://auth.openai.com/oauth/token"
	codexOAuthRedirectURI  = "http://127.0.0.1:1455/auth/callback"
	codexOAuthScopes       = "openid profile email offline_access api.connectors.read api.connectors.invoke"

	codexChatGPTAccountsCheckURL = "https://chatgpt.com/backend-api/accounts/check/v4-2023-04-27"
	codexChatGPTSubscriptionsURL = "https://chatgpt.com/backend-api/subscriptions"
	codexChatGPTPrivacyURL       = "https://chatgpt.com/backend-api/settings/account_user_setting"

	pluginOAuthSessionTTL  = 30 * time.Minute
	pluginOAuthMaxSessions = 64
)

type pluginOAuthEndpoints struct {
	authorizeURL     string
	tokenURL         string
	accountsCheckURL string
	subscriptionsURL string
	privacyURL       string
}

func defaultPluginOAuthEndpoints() pluginOAuthEndpoints {
	return pluginOAuthEndpoints{
		authorizeURL:     codexOAuthAuthorizeURL,
		tokenURL:         codexOAuthTokenURL,
		accountsCheckURL: codexChatGPTAccountsCheckURL,
		subscriptionsURL: codexChatGPTSubscriptionsURL,
		privacyURL:       codexChatGPTPrivacyURL,
	}
}

type pluginOAuthSession struct {
	SessionID         string
	State             string
	CodeVerifier      string
	RedirectURI       string
	ClientID          string
	ProxyID           int64
	AccountID         int64
	FingerprintActive bool
	Platform          string
	Originator        string
	UserAgent         string
	TLSProfile        string
	AcceptEncoding    string
	TemplateName      string
	Profile           *DeviceProfile
	CreatedAt         time.Time
	ExpiresAt         time.Time
}

type pendingProfileBind struct {
	Profile   *DeviceProfile
	ExpiresAt time.Time
}

type pluginOAuthStore struct {
	mu       sync.Mutex
	sessions map[string]*pluginOAuthSession
	order    []string
	binds    map[string]pendingProfileBind
}

func newPluginOAuthStore() *pluginOAuthStore {
	return &pluginOAuthStore{
		sessions: map[string]*pluginOAuthSession{},
		binds:    map[string]pendingProfileBind{},
	}
}

func (st *pluginOAuthStore) pruneLocked(now time.Time) {
	kept := st.order[:0]
	for _, id := range st.order {
		sess, ok := st.sessions[id]
		if !ok || now.After(sess.ExpiresAt) {
			delete(st.sessions, id)
			continue
		}
		kept = append(kept, id)
	}
	st.order = kept
	for k, b := range st.binds {
		if now.After(b.ExpiresAt) {
			delete(st.binds, k)
		}
	}
}

func (st *pluginOAuthStore) putSession(sess *pluginOAuthSession) {
	now := time.Now()
	st.mu.Lock()
	defer st.mu.Unlock()
	st.pruneLocked(now)
	for len(st.order) >= pluginOAuthMaxSessions {
		oldest := st.order[0]
		st.order = st.order[1:]
		delete(st.sessions, oldest)
	}
	st.sessions[sess.SessionID] = sess
	st.order = append(st.order, sess.SessionID)
}

func (st *pluginOAuthStore) getSession(id string) (*pluginOAuthSession, bool) {
	now := time.Now()
	st.mu.Lock()
	defer st.mu.Unlock()
	st.pruneLocked(now)
	sess, ok := st.sessions[id]
	if !ok || now.After(sess.ExpiresAt) {
		delete(st.sessions, id)
		return nil, false
	}
	cp := *sess
	if sess.Profile != nil {
		p := *sess.Profile
		cp.Profile = &p
	}
	return &cp, true
}

func (st *pluginOAuthStore) deleteSession(id string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	delete(st.sessions, id)
}

func (st *pluginOAuthStore) putPendingBind(profile *DeviceProfile) string {
	if profile == nil {
		return ""
	}
	token := randomHexToken(32)
	now := time.Now()
	cp := *profile
	st.mu.Lock()
	defer st.mu.Unlock()
	st.pruneLocked(now)
	if len(st.binds) >= pluginOAuthMaxSessions {
		for k := range st.binds {
			delete(st.binds, k)
			if len(st.binds) < pluginOAuthMaxSessions {
				break
			}
		}
	}
	st.binds[token] = pendingProfileBind{
		Profile:   &cp,
		ExpiresAt: now.Add(pluginOAuthSessionTTL),
	}
	return token
}

func (st *pluginOAuthStore) takePendingBind(token string) (*DeviceProfile, bool) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, false
	}
	now := time.Now()
	st.mu.Lock()
	defer st.mu.Unlock()
	st.pruneLocked(now)
	b, ok := st.binds[token]
	if !ok || b.Profile == nil || now.After(b.ExpiresAt) {
		delete(st.binds, token)
		return nil, false
	}
	delete(st.binds, token)
	cp := *b.Profile
	return &cp, true
}

func randomBase64URL(byteLen int) string {
	b := make([]byte, byteLen)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func randomPositiveInt64() int64 {
	var b [8]byte
	_, _ = rand.Read(b[:])
	v := int64(binary.BigEndian.Uint64(b[:]) & 0x7fffffffffffffff)
	if v == 0 {
		return 1
	}
	return v
}

func pkceS256Challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// buildCodexOAuthAuthorizeURL builds an authorization URL matching official
// codex-rs/login/src/server.rs (127.0.0.1 callback, connectors scopes, originator).
func buildCodexOAuthAuthorizeURL(baseURL, clientID, redirectURI, state, codeChallenge, originator string) string {
	if baseURL == "" {
		baseURL = codexOAuthAuthorizeURL
	}
	if clientID == "" {
		clientID = codexOAuthClientID
	}
	if redirectURI == "" {
		redirectURI = codexOAuthRedirectURI
	}
	if strings.TrimSpace(originator) == "" {
		originator = codexOriginatorCLI
	}
	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("client_id", clientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("scope", codexOAuthScopes)
	q.Set("code_challenge", codeChallenge)
	q.Set("code_challenge_method", "S256")
	q.Set("id_token_add_organizations", "true")
	q.Set("codex_cli_simplified_flow", "true")
	q.Set("originator", originator)
	q.Set("state", state)
	// Official Codex CLI encodes spaces as %20 rather than + in OAuth query strings.
	encoded := strings.ReplaceAll(q.Encode(), "+", "%20")
	return baseURL + "?" + encoded
}

type pluginOAuthURLRequest struct {
	ProxyID     int64                   `json:"proxy_id,omitempty"`
	AccountID   int64                   `json:"account_id,omitempty"`
	Fingerprint *AccountFingerprintRule `json:"fingerprint,omitempty"`
}

type pluginOAuthURLResponse struct {
	SessionID         string `json:"session_id"`
	AuthURL           string `json:"auth_url"`
	State             string `json:"state"`
	RedirectURI       string `json:"redirect_uri"`
	FingerprintActive bool   `json:"fingerprint_active"`
	Platform          string `json:"platform"`
	Originator        string `json:"originator"`
	UserAgent         string `json:"user_agent"`
	TLSProfile        string `json:"tls_profile"`
	TemplateName      string `json:"template_name,omitempty"`
}

type pluginOAuthExchangeRequest struct {
	SessionID string `json:"session_id"`
	Code      string `json:"code"`
	State     string `json:"state"`
	ProxyID   int64  `json:"proxy_id,omitempty"`
}

type pluginOAuthExchangeResponse struct {
	AccessToken           string `json:"access_token"`
	RefreshToken          string `json:"refresh_token,omitempty"`
	IDToken               string `json:"id_token,omitempty"`
	ExpiresIn             int64  `json:"expires_in"`
	ExpiresAt             int64  `json:"expires_at"`
	ClientID              string `json:"client_id"`
	Email                 string `json:"email,omitempty"`
	ChatGPTAccountID      string `json:"chatgpt_account_id,omitempty"`
	ChatGPTUserID         string `json:"chatgpt_user_id,omitempty"`
	OrganizationID        string `json:"organization_id,omitempty"`
	PlanType              string `json:"plan_type,omitempty"`
	SubscriptionExpiresAt string `json:"subscription_expires_at,omitempty"`
	PrivacyMode           string `json:"privacy_mode,omitempty"`
	ProfileBindToken      string `json:"profile_bind_token,omitempty"`
	OAuthOriginator       string `json:"oauth_originator,omitempty"`
	OAuthUserAgent        string `json:"oauth_user_agent,omitempty"`
	OAuthTLSProfile       string `json:"oauth_tls_profile,omitempty"`
	OAuthPlatform         string `json:"oauth_platform,omitempty"`
}

type pluginOAuthBindProfileRequest struct {
	AccountID        int64  `json:"account_id"`
	ProfileBindToken string `json:"profile_bind_token"`
}

func (s *Service) oauthEndpoints() pluginOAuthEndpoints {
	s.mu.Lock()
	ep := s.oauthEP
	s.mu.Unlock()
	def := defaultPluginOAuthEndpoints()
	if ep.authorizeURL == "" {
		ep.authorizeURL = def.authorizeURL
	}
	if ep.tokenURL == "" {
		ep.tokenURL = def.tokenURL
	}
	if ep.accountsCheckURL == "" {
		ep.accountsCheckURL = def.accountsCheckURL
	}
	if ep.subscriptionsURL == "" {
		ep.subscriptionsURL = def.subscriptionsURL
	}
	if ep.privacyURL == "" {
		ep.privacyURL = def.privacyURL
	}
	return ep
}

func (s *Service) serveOAuth(w http.ResponseWriter, r *http.Request, path string, fail func(int, string)) {
	if r.Method != http.MethodPost {
		fail(405, "不支持的请求方法")
		return
	}
	switch path {
	case "oauth/auth-url":
		s.handleOAuthAuthURL(w, r, fail)
	case "oauth/exchange":
		s.handleOAuthExchange(w, r, fail)
	case "oauth/bind-profile":
		s.handleOAuthBindProfile(w, r, fail)
	default:
		fail(404, "未找到 OAuth 接口")
	}
}

func (s *Service) handleOAuthAuthURL(w http.ResponseWriter, r *http.Request, fail func(int, string)) {
	var req pluginOAuthURLRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		fail(400, "授权链接参数无效")
		return
	}
	if req.ProxyID < 0 || req.AccountID < 0 {
		fail(400, "代理或账号 ID 无效")
		return
	}
	fpCfg := s.fingerprintConfig()
	var resolved ResolvedFingerprint
	if req.Fingerprint != nil {
		rule := *req.Fingerprint
		rule.normalize()
		if rule.TemplateID != "" && fpCfg.findTemplate(rule.TemplateID) == nil {
			fail(400, "所选设备指纹模板不存在，请先保存设置后再试")
			return
		}
		if rule.Mode != fingerprintModeInherit && rule.Mode != fingerprintModeOn && rule.Mode != fingerprintModeOff {
			fail(400, "设备指纹模式无效")
			return
		}
		resolved = fpCfg.resolveForRule(rule)
	} else if req.AccountID > 0 {
		resolved = fpCfg.resolveForAccount(req.AccountID)
	} else {
		resolved = fpCfg.resolveForRule(AccountFingerprintRule{Mode: fingerprintModeInherit})
	}

	var profile *DeviceProfile
	if resolved.Active {
		if req.AccountID > 0 {
			profile = s.fingerprints.getOrCreateForPlatform(r.Context(), s.hostClient(), req.AccountID, resolved.Platform)
		} else {
			pepper := s.fingerprints.ensurePepper(r.Context(), s.hostClient())
			nowISO := time.Now().UTC().Format(time.RFC3339)
			profile = deriveDeviceProfileForPlatform(pepper, randomPositiveInt64(), 1, resolved.Platform, nowISO)
		}
	}

	ua, orig, _ := resolved.Config.resolveIdentity(profile, nil)
	tlsMode := tlsProfileOff
	ae := ""
	tplName := ""
	if resolved.Active {
		tlsMode = resolved.Config.TLSProfile
		ae = codexDefaultAcceptEncoding
		if resolved.Template != nil {
			tplName = resolved.Template.Name
			if resolved.Template.AcceptEncoding != "" {
				ae = resolved.Template.AcceptEncoding
			}
		}
	} else {
		// Fingerprint disabled: use standard CLI originator for authorize query.
		orig = codexOriginatorCLI
		ua = ""
	}

	verifier := randomBase64URL(64)
	challenge := pkceS256Challenge(verifier)
	state := randomBase64URL(32)
	sessionID := randomHexToken(32)
	now := time.Now()
	ep := s.oauthEndpoints()
	authURL := buildCodexOAuthAuthorizeURL(ep.authorizeURL, codexOAuthClientID, codexOAuthRedirectURI, state, challenge, orig)

	s.oauth.putSession(&pluginOAuthSession{
		SessionID:         sessionID,
		State:             state,
		CodeVerifier:      verifier,
		RedirectURI:       codexOAuthRedirectURI,
		ClientID:          codexOAuthClientID,
		ProxyID:           req.ProxyID,
		AccountID:         req.AccountID,
		FingerprintActive: resolved.Active,
		Platform:          resolved.Platform,
		Originator:        orig,
		UserAgent:         ua,
		TLSProfile:        tlsMode,
		AcceptEncoding:    ae,
		TemplateName:      tplName,
		Profile:           profile,
		CreatedAt:         now,
		ExpiresAt:         now.Add(pluginOAuthSessionTTL),
	})

	_ = json.NewEncoder(w).Encode(pluginOAuthURLResponse{
		SessionID:         sessionID,
		AuthURL:           authURL,
		State:             state,
		RedirectURI:       codexOAuthRedirectURI,
		FingerprintActive: resolved.Active,
		Platform:          resolved.Platform,
		Originator:        orig,
		UserAgent:         ua,
		TLSProfile:        tlsMode,
		TemplateName:      tplName,
	})
}

func (s *Service) handleOAuthExchange(w http.ResponseWriter, r *http.Request, fail func(int, string)) {
	var req pluginOAuthExchangeRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || dec.Decode(new(any)) != io.EOF {
		fail(400, "换票参数无效")
		return
	}
	code, state := extractOAuthCodeAndState(req.Code, req.State)
	sessionID := strings.TrimSpace(req.SessionID)
	if sessionID == "" || code == "" || state == "" {
		fail(400, "请粘贴授权后浏览器地址栏中的完整回调地址（含 code 和 state）")
		return
	}
	sess, ok := s.oauth.getSession(sessionID)
	if !ok {
		fail(400, "授权会话不存在或已过期，请重新生成授权链接")
		return
	}
	if subtle.ConstantTimeCompare([]byte(state), []byte(sess.State)) != 1 {
		fail(400, "授权 state 校验不匹配，请重新生成授权链接")
		return
	}

	proxyID := sess.ProxyID
	if req.ProxyID > 0 {
		proxyID = req.ProxyID
	}
	proxyURL := ""
	if proxyID > 0 {
		resolvedProxy, err := s.lookupAdminProxyURL(r.Context(), proxyID, r.Header.Get("X-Account-Monitor-Authorization"))
		if err != nil {
			fail(400, err.Error())
			return
		}
		proxyURL = resolvedProxy
	}

	tlsMode := tlsProfileOff
	if sess.FingerprintActive {
		tlsMode = sess.TLSProfile
	}
	tr, err := buildCodexTransport(proxyURL, tlsMode, s.pool.rootCAs)
	if err != nil {
		fail(400, "代理配置无效："+err.Error())
		return
	}
	defer tr.CloseIdleConnections()

	httpClient := &http.Client{
		Transport:     tr,
		Timeout:       30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	ep := s.oauthEndpoints()
	tok, err := exchangeCodexOAuthCode(r.Context(), httpClient, ep.tokenURL, sess, code)
	if err != nil {
		fail(502, err.Error())
		return
	}
	// Exchange succeeded; consume one-time session.
	s.oauth.deleteSession(sessionID)

	resp := pluginOAuthExchangeResponse{
		AccessToken:     tok.AccessToken,
		RefreshToken:    tok.RefreshToken,
		IDToken:         tok.IDToken,
		ExpiresIn:       tok.ExpiresIn,
		ExpiresAt:       time.Now().Unix() + tok.ExpiresIn,
		ClientID:        sess.ClientID,
		OAuthOriginator: sess.Originator,
		OAuthUserAgent:  sess.UserAgent,
		OAuthTLSProfile: tlsMode,
		OAuthPlatform:   sess.Platform,
	}

	// Parse ID token claims (and access_token poid fallback).
	if tok.IDToken != "" {
		if claims, parseErr := decodeOpenAIJWTClaims(tok.IDToken); parseErr == nil {
			resp.Email = claims.Email
			if claims.OpenAIAuth != nil {
				resp.ChatGPTAccountID = claims.OpenAIAuth.ChatGPTAccountID
				resp.ChatGPTUserID = claims.OpenAIAuth.ChatGPTUserID
				resp.PlanType = claims.OpenAIAuth.ChatGPTPlanType
				resp.OrganizationID = claims.defaultOrganizationID()
			}
		}
	}
	orgID := resp.OrganizationID
	if orgID == "" && tok.AccessToken != "" {
		if atClaims, parseErr := decodeOpenAIJWTClaims(tok.AccessToken); parseErr == nil && atClaims.OpenAIAuth != nil {
			orgID = atClaims.OpenAIAuth.POID
		}
	}

	// Best-effort account info & privacy enrichment using the SAME uTLS transport,
	// proxy and selected device fingerprint.
	enrichOAuthTokenWithFingerprint(r.Context(), httpClient, ep, sess, &resp, orgID)

	// Retain pre-generated DeviceProfile for newly added accounts so account creation
	// binds the exact same device identity (installation_id / hardware UUID / OS version).
	if sess.AccountID == 0 && sess.FingerprintActive && sess.Profile != nil {
		resp.ProfileBindToken = s.oauth.putPendingBind(sess.Profile)
	}

	_ = json.NewEncoder(w).Encode(resp)
}

func (s *Service) handleOAuthBindProfile(w http.ResponseWriter, r *http.Request, fail func(int, string)) {
	var req pluginOAuthBindProfileRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || dec.Decode(new(any)) != io.EOF {
		fail(400, "绑定参数无效")
		return
	}
	if req.AccountID <= 0 || strings.TrimSpace(req.ProfileBindToken) == "" {
		fail(400, "缺少账号 ID 或绑定令牌")
		return
	}
	profile, ok := s.oauth.takePendingBind(req.ProfileBindToken)
	if !ok {
		fail(404, "预生成设备档案不存在或已过期")
		return
	}
	bound, err := s.fingerprints.bindPreGeneratedProfile(r.Context(), s.hostClient(), req.AccountID, profile)
	if err != nil {
		fail(503, err.Error())
		return
	}
	s.pool.evictAccount(req.AccountID)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"bound":   true,
		"profile": bound,
	})
}

func extractOAuthCodeAndState(rawCode, fallbackState string) (code, state string) {
	code = strings.TrimSpace(rawCode)
	state = strings.TrimSpace(fallbackState)
	if strings.Contains(code, "://") || strings.Contains(code, "?") {
		if u, err := url.Parse(code); err == nil {
			q := u.Query()
			if c := strings.TrimSpace(q.Get("code")); c != "" {
				code = c
			}
			if st := strings.TrimSpace(q.Get("state")); st != "" {
				state = st
			}
		}
	}
	return code, state
}

func (s *Service) lookupAdminProxyURL(ctx context.Context, proxyID int64, adminAuthHeader string) (string, error) {
	if proxyID <= 0 {
		return "", nil
	}
	base := s.localAdminAPIBase()
	endpoint := base + "/admin/proxies/" + strconv.FormatInt(proxyID, 10)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", errors.New("无法构造代理查询请求")
	}
	if strings.HasPrefix(strings.TrimSpace(adminAuthHeader), "Bearer ") {
		req.Header.Set("Authorization", strings.TrimSpace(adminAuthHeader))
	} else if key := s.configuredAdminKey(); key != "" {
		req.Header.Set("x-api-key", key)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Admin-UI-Request", "1")
	client := s.adminClient
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("redirect refused") }}
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", errors.New("无法读取原版代理配置，请检查后台服务")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("读取代理 #%d 失败（HTTP %d）", proxyID, resp.StatusCode)
	}
	var env struct {
		Code int `json:"code"`
		Data struct {
			ID       int64  `json:"id"`
			Protocol string `json:"protocol"`
			Host     string `json:"host"`
			Port     int    `json:"port"`
			Username string `json:"username"`
			Password string `json:"password"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 256*1024)).Decode(&env); err != nil || env.Code != 0 {
		return "", fmt.Errorf("代理 #%d 返回格式无效", proxyID)
	}
	p := env.Data
	if strings.TrimSpace(p.Protocol) == "" || strings.TrimSpace(p.Host) == "" || p.Port <= 0 {
		return "", fmt.Errorf("代理 #%d 地址配置不完整", proxyID)
	}
	u := &url.URL{
		Scheme: strings.ToLower(strings.TrimSpace(p.Protocol)),
		Host:   fmt.Sprintf("%s:%d", strings.TrimSpace(p.Host), p.Port),
	}
	if p.Username != "" {
		if p.Password != "" {
			u.User = url.UserPassword(p.Username, p.Password)
		} else {
			u.User = url.User(p.Username)
		}
	}
	return u.String(), nil
}

func (s *Service) localAdminAPIBase() string {
	endpoint := strings.TrimSpace(s.adminVerifyURL)
	if endpoint == "" {
		return "http://127.0.0.1:8080/api/v1"
	}
	if idx := strings.Index(endpoint, "/admin/"); idx > 0 {
		return endpoint[:idx]
	}
	return "http://127.0.0.1:8080/api/v1"
}

type openAITokenEndpointResp struct {
	AccessToken  string `json:"access_token"`
	IDToken      string `json:"id_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	Scope        string `json:"scope"`
}

func exchangeCodexOAuthCode(ctx context.Context, client *http.Client, tokenURL string, sess *pluginOAuthSession, code string) (*openAITokenEndpointResp, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("client_id", sess.ClientID)
	form.Set("code", code)
	form.Set("redirect_uri", sess.RedirectURI)
	form.Set("code_verifier", sess.CodeVerifier)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, errors.New("无法构造换票请求")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if sess.FingerprintActive {
		if sess.UserAgent != "" {
			req.Header.Set("User-Agent", sess.UserAgent)
		}
		if sess.Originator != "" {
			req.Header.Set("Originator", sess.Originator)
		}
		if sess.AcceptEncoding != "" {
			req.Header.Set("Accept-Encoding", sess.AcceptEncoding)
		}
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连接 OpenAI 换票失败：%s", sanitizeDetail(clip(err.Error(), 240)))
	}
	defer resp.Body.Close()
	decodeCompressedResponse(resp)

	rawBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail, _, _ := httpDetail(rawBody)
		if detail == "" {
			detail = sanitizeDetail(clip(string(rawBody), 240))
		}
		return nil, fmt.Errorf("OpenAI 换票被拒绝（HTTP %d）：%s", resp.StatusCode, detail)
	}
	var out openAITokenEndpointResp
	if err := json.Unmarshal(rawBody, &out); err != nil || strings.TrimSpace(out.AccessToken) == "" {
		return nil, errors.New("OpenAI 换票返回数据缺少 access_token")
	}
	return &out, nil
}

type openAIJWTClaims struct {
	Email      string `json:"email"`
	Exp        int64  `json:"exp"`
	OpenAIAuth *struct {
		ChatGPTAccountID string `json:"chatgpt_account_id"`
		ChatGPTUserID    string `json:"chatgpt_user_id"`
		ChatGPTPlanType  string `json:"chatgpt_plan_type"`
		POID             string `json:"poid"`
		Organizations    []struct {
			ID        string `json:"id"`
			IsDefault bool   `json:"is_default"`
		} `json:"organizations"`
	} `json:"https://api.openai.com/auth"`
}

func (c *openAIJWTClaims) defaultOrganizationID() string {
	if c == nil || c.OpenAIAuth == nil {
		return ""
	}
	for _, org := range c.OpenAIAuth.Organizations {
		if org.IsDefault && strings.TrimSpace(org.ID) != "" {
			return strings.TrimSpace(org.ID)
		}
	}
	if len(c.OpenAIAuth.Organizations) > 0 {
		return strings.TrimSpace(c.OpenAIAuth.Organizations[0].ID)
	}
	return ""
}

func decodeOpenAIJWTClaims(jwtToken string) (*openAIJWTClaims, error) {
	parts := strings.Split(strings.TrimSpace(jwtToken), ".")
	if len(parts) != 3 {
		return nil, errors.New("invalid jwt")
	}
	decoded, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		padded := parts[1]
		switch len(padded) % 4 {
		case 2:
			padded += "=="
		case 3:
			padded += "="
		}
		decoded, err = base64.URLEncoding.DecodeString(padded)
		if err != nil {
			return nil, err
		}
	}
	var claims openAIJWTClaims
	if err := json.Unmarshal(decoded, &claims); err != nil {
		return nil, err
	}
	return &claims, nil
}

func enrichOAuthTokenWithFingerprint(
	parent context.Context,
	client *http.Client,
	ep pluginOAuthEndpoints,
	sess *pluginOAuthSession,
	out *pluginOAuthExchangeResponse,
	orgID string,
) {
	if out == nil || strings.TrimSpace(out.AccessToken) == "" {
		return
	}
	applyAuthHeaders := func(req *http.Request) {
		req.Header.Set("Authorization", "Bearer "+out.AccessToken)
		req.Header.Set("Accept", "application/json")
		if sess.FingerprintActive {
			if sess.UserAgent != "" {
				req.Header.Set("User-Agent", sess.UserAgent)
			}
			if sess.Originator != "" {
				req.Header.Set("Originator", sess.Originator)
			}
			if sess.AcceptEncoding != "" {
				req.Header.Set("Accept-Encoding", sess.AcceptEncoding)
			}
		}
	}

	// 1. Best-effort accounts/check for plan_type / subscription_expires_at / email.
	forcePersonalSubLookup := false
	if ep.accountsCheckURL != "" {
		ctx, cancel := context.WithTimeout(parent, 10*time.Second)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, ep.accountsCheckURL, nil)
		if err == nil {
			applyAuthHeaders(req)
			req.Header.Set("Origin", "https://chatgpt.com")
			req.Header.Set("Referer", "https://chatgpt.com/")
			if resp, doErr := client.Do(req); doErr == nil {
				func() {
					defer resp.Body.Close()
					decodeCompressedResponse(resp)
					if resp.StatusCode < 200 || resp.StatusCode >= 300 {
						return
					}
					var payload map[string]any
					if json.NewDecoder(io.LimitReader(resp.Body, 512*1024)).Decode(&payload) != nil {
						return
					}
					plan, expiresAt, acctID := extractChatGPTCheckAccountInfo(payload, orgID)
					appliedPlan := strings.TrimSpace(out.PlanType) == "" && strings.TrimSpace(plan) != ""
					if appliedPlan {
						out.PlanType = plan
					}
					if expiresAt != "" {
						personal := strings.TrimSpace(out.ChatGPTAccountID)
						if appliedPlan || personal == "" || acctID == "" || strings.EqualFold(personal, acctID) {
							out.SubscriptionExpiresAt = expiresAt
						} else {
							forcePersonalSubLookup = true
						}
					}
				}()
			}
		}
		cancel()
	}

	// 2. Best-effort personal subscription endpoint if expires_at is missing.
	if (forcePersonalSubLookup || strings.TrimSpace(out.SubscriptionExpiresAt) == "") && ep.subscriptionsURL != "" {
		subAcctID := firstNonEmpty(out.ChatGPTAccountID, out.OrganizationID, orgID)
		if subAcctID != "" {
			ctx, cancel := context.WithTimeout(parent, 10*time.Second)
			u := ep.subscriptionsURL + "?account_id=" + url.QueryEscape(subAcctID)
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
			if err == nil {
				applyAuthHeaders(req)
				req.Header.Set("Origin", "https://chatgpt.com")
				req.Header.Set("Referer", "https://chatgpt.com/")
				if resp, doErr := client.Do(req); doErr == nil {
					func() {
						defer resp.Body.Close()
						decodeCompressedResponse(resp)
						if resp.StatusCode < 200 || resp.StatusCode >= 300 {
							return
						}
						var sub struct {
							ActiveUntil string `json:"active_until"`
						}
						if json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(&sub) == nil {
							if until := strings.TrimSpace(sub.ActiveUntil); until != "" {
								if _, parseErr := time.Parse(time.RFC3339, until); parseErr == nil {
									out.SubscriptionExpiresAt = until
								}
							}
						}
					}()
				}
			}
			cancel()
		}
	}

	// 3. Best-effort disable model training sharing.
	if ep.privacyURL != "" {
		ctx, cancel := context.WithTimeout(parent, 10*time.Second)
		u := ep.privacyURL + "?feature=training_allowed&value=false"
		req, err := http.NewRequestWithContext(ctx, http.MethodPatch, u, nil)
		if err == nil {
			applyAuthHeaders(req)
			req.Header.Set("Origin", "https://chatgpt.com")
			req.Header.Set("Referer", "https://chatgpt.com/")
			req.Header.Set("sec-fetch-mode", "cors")
			req.Header.Set("sec-fetch-site", "same-origin")
			req.Header.Set("sec-fetch-dest", "empty")
			resp, doErr := client.Do(req)
			if doErr != nil {
				out.PrivacyMode = "training_set_failed"
			} else {
				func() {
					defer resp.Body.Close()
					decodeCompressedResponse(resp)
					if resp.StatusCode >= 200 && resp.StatusCode < 300 {
						out.PrivacyMode = "training_off"
						return
					}
					bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
					bodyStr := string(bodyBytes)
					if (resp.StatusCode == 403 || resp.StatusCode == 503) &&
						(strings.EqualFold(strings.TrimSpace(resp.Header.Get("cf-mitigated")), "challenge") ||
							strings.Contains(bodyStr, "cloudflare") || strings.Contains(bodyStr, "Just a moment")) {
						out.PrivacyMode = "training_set_cf_blocked"
						return
					}
					out.PrivacyMode = "training_set_failed"
				}()
			}
		}
		cancel()
	}
}

func extractChatGPTCheckAccountInfo(payload map[string]any, orgID string) (planType, expiresAt, accountID string) {
	accounts, _ := payload["accounts"].(map[string]any)
	if len(accounts) == 0 {
		return "", "", ""
	}
	extractOne := func(acct map[string]any, fallbackKey string) (p, exp, id string) {
		if acctObj, _ := acct["account"].(map[string]any); acctObj != nil {
			if deactivated, _ := acctObj["is_deactivated"].(bool); deactivated {
				return "", "", ""
			}
			p = strings.TrimSpace(stringField(acctObj, "plan_type"))
			id = strings.TrimSpace(stringField(acctObj, "account_id"))
		}
		if ent, _ := acct["entitlement"].(map[string]any); ent != nil {
			if p == "" {
				p = strings.TrimSpace(stringField(ent, "subscription_plan"))
			}
			exp = strings.TrimSpace(stringField(ent, "expires_at"))
		}
		if id == "" && fallbackKey != "default" {
			id = fallbackKey
		}
		return p, exp, id
	}
	if orgID != "" {
		if acct, _ := accounts[orgID].(map[string]any); acct != nil {
			p, exp, id := extractOne(acct, orgID)
			if p != "" {
				return p, exp, id
			}
		}
	}
	type cand struct{ p, exp, id string }
	var defC, paidC, anyC cand
	for k, raw := range accounts {
		acct, _ := raw.(map[string]any)
		if acct == nil {
			continue
		}
		p, exp, id := extractOne(acct, k)
		if p == "" {
			continue
		}
		if anyC.p == "" {
			anyC = cand{p, exp, id}
		}
		if acctObj, _ := acct["account"].(map[string]any); acctObj != nil {
			if isDef, _ := acctObj["is_default"].(bool); isDef {
				defC = cand{p, exp, id}
			}
		}
		if !strings.EqualFold(p, "free") && paidC.p == "" {
			paidC = cand{p, exp, id}
		}
	}
	switch {
	case defC.p != "":
		return defC.p, defC.exp, defC.id
	case paidC.p != "":
		return paidC.p, paidC.exp, paidC.id
	default:
		return anyC.p, anyC.exp, anyC.id
	}
}
