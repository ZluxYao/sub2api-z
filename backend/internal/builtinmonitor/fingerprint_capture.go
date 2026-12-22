package builtinmonitor

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	fpCaptureMaxSessions       = 16
	fpCaptureDefaultTTLMinutes = 30
	fpCaptureMaxTTLMinutes     = 120
	fpCaptureDefaultMaxHits    = 5
	fpCaptureMaxHitsLimit      = 20
	fpCaptureBodyLimit         = 256 * 1024
	fpOutboundMaxHits          = 5
	fpOutboundDefaultTTL       = 15 * time.Minute
)

var (
	fpDesktopAppVerRe = regexp.MustCompile(`\((?:Codex Desktop|codex_work_desktop)\s*;\s*([^)]+)\)`)
)

type CapturedHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// CapturedFingerprint records one sanitized real client request received by the
// temporary capture probe endpoint (/account-monitor/api/fp-capture/<token>/...).
type CapturedFingerprint struct {
	ID                  string               `json:"id"`
	CapturedAt          string               `json:"captured_at"`
	Method              string               `json:"method"`
	Path                string               `json:"path"`
	Proto               string               `json:"proto"`
	RequestKind         string               `json:"request_kind,omitempty"` // "chat_turn" | "websocket" | "subagent" | "thread_title" | "models"
	Subagent            string               `json:"subagent,omitempty"`
	KeyMatch            string               `json:"key_match"` // "matched" | "token_only" | "unrestricted"
	UserAgent           string               `json:"user_agent"`
	Originator          string               `json:"originator,omitempty"`
	Version             string               `json:"version,omitempty"`
	DetectedPlatform    string               `json:"detected_platform"`
	AppVersion          string               `json:"app_version,omitempty"`
	BetaFeatures        string               `json:"beta_features,omitempty"`
	Exclude             string               `json:"exclude,omitempty"`
	ExcludeStreamFields string               `json:"exclude_stream_fields,omitempty"`
	AcceptEncoding      string               `json:"accept_encoding,omitempty"`
	Headers             []CapturedHeader     `json:"headers"`
	TurnMetadataKeys    []string             `json:"turn_metadata_keys,omitempty"`
	TurnMetadataSandbox string               `json:"turn_metadata_sandbox,omitempty"`
	ClientMetadataKeys  []string             `json:"client_metadata_keys,omitempty"`
	BodyModel           string               `json:"body_model,omitempty"`
	BodyServiceTier     string               `json:"body_service_tier,omitempty"`
	SuggestedTemplate   *FingerprintTemplate `json:"suggested_template,omitempty"`
}

// FingerprintCaptureSession represents one admin-created probe session targeting
// a specific API key (stored only as SHA-256 + masked label) or client device.
type FingerprintCaptureSession struct {
	ID            string                `json:"id"`
	Token         string                `json:"token"`
	Label         string                `json:"label"`
	TargetKeyMask string                `json:"target_key_mask,omitempty"`
	TargetKeyHash string                `json:"-"`
	HasTargetKey  bool                  `json:"has_target_key"`
	CreatedAt     string                `json:"created_at"`
	ExpiresAt     string                `json:"expires_at"`
	MaxHits       int                   `json:"max_hits"`
	Active        bool                  `json:"active"`
	Hits          []CapturedFingerprint `json:"hits"`
	expiresTime   time.Time
}

// OutboundFingerprintCapture records the actual final outbound headers and TLS
// mode sent by Forward or probe for an OAuth account when armed by an admin.
type OutboundFingerprintCapture struct {
	CapturedAt            string           `json:"captured_at"`
	Source                string           `json:"source"` // "forward" | "probe"
	Endpoint              string           `json:"endpoint"`
	AccountID             int64            `json:"account_id"`
	FingerprintActive     bool             `json:"fingerprint_active"`
	RuleSource            string           `json:"rule_source"`
	Platform              string           `json:"platform"`
	TemplateName          string           `json:"template_name,omitempty"`
	TLSProfile            string           `json:"tls_profile"`
	Switched              bool             `json:"switched"`
	ClientFeaturesApplied bool             `json:"client_features_applied"`
	UserAgent             string           `json:"user_agent"`
	Originator            string           `json:"originator,omitempty"`
	Version               string           `json:"version,omitempty"`
	InstallationID        string           `json:"installation_id,omitempty"`
	Headers               []CapturedHeader `json:"headers"`
}

