package builtinmonitor

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
)

// An upstream identity is bound to one HTTPS origin and one ordinary user.
// Only the random wrapping key belongs in the encrypted plugin configuration.
type SupplierConfig struct {
	ID         string            `json:"id"`
	Kind       string            `json:"kind,omitempty"`      // sub2api-z: ""|"sub2api" | "standalone"
	OwnPool    bool              `json:"own_pool,omitempty"`  // sub2api-z: 自有号池/自营（如 CPR）
	Origin     string            `json:"origin,omitempty"`
	Session    string            `json:"session,omitempty"`
	Name       string            `json:"name"`
	Interval   int               `json:"interval"`
	Paused     bool              `json:"paused"`
	Archived   bool              `json:"archived,omitempty"` // sub2api-z: 移入收藏夹，收起不占主列表
	UpRate     float64           `json:"up_rate,omitempty"`
	LocalRate  float64           `json:"local_rate,omitempty"`
	CostRate   float64           `json:"cost_rate,omitempty"` // sub2api-z: 独立外部渠道默认固定成本倍率
	ErrorLimit float64           `json:"error_limit"`
	CacheFloor float64           `json:"cache_floor,omitempty"`
	Recover    int               `json:"recover"`
	Channels   []SupplierChannel `json:"channels"`

	// Read-only fields of v0.5.82–v0.5.84, cleared during migration.
	OldLine  float64        `json:"line,omitempty"`
	OldRules map[string]any `json:"rules,omitempty"`
}

// A channel is one upstream key and exactly one local OpenAI API key account.
type SupplierChannel struct {
	KeyID   int64    `json:"key_id"`
	GroupID int64    `json:"group_id"`
	Name    string   `json:"name"`
	Account int64    `json:"account_id"`
	BaseURL string   `json:"base_url,omitempty"`
	Groups  []int64  `json:"groups,omitempty"`
	Models  []string `json:"models,omitempty"`
	// Mapping replaces the whitelist when set, as in the original dialog.
	Mapping map[string]string `json:"mapping,omitempty"`
	Options *SupplierOptions  `json:"options,omitempty"`
	Limit    int               `json:"limit,omitempty"`
	Policy   string            `json:"policy_id,omitempty"`
	MixMode  string            `json:"mix_mode,omitempty"`  // sub2api-z: "" | "auto" | "ahead" | "own" | "behind" | "manual"
	CostRate float64           `json:"cost_rate,omitempty"` // sub2api-z: 独立外部渠道单通道固定成本倍率
	Legacy   bool              `json:"legacy,omitempty"`

	// Read-only fields of v0.5.82–v0.5.84, cleared during migration.
	OldRole         string `json:"role,omitempty"`
	OldBase         int    `json:"base,omitempty"`
	OldBurst        int    `json:"burst,omitempty"`
	OldManage       bool   `json:"manage,omitempty"`
	OldProtect      bool   `json:"protect,omitempty"`
	OldModel        string `json:"model,omitempty"`
	OldProbeMinutes int    `json:"probe_minutes,omitempty"`
}

const (
	supplierErrorLimit = 20
	supplierRecover    = 3
)

