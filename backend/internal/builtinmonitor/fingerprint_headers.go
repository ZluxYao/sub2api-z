package builtinmonitor

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/klauspost/compress/zstd"
)

const (
	codexDefaultExclude             = "tools,usage.attribution"
	codexDefaultExcludeStreamFields = "delta.sequence_number,reasoning.added.encrypted_content"
	codexDesktopDefaultBetaFeatures = "remote_compaction_v2"
	codexDefaultAcceptEncoding      = "zstd,gzip"
	codexMaxClientMetadataBodyBytes = 16 * 1024 * 1024
	switchTrackerMaxEntries         = 8192
	switchTrackerTTL                = 2 * time.Hour
)

// codexHTTPHeaderOrder matches official Codex CLI / vm2api HTTP PLAN insertion order.
var codexHTTPHeaderOrder = []string{
	"version",
	"x-codex-exclude-stream-fields",
	"x-codex-exclude",
	"x-codex-beta-features",
	"x-codex-turn-state",
	"x-codex-window-id",
	"x-codex-turn-metadata",
	"x-codex-parent-thread-id",
	"x-openai-subagent",
	"x-openai-memgen-request",
	"x-openai-internal-codex-responses-lite",
	"x-responsesapi-include-timing-metrics",
	"traceparent",
	"tracestate",
	"x-codex-guardian",
	"x-codex-routing-hint",
	"x-codex-installation-id",
	"x-client-request-id",
	"session-id",
	"thread-id",
	"accept",
	"content-type",
	"authorization",
	"chatgpt-account-id",
	"originator",
	"user-agent",
}

// codexPseudoHeaderOrder matches Rust hyper / reqwest HTTP/2 pseudo-header order.
var codexPseudoHeaderOrder = []string{
	":method",
	":authority",
	":scheme",
	":path",
}

// managedCodexStripHeaders are downstream identity/attestation/risk headers that
// must be stripped and resynthesized strictly from the account's device profile.
var managedCodexStripHeaders = map[string]bool{
	"x-codex-installation-id":           true,
	"x-openai-internal-codex-residency": true,
	"x-openai-account-routing-override": true,
	"x-oai-attestation":                 true,
	"x-oai-is":                          true,
	"x-oai-is-update":                   true,
	"originator":                        true,
	"user-agent":                        true,
	"version":                           true,
	"openai-beta":                       true,
	"x-codex-routing-hint":              true,
	"x-forwarded-for":                   true,
	"x-real-ip":                         true,
}

type codexEndpointKind int

const (
	codexEndpointOther codexEndpointKind = iota
	codexEndpointResponses
	codexEndpointCodexAPI
	codexEndpointAuth
)

func classifyCodexEndpoint(rawURL string) codexEndpointKind {
	u, err := url.Parse(rawURL)
	if err != nil {
		return codexEndpointOther
	}
	host := strings.ToLower(u.Hostname())
	path := strings.ToLower(strings.TrimRight(u.Path, "/"))
	if strings.Contains(host, "auth.openai.com") || strings.HasPrefix(path, "/oauth/") {
		return codexEndpointAuth
	}
	if strings.HasSuffix(path, "/codex/responses") ||
		strings.HasSuffix(path, "/codex/responses/compact") ||
		strings.HasSuffix(path, "/v1/responses") ||
		strings.HasSuffix(path, "/v1/responses/compact") {
		return codexEndpointResponses
	}
	if strings.Contains(path, "/backend-api/codex") || strings.Contains(path, "/backend-api/wham") {
		return codexEndpointCodexAPI
	}
	return codexEndpointOther
}

func isCodexGuardianSampler(h http.Header) bool {
	for _, key := range []string{"X-Codex-Guardian", "X-Codex-Guardian-Role"} {
		v := strings.TrimSpace(h.Get(key))
		if strings.EqualFold(v, "reviewer") || strings.EqualFold(v, "classifier") || strings.EqualFold(v, "housekeeper") {
			return true
		}
	}
	if strings.EqualFold(strings.TrimSpace(h.Get("X-Openai-Subagent")), "guardian") {
		return true
	}
	return false
}

func isCodexLocalIdentityKey(lower string) bool {
	switch lower {
	case "hostname", "host_name", "username", "user_name", "cwd", "workdir",
		"workspace_root", "machine_id", "machineid", "device_fingerprint",
		"hardware_uuid", "mac_address":
		return true
	}
	return false
}