type accountOutboundCaptureState struct {
	armedUntil time.Time
	remaining  int
	captures   []OutboundFingerprintCapture
}

type fingerprintCaptureStore struct {
	mu       sync.Mutex
	sessions []*FingerprintCaptureSession
	outbound map[int64]*accountOutboundCaptureState
}

func newFingerprintCaptureStore() *fingerprintCaptureStore {
	return &fingerprintCaptureStore{
		outbound: map[int64]*accountOutboundCaptureState{},
	}
}

func randomHexToken(byteLen int) string {
	b := make([]byte, byteLen)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func maskCaptureKey(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	r := []rune(raw)
	if len(r) <= 8 {
		return "****"
	}
	if len(r) <= 14 {
		return string(r[:3]) + "…" + string(r[len(r)-3:])
	}
	return string(r[:6]) + "…" + string(r[len(r)-4:])
}

func sha256Hex(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func (c *fingerprintCaptureStore) pruneLocked(now time.Time) {
	for _, s := range c.sessions {
		if s.Active && now.After(s.expiresTime) {
			s.Active = false
		}
	}
	for id, st := range c.outbound {
		if st == nil {
			delete(c.outbound, id)
			continue
		}
		if !st.armedUntil.IsZero() && now.After(st.armedUntil) {
			st.armedUntil = time.Time{}
			st.remaining = 0
		}
	}
}

func (c *fingerprintCaptureStore) startSession(label, targetKey string, ttlMinutes, maxHits int) (*FingerprintCaptureSession, error) {
	label = strings.TrimSpace(label)
	if label == "" {
		label = "客户端指纹捕捉"
	}
	if len([]rune(label)) > 48 {
		return nil, errors.New("捕捉任务名称不能超过 48 个字符")
	}
	if ttlMinutes <= 0 {
		ttlMinutes = fpCaptureDefaultTTLMinutes
	}
	if ttlMinutes < 5 || ttlMinutes > fpCaptureMaxTTLMinutes {
		return nil, errors.New("有效时长须为 5–120 分钟")
	}
	if maxHits <= 0 {
		maxHits = fpCaptureDefaultMaxHits
	}
	if maxHits < 1 || maxHits > fpCaptureMaxHitsLimit {
		return nil, errors.New("最多捕捉条数须为 1–20")
	}
	targetKey = strings.TrimSpace(targetKey)
	targetKey = strings.TrimPrefix(targetKey, "Bearer ")
	targetKey = strings.TrimSpace(targetKey)
	if len(targetKey) > 512 {
		return nil, errors.New("目标 Key 过长")
	}

	now := time.Now().UTC()
	exp := now.Add(time.Duration(ttlMinutes) * time.Minute)
	sess := &FingerprintCaptureSession{
		ID:            "cap_" + randomHexToken(6),
		Token:         randomHexToken(16),
		Label:         label,
		TargetKeyMask: maskCaptureKey(targetKey),
		HasTargetKey:  targetKey != "",
		CreatedAt:     now.Format(time.RFC3339),
		ExpiresAt:     exp.Format(time.RFC3339),
		MaxHits:       maxHits,
		Active:        true,
		Hits:          []CapturedFingerprint{},
		expiresTime:   exp,
	}
	if targetKey != "" {
		sess.TargetKeyHash = sha256Hex(targetKey)
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.pruneLocked(now)
	c.sessions = append([]*FingerprintCaptureSession{sess}, c.sessions...)
	if len(c.sessions) > fpCaptureMaxSessions {
		c.sessions = c.sessions[:fpCaptureMaxSessions]
	}
	return cloneCaptureSession(sess), nil
}

func (c *fingerprintCaptureStore) listSessions() []FingerprintCaptureSession {
	now := time.Now().UTC()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pruneLocked(now)
	out := make([]FingerprintCaptureSession, 0, len(c.sessions))
	for _, s := range c.sessions {
		out = append(out, *cloneCaptureSession(s))
	}
	return out
}

func (c *fingerprintCaptureStore) stopSession(id string, remove bool) bool {
	id = strings.TrimSpace(id)
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, s := range c.sessions {
		if s.ID == id {
			if remove {
				c.sessions = append(c.sessions[:i], c.sessions[i+1:]...)
			} else {
				s.Active = false
			}
			return true
		}
	}
	return false
}

func (c *fingerprintCaptureStore) clearSessionHits(id string) bool {
	id = strings.TrimSpace(id)
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, s := range c.sessions {
		if s.ID == id {
			s.Hits = []CapturedFingerprint{}
			return true
		}
	}
	return false
}

func (c *fingerprintCaptureStore) matchAndRecord(token string, r *http.Request, subpath string, body []byte) (hit *CapturedFingerprint, statusCode int, errMsg string) {
	now := time.Now().UTC()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pruneLocked(now)

	var sess *FingerprintCaptureSession
	for _, cand := range c.sessions {
		if len(cand.Token) == len(token) && subtle.ConstantTimeCompare([]byte(cand.Token), []byte(token)) == 1 {
			sess = cand
			break
		}
	}
	if sess == nil {
		return nil, http.StatusNotFound, "capture session not found"
	}
	if !sess.Active {
		return nil, http.StatusGone, "capture session is stopped or expired"
	}

	// Verify target API key when configured AND presented on the request.
	keyMatch := "unrestricted"
	if sess.TargetKeyHash != "" {
		presented := extractPresentedKey(r)
		if presented != "" {
			gotHash := sha256Hex(presented)
			if subtle.ConstantTimeCompare([]byte(gotHash), []byte(sess.TargetKeyHash)) != 1 {
				return nil, http.StatusForbidden, "API key does not match the capture target"
			}
			keyMatch = "matched"
		} else {
			// Documented openresty-account-monitor.conf strips Authorization on /account-monitor/.
			keyMatch = "token_only"
		}
	}

	// GET /models is often sent by Codex Desktop before POST /responses: answer cleanly
	// without consuming the capture slot if the client has not sent /responses yet,
	// unless it already carries a Codex UA and the session has room.
	captured := buildCapturedFingerprint(r, subpath, body, keyMatch, sess.Label, sess.TargetKeyMask, now)
	if len(sess.Hits) < sess.MaxHits {
		sess.Hits = append([]CapturedFingerprint{captured}, sess.Hits...)
		if len(sess.Hits) >= sess.MaxHits && !isModelsProbePath(subpath) {
			sess.Active = false
		}
	}
	cp := captured
	return &cp, http.StatusOK, ""
}

func (c *fingerprintCaptureStore) setOutboundArmed(accountID int64, armed bool) (bool, []OutboundFingerprintCapture) {
	now := time.Now().UTC()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pruneLocked(now)
	st := c.outbound[accountID]
	if st == nil {
		st = &accountOutboundCaptureState{}
		c.outbound[accountID] = st
	}
	if armed {
		st.armedUntil = now.Add(fpOutboundDefaultTTL)
		st.remaining = fpOutboundMaxHits
	} else {
		st.armedUntil = time.Time{}
		st.remaining = 0
	}
	return c.isOutboundArmedLocked(st, now), append([]OutboundFingerprintCapture(nil), st.captures...)
}

func (c *fingerprintCaptureStore) outboundView(accountID int64) (bool, []OutboundFingerprintCapture) {
	now := time.Now().UTC()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pruneLocked(now)
	st := c.outbound[accountID]
	if st == nil {
		return false, nil
	}
	return c.isOutboundArmedLocked(st, now), append([]OutboundFingerprintCapture(nil), st.captures...)
}

func (c *fingerprintCaptureStore) isOutboundArmedLocked(st *accountOutboundCaptureState, now time.Time) bool {
	return st != nil && st.remaining > 0 && !st.armedUntil.IsZero() && now.Before(st.armedUntil)
}

func (c *fingerprintCaptureStore) isOutboundArmed(accountID int64) bool {
	if c == nil || accountID <= 0 {
		return false
	}
	now := time.Now().UTC()
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.isOutboundArmedLocked(c.outbound[accountID], now)
}

func (c *fingerprintCaptureStore) recordOutbound(rec OutboundFingerprintCapture) {
	if c == nil || rec.AccountID <= 0 {
		return
	}
	now := time.Now().UTC()
	c.mu.Lock()
	defer c.mu.Unlock()
	st := c.outbound[rec.AccountID]
	if !c.isOutboundArmedLocked(st, now) {
		return
	}
	rec.CapturedAt = now.Format(time.RFC3339)
	st.captures = append([]OutboundFingerprintCapture{rec}, st.captures...)
	if len(st.captures) > fpOutboundMaxHits {
		st.captures = st.captures[:fpOutboundMaxHits]
	}
	st.remaining--
	if st.remaining <= 0 {
		st.armedUntil = time.Time{}
	}
}

func cloneCaptureSession(s *FingerprintCaptureSession) *FingerprintCaptureSession {
	if s == nil {
		return nil
	}
	cp := *s
	cp.Hits = make([]CapturedFingerprint, len(s.Hits))
	for i := range s.Hits {
		h := s.Hits[i]
		h.Headers = append([]CapturedHeader(nil), h.Headers...)
		h.TurnMetadataKeys = append([]string(nil), h.TurnMetadataKeys...)
		h.ClientMetadataKeys = append([]string(nil), h.ClientMetadataKeys...)
		if h.SuggestedTemplate != nil {
			t := *h.SuggestedTemplate
			if len(t.ExtraHeaders) > 0 {
				t.ExtraHeaders = make(map[string]string, len(h.SuggestedTemplate.ExtraHeaders))
				for k, v := range h.SuggestedTemplate.ExtraHeaders {
					t.ExtraHeaders[k] = v
				}
			}
			h.SuggestedTemplate = &t
		}
		cp.Hits[i] = h
	}
	return &cp
}

func extractPresentedKey(r *http.Request) string {
	if auth := strings.TrimSpace(r.Header.Get("Authorization")); auth != "" {
		if strings.HasPrefix(strings.ToLower(auth), "bearer ") {
			return strings.TrimSpace(auth[7:])
		}
		return auth
	}
	if apiKey := strings.TrimSpace(r.Header.Get("X-Api-Key")); apiKey != "" {
		return apiKey
	}
	return ""
}

func isModelsProbePath(subpath string) bool {
	p := strings.ToLower(strings.TrimRight(subpath, "/"))
	return strings.HasSuffix(p, "/models") || p == "models"
}

func sanitizeEndpointForCapture(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	if u.Host == "" {
		return u.Path
	}
	return u.Scheme + "://" + u.Host + u.Path
}

func sanitizeCapturedHeaders(h http.Header) []CapturedHeader {
	keys := make([]string, 0, len(h))
	for k := range h {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]CapturedHeader, 0, len(keys))
	for _, k := range keys {
		lower := strings.ToLower(strings.TrimSpace(k))
		if lower == "" {
			continue
		}
		switch lower {
		case "authorization", "proxy-authorization", "cookie", "set-cookie", "x-api-key",
			"x-account-monitor-authorization", "x-account-monitor-sync-token":
			out = append(out, CapturedHeader{Name: k, Value: "[REDACTED]"})
			continue
		}
		for _, v := range h[k] {
			val := v
			if len(val) > 2048 {
				val = val[:2048] + "…"
			}
			out = append(out, CapturedHeader{Name: k, Value: val})
		}
	}
	return out
}

func detectPlatformFromUA(ua string) string {
	l := strings.ToLower(ua)
	switch {
	case strings.Contains(l, "mac os") || strings.Contains(l, "macos") || strings.Contains(l, "darwin"):
		return fingerprintPlatformMacOS
	case strings.Contains(l, "windows") || strings.Contains(l, "win64") || strings.Contains(l, "win32"):
		return fingerprintPlatformWindows
	case strings.Contains(l, "ubuntu") || strings.Contains(l, "debian") || strings.Contains(l, "fedora") || strings.Contains(l, "linux"):
		return fingerprintPlatformLinux
	default:
		return fingerprintPlatformCustom
	}
}

func extractDesktopAppVersion(ua string) string {
	m := fpDesktopAppVerRe.FindStringSubmatch(ua)
	if len(m) >= 2 {
		return strings.TrimSpace(m[1])
	}
	return ""
}

// isAutoCapturableProtocolHeader returns true for static Codex/OpenAI protocol
// feature flags that should be preserved on captured templates (never per-session
// IDs, turn state, installation IDs, auxiliary subagent/memgen tags, or WS headers).
func isAutoCapturableProtocolHeader(lower string) bool {
	switch lower {
	case "x-openai-internal-codex-responses-lite",
		"x-responsesapi-include-timing-metrics":
		return true
	}
	return false
}

func extractCapturableExtraHeaders(h http.Header) map[string]string {
	out := map[string]string{}
	for k, vals := range h {
		lower := strings.ToLower(strings.TrimSpace(k))
		if !isAutoCapturableProtocolHeader(lower) || isForbiddenTemplateHeader(k) {
			continue
		}
		for _, v := range vals {
			v = strings.TrimSpace(v)
			if v != "" && len(v) <= 256 && len(out) < maxFingerprintTemplateHeaders {
				out[http.CanonicalHeaderKey(k)] = v
				break
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func buildCapturedFingerprint(r *http.Request, subpath string, body []byte, keyMatch, sessLabel, keyMask string, now time.Time) CapturedFingerprint {
	ua := strings.TrimSpace(r.Header.Get("User-Agent"))
	orig := strings.TrimSpace(r.Header.Get("Originator"))
	ver := strings.TrimSpace(r.Header.Get("Version"))
	if prodName, prodVer, ok := splitProductToken(ua); ok {
		if orig == "" {
			orig = prodName
		}
		if ver == "" {
			ver = prodVer
		}
	}
	plat := detectPlatformFromUA(ua)
	appVer := extractDesktopAppVersion(ua)

	hit := CapturedFingerprint{
		ID:                  "hit_" + randomHexToken(5),
		CapturedAt:          now.Format(time.RFC3339),
		Method:              r.Method,
		Path:                "/" + strings.TrimLeft(subpath, "/"),
		Proto:               r.Proto,
		RequestKind:         "chat_turn",
		Subagent:            strings.TrimSpace(r.Header.Get("X-Openai-Subagent")),
		KeyMatch:            keyMatch,
		UserAgent:           ua,
		Originator:          orig,
		Version:             ver,
		DetectedPlatform:    plat,
		AppVersion:          appVer,
		BetaFeatures:        strings.TrimSpace(r.Header.Get("X-Codex-Beta-Features")),
		Exclude:             strings.TrimSpace(r.Header.Get("X-Codex-Exclude")),
		ExcludeStreamFields: strings.TrimSpace(r.Header.Get("X-Codex-Exclude-Stream-Fields")),
		AcceptEncoding:      strings.TrimSpace(r.Header.Get("Accept-Encoding")),
		Headers:             sanitizeCapturedHeaders(r.Header),
	}
	if isModelsProbePath(subpath) {
		hit.RequestKind = "models"
	} else if strings.TrimSpace(r.Header.Get("Sec-Websocket-Key")) != "" || strings.EqualFold(strings.TrimSpace(r.Header.Get("Upgrade")), "websocket") {
		hit.RequestKind = "websocket"
	} else if hit.Subagent != "" {
		hit.RequestKind = "subagent"
	}

	// Inspect X-Codex-Turn-Metadata keys safely (never storing session/turn/path values).
	if rawTM := strings.TrimSpace(r.Header.Get("X-Codex-Turn-Metadata")); rawTM != "" {
		var tm map[string]any
		if json.Unmarshal([]byte(rawTM), &tm) == nil && len(tm) > 0 {
			for k := range tm {
				hit.TurnMetadataKeys = append(hit.TurnMetadataKeys, k)
			}
			sort.Strings(hit.TurnMetadataKeys)
			if sb, ok := tm["sandbox"].(string); ok {
				hit.TurnMetadataSandbox = strings.TrimSpace(sb)
			}
			if ts, ok := tm["thread_source"].(string); ok && strings.EqualFold(strings.TrimSpace(ts), "thread_title") && hit.RequestKind == "chat_turn" {
				hit.RequestKind = "thread_title"
			}
		}
	}

	// Inspect non-prompt metadata from JSON body only (never persist input/messages/instructions).
	if len(body) > 0 {
		var root map[string]any
		if json.Unmarshal(body, &root) == nil && root != nil {
			if m, ok := root["model"].(string); ok {
				hit.BodyModel = strings.TrimSpace(m)
			}
			if st, ok := root["service_tier"].(string); ok {
				hit.BodyServiceTier = strings.TrimSpace(st)
			}
			if cm, ok := root["client_metadata"].(map[string]any); ok && len(cm) > 0 {
				for k := range cm {
					hit.ClientMetadataKeys = append(hit.ClientMetadataKeys, k)
				}
				sort.Strings(hit.ClientMetadataKeys)
			}
		}
	}

	if ua != "" {
		tplName := sessLabel
		if tplName == "" || tplName == "客户端指纹捕捉" {
			switch plat {
			case fingerprintPlatformMacOS:
				tplName = "捕捉 · macOS"
			case fingerprintPlatformWindows:
				tplName = "捕捉 · Windows"
			case fingerprintPlatformLinux:
				tplName = "捕捉 · Linux"
			default:
				tplName = "捕捉模板"
			}
			if orig != "" {
				tplName += " (" + orig + ")"
			}
		}
		if len([]rune(tplName)) > 48 {
			tplName = string([]rune(tplName)[:48])
		}
		extraHeaders := extractCapturableExtraHeaders(r.Header)
		tpl := &FingerprintTemplate{
			ID:                  "tpl_" + randomHexToken(4),
			Name:                tplName,
			Platform:            plat,
			Originator:          orig,
			Version:             ver,
			UserAgent:           ua,
			AppVersion:          appVer,
			VaryByAccount:       boolPtr(true),
			BetaFeatures:        hit.BetaFeatures,
			Exclude:             hit.Exclude,
			ExcludeStreamFields: hit.ExcludeStreamFields,
			AcceptEncoding:      hit.AcceptEncoding,
			ExtraHeaders:        extraHeaders,
			SourceKeyLabel:      keyMask,
			CapturedAt:          hit.CapturedAt,
		}
		hit.SuggestedTemplate = tpl
	}

	return hit
}

// serveFingerprintCaptureProbe handles unauthenticated-admin probe requests sent
// by real Codex clients to /account-monitor/api/fp-capture/<token>[/<subpath>].
// Security: requires a live 128-bit random session token (constant-time compare)
// and optional target API key SHA-256 verification. Never proxies upstream and
// never stores credentials or prompt text.
func (s *Service) serveFingerprintCaptureProbe(w http.ResponseWriter, r *http.Request, path string, fail func(int, string)) {
	rest := strings.TrimPrefix(path, "fp-capture/")
	token, subpath, _ := strings.Cut(rest, "/")
	token = strings.TrimSpace(token)
	if len(token) < 16 || len(token) > 64 {
		fail(404, "捕捉会话不存在或已过期")
		return
	}

	var body []byte
	if r.Method == http.MethodPost && r.Body != nil {
		body, _ = io.ReadAll(io.LimitReader(r.Body, fpCaptureBodyLimit))
	}

	hit, code, errMsg := s.fpCapture.matchAndRecord(token, r, subpath, body)
	if code != http.StatusOK {
		w.Header().Set("x-should-retry", "false")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]string{
				"message": errMsg,
				"type":    "fingerprint_capture_error",
			},
		})
		return
	}

	if r.Method == http.MethodGet && isModelsProbePath(subpath) {
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"object": "list",
			"data":   []map[string]string{{"id": "gpt-5.4", "object": "model"}},
			"models": []map[string]string{{"slug": "gpt-5.4", "display_name": "gpt-5.4"}},
		})
		return
	}

	w.Header().Set("x-should-retry", "false")
	w.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{
			"message":    "Fingerprint captured by account-monitor (" + hit.DetectedPlatform + "). Return to the plugin UI to save as a template.",
			"type":       "fingerprint_captured",
			"capture_id": hit.ID,
		},
	})
}