// v0.5.82 links had no concurrency limit and stay read-only until a
// deliberate save. Roles, priority lines and health rules of v0.5.84 are
// replaced by the circuit breaker and are dropped here.
func migrateSuppliers(list []SupplierConfig) {
	for i := range list {
		p := &list[i]
		if p.ErrorLimit == 0 {
			p.ErrorLimit = supplierErrorLimit
		}
		if p.Recover == 0 {
			p.Recover = supplierRecover
		}
		p.OldLine, p.OldRules = 0, nil
		if p.isStandalone() {
			// sub2api-z: 独立/自营供应商通道直接绑定已有本地账号，不强制要求 Limit，也不标为 Legacy。
			for j := range p.Channels {
				ch := &p.Channels[j]
				ch.OldRole, ch.OldBase, ch.OldBurst, ch.OldManage, ch.OldProtect, ch.OldModel, ch.OldProbeMinutes = "", 0, 0, false, false, "", 0
			}
			continue
		}
		for j := range p.Channels {
			ch := &p.Channels[j]
			if ch.Limit == 0 {
				ch.Legacy = true
				ch.Limit = max(ch.OldBurst, 3)
			}
			ch.OldRole, ch.OldBase, ch.OldBurst, ch.OldManage, ch.OldProtect, ch.OldModel, ch.OldProbeMinutes = "", 0, 0, false, false, "", 0
		}
	}
}
func validateSuppliers(list []SupplierConfig) error {
	if len(list) > 20 {
		return errors.New("最多接入 20 个供应商")
	}
	seen, local := map[string]bool{}, map[int64]string{}
	count := 0
	for _, p := range list {
		if p.Kind != "" && p.Kind != supplierKindSub2API && p.Kind != supplierKindStandalone {
			return errors.New("供应商类型无效")
		}
		if p.isStandalone() {
			if err := validateStandaloneSupplier(p, seen, local, &count); err != nil {
				return err
			}
			continue
		}
		origin, err := supplierOrigin(p.Origin)
		secret, e := base64.RawURLEncoding.DecodeString(p.Session)
		if err != nil || origin != p.Origin || e != nil || len(secret) != 32 || len(p.ID) != 32 || strings.Trim(p.ID, "0123456789abcdef") != "" {
			return errors.New("供应商连接无效，请重新登录")
		}
		if seen[p.ID] {
			return errors.New("同一供应商账号已接入，请编辑已有通道")
		}
		seen[p.ID] = true
		if p.ErrorLimit < 1 || p.ErrorLimit > 100 || p.CacheFloor < 0 || p.CacheFloor > 100 || p.Recover < 1 || p.Recover > 20 {
			return errors.New("熔断设置无效：报错率 1–100%，缓存率 0–100%，恢复轮数 1–20")
		}
		if strings.TrimSpace(p.Name) == "" || utf8.RuneCountInString(p.Name) > 60 || p.Interval < 5 || p.Interval > 1440 {
			return errors.New("请填写供应商名称和 5–1440 分钟的同步间隔")
		}
		for _, rate := range []float64{p.UpRate, p.LocalRate} {
			if rate < 0 || rate > 1e6 || (rate > 0 && rate < 0.000001) {
				return errors.New("充值倍率须为正数，留空自动读取")
			}
		}
		if len(p.Channels) == 0 {
			return errors.New("每家供应商请至少选择一个通道")
		}
		keys := map[int64]bool{}
		for _, ch := range p.Channels {
			count++
			if count > 100 {
				return errors.New("供应商监控最多支持 100 个通道")
			}
			if ch.KeyID <= 0 || keys[ch.KeyID] || ch.GroupID <= 0 || strings.TrimSpace(ch.Name) == "" || utf8.RuneCountInString(ch.Name) > 100 {
				return errors.New("供应商通道重复或未绑定有效分组")
			}
			if !validSupplierMixMode(ch.MixMode) {
				return errors.New("通道融合调度档位无效")
			}
			keys[ch.KeyID] = true
			if ch.BaseURL != "" {
				if base, err := supplierBase(ch.BaseURL); err != nil || base != ch.BaseURL {
					return errSupplierBase
				}
			}
			if !ch.Legacy {
				if ch.Account <= 0 {
					return errors.New("供应商通道缺少托管账号")
				}
				if err := validateChannel(ch); err != nil {
					return err
				}
			}
			if id := ch.Account; id != 0 {
				if id <= 0 {
					return errors.New("本地账号 ID 无效")
				}
				if prev := local[id]; prev != "" {
					return fmt.Errorf("本地账号 #%d 已绑定 %s，不能重复计算收入", id, prev)
				}
				local[id] = p.Name + " / " + ch.Name
			}
		}
	}
	return nil
}

func supplierOrigin(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery || (u.Path != "" && u.Path != "/") || strings.Contains(u.Host, "%") {
		return "", errors.New("请填供应商网站的完整 HTTPS 地址，不含路径、参数或账号信息")
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") {
		return "", errors.New("仅支持公网供应商地址")
	}
	if addr, e := netip.ParseAddr(host); e == nil {
		if !publicSupplierIP(addr) {
			return "", errors.New("仅支持公网供应商地址")
		}
		host = addr.String()
		if addr.Is6() {
			host = "[" + host + "]"
		}
	}
	if port := u.Port(); port != "" && port != "443" {
		n, e := strconv.Atoi(port)
		if e != nil || n < 1 || n > 65535 {
			return "", errors.New("供应商端口无效")
		}
		host += ":" + strconv.Itoa(n)
	}
	return "https://" + host, nil
}