// codexHeaderPlan describes optional context extracted from a request (such as
// model/service_tier for x-codex-routing-hint, or session_id for probes).
type codexHeaderHints struct {
	Model          string
	ServiceTier    string
	SessionID      string
	RequestID      string
	WindowID       string
	Switched       bool
	ForceResponses bool
	Template       *FingerprintTemplate
}

// applyCodexFingerprintHeaders rewrites reqHeaders in place to align with
// official Codex CLI / vm2api outbound header rules for the given account profile.
func applyCodexFingerprintHeaders(
	dst http.Header,
	src http.Header,
	rawURL string,
	cfg FingerprintConfig,
	profile *DeviceProfile,
	hints codexHeaderHints,
) {
	kind := classifyCodexEndpoint(rawURL)
	if hints.ForceResponses {
		kind = codexEndpointResponses
	}
	ua, originator, version := cfg.resolveIdentity(profile, src)
	guardian := isCodexGuardianSampler(src)

	// Start clean from non-managed headers so downstream forged headers never leak.
	for k := range dst {
		delete(dst, k)
	}
	// Preserve explicit empty-string opt-outs for exclude headers and valid incoming routing hint before filtering.
	rawExclude, hasExclude := headerRawValue(src, "X-Codex-Exclude")
	rawExcludeStream, hasExcludeStream := headerRawValue(src, "X-Codex-Exclude-Stream-Fields")
	rawRoutingHint := strings.TrimSpace(src.Get("X-Codex-Routing-Hint"))

	for k, vals := range src {
		lower := strings.ToLower(strings.TrimSpace(k))
		if lower == "" || managedCodexStripHeaders[lower] {
			continue
		}
		// Normalize legacy underscore session aliases into canonical session-id below.
		if kind == codexEndpointResponses && (lower == "session_id" || lower == "conversation_id") {
			continue
		}
		for _, v := range vals {
			dst.Add(k, v)
		}
	}

	// Cross-account switch purification (matches vm2api build_codex_kernel_headers_for_slot).
	if hints.Switched {
		for _, drop := range []string{
			"X-Codex-Turn-State",
			"X-Codex-Installation-Id",
			"X-Client-Request-Id",
			"X-Codex-Turn-Id",
			"X-Codex-Parent-Thread-Id",
			"Traceparent",
			"Tracestate",
		} {
			dst.Del(drop)
		}
		if rawMeta := strings.TrimSpace(dst.Get("X-Codex-Turn-Metadata")); rawMeta != "" {
			if cleaned := sanitizeTurnMetadataOnSwitch(rawMeta); cleaned != "" {
				dst.Set("X-Codex-Turn-Metadata", cleaned)
			} else {
				dst.Del("X-Codex-Turn-Metadata")
			}
		}
	}

	// Apply identity headers by endpoint class.
	dst.Set("Originator", originator)
	dst.Set("User-Agent", ua)
	if kind != codexEndpointAuth {
		dst.Set("Version", version)
		if profile != nil && looksLikeUUID(profile.InstallationID) && !guardian {
			dst.Set("X-Codex-Installation-Id", profile.InstallationID)
		}
	}

	if kind == codexEndpointResponses {
		// Exclude defaults (honor explicit empty opt-out; allow template override).
		defaultExclude := codexDefaultExclude
		defaultExcludeStream := codexDefaultExcludeStreamFields
		if hints.Template != nil {
			if hints.Template.Exclude != "" {
				defaultExclude = hints.Template.Exclude
			}
			if hints.Template.ExcludeStreamFields != "" {
				defaultExcludeStream = hints.Template.ExcludeStreamFields
			}
		}
		if hasExclude {
			if strings.TrimSpace(rawExclude) == "" {
				dst.Del("X-Codex-Exclude")
			} else {
				dst.Set("X-Codex-Exclude", strings.TrimSpace(rawExclude))
			}
		} else {
			dst.Set("X-Codex-Exclude", defaultExclude)
		}
		if hasExcludeStream {
			if strings.TrimSpace(rawExcludeStream) == "" {
				dst.Del("X-Codex-Exclude-Stream-Fields")
			} else {
				dst.Set("X-Codex-Exclude-Stream-Fields", strings.TrimSpace(rawExcludeStream))
			}
		} else {
			dst.Set("X-Codex-Exclude-Stream-Fields", defaultExcludeStream)
		}

		// Beta features from captured template or official Codex baseline (all platforms advertise remote_compaction_v2).
		if strings.TrimSpace(dst.Get("X-Codex-Beta-Features")) == "" {
			if hints.Template != nil && hints.Template.BetaFeatures != "" {
				dst.Set("X-Codex-Beta-Features", hints.Template.BetaFeatures)
			} else {
				dst.Set("X-Codex-Beta-Features", codexDesktopDefaultBetaFeatures)
			}
		}

		// Apply safe allowlisted extra headers captured on a custom template.
		if hints.Template != nil && len(hints.Template.ExtraHeaders) > 0 {
			for hk, hv := range hints.Template.ExtraHeaders {
				if isForbiddenTemplateHeader(hk) || managedCodexStripHeaders[strings.ToLower(strings.TrimSpace(hk))] {
					continue
				}
				if strings.TrimSpace(dst.Get(hk)) == "" && strings.TrimSpace(hv) != "" {
					dst.Set(hk, strings.TrimSpace(hv))
				}
			}
		}

		// Canonical session-id / thread-id / x-client-request-id / x-codex-window-id.
		// Official Codex sets x-client-request-id and x-codex-window-id from thread_id
		// (which equals session_id for root turns and differs for subagent/guardian turns).
		sessionID := firstNonEmpty(
			strings.TrimSpace(src.Get("Session-Id")),
			strings.TrimSpace(src.Get("Session_id")),
			strings.TrimSpace(src.Get("Conversation_id")),
			strings.TrimSpace(hints.SessionID),
		)
		threadID := strings.TrimSpace(dst.Get("Thread-Id"))
		if hints.Switched || threadID == "" {
			threadID = sessionID
		}
		if sessionID != "" {
			dst.Set("Session-Id", sessionID)
			if threadID != "" {
				dst.Set("Thread-Id", threadID)
			}
			reqID := threadID
			if looksLikeUUID(hints.RequestID) {
				reqID = strings.TrimSpace(hints.RequestID)
			}
			if strings.TrimSpace(dst.Get("X-Client-Request-Id")) == "" && reqID != "" {
				dst.Set("X-Client-Request-Id", reqID)
			}
			if hints.Switched && strings.TrimSpace(dst.Get("X-Codex-Window-Id")) != "" {
				dst.Set("X-Codex-Window-Id", threadID+":0")
			} else if strings.TrimSpace(dst.Get("X-Codex-Window-Id")) == "" && threadID != "" {
				dst.Set("X-Codex-Window-Id", threadID+":0")
			}
		} else if hints.Switched {
			dst.Del("X-Codex-Window-Id")
		}
		if hints.WindowID != "" && strings.TrimSpace(dst.Get("X-Codex-Window-Id")) == "" {
			dst.Set("X-Codex-Window-Id", hints.WindowID)
		}

		// Rewrite x-codex-turn-metadata to keep installation_id & sandbox aligned and strip local noise.
		// Even when client_features is off, an incoming X-Codex-Turn-Metadata header must have its
		// installation_id rewritten to match X-Codex-Installation-Id rather than deleted.
		sandboxName := ""
		if profile != nil {
			sandboxName = profile.Sandbox
			if sandboxName == "" {
				sandboxName = defaultSandboxForPlatform(profile.Platform)
			}
		}
		if rawMeta := strings.TrimSpace(dst.Get("X-Codex-Turn-Metadata")); rawMeta != "" {
			if profile != nil && looksLikeUUID(profile.InstallationID) {
				dst.Set("X-Codex-Turn-Metadata", rewriteTurnMetadataFields(rawMeta, profile.InstallationID, sandboxName, sessionID, threadID, hints.Model))
			} else if cleaned := stripTurnMetadataLocalIdentity(rawMeta, true); cleaned != "" {
				dst.Set("X-Codex-Turn-Metadata", cleaned)
			} else {
				dst.Del("X-Codex-Turn-Metadata")
			}
		} else if cfg.ClientFeatures && profile != nil && looksLikeUUID(profile.InstallationID) && !guardian {
			dst.Set("X-Codex-Turn-Metadata", rewriteTurnMetadataFields("", profile.InstallationID, sandboxName, sessionID, threadID, hints.Model))
		}

		// x-codex-routing-hint (skip for guardian sampler). Prefer body-derived model/tier,
		// falling back to a validated incoming hint when client_features body inspection is off.
		if !guardian {
			if hint := buildCodexRoutingHint(hints.Model, hints.ServiceTier); hint != "" {
				dst.Set("X-Codex-Routing-Hint", hint)
			} else if hint := sanitizeCodexRoutingHint(rawRoutingHint); hint != "" {
				dst.Set("X-Codex-Routing-Hint", hint)
			}
		}

		if strings.TrimSpace(dst.Get("Accept")) == "" {
			dst.Set("Accept", "text/event-stream")
		}
		if strings.TrimSpace(dst.Get("Accept-Encoding")) == "" {
			ae := codexDefaultAcceptEncoding
			if hints.Template != nil && strings.TrimSpace(hints.Template.AcceptEncoding) != "" {
				ae = strings.TrimSpace(hints.Template.AcceptEncoding)
			}
			dst.Set("Accept-Encoding", ae)
		}
	}
}

