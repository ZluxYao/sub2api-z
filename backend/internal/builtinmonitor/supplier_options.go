package builtinmonitor

import (
	"context"
	"errors"
	"maps"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
)

// SupplierOptions mirrors the OpenAI API key section of the original account
// dialog. The original account stays the source of truth: the editor loads
// these values from the account and writes them back on save. A nil pointer
// on a channel means the options were never edited here and are left alone.
type SupplierOptions struct {
	WS        string   `json:"ws_mode,omitempty"`
	Pool      bool     `json:"pool_mode,omitempty"`
	Responses string   `json:"responses_mode,omitempty"`
	ImageB64  bool     `json:"image_b64,omitempty"`
	ImageTool string   `json:"image_tool,omitempty"`
	Probe     bool     `json:"billing_probe,omitempty"`
	RateSync  bool     `json:"rate_sync,omitempty"`
	Rate      *float64 `json:"rate,omitempty"`
}

// supplierAccountView is what the original account actually holds.
type supplierAccountView struct {
	BaseURL  string            `json:"base_url,omitempty"`
	Missing  bool              `json:"missing,omitempty"`
	Models   []string          `json:"models"`
	Mapping  map[string]string `json:"mapping,omitempty"`
	Options  SupplierOptions   `json:"options"`
	Rate     float64           `json:"rate"`
	Declared *float64          `json:"declared,omitempty"`
	ProbeOK  string            `json:"probe_status,omitempty"`
	ProbeAt  *time.Time        `json:"probe_at,omitempty"`
}

const poolRetries = 3

var (
	supplierWSModes   = []string{"", "off", "ctx_pool", "passthrough", "http_bridge"}
	supplierResponses = []string{"", "force_responses", "force_chat_completions"}
	supplierImageTool = []string{"", "enabled", "disabled", "strip"}
)

func validModelID(m string, wildcard bool) bool {
	if m == "" || len(m) > 128 || strings.ContainsAny(m, " \t\r\n") {
		return false
	}
	i := strings.IndexByte(m, '*')
	return i < 0 || wildcard && i == len(m)-1 && len(m) > 1
}

func validateSupplierModels(ch SupplierChannel) error {
	if len(ch.Models) > 0 && len(ch.Mapping) > 0 {
		return errors.New("模型白名单和模型映射只能选一种")
	}
	if len(ch.Models) > 100 || len(ch.Mapping) > 100 {
		return errors.New("模型不能超过 100 个")
	}
	for _, m := range ch.Models {
		if !validModelID(m, true) {
			return errors.New("请填写完整模型 ID，通配符 * 只能放在末尾")
		}
	}
	for from, to := range ch.Mapping {
		if !validModelID(from, true) || !validModelID(to, false) {
			return errors.New("模型映射须填写请求模型和实际模型，通配符 * 只能放在请求模型末尾")
		}
	}
	if o := ch.Options; o != nil {
		if !slices.Contains(supplierWSModes, o.WS) || !slices.Contains(supplierResponses, o.Responses) || !slices.Contains(supplierImageTool, o.ImageTool) {
			return errors.New("账号选项无效，请重新选择")
		}
		if o.RateSync && !o.Probe {
			return errors.New("同步上游倍率需要先开启自动探测")
		}
		if o.Rate != nil && (*o.Rate < 0 || *o.Rate > 1000) {
			return errors.New("账号倍率须在 0–1000 之间")
		}
	}
	return nil
}

// upstreamModel returns the model the local account forwards for m, following
// the original rules: exact entries first, then the longest wildcard prefix.
func (ch SupplierChannel) upstreamModel(m string) (string, bool) {
	if len(ch.Mapping) == 0 {
		if len(ch.Models) == 0 {
			return m, true
		}
		return m, slices.ContainsFunc(ch.Models, func(p string) bool { return modelMatches(p, m) })
	}
	if to, ok := ch.Mapping[m]; ok {
		return to, true
	}
	best, to := -1, ""
	for from, target := range ch.Mapping {
		if modelMatches(from, m) && len(from) > best {
			best, to = len(from), target
		}
	}
	return to, best >= 0
}
func modelMatches(pattern, m string) bool {
	if p, ok := strings.CutSuffix(pattern, "*"); ok {
		return strings.HasPrefix(m, p)
	}
	return pattern == m
}