func publicSupplierIP(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsGlobalUnicast() || a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() || a.Zone() != "" {
		return false
	}
	for _, s := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "198.18.0.0/15", "240.0.0.0/4", "64:ff9b::/96", "64:ff9b:1::/48", "2002::/16", "2001::/32", "fec0::/10"} {
		if netip.MustParsePrefix(s).Contains(a) {
			return false
		}
	}
	return true
}

// Check the resolved address at dial time. Never send credentials through a
// system proxy, a redirect, or a second, unchecked DNS lookup.
func supplierDial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	for _, ip := range ips {
		if !publicSupplierIP(ip) {
			continue
		}
		d := net.Dialer{Timeout: 4 * time.Second}
		if conn, e := d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port)); e == nil {
			return conn, nil
		}
	}
	return nil, errors.New("供应商地址无法连接")
}

var supplierTransport = &http.Transport{DialContext: supplierDial, TLSHandshakeTimeout: 6 * time.Second, IdleConnTimeout: 60 * time.Second, MaxIdleConnsPerHost: 3, MaxConnsPerHost: 4, MaxResponseHeaderBytes: 65536}

type supplierClient struct {
	origin string
	http   http.Client
	token  string
}

func (s *Service) supplierClient(origin string) *supplierClient {
	transport := s.suppliers.transport
	if transport == nil {
		transport = supplierTransport
	}
	return &supplierClient{origin: origin, http: http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}
func (c *supplierClient) request(ctx context.Context, path string, body any, token string) (*http.Response, error) {
	method := http.MethodGet
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, errors.New("请求格式无效")
		}
		reader = bytes.NewReader(b)
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, c.origin+path, reader)
	if err != nil {
		return nil, errors.New("供应商地址无效")
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	if path == "/v1/responses" {
		req.Header.Set("Accept", "text/event-stream")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, errors.New("请求超时或取消")
		}
		return nil, errors.New("无法连接供应商，请检查公网地址和证书")
	}
	if resp.StatusCode != 200 {
		defer resp.Body.Close()
		if path == "/api/v1/auth/refresh" {
			// Only map known reason codes. The response can echo credentials.
			var failure struct {
				Reason string `json:"reason"`
			}
			_ = json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(&failure)
			switch failure.Reason {
			case "SESSION_BINDING_MISMATCH":
				return nil, errors.New("供应商绑定了登录 IP 或浏览器，当前会话已失效。请改用账号密码或联系供应商提供授权方式")
			case "REFRESH_TOKEN_INVALID", "REFRESH_TOKEN_REUSED", "REFRESH_TOKEN_EXPIRED", "TOKEN_REVOKED":
				return nil, errors.New("刷新令牌已失效或已使用，请用新的会话重新连接")
			}
		}
		if resp.StatusCode == 401 {
			return nil, errSupplierAuth
		}
		return nil, fmt.Errorf("供应商返回 HTTP %d", resp.StatusCode)
	}
	return resp, nil
}

var errSupplierAuth = errors.New("供应商登录无效，请重新连接")