func headerRawValue(h http.Header, canonical string) (string, bool) {
	if h == nil {
		return "", false
	}
	vals, ok := h[canonical]
	if !ok {
		for k, v := range h {
			if strings.EqualFold(k, canonical) {
				vals, ok = v, true
				break
			}
		}
	}
	if !ok || len(vals) == 0 {
		return "", false
	}
	return vals[0], true
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

func buildCodexRoutingHint(model, serviceTier string) string {
	model = strings.TrimSpace(model)
	if model == "" || strings.ContainsAny(model, ";=\r\n") {
		return ""
	}
	tier := strings.ToLower(strings.TrimSpace(serviceTier))
	if tier != "" && tier != "default" && tier != "standard" && tier != "auto" && !strings.ContainsAny(tier, ";=\r\n") {
		return "model=" + model + ";tier=" + tier
	}
	return "model=" + model
}

func sanitizeCodexRoutingHint(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 256 || strings.ContainsAny(raw, "\r\n") {
		return ""
	}
	var model, tier string
	for _, seg := range strings.Split(raw, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(seg), "=")
		if !ok {
			continue
		}
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		switch k {
		case "model":
			model = v
		case "tier":
			tier = v
		}
	}
	return buildCodexRoutingHint(model, tier)
}

func sanitizeTurnMetadataOnSwitch(raw string) string {
	var m map[string]any
	if json.Unmarshal([]byte(raw), &m) != nil || m == nil {
		return ""
	}
	for _, k := range []string{"turn_id", "thread_id", "session_id", "window_id", "installation_id"} {
		delete(m, k)
	}
	for k := range m {
		if isCodexLocalIdentityKey(strings.ToLower(k)) {
			delete(m, k)
		}
	}
	if len(m) == 0 {
		return ""
	}
	return serializeASCIIJSON(m)
}

