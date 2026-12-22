package builtinmonitor

import (
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

const (
	// codexDefaultBaselineVersion is the verified Codex Linux CLI/TUI version used
	// when FingerprintConfig.Version is "auto" and the host did not supply one.
	codexDefaultBaselineVersion = "0.180.0"
	// codexDesktopBaselineVersion matches current official Codex Desktop builds
	// on macOS and Windows when Version is "auto" and the host did not supply one.
	codexDesktopBaselineVersion = "0.179.0-alpha.5.1"
	// codexMinSupportedVersion matches upstream's /backend-api/codex minimum version gate.
	codexMinSupportedVersion = "0.144.0"

	codexMacOSAppVersion   = "26.1215.41732"
	codexWindowsAppVersion = "26.1215.41732"

	fingerprintPlatformLinux   = "linux"
	fingerprintPlatformMacOS   = "macos"
	fingerprintPlatformWindows = "windows"
	fingerprintPlatformCustom  = "custom"

	fingerprintModeInherit = "inherit"
	fingerprintModeOn      = "on"
	fingerprintModeOff     = "off"

	codexOriginatorAuto        = "auto"
	codexOriginatorTUI         = "codex-tui"
	codexOriginatorCLI         = "codex_cli_rs"
	codexOriginatorDesktop     = "Codex Desktop"
	codexOriginatorWorkDesktop = "codex_work_desktop"

	tlsProfileRustls = "rustls"
	tlsProfileChrome = "chrome"
	tlsProfileOff    = "off"

	maxFingerprintTemplates       = 32
	maxFingerprintTemplateHeaders = 16
)

var codexVersionPattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+){1,3}(-[0-9A-Za-z.]+)?$`)
var fpTemplateIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
var codexUAOSClausePattern = regexp.MustCompile(`\(([^()]+;\s*[^()]+)\)`)

// FingerprintTemplate stores a captured or admin-defined client fingerprint preset
// (macOS / Windows / Linux / custom) that can be selected globally, at OAuth add-time,
// or for individual accounts.
type FingerprintTemplate struct {
	ID                  string            `json:"id"`
	Name                string            `json:"name"`
	Platform            string            `json:"platform"`
	Originator          string            `json:"originator,omitempty"`
	Version             string            `json:"version,omitempty"`
	UserAgent           string            `json:"user_agent"`
	AppVersion          string            `json:"app_version,omitempty"`
	VaryByAccount       *bool             `json:"vary_by_account,omitempty"`
	TLSProfile          string            `json:"tls_profile,omitempty"`
	BetaFeatures        string            `json:"beta_features,omitempty"`
	Exclude             string            `json:"exclude,omitempty"`
	ExcludeStreamFields string            `json:"exclude_stream_fields,omitempty"`
	AcceptEncoding      string            `json:"accept_encoding,omitempty"`
	ExtraHeaders        map[string]string `json:"extra_headers,omitempty"`
	SourceKeyLabel      string            `json:"source_key_label,omitempty"`
	CapturedAt          string            `json:"captured_at,omitempty"`
}

func (t *FingerprintTemplate) shouldVaryByAccount() bool {
	if t == nil || t.VaryByAccount == nil {
		return true
	}
	return *t.VaryByAccount
}

func boolPtr(v bool) *bool { return &v }

// AccountFingerprintRule controls per-account enablement and platform/template
// overrides. Mode="on" activates fingerprinting for that account even when global
// FingerprintConfig.Enabled is false; Mode="off" disables it even when global is on.
type AccountFingerprintRule struct {
	Mode       string `json:"mode"`
	Platform   string `json:"platform,omitempty"`
	TemplateID string `json:"template_id,omitempty"`
	Originator string `json:"originator,omitempty"`
	TLSProfile string `json:"tls_profile,omitempty"`
}

// FingerprintConfig controls official Codex client request fingerprinting and
// per-account simulated device profiles for OpenAI OAuth traffic (Forward + probe).
type FingerprintConfig struct {
	Enabled        bool                              `json:"enabled"`
	Platform       string                            `json:"platform,omitempty"`
	TemplateID     string                            `json:"template_id,omitempty"`
	Originator     string                            `json:"originator"`
	Version        string                            `json:"version"`
	UserAgent      string                            `json:"user_agent,omitempty"`
	TLSProfile     string                            `json:"tls_profile"`
	ClientFeatures bool                              `json:"client_features"`
	PurifyOnSwitch bool                              `json:"purify_on_switch"`
	Templates      []FingerprintTemplate             `json:"templates,omitempty"`
	Accounts       map[string]AccountFingerprintRule `json:"accounts,omitempty"`
}

// ResolvedFingerprint is the concrete, self-consistent fingerprint policy for one
// OpenAI OAuth account after merging global defaults, per-account rule and template.
type ResolvedFingerprint struct {
	Active   bool
	Source   string // "account_on" | "account_off" | "global_on" | "global_off"
	Platform string // "linux" | "macos" | "windows"
	Template *FingerprintTemplate
	Config   FingerprintConfig
	Rule     AccountFingerprintRule
}

func defaultFingerprint() FingerprintConfig {
	return FingerprintConfig{
		Enabled:        false,
		Platform:       fingerprintPlatformLinux,
		Originator:     codexOriginatorAuto,
		Version:        "auto",
		UserAgent:      "",
		TLSProfile:     tlsProfileRustls,
		ClientFeatures: false,
		PurifyOnSwitch: true,
	}
}

func (c Config) effectiveFingerprint() FingerprintConfig {
	if c.Fingerprint == nil {
		return defaultFingerprint()
	}
	f := *c.Fingerprint
	f.normalize()
	return f
}

func normalizeDevicePlatform(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case fingerprintPlatformMacOS, "mac", "darwin":
		return fingerprintPlatformMacOS
	case fingerprintPlatformWindows, "win", "win32":
		return fingerprintPlatformWindows
	default:
		return fingerprintPlatformLinux
	}
}

func normalizeTemplatePlatform(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case fingerprintPlatformMacOS, "mac", "darwin":
		return fingerprintPlatformMacOS
	case fingerprintPlatformWindows, "win", "win32":
		return fingerprintPlatformWindows
	case fingerprintPlatformCustom:
		return fingerprintPlatformCustom
	default:
		return fingerprintPlatformLinux
	}
}

func validOriginatorValue(orig string) bool {
	switch orig {
	case codexOriginatorAuto, codexOriginatorTUI, codexOriginatorCLI, codexOriginatorDesktop, codexOriginatorWorkDesktop:
		return true
	}
	return false
}

func defaultOriginatorForPlatform(platform string) string {
	switch normalizeDevicePlatform(platform) {
	case fingerprintPlatformMacOS, fingerprintPlatformWindows:
		return codexOriginatorDesktop
	default:
		return codexOriginatorTUI
	}
}

func defaultBaselineVersionForPlatform(platform string) string {
	switch normalizeDevicePlatform(platform) {
	case fingerprintPlatformMacOS, fingerprintPlatformWindows:
		return codexDesktopBaselineVersion
	default:
		return codexDefaultBaselineVersion
	}
}

func (r *AccountFingerprintRule) normalize() {
	if r == nil {
		return
	}
	r.Mode = strings.ToLower(strings.TrimSpace(r.Mode))
	if r.Mode == "" {
		r.Mode = fingerprintModeInherit
	}
	r.Platform = strings.ToLower(strings.TrimSpace(r.Platform))
	r.TemplateID = strings.TrimSpace(r.TemplateID)
	r.Originator = strings.TrimSpace(r.Originator)
	r.TLSProfile = strings.ToLower(strings.TrimSpace(r.TLSProfile))
}

func (r AccountFingerprintRule) isEmpty() bool {
	r.normalize()
	return r.Mode == fingerprintModeInherit && r.Platform == "" && r.TemplateID == "" && r.Originator == "" && r.TLSProfile == ""
}

func (f *FingerprintConfig) normalize() {
	if f == nil {
		return
	}
	f.Platform = strings.ToLower(strings.TrimSpace(f.Platform))
	if f.Platform == "" {
		f.Platform = fingerprintPlatformLinux
	}
	f.TemplateID = strings.TrimSpace(f.TemplateID)
	f.Originator = strings.TrimSpace(f.Originator)
	if f.Originator == "" {
		f.Originator = codexOriginatorAuto
	}
	f.Version = strings.TrimSpace(f.Version)
	if f.Version == "" || strings.EqualFold(f.Version, "auto") {
		f.Version = "auto"
	}
	f.UserAgent = strings.TrimSpace(f.UserAgent)
	if strings.EqualFold(f.UserAgent, "auto") {
		f.UserAgent = ""
	}
	f.TLSProfile = strings.ToLower(strings.TrimSpace(f.TLSProfile))
	if f.TLSProfile == "" {
		f.TLSProfile = tlsProfileRustls
	}
	for i := range f.Templates {
		t := &f.Templates[i]
		t.ID = strings.TrimSpace(t.ID)
		t.Name = strings.TrimSpace(t.Name)
		t.Platform = normalizeTemplatePlatform(t.Platform)
		t.Originator = strings.TrimSpace(t.Originator)
		t.Version = strings.TrimSpace(t.Version)
		t.UserAgent = strings.TrimSpace(t.UserAgent)
		t.AppVersion = strings.TrimSpace(t.AppVersion)
		t.TLSProfile = strings.ToLower(strings.TrimSpace(t.TLSProfile))
		t.BetaFeatures = strings.TrimSpace(t.BetaFeatures)
		t.Exclude = strings.TrimSpace(t.Exclude)
		t.ExcludeStreamFields = strings.TrimSpace(t.ExcludeStreamFields)
		t.AcceptEncoding = strings.TrimSpace(t.AcceptEncoding)
		t.SourceKeyLabel = strings.TrimSpace(t.SourceKeyLabel)
		t.CapturedAt = strings.TrimSpace(t.CapturedAt)
	}
	if len(f.Accounts) > 0 {
		cleaned := make(map[string]AccountFingerprintRule, len(f.Accounts))
		for k, rule := range f.Accounts {
			rule.normalize()
			if rule.isEmpty() {
				continue
			}
			cleaned[strings.TrimSpace(k)] = rule
		}
		if len(cleaned) > 0 {
			f.Accounts = cleaned
		} else {
			f.Accounts = nil
		}
	}
}

func validateHeaderValueSafe(label, v string, maxLen int) error {
	if len(v) > maxLen {
		return errors.New("请求指纹：" + label + "不能超过 " + strconv.Itoa(maxLen) + " 字符")
	}
	for i := 0; i < len(v); i++ {
		b := v[i]
		if b < 0x20 || b == 0x7f {
			return errors.New("请求指纹：" + label + "包含非法控制字符")
		}
	}
	return nil
}

func isForbiddenTemplateHeader(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "authorization", "proxy-authorization", "cookie", "set-cookie",
		"host", "content-length", "transfer-encoding", "connection",
		"accept-encoding", "content-type", "x-api-key",
		"x-openai-subagent", "x-openai-memgen-request",
		"sec-websocket-key", "sec-websocket-version", "sec-websocket-extensions", "upgrade",
		"x-account-monitor-authorization", "x-account-monitor-sync-token":
		return true
	}
	return false
}

func (f *FingerprintConfig) validate() error {
	if f == nil {
		return nil
	}
	f.normalize()
	switch f.Platform {
	case fingerprintPlatformLinux, fingerprintPlatformMacOS, fingerprintPlatformWindows:
	default:
		return errors.New("请求指纹：默认模拟平台仅支持 linux、macos 或 windows")
	}
	if !validOriginatorValue(f.Originator) {
		return errors.New("请求指纹：客户端身份无效（支持 auto、Codex Desktop、codex_work_desktop、codex-tui、codex_cli_rs）")
	}
	if f.Version != "auto" {
		if len(f.Version) > 64 || !codexVersionPattern.MatchString(f.Version) {
			return errors.New("请求指纹：版本号格式无效（留空或填 auto 跟随宿主，或填写如 0.179.0-alpha.5.1 / 0.180.0）")
		}
		if compareSemver(f.Version, codexMinSupportedVersion) < 0 {
			return errors.New("请求指纹：版本号不能低于 " + codexMinSupportedVersion)
		}
	}
	if f.UserAgent != "" {
		if err := validateHeaderValueSafe("自定义 User-Agent", f.UserAgent, 256); err != nil {
			return err
		}
	}
	switch f.TLSProfile {
	case tlsProfileRustls, tlsProfileChrome, tlsProfileOff:
	default:
		return errors.New("请求指纹：TLS 指纹模式无效")
	}
	if len(f.Templates) > maxFingerprintTemplates {
		return errors.New("请求指纹：自定义指纹模板最多保留 32 个")
	}
	tplIDs := map[string]bool{}
	for _, t := range f.Templates {
		if !fpTemplateIDPattern.MatchString(t.ID) {
			return errors.New("请求指纹：模板 ID 格式无效")
		}
		if tplIDs[t.ID] {
			return errors.New("请求指纹：存在重复的模板 ID「" + t.ID + "」")
		}
		tplIDs[t.ID] = true
		if t.Name == "" || len([]rune(t.Name)) > 48 {
			return errors.New("请求指纹：模板名称须为 1–48 个字符")
		}
		if t.UserAgent == "" {
			return errors.New("请求指纹：模板「" + t.Name + "」缺少 User-Agent")
		}
		if err := validateHeaderValueSafe("模板 User-Agent", t.UserAgent, 256); err != nil {
			return err
		}
		if t.Originator != "" {
			if err := validateHeaderValueSafe("模板客户端身份", t.Originator, 64); err != nil {
				return err
			}
		}
		if t.Version != "" && !strings.EqualFold(t.Version, "auto") {
			if len(t.Version) > 64 || !codexVersionPattern.MatchString(t.Version) {
				return errors.New("请求指纹：模板「" + t.Name + "」版本号格式无效")
			}
		}
		if t.TLSProfile != "" {
			switch t.TLSProfile {
			case tlsProfileRustls, tlsProfileChrome, tlsProfileOff:
			default:
				return errors.New("请求指纹：模板「" + t.Name + "」TLS 模式无效")
			}
		}
		for _, pair := range [][2]string{
			{"模板 beta 特性", t.BetaFeatures},
			{"模板 exclude", t.Exclude},
			{"模板 exclude-stream-fields", t.ExcludeStreamFields},
			{"模板 accept-encoding", t.AcceptEncoding},
			{"模板桌面版本", t.AppVersion},
		} {
			if pair[1] != "" {
				if err := validateHeaderValueSafe(pair[0], pair[1], 256); err != nil {
					return err
				}
			}
		}
		if len(t.ExtraHeaders) > maxFingerprintTemplateHeaders {
			return errors.New("请求指纹：模板附加请求头最多 16 项")
		}
		for hk, hv := range t.ExtraHeaders {
			if isForbiddenTemplateHeader(hk) {
				return errors.New("请求指纹：模板不能包含敏感或受控请求头 " + hk)
			}
			if err := validateHeaderValueSafe("模板附加头键名", hk, 64); err != nil {
				return err
			}
			if err := validateHeaderValueSafe("模板附加头值", hv, 256); err != nil {
				return err
			}
		}
	}
	if f.TemplateID != "" && !tplIDs[f.TemplateID] {
		return errors.New("请求指纹：全局所选模板不存在")
	}
	if len(f.Accounts) > maxAccounts*2 {
		return errors.New("请求指纹：单账号规则数量超限")
	}
	for idStr, rule := range f.Accounts {
		id, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil || id <= 0 {
			return errors.New("请求指纹：单账号规则包含无效账号 ID")
		}
		switch rule.Mode {
		case fingerprintModeInherit, fingerprintModeOn, fingerprintModeOff:
		default:
			return errors.New("请求指纹：账号 #" + idStr + " 的启用模式无效")
		}
		switch rule.Platform {
		case "", fingerprintPlatformLinux, fingerprintPlatformMacOS, fingerprintPlatformWindows:
		default:
			return errors.New("请求指纹：账号 #" + idStr + " 的模拟平台无效")
		}
		if rule.TemplateID != "" && !tplIDs[rule.TemplateID] {
			return errors.New("请求指纹：账号 #" + idStr + " 引用的指纹模板不存在")
		}
		if rule.Originator != "" && !validOriginatorValue(rule.Originator) {
			return errors.New("请求指纹：账号 #" + idStr + " 的客户端身份无效")
		}
		if rule.TLSProfile != "" {
			switch rule.TLSProfile {
			case tlsProfileRustls, tlsProfileChrome, tlsProfileOff:
			default:
				return errors.New("请求指纹：账号 #" + idStr + " 的 TLS 模式无效")
			}
		}
	}
	return nil
}

func (f FingerprintConfig) findTemplate(id string) *FingerprintTemplate {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil
	}
	for i := range f.Templates {
		if f.Templates[i].ID == id {
			cp := f.Templates[i]
			return &cp
		}
	}
	return nil
}

// resolveForRule merges global defaults, an explicit candidate AccountFingerprintRule
// (for example before an OAuth account has been created) and any referenced template.
func (f FingerprintConfig) resolveForRule(rule AccountFingerprintRule) ResolvedFingerprint {
	f.normalize()
	rule.normalize()
	if rule.Mode == "" {
		rule.Mode = fingerprintModeInherit
	}
	res := ResolvedFingerprint{
		Platform: normalizeDevicePlatform(f.Platform),
		Config:   f,
		Rule:     rule,
	}
	switch rule.Mode {
	case fingerprintModeOn:
		res.Active = true
		res.Source = "account_on"
	case fingerprintModeOff:
		res.Active = false
		res.Source = "account_off"
	default:
		res.Active = f.Enabled
		if f.Enabled {
			res.Source = "global_on"
		} else {
			res.Source = "global_off"
		}
	}

	// Determine effective template / platform.
	if rule.TemplateID != "" {
		if tpl := f.findTemplate(rule.TemplateID); tpl != nil {
			res.Template = tpl
			res.Platform = normalizeDevicePlatform(tpl.Platform)
		}
	} else if rule.Platform != "" {
		res.Platform = normalizeDevicePlatform(rule.Platform)
		res.Template = nil
	} else if f.TemplateID != "" {
		if tpl := f.findTemplate(f.TemplateID); tpl != nil {
			res.Template = tpl
			res.Platform = normalizeDevicePlatform(tpl.Platform)
		}
	}

	eff := f
	eff.Platform = res.Platform
	if res.Template != nil {
		eff.TemplateID = res.Template.ID
		eff.UserAgent = res.Template.UserAgent
		if res.Template.Originator != "" {
			eff.Originator = res.Template.Originator
		}
		if res.Template.Version != "" {
			eff.Version = res.Template.Version
		}
		if res.Template.TLSProfile != "" {
			eff.TLSProfile = res.Template.TLSProfile
		}
	} else {
		eff.TemplateID = ""
		// If account explicitly chose a different OS platform than global without
		// setting its own originator, avoid leaking a Linux-only originator onto macOS/Win.
		if rule.Platform != "" && rule.Platform != f.Platform && rule.Originator == "" {
			eff.UserAgent = ""
			eff.Originator = codexOriginatorAuto
		}
	}
	if rule.Originator != "" {
		eff.Originator = rule.Originator
	}
	if rule.TLSProfile != "" {
		eff.TLSProfile = rule.TLSProfile
	}
	res.Config = eff
	return res
}

// resolveForAccount merges global defaults, optional per-account overrides and
// any referenced custom template into a single ResolvedFingerprint decision.
func (f FingerprintConfig) resolveForAccount(accountID int64) ResolvedFingerprint {
	f.normalize()
	var rule AccountFingerprintRule
	if accountID > 0 && len(f.Accounts) > 0 {
		if r, ok := f.Accounts[strconv.FormatInt(accountID, 10)]; ok {
			rule = r
		}
	}
	return f.resolveForRule(rule)
}

// resolveVersion returns the effective Codex version for a request.
// When configured as "auto", it prefers a valid version already present on the
// host-supplied headers (version header or User-Agent) so upstream version bumps
// synced by sub2api take effect automatically, falling back to the platform baseline.
func (f FingerprintConfig) resolveVersion(hostHeaders http.Header) string {
	return f.resolveVersionForPlatform(hostHeaders, f.Platform)
}

func (f FingerprintConfig) resolveVersionForPlatform(hostHeaders http.Header, platform string) string {
	if f.Version != "" && !strings.EqualFold(f.Version, "auto") && isValidCodexVersion(f.Version) {
		return f.Version
	}
	if hostHeaders != nil {
		if v := strings.TrimSpace(hostHeaders.Get("Version")); isValidCodexVersion(v) {
			return v
		}
		if ua := strings.TrimSpace(hostHeaders.Get("User-Agent")); ua != "" {
			if prod, v, ok := splitProductToken(ua); ok && strings.Contains(strings.ToLower(prod), "codex") && isValidCodexVersion(v) {
				return v
			}
		}
	}
	return defaultBaselineVersionForPlatform(platform)
}

// resolveIdentity computes the self-consistent (userAgent, originator, version) triad.
func (f FingerprintConfig) resolveIdentity(profile *DeviceProfile, hostHeaders http.Header) (userAgent, originator, version string) {
	platform := normalizeDevicePlatform(f.Platform)
	if profile != nil && profile.Platform != "" {
		platform = normalizeDevicePlatform(profile.Platform)
	}
	if f.UserAgent != "" {
		userAgent = f.UserAgent
		if f.TemplateID != "" {
			if tpl := f.findTemplate(f.TemplateID); tpl != nil && tpl.shouldVaryByAccount() {
				userAgent = varyTemplateUserAgent(userAgent, profile, tpl.Platform)
			}
		}
		if orig, ver, ok := splitProductToken(userAgent); ok {
			originator = orig
			if isValidCodexVersion(ver) {
				version = ver
			} else {
				version = f.resolveVersionForPlatform(hostHeaders, platform)
			}
			// Explicit non-auto originator override (e.g. codex_work_desktop) wins if set on a template.
			if f.Originator != "" && f.Originator != codexOriginatorAuto && f.TemplateID != "" && f.Originator != originator {
				originator = f.Originator
			}
			return userAgent, originator, version
		}
		orig := f.Originator
		if orig == "" || orig == codexOriginatorAuto {
			orig = defaultOriginatorForPlatform(platform)
		}
		return userAgent, orig, f.resolveVersionForPlatform(hostHeaders, platform)
	}

	originator = f.Originator
	if originator == "" || originator == codexOriginatorAuto {
		originator = defaultOriginatorForPlatform(platform)
	}
	version = f.resolveVersionForPlatform(hostHeaders, platform)

	// Real Codex Desktop sends User-Agent starting with "Codex Desktop/<ver>" even
	// when a work/enterprise thread overrides the request Originator header to "codex_work_desktop".
	uaProduct := originator
	if originator == codexOriginatorWorkDesktop {
		uaProduct = codexOriginatorDesktop
	}

	switch platform {
	case fingerprintPlatformMacOS:
		osName, osVer, arch, term, appVer := "Mac OS", "27.2.1", "arm64", "unknown", codexMacOSAppVersion
		if profile != nil {
			if profile.OSName != "" {
				osName = profile.OSName
			}
			if profile.OSVersion != "" {
				osVer = profile.OSVersion
			}
			if profile.Machine != "" {
				arch = profile.Machine
			}
			if profile.Term != "" {
				term = profile.Term
			}
			if profile.AppVersion != "" {
				appVer = profile.AppVersion
			}
		}
		prefix := uaProduct + "/" + version + " (" + osName + " " + osVer + "; " + arch + ") " + term
		if originator == codexOriginatorDesktop || originator == codexOriginatorWorkDesktop {
			return prefix + " (Codex Desktop; " + appVer + ")", originator, version
		}
		if originator == codexOriginatorTUI {
			return prefix + " (" + originator + "; " + version + ")", originator, version
		}
		return prefix, originator, version

	case fingerprintPlatformWindows:
		osName, osVer, arch, term, appVer := "Windows", "10.0.26300", "x86_64", "unknown", codexWindowsAppVersion
		if profile != nil {
			if profile.OSName != "" {
				osName = profile.OSName
			}
			if profile.OSVersion != "" {
				osVer = profile.OSVersion
			}
			if profile.Machine != "" {
				arch = profile.Machine
			}
			if profile.Term != "" {
				term = profile.Term
			}
			if profile.AppVersion != "" {
				appVer = profile.AppVersion
			}
		}
		prefix := uaProduct + "/" + version + " (" + osName + " " + osVer + "; " + arch + ") " + term
		if originator == codexOriginatorDesktop || originator == codexOriginatorWorkDesktop {
			return prefix + " (Codex Desktop; " + appVer + ")", originator, version
		}
		if originator == codexOriginatorTUI {
			return prefix + " (" + originator + "; " + version + ")", originator, version
		}
		return prefix, originator, version

	default:
		osName, osVer, arch, term := "Debian", "12.0.0", "x86_64", "xterm-256color"
		if profile != nil {
			if profile.OSName != "" {
				osName = profile.OSName
			}
			if profile.OSVersion != "" {
				osVer = profile.OSVersion
			}
			if profile.Machine != "" {
				arch = profile.Machine
			}
			if profile.Term != "" {
				term = profile.Term
			}
		}
		prefix := uaProduct + "/" + version + " (" + osName + " " + osVer + "; " + arch + ") " + term
		if originator == codexOriginatorTUI {
			return prefix + " (" + originator + "; " + version + ")", originator, version
		}
		if originator == codexOriginatorDesktop || originator == codexOriginatorWorkDesktop {
			return prefix + " (Codex Desktop; " + codexMacOSAppVersion + ")", originator, version
		}
		return prefix, originator, version
	}
}

// varyTemplateUserAgent keeps a captured template's client product, Codex version,
// desktop build suffix and flags intact while substituting the OS/arch segment
// (and terminal token on Linux) from each account's persistent simulated DeviceProfile.
func varyTemplateUserAgent(rawUA string, profile *DeviceProfile, tplPlatform string) string {
	if rawUA == "" || profile == nil || tplPlatform == fingerprintPlatformCustom {
		return rawUA
	}
	if profile.OSName == "" || profile.OSVersion == "" || profile.Machine == "" {
		return rawUA
	}
	loc := codexUAOSClausePattern.FindStringIndex(rawUA)
	if loc == nil {
		return rawUA
	}
	replacement := "(" + profile.OSName + " " + profile.OSVersion + "; " + profile.Machine + ")"
	out := rawUA[:loc[0]] + replacement + rawUA[loc[1]:]
	// On Linux CLI templates, also vary the terminal token right after the OS clause when present.
	if normalizeDevicePlatform(tplPlatform) == fingerprintPlatformLinux && profile.Term != "" {
		after := out[loc[0]+len(replacement):]
		if strings.HasPrefix(after, " ") {
			rest := after[1:]
			tokEnd := strings.IndexAny(rest, " \t")
			var oldTerm, tail string
			if tokEnd < 0 {
				oldTerm, tail = rest, ""
			} else {
				oldTerm, tail = rest[:tokEnd], rest[tokEnd:]
			}
			if oldTerm != "" && !strings.HasPrefix(oldTerm, "(") {
				out = out[:loc[0]+len(replacement)] + " " + profile.Term + tail
			}
		}
	}
	return out
}

// splitProductToken parses the leading "<product>/<version>" segment of a Codex
// User-Agent, supporting product names with spaces such as "Codex Desktop/0.179.0-alpha.5.1 (...)".
func splitProductToken(ua string) (name, version string, ok bool) {
	ua = strings.TrimSpace(ua)
	if ua == "" {
		return "", "", false
	}
	head := ua
	if paren := strings.IndexByte(head, '('); paren >= 0 {
		head = strings.TrimSpace(head[:paren])
	}
	slash := strings.IndexByte(head, '/')
	if slash <= 0 || slash >= len(head)-1 {
		return "", "", false
	}
	n := strings.TrimSpace(head[:slash])
	rest := strings.TrimSpace(head[slash+1:])
	if sp := strings.IndexAny(rest, " \t"); sp >= 0 {
		rest = rest[:sp]
	}
	if n == "" || rest == "" {
		return "", "", false
	}
	return n, rest, true
}

func isValidCodexVersion(v string) bool {
	v = strings.TrimSpace(v)
	return v != "" && len(v) <= 64 && codexVersionPattern.MatchString(v) && compareSemver(v, codexMinSupportedVersion) >= 0
}

func compareSemver(a, b string) int {
	pa := parseSemverParts(a)
	pb := parseSemverParts(b)
	for i := 0; i < 4; i++ {
		if pa[i] != pb[i] {
			if pa[i] < pb[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

func parseSemverParts(v string) [4]int {
	var out [4]int
	core, _, _ := strings.Cut(strings.TrimSpace(v), "-")
	for i, seg := range strings.Split(core, ".") {
		if i >= len(out) {
			break
		}
		n, _ := strconv.Atoi(seg)
		out[i] = n
	}
	return out
}