func (c *supplierClient) api(ctx context.Context, path string, body, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	resp, err := c.request(ctx, "/api/v1"+path, body, c.token)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var envelope struct {
		Code *int            `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&envelope) != nil || envelope.Code == nil || *envelope.Code != 0 || len(envelope.Data) == 0 || (string(envelope.Data) == "null" && path != "/groups/rates") || json.Unmarshal(envelope.Data, out) != nil {
		return errors.New("供应商接口未返回有效的 sub2api 数据")
	}
	return nil
}

type supplierSession struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
}
type supplierLogin struct {
	Origin       string `json:"origin"`
	Email        string `json:"email"`
	Password     string `json:"password"`
	TOTP         string `json:"totp"`
	RefreshToken string `json:"refresh_token"`
	Preview      string `json:"preview"`
	ExpectedID   string `json:"expected_id"`
}
type supplierProfile struct {
	ID      int64    `json:"id"`
	Balance *float64 `json:"balance"`
}
type supplierKey struct {
	ID      int64          `json:"id"`
	Name    string         `json:"name"`
	Status  string         `json:"status"`
	GroupID int64          `json:"group_id"`
	Group   *supplierGroup `json:"group"`
	Secret  string         `json:"key"`
}
type supplierGroup struct {
	ID       int64    `json:"id"`
	Name     string   `json:"name"`
	Platform string   `json:"platform"`
	Rate     *float64 `json:"rate_multiplier"`
	Plan     string   `json:"subscription_type"`
	Peak     bool     `json:"peak_rate_enabled"`
	Start    string   `json:"peak_start"`
	End      string   `json:"peak_end"`
	PeakRate float64  `json:"peak_rate_multiplier"`
}
type supplierChoice struct {
	NeedsKey   bool     `json:"needs_key"`
	Models     []string `json:"models,omitempty"`
	Rate       *float64 `json:"rate,omitempty"`
	RateSource string   `json:"rate_source,omitempty"`
	Recharge   float64  `json:"recharge,omitempty"`
	ID         int64    `json:"key_id"`
	Name       string   `json:"name"`
	Status     string   `json:"status"`
	GroupID    int64    `json:"group_id"`
	Group      string   `json:"group"`
	Platform   string   `json:"platform"`
}

func supplierChoices(keys []supplierKey) []supplierChoice {
	out := make([]supplierChoice, 0, len(keys))
	for _, k := range keys {
		choice := supplierChoice{ID: k.ID, Name: clip(k.Name, 80), Status: clip(k.Status, 20), GroupID: k.GroupID}
		if k.Group != nil {
			choice.Group = clip(k.Group.Name, 60)
			choice.Platform = clip(k.Group.Platform, 20)
		}
		out = append(out, choice)
	}
	return out
}
func (c *supplierClient) keys(ctx context.Context) ([]supplierKey, error) {
	var keys []supplierKey
	for page := 1; page <= 20; page++ {
		var data struct {
			Items []supplierKey `json:"items"`
			Pages int           `json:"pages"`
			Total int           `json:"total"`
		}
		if err := c.api(ctx, fmt.Sprintf("/keys?page_size=100&page=%d&sort_by=id&sort_order=asc", page), nil, &data); err != nil {
			return nil, err
		}
		keys = append(keys, data.Items...)
		if data.Pages > 0 && page >= data.Pages || data.Pages == 0 && data.Total <= len(keys) {
			return keys, nil
		}
	}
	return nil, errors.New("供应商 Key 列表未读完整，请减少通道数量")
}
func supplierID(origin string, owner int64) string {
	digest := sha256.Sum256([]byte(fmt.Sprintf("%s/%d", origin, owner)))
	return fmt.Sprintf("%x", digest[:16])
}
func supplierSessionKey(p SupplierConfig) string {
	return fmt.Sprintf("auth.%x", sha256.Sum256([]byte(p.Session)))
}
func sessionCipher(p SupplierConfig) (cipher.AEAD, []byte, error) {
	k, err := base64.RawURLEncoding.DecodeString(p.Session)
	if err != nil {
		return nil, nil, err
	}
	block, err := aes.NewCipher(k)
	if err != nil {
		return nil, nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	return aead, []byte(p.Origin + "/" + p.ID), err
}

const (
	supplierNS         = "supplier"
	supplierPreviewTTL = 3600
	supplierSessionTTL = 90 * 86400
)

func saveSupplierSession(ctx context.Context, h pluginv1.HostServiceClient, p SupplierConfig, ss supplierSession, ttl int64) error {
	aead, aad, err := sessionCipher(p)
	if err != nil {
		return errSupplierAuth
	}
	raw, _ := json.Marshal(ss)
	_, err = h.KVSet(ctx, &pluginv1.KVSetRequest{Namespace: supplierNS, Key: supplierSessionKey(p), Value: aead.Seal(nil, nil, raw, aad), TtlSeconds: ttl})
	if err != nil {
		return errors.New("供应商会话保存失败，请重新连接")
	}
	return nil
}

// A paused connection should survive the short-lived login preview without
// reaching out to the provider. This copies only an existing sealed session.
func extendSupplierSession(ctx context.Context, h pluginv1.HostServiceClient, p SupplierConfig) error {
	key := supplierSessionKey(p)
	record, err := h.KVGet(ctx, &pluginv1.KVGetRequest{Namespace: supplierNS, Key: key})
	if err != nil || !record.Found {
		return errSupplierAuth
	}
	_, err = h.KVSet(ctx, &pluginv1.KVSetRequest{Namespace: supplierNS, Key: key, Value: record.Value, TtlSeconds: supplierSessionTTL})
	if err != nil {
		return errors.New("供应商会话保存失败")
	}
	return nil
}

func newSupplierSessionKey() string {
	secret := make([]byte, 32)
	rand.Read(secret)
	return base64.RawURLEncoding.EncodeToString(secret)
}

// Serialize by wrapping key, including the transition from a preview without
// an owner to the verified, owner-bound session.
func (s *Service) lockSupplierSession(p SupplierConfig) func() {
	digest := sha256.Sum256([]byte(p.Session))
	lock := &s.suppliers.auth[int(digest[0])%len(s.suppliers.auth)]
	lock.Lock()
	return lock.Unlock
}

func loadSupplierSession(ctx context.Context, h pluginv1.HostServiceClient, p SupplierConfig) (supplierSession, error) {
	var ss supplierSession
	record, err := h.KVGet(ctx, &pluginv1.KVGetRequest{Namespace: supplierNS, Key: supplierSessionKey(p)})
	if err != nil {
		return ss, errors.New("读取供应商会话失败")
	}
	aead, aad, err := sessionCipher(p)
	if err != nil || !record.Found {
		return ss, errSupplierAuth
	}
	raw, err := aead.Open(nil, nil, record.Value, aad)
	if err != nil || json.Unmarshal(raw, &ss) != nil || ss.Access == "" {
		return supplierSession{}, errSupplierAuth
	}
	return ss, nil
}

// Exchange once. As soon as the old refresh token is consumed, persist the
// replacement before attempting any other upstream operation. Only retry KV.
func (c *supplierClient) rotateSession(ctx context.Context, h pluginv1.HostServiceClient, p SupplierConfig, token string, active bool) (supplierSession, error) {
	var next supplierSession
	c.token = ""
	if err := c.api(ctx, "/auth/refresh", map[string]string{"refresh_token": token}, &next); err != nil {
		return supplierSession{}, err
	}
	if next.Access == "" || next.Refresh == "" {
		return supplierSession{}, errors.New("供应商未返回完整的续期凭证，请重新登录")
	}
	ttl := int64(supplierSessionTTL)
	if !active {
		ttl = supplierPreviewTTL
	}
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Second)
	defer cancel()
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-persist.Done():
				return supplierSession{}, errSupplierRotated
			case <-time.After(time.Duration(attempt) * 150 * time.Millisecond):
			}
		}
		if err := saveSupplierSession(persist, h, p, next, ttl); err == nil {
			return next, nil
		}
	}
	return supplierSession{}, errSupplierRotated
}

var errSupplierRotated = errors.New("上游已轮换令牌，但保存新会话失败。请检查插件存储后用新凭证重新连接")

// A separate first response lets the editor keep its preview across profile
// or catalog failures. Empty ID in the AAD prevents use as a saved supplier.
func (s *Service) importSupplierToken(ctx context.Context, h pluginv1.HostServiceClient, in supplierLogin) (SupplierConfig, error) {
	var p SupplierConfig
	origin, err := supplierOrigin(in.Origin)
	if err != nil {
		return p, err
	}
	token := strings.TrimSpace(in.RefreshToken)
	if in.Preview != "" || in.Email != "" || in.Password != "" || in.TOTP != "" {
		return p, errors.New("请只选择一种供应商登录方式")
	}
	if len(token) != 67 || !strings.HasPrefix(token, "rt_") || strings.Trim(token[3:], "0123456789abcdef") != "" {
		return p, errors.New("请填写供应商 sub2api 的 Refresh Token（rt_ 开头，后接 64 位十六进制字符）")
	}
	p = SupplierConfig{Origin: origin, Session: newSupplierSessionKey()}
	// Check that the host can write this key before spending a one-use token.
	if err := saveSupplierSession(ctx, h, p, supplierSession{}, 60); err != nil {
		return SupplierConfig{}, errors.New("插件存储不可用，尚未兑换令牌，请稍后重试")
	}
	if _, err := s.supplierClient(origin).rotateSession(ctx, h, p, token, false); err != nil {
		return SupplierConfig{}, err
	}
	return p, nil
}

func (c *supplierClient) passwordLogin(ctx context.Context, in supplierLogin) (supplierSession, int64, error) {
	if strings.TrimSpace(in.Email) == "" || in.Password == "" {
		return supplierSession{}, 0, errors.New("请填写供应商登录邮箱与密码")
	}
	var auth struct {
		supplierSession
		Requires bool            `json:"requires_2fa"`
		Temp     string          `json:"temp_token"`
		User     supplierProfile `json:"user"`
	}
	err := c.api(ctx, "/auth/login", map[string]string{"email": strings.TrimSpace(in.Email), "password": in.Password}, &auth)
	if err != nil {
		return supplierSession{}, 0, fmt.Errorf("登录失败，请检查账号、密码或网站验证要求（%w）", err)
	}
	if auth.Requires {
		if len(in.TOTP) != 6 {
			return supplierSession{}, 0, errors.New("供应商需要 6 位动态验证码，请填写后重新连接")
		}
		if err = c.api(ctx, "/auth/login/2fa", map[string]string{"temp_token": auth.Temp, "totp_code": in.TOTP}, &auth); err != nil {
			return supplierSession{}, 0, errors.New("动态验证码验证失败，请重试")
		}
	}
	if auth.Access == "" || auth.User.ID <= 0 {
		return supplierSession{}, 0, errSupplierAuth
	}
	return auth.supplierSession, auth.User.ID, nil
}

func (s *Service) connectSupplier(ctx context.Context, h pluginv1.HostServiceClient, in supplierLogin) (SupplierConfig, []supplierChoice, error) {
	origin, err := supplierOrigin(in.Origin)
	if err != nil {
		return SupplierConfig{}, nil, err
	}
	if in.RefreshToken != "" || in.Preview != "" && (in.Email != "" || in.Password != "" || in.TOTP != "") {
		return SupplierConfig{}, nil, errors.New("请只选择一种供应商登录方式")
	}
	p := SupplierConfig{Origin: origin, Session: in.Preview}
	c := s.supplierClient(origin)
	var ss supplierSession
	var owner int64
	if in.Preview != "" {
		defer s.lockSupplierSession(p)()
		var profile supplierProfile
		ss, profile, err = c.sessionProfile(ctx, h, p, false)
		owner = profile.ID
	} else {
		ss, owner, err = c.passwordLogin(ctx, in)
		p.Session = newSupplierSessionKey()
	}
	if err != nil {
		return SupplierConfig{}, nil, err
	}
	p.ID = supplierID(origin, owner)
	if in.ExpectedID != "" && in.ExpectedID != p.ID {
		return SupplierConfig{}, nil, errors.New("登录账号与原供应商不一致，请更换凭证或单独接入新账号")
	}
	c.token = ss.Access
	keys, err := c.keys(ctx)
	if err != nil {
		return SupplierConfig{}, nil, err
	}
	if len(keys) == 0 {
		return SupplierConfig{}, nil, errors.New("未找到 Key，请先在供应商网站创建并绑定分组")
	}
	if err = saveSupplierSession(ctx, h, p, ss, supplierPreviewTTL); err != nil {
		return SupplierConfig{}, nil, err
	}
	return p, c.catalog(ctx, keys), nil
}

// Caller holds the session lock through any subsequent write. Once a supplier
// has an owner, every profile read must agree with the stored identity.
func (c *supplierClient) sessionProfile(ctx context.Context, h pluginv1.HostServiceClient, p SupplierConfig, active bool) (supplierSession, supplierProfile, error) {
	var profile supplierProfile
	ss, err := loadSupplierSession(ctx, h, p)
	if err != nil {
		return supplierSession{}, profile, err
	}
	c.token = ss.Access
	err = c.api(ctx, "/user/profile", nil, &profile)
	rotate := errors.Is(err, errSupplierAuth) && ss.Refresh != ""
	if rotate {
		ss, err = c.rotateSession(ctx, h, p, ss.Refresh, active)
		if err != nil {
			return supplierSession{}, profile, err
		}
		c.token = ss.Access
		err = c.api(ctx, "/user/profile", nil, &profile)
	}
	if err != nil {
		return supplierSession{}, profile, err
	}
	if profile.ID <= 0 || p.ID != "" && supplierID(p.Origin, profile.ID) != p.ID {
		return supplierSession{}, profile, errSupplierAuth
	}
	// A rotation already wrote the full TTL. Leave unverified previews short.
	if active && !rotate {
		if err = saveSupplierSession(ctx, h, p, ss, supplierSessionTTL); err != nil {
			return supplierSession{}, profile, err
		}
	}
	return ss, profile, nil
}

func (s *Service) openSupplier(ctx context.Context, h pluginv1.HostServiceClient, p SupplierConfig) (*supplierClient, supplierProfile, error) {
	return s.readSupplier(ctx, h, p, true)
}
func (s *Service) readSupplier(ctx context.Context, h pluginv1.HostServiceClient, p SupplierConfig, active bool) (*supplierClient, supplierProfile, error) {
	defer s.lockSupplierSession(p)()
	c := s.supplierClient(p.Origin)
	_, profile, err := c.sessionProfile(ctx, h, p, active)
	if err != nil {
		return nil, profile, err
	}
	return c, profile, nil
}