func stripTurnMetadataLocalIdentity(raw string, dropInstallationID bool) string {
	var m map[string]any
	if json.Unmarshal([]byte(raw), &m) != nil || m == nil {
		return raw
	}
	if dropInstallationID {
		delete(m, "installation_id")
	}
	for k := range m {
		if isCodexLocalIdentityKey(strings.ToLower(k)) {
			delete(m, k)
		}
	}
	if len(m) == 0 {
		return ""
	}
	return serializeASCIIJSON(m)
}

func rewriteTurnMetadataInstallationID(raw, deviceID string) string {
	return rewriteTurnMetadataFields(raw, deviceID, "", "", "", "")
}

func rewriteTurnMetadataFields(raw, deviceID, sandbox, sessionID, threadID, model string) string {
	m := map[string]any{}
	hadInput := strings.TrimSpace(raw) != ""
	if hadInput {
		_ = json.Unmarshal([]byte(raw), &m)
	}
	for k := range m {
		if isCodexLocalIdentityKey(strings.ToLower(k)) {
			delete(m, k)
		}
	}
	m["installation_id"] = deviceID
	if sandbox != "" {
		if existing, exists := m["sandbox"].(string); !exists || strings.TrimSpace(existing) == "" || existing == "windows-restricted-token" {
			m["sandbox"] = sandbox
		}
	}
	if !hadInput {
		sid := strings.TrimSpace(sessionID)
		if sid == "" {
			sid = randomUUIDv7()
		}
		tid := strings.TrimSpace(threadID)
		if tid == "" {
			tid = sid
		}
		turnID := randomUUIDv7()
		m["session_id"] = sid
		m["thread_id"] = tid
		m["agent_name"] = "/root"
		m["turn_id"] = turnID
		m["window_id"] = tid + ":0"
		m["window_number"] = 0
		m["context_window_id"] = randomUUIDv7()
		m["request_kind"] = "turn"
		m["history_initialization"] = "new"
		m["root_turn_id"] = turnID
		m["thread_source"] = "user"
		m["turn_trigger"] = "user_message"
		m["sandbox_mode"] = "workspace-write"
		m["turn_started_at_unix_ms"] = time.Now().UnixMilli()
		if strings.TrimSpace(model) != "" {
			m["model"] = strings.TrimSpace(model)
		}
	}
	return serializeASCIIJSON(m)
}