// upstreamModels lists concrete upstream models for price lookups.
func (ch SupplierChannel) upstreamModels() []string {
	var out []string
	add := func(m string) {
		if !strings.Contains(m, "*") && !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	for _, m := range ch.Models {
		add(m)
	}
	for _, k := range slices.Sorted(maps.Keys(ch.Mapping)) {
		add(ch.Mapping[k])
	}
	return out
}

func (ch SupplierChannel) modelMapping() map[string]string {
	if len(ch.Mapping) > 0 {
		return maps.Clone(ch.Mapping)
	}
	out := map[string]string{}
	for _, m := range ch.Models {
		out[m] = m
	}
	return out
}

func readSupplierView(a supplyAccount) supplierAccountView {
	v := supplierAccountView{Rate: a.Rate, Models: []string{}}
	v.BaseURL, _ = supplierBase(a.Credentials.URL)
	identity := true
	mapping := map[string]string{}
	for from, raw := range a.Credentials.Models {
		to, _ := raw.(string)
		mapping[from] = to
		identity = identity && from == to
	}
	if identity {
		v.Models = slices.Sorted(maps.Keys(mapping))
	} else {
		v.Mapping = mapping
	}
	x := a.Extra
	o := &v.Options
	o.Pool = a.Credentials.Pool
	o.WS = "off"
	if mode, _ := x["openai_apikey_responses_websockets_v2_mode"].(string); mode != "" {
		mode = strings.ToLower(strings.TrimSpace(mode))
		if mode == "shared" || mode == "dedicated" {
			mode = "ctx_pool"
		}
		if slices.Contains(supplierWSModes[1:], mode) {
			o.WS = mode
		}
	} else {
		for _, key := range []string{"openai_apikey_responses_websockets_v2_enabled", "responses_websockets_v2_enabled", "openai_ws_enabled"} {
			if on, ok := x[key].(bool); ok {
				if on {
					o.WS = "ctx_pool"
				}
				break
			}
		}
	}
	if mode, _ := x["openai_responses_mode"].(string); slices.Contains(supplierResponses[1:], mode) {
		o.Responses = mode
	}
	o.ImageB64 = x["images_url_to_b64_json"] == true
	bridge, ok := x["codex_image_generation_bridge"].(bool)
	if !ok {
		bridge, ok = x["codex_image_generation_bridge_enabled"].(bool)
	}
	switch {
	case x["codex_image_generation_explicit_tool_policy"] == "strip":
		o.ImageTool = "strip"
	case ok && bridge:
		o.ImageTool = "enabled"
	case ok:
		o.ImageTool = "disabled"
	}
	o.Probe = x["upstream_billing_probe_enabled"] == true
	o.RateSync = o.Probe && x["upstream_billing_rate_sync_enabled"] == true
	rate := a.Rate
	o.Rate = &rate
	if snap, _ := x["upstream_billing_probe"].(map[string]any); snap != nil {
		v.ProbeOK, _ = snap["status"].(string)
		if data, _ := snap["data"].(map[string]any); data != nil {
			if r, ok := data["resolved_rate_multiplier"].(float64); ok {
				v.Declared = &r
			}
		}
		if at, _ := snap["last_attempt_at"].(string); at != "" {
			if t, err := time.Parse(time.RFC3339Nano, at); err == nil {
				v.ProbeAt = &t
			}
		}
	}
	return v
}

// applySupplierOptions writes the options with the same keys the original
// dialog uses. Unrelated credential and extra keys are kept as they are.
func applySupplierOptions(o *SupplierOptions, credentials, extra, body map[string]any, created bool) {
	if o == nil {
		return
	}
	if o.Pool {
		credentials["pool_mode"] = true
		if _, ok := credentials["pool_mode_retry_count"]; !ok {
			credentials["pool_mode_retry_count"] = poolRetries
		}
	} else {
		delete(credentials, "pool_mode")
		delete(credentials, "pool_mode_retry_count")
		delete(credentials, "pool_mode_retry_status_codes")
	}
	ws := o.WS
	if ws == "" {
		ws = "off"
	}
	extra["openai_apikey_responses_websockets_v2_mode"] = ws
	extra["openai_apikey_responses_websockets_v2_enabled"] = ws != "off"
	delete(extra, "responses_websockets_v2_enabled")
	delete(extra, "openai_ws_enabled")
	setOrDelete(extra, "openai_responses_mode", o.Responses, o.Responses != "")
	setOrDelete(extra, "images_url_to_b64_json", true, o.ImageB64)
	delete(extra, "codex_image_generation_bridge_enabled")
	delete(extra, "codex_image_generation_bridge")
	delete(extra, "codex_image_generation_explicit_tool_policy")
	switch o.ImageTool {
	case "enabled", "disabled":
		extra["codex_image_generation_bridge"] = o.ImageTool == "enabled"
	case "strip":
		extra["codex_image_generation_explicit_tool_policy"] = "strip"
	}
	// The original rejects the probe flag in both places when they differ.
	delete(extra, "upstream_billing_probe_enabled")
	delete(extra, "upstream_billing_rate_sync_enabled")
	body["upstream_billing_probe_enabled"] = o.Probe
	if !created {
		body["upstream_billing_rate_sync_enabled"] = o.RateSync
	}
	if !o.RateSync {
		rate := 1.0
		if o.Rate != nil {
			rate = *o.Rate
		}
		body["rate_multiplier"] = rate
	}
}
func setOrDelete(m map[string]any, key string, v any, set bool) {
	if set {
		m[key] = v
	} else {
		delete(m, key)
	}
}

// sameSupplierOptions compares what the account holds after a write.
func sameSupplierOptions(v supplierAccountView, o *SupplierOptions) bool {
	if o == nil {
		return true
	}
	want := *o
	if want.WS == "" {
		want.WS = "off"
	}
	got := v.Options
	if want.RateSync || want.Rate == nil {
		got.Rate, want.Rate = nil, nil
	}
	if got.Rate != nil && want.Rate != nil && math.Abs(*got.Rate-*want.Rate) > 1e-4 {
		return false
	}
	got.Rate, want.Rate = nil, nil
	return got == want
}

type supplierModelList struct {
	Models   []string `json:"models"`
	Source   string   `json:"source"`
	Warnings int      `json:"warnings,omitempty"`
}

// supplierModels asks the original console for the live upstream catalog:
// through the bound account when there is one, otherwise with the upstream
// key on the server side. The key never reaches the browser.
func (s *Service) supplierModels(ctx context.Context, h pluginv1.HostServiceClient, in supplierEdit) (supplierModelList, error) {
	s.mu.Lock()
	cfg := s.config
	s.mu.Unlock()
	key := cfg.supplierAdmin()
	p := in.Provider
	if key == "" || len(p.Channels) != 1 {
		return supplierModelList{}, errors.New("请先在设置中填写本地管理员 Key")
	}
	ch := p.Channels[0]
	base, err := supplierBase(ch.apiBase(p))
	if err != nil || base != ch.apiBase(p) {
		return supplierModelList{}, errSupplierBase
	}
	var catalog struct {
		Models   []string `json:"models"`
		Source   string   `json:"discovery_source"`
		Warnings []any    `json:"warnings"`
	}
	saved, exists := cfg.supplierByID(p.ID)
	bound := false
	for _, c := range saved.Channels {
		bound = bound || exists && c.KeyID == ch.KeyID && c.Account > 0 && c.Account == ch.Account && saved.Origin == p.Origin && c.apiBase(saved) == base
	}
	if bound {
		var a supplyAccount
		if s.adminCall(ctx, key, "GET", accountPath(ch.Account), nil, &a) != nil || !a.matches(saved, ch) {
			return supplierModelList{}, errors.New("原版账号或站点已变化，请刷新后重试")
		}
		if err := s.adminCall(ctx, key, http.MethodPost, accountPath(ch.Account)+"/models/sync-upstream", map[string]any{}, &catalog); err != nil {
			return supplierModelList{}, errors.New("上游未返回模型列表：" + clip(err.Error(), 160))
		}
	} else {
		c, _, err := s.readSupplier(ctx, h, p, exists && saved.Session == p.Session)
		if err != nil {
			return supplierModelList{}, err
		}
		keys, err := c.keys(ctx)
		if err != nil {
			return supplierModelList{}, err
		}
		i := slices.IndexFunc(keys, func(k supplierKey) bool { return k.ID == ch.KeyID })
		if i < 0 {
			return supplierModelList{}, errors.New("上游 Key 已移除，请更新列表")
		}
		secret := keys[i].Secret
		if !fullSupplierKey(secret) {
			secret = strings.TrimSpace(in.Secret)
		}
		if !fullSupplierKey(secret) {
			return supplierModelList{}, errors.New("上游未返回完整密钥，请先在通道内粘贴一次")
		}
		body := map[string]any{"platform": "openai", "type": "apikey", "base_url": base, "api_key": secret}
		if err := s.adminCall(ctx, key, http.MethodPost, "/admin/accounts/models/sync-upstream-preview", body, &catalog); err != nil {
			return supplierModelList{}, errors.New("上游未返回模型列表：" + clip(err.Error(), 160))
		}
	}
	if catalog.Source == "configured_fallback" {
		return supplierModelList{}, errors.New("未获得实时上游目录，已保留现有配置")
	}
	out := supplierModelList{Models: []string{}, Source: catalog.Source, Warnings: len(catalog.Warnings)}
	for _, m := range catalog.Models {
		if validModelID(m, false) && !slices.Contains(out.Models, m) && len(out.Models) < 500 {
			out.Models = append(out.Models, m)
		}
	}
	if len(out.Models) == 0 {
		return out, errors.New("上游没有返回可同步的模型")
	}
	return out, nil
}

// supplierAccount reads the current settings of one original API key account.
func (s *Service) supplierAccount(ctx context.Context, id int64) (supplierAccountView, error) {
	s.mu.Lock()
	key := s.config.supplierAdmin()
	s.mu.Unlock()
	if key == "" {
		return supplierAccountView{}, errors.New("请先保存本地管理员 Key")
	}
	var a supplyAccount
	if err := s.adminCall(ctx, key, "GET", accountPath(id), nil, &a); err != nil {
		if accountMissing(err) {
			return supplierAccountView{Missing: true}, nil
		}
		return supplierAccountView{}, errors.New("读取原版账号失败：" + clip(err.Error(), 160))
	}
	if a.ID != id || a.Type != "apikey" || a.Platform != "openai" {
		return supplierAccountView{}, errors.New("只能读取 OpenAI API Key 账号")
	}
	return readSupplierView(a), nil
}