func serializeASCIIJSON(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if enc.Encode(v) != nil {
		return ""
	}
	raw := strings.TrimSpace(buf.String())
	// Escape non-ASCII runes as \uXXXX for strict HTTP header safety (official to_ascii_json_string parity).
	var out strings.Builder
	out.Grow(len(raw))
	for _, r := range raw {
		if r < 0x80 {
			out.WriteRune(r)
		} else {
			out.WriteString(escapeRuneASCII(r))
		}
	}
	return out.String()
}

func escapeRuneASCII(r rune) string {
	const hexDigits = "0123456789abcdef"
	if r <= 0xFFFF {
		return string([]byte{
			'\\', 'u',
			hexDigits[(r>>12)&0xf], hexDigits[(r>>8)&0xf], hexDigits[(r>>4)&0xf], hexDigits[r&0xf],
		})
	}
	r -= 0x10000
	hi := 0xD800 + (r >> 10)
	lo := 0xDC00 + (r & 0x3FF)
	return escapeRuneASCII(hi) + escapeRuneASCII(lo)
}

// alignCodexRequestBody optionally injects/aligns client_metadata in a Responses
// JSON body (when ClientFeatures is enabled) and extracts model / service_tier /
// prompt_cache_key for header hints. If body is not a JSON object it returns the
// original bytes unchanged.
func alignCodexRequestBody(
	body []byte,
	cfg FingerprintConfig,
	profile *DeviceProfile,
	originator string,
	sessionID string,
	requestID string,
	guardian bool,
) (out []byte, model, serviceTier, promptCacheKey string, modified bool) {
	if len(body) == 0 {
		return body, "", "", "", false
	}
	var root map[string]any
	if json.Unmarshal(body, &root) != nil || root == nil {
		return body, "", "", "", false
	}
	if s, ok := root["model"].(string); ok {
		model = strings.TrimSpace(s)
	}
	if s, ok := root["service_tier"].(string); ok {
		serviceTier = strings.TrimSpace(s)
	}
	if s, ok := root["prompt_cache_key"].(string); ok {
		promptCacheKey = strings.TrimSpace(s)
	}
	if !cfg.ClientFeatures || profile == nil || !looksLikeUUID(profile.InstallationID) {
		return body, model, serviceTier, promptCacheKey, false
	}

	meta, _ := root["client_metadata"].(map[string]any)
	if meta == nil {
		meta = map[string]any{}
	}
	_, hasInstall := meta["x-codex-installation-id"]
	for k := range meta {
		if isCodexLocalIdentityKey(strings.ToLower(k)) {
			delete(meta, k)
		}
	}
	if !guardian || hasInstall {
		meta["x-codex-installation-id"] = profile.InstallationID
	}
	for _, alt := range []string{"installation_id", "installationId"} {
		if _, ok := meta[alt].(string); ok {
			meta[alt] = profile.InstallationID
		}
	}
	sandboxName := profile.Sandbox
	if sandboxName == "" {
		sandboxName = defaultSandboxForPlatform(profile.Platform)
	}
	sid := firstNonEmpty(sessionID, promptCacheKey)
	tid := firstNonEmpty(stringField(meta, "thread_id"), sid)
	if sid == "" && tid != "" {
		sid = tid
	}
	turnID := ""
	if existingTurn, ok := meta["turn_id"].(string); ok && looksLikeUUID(existingTurn) {
		turnID = strings.TrimSpace(existingTurn)
	} else if looksLikeUUID(requestID) {
		turnID = strings.TrimSpace(requestID)
	} else if !guardian {
		turnID = randomUUIDv7()
	}

	hasTurnMeta := false
	for _, tmKey := range []string{"x-codex-turn-metadata", "turn_metadata", "turnMetadata"} {
		if val, ok := meta[tmKey]; ok {
			hasTurnMeta = true
			switch typed := val.(type) {
			case string:
				meta[tmKey] = rewriteTurnMetadataFields(typed, profile.InstallationID, sandboxName, sid, tid, model)
			case map[string]any:
				for k := range typed {
					if isCodexLocalIdentityKey(strings.ToLower(k)) {
						delete(typed, k)
					}
				}
				if _, exists := typed["installation_id"]; exists || !guardian {
					typed["installation_id"] = profile.InstallationID
				}
			}
		}
	}
	if !guardian && originator != "" {
		meta["originator"] = originator
	}
	if sid != "" {
		meta["session_id"] = sid
	}
	if tid != "" {
		meta["thread_id"] = tid
		if strings.TrimSpace(stringField(meta, "x-codex-window-id")) == "" {
			meta["x-codex-window-id"] = tid + ":0"
		}
	}
	if turnID != "" {
		meta["turn_id"] = turnID
		if strings.TrimSpace(stringField(meta, "root_turn_id")) == "" {
			meta["root_turn_id"] = turnID
		}
	}
	if !hasTurnMeta && !guardian {
		meta["x-codex-turn-metadata"] = rewriteTurnMetadataFields("", profile.InstallationID, sandboxName, sid, tid, model)
	}
	root["client_metadata"] = meta

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if enc.Encode(root) != nil {
		return body, model, serviceTier, promptCacheKey, false
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), model, serviceTier, promptCacheKey, true
}

func stringField(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	s, _ := m[key].(string)
	return strings.TrimSpace(s)
}

// decodeCompressedResponse transparently wraps resp.Body when the upstream replied
// with zstd or gzip because the plugin injected Accept-Encoding. Uncompressed
// responses are returned untouched.
func decodeCompressedResponse(resp *http.Response) {
	if resp == nil || resp.Body == nil {
		return
	}
	ce := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Encoding")))
	switch ce {
	case "zstd":
		dec, err := zstd.NewReader(resp.Body)
		if err != nil {
			return
		}
		orig := resp.Body
		resp.Body = &decodedReadCloser{
			Reader: dec,
			closeFn: func() error {
				dec.Close()
				return orig.Close()
			},
		}
		resp.Header.Del("Content-Encoding")
		resp.Header.Del("Content-Length")
		resp.ContentLength = -1
	case "gzip":
		gr, err := gzip.NewReader(resp.Body)
		if err != nil {
			return
		}
		orig := resp.Body
		resp.Body = &decodedReadCloser{
			Reader: gr,
			closeFn: func() error {
				_ = gr.Close()
				return orig.Close()
			},
		}
		resp.Header.Del("Content-Encoding")
		resp.Header.Del("Content-Length")
		resp.ContentLength = -1
	}
}

type decodedReadCloser struct {
	io.Reader
	closeFn func() error
}

func (d *decodedReadCloser) Close() error {
	if d.closeFn != nil {
		return d.closeFn()
	}
	return nil
}

// switchTracker remembers which account_id minted each x-codex-turn-state so
// failover onto a different account can purify stale turn/session headers.
type switchTracker struct {
	mu      sync.Mutex
	entries map[string]turnStateOwner
	order   []string
}

type turnStateOwner struct {
	accountID int64
	seenAt    time.Time
}

func newSwitchTracker() *switchTracker {
	return &switchTracker{entries: map[string]turnStateOwner{}}
}

func (t *switchTracker) isCrossAccount(turnState string, accountID int64, now time.Time) bool {
	turnState = strings.TrimSpace(turnState)
	if t == nil || turnState == "" || accountID <= 0 {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	owner, ok := t.entries[turnState]
	if !ok {
		return false
	}
	if now.Sub(owner.seenAt) > switchTrackerTTL {
		delete(t.entries, turnState)
		return false
	}
	return owner.accountID != accountID
}

func (t *switchTracker) record(turnState string, accountID int64, now time.Time) {
	turnState = strings.TrimSpace(turnState)
	if t == nil || turnState == "" || accountID <= 0 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, exists := t.entries[turnState]; !exists {
		if len(t.order) >= switchTrackerMaxEntries {
			// Evict oldest 1/8th when full.
			cut := max(1, switchTrackerMaxEntries/8)
			for _, old := range t.order[:cut] {
				delete(t.entries, old)
			}
			t.order = t.order[cut:]
		}
		t.order = append(t.order, turnState)
	}
	t.entries[turnState] = turnStateOwner{accountID: accountID, seenAt: now}
}
