package builtinmonitor

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
)

func validateChannel(ch SupplierChannel) error {
	if ch.Limit < 1 || ch.Limit > 10000 || len(ch.Groups) == 0 || len(ch.Groups) > 200 {
		return errors.New("请选择本地分组，并设置 1–10000 的并发上限")
	}
	ids, err := normalizeIDs(ch.Groups)
	if err != nil || len(ids) != len(ch.Groups) {
		return errors.New("本地分组无效或重复")
	}
	return validateSupplierModels(ch)
}

func fullSupplierKey(key string) bool {
	return len(key) >= 8 && !strings.ContainsAny(key, "*… \r\n\t") && !strings.Contains(key, "...")
}

// Never expose API keys to the browser. Model and pricing enrichment is
// optional, since some suppliers do not publish a catalog.
func (c *supplierClient) catalog(parent context.Context, keys []supplierKey) []supplierChoice {
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	var market supplierMarket
	_ = c.api(ctx, "/channels/available", nil, &market.Offers)
	market.RatesOK = c.api(ctx, "/groups/rates", nil, &market.Custom) == nil
	var pay struct {
		Rate float64 `json:"balance_recharge_multiplier"`
	}
	_ = c.api(ctx, "/payment/config", nil, &pay)
	choices := supplierChoices(keys)
	for i, k := range keys {
		v := &choices[i]
		v.NeedsKey = !fullSupplierKey(k.Secret)
		v.Recharge = pay.Rate
		v.Rate, v.RateSource = market.groupRate(k)
		for _, offer := range market.Offers {
			for _, platform := range offer.Platforms {
				if !slices.ContainsFunc(platform.Groups, func(g supplierGroup) bool { return g.ID == k.GroupID }) {
					continue
				}
				for _, item := range platform.Models {
					if item.Name != "" && len(item.Name) <= 128 && len(v.Models) < 100 && !slices.Contains(v.Models, item.Name) {
						v.Models = append(v.Models, item.Name)
					}
				}
			}
		}
	}
	return choices
}

func (m supplierMarket) groupRate(k supplierKey) (*float64, string) {
	if k.Group != nil && k.Group.Plan == "subscription" {
		return nil, "订阅分组"
	}
	if v, ok := m.Custom[k.GroupID]; ok && v >= 0 {
		return &v, "个人倍率"
	}
	if k.Group != nil && k.Group.Rate != nil && *k.Group.Rate >= 0 {
		if !m.RatesOK {
			return k.Group.Rate, "分组倍率（个人倍率未知）"
		}
		return k.Group.Rate, "分组倍率"
	}
	return nil, "倍率未知"
}
func supplierCost(rate *float64, recharge float64) *float64 {
	if rate == nil || recharge <= 0 {
		return nil
	}
	return supplierNum(*rate / recharge)
}

func supplierAccountName(rule *NamingRule, p SupplierConfig, ch SupplierChannel) string {
	format := "{通道码}{档位码} {套餐} {邮箱}"
	code := "0"
	if rule != nil {
		if rule.Format != "" {
			format = rule.Format
		}
		if v, ok := rule.channelCode(ch.Groups); ok {
			code = v
		}
	}
	// API-key accounts have no subscription tier or login email.
	values := map[string]string{"通道码": code, "状态码": code, "档位码": strconv.FormatInt(ch.KeyID, 10), "套餐": p.Name, "邮箱": ch.Name}
	return strings.TrimSpace(namingToken.ReplaceAllStringFunc(format, func(v string) string { return values[v[1:len(v)-1]] }))
}

type supplierEdit struct {
	Provider     SupplierConfig `json:"supplier"`
	Replace      int64          `json:"replace_account_id,omitempty"`
	ExpectedBase string         `json:"expected_base_url,omitempty"`
	Admin        string         `json:"admin_key"`
	Secret       string         `json:"secret"`
	Action       string         `json:"action"`
}

func accountMissing(err error) bool {
	var e *adminError
	return errors.As(err, &e) && e.status == http.StatusNotFound
}

type supplierEditResult struct {
	Account int64  `json:"account_id,omitempty"`
	Action  string `json:"action,omitempty"`
	Error   string `json:"error,omitempty"`
}

func accountPath(id int64) string { return "/admin/accounts/" + strconv.FormatInt(id, 10) }
func (s *Service) supplierSwitch(ctx context.Context, key string, id int64, on bool) error {
	var a supplyAccount
	if s.adminCall(ctx, key, "POST", accountPath(id)+"/schedulable", map[string]bool{"schedulable": on}, &a) != nil || a.ID != id || a.Schedulable == nil || *a.Schedulable != on {
		return errors.New("原版未确认调度开关，请核对账号")
	}
	return nil
}
func (s *Service) validateSupplierGroups(ctx context.Context, key string, ids []int64) error {
	type group struct {
		ID       int64  `json:"id"`
		Name     string `json:"name"`
		Platform string `json:"platform"`
		Status   string `json:"status"`
		OAuth    bool   `json:"require_oauth_only"`
	}
	var groups []group
	// sub2api-z: 优先拉取含已停用分组的完整目录，以便准确给出分组名和不可用原因；旧桩不支持时回退。
	if err := s.adminCall(ctx, key, "GET", "/admin/groups/all?include_inactive=true", nil, &groups); err != nil {
		if err2 := s.adminCall(ctx, key, "GET", "/admin/groups/all?platform=openai", nil, &groups); err2 != nil {
			return errors.New("无法读取本地分组列表，请检查管理员权限")
		}
	}
	byID := make(map[int64]group, len(groups))
	for _, g := range groups {
		byID[g.ID] = g
	}
	var problems []string
	for _, id := range ids {
		g, ok := byID[id]
		if !ok {
			problems = append(problems, fmt.Sprintf("已删除分组 #%d", id))
			continue
		}
		label := strings.TrimSpace(g.Name)
		if label == "" {
			label = fmt.Sprintf("#%d", id)
		}
		switch {
		case g.Platform != "openai":
			problems = append(problems, fmt.Sprintf("「%s」（非 OpenAI 分组）", label))
		case g.Status != "active":
			problems = append(problems, fmt.Sprintf("「%s」（已停用）", label))
		case g.OAuth:
			problems = append(problems, fmt.Sprintf("「%s」（仅限 OAuth，不允许 API Key）", label))
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("本地分组不可用：%s，请刷新设置后重新保存", strings.Join(problems, "、"))
	}
	return nil
}

// One mutation per request. Keep successful IDs in the draft even if a later
// account fails. The marker recovers a create whose HTTP reply was lost.
func (s *Service) editSupplier(ctx context.Context, h pluginv1.HostServiceClient, in supplierEdit, detach bool) (out supplierEditResult, err error) {
	s.suppliers.writes.Lock()
	defer s.suppliers.writes.Unlock()
	s.mu.Lock()
	cfg := s.config
	s.mu.Unlock()
	key := strings.TrimSpace(in.Admin)
	if key == "" {
		key = cfg.supplierAdmin()
	}
	p := in.Provider
	if key == "" || len(p.Channels) != 1 {
		return out, errors.New("请填写本地管理员 Key 并选择一个通道")
	}
	ch := p.Channels[0]
	saved, exists := cfg.supplierByID(p.ID)
	var old SupplierChannel
	for _, c := range saved.Channels {
		if c.KeyID == ch.KeyID {
			old = c
		}
	}
	if detach {
		if saved.isStandalone() {
			if !exists || old.Account <= 0 || ch.Account != old.Account || (in.Action != "keep" && in.Action != "delete" && in.Action != "stop" && in.Action != "unlink") {
				return out, errors.New("原绑定已变更，请重新打开设置")
			}
			return s.detachStandaloneChannel(ctx, h, key, saved, old, in.Action)
		}
		if !exists || old.Account <= 0 || ch.Account != old.Account || p.Origin != saved.Origin || (in.Action != "delete" && in.Action != "stop" && in.Action != "unlink") {
			return out, errors.New("原绑定已变更，请重新打开设置")
		}
		return s.detachSupplier(ctx, h, key, saved, old, in.Action)
	}
	if ch.Legacy || ch.Account < 0 {
		return out, errors.New("请确认接管配置")
	}
	check := ch
	if check.Account == 0 {
		check.Account = 1
	}
	validated := p
	validated.Channels = []SupplierChannel{check}
	if err = validateSuppliers([]SupplierConfig{validated}); err != nil {
		return out, err
	}
	if in.Replace != 0 {
		if in.Replace <= 0 || old.Account != in.Replace || saved.Origin != p.Origin || ch.Account == old.Account {
			return out, errors.New("原绑定已变更，请重新打开设置")
		}
	} else if old.Account != 0 && old.Account != ch.Account {
		return out, errors.New("请先解除原绑定再更换托管账号")
	}
	if err = s.validateSupplierGroups(ctx, key, ch.Groups); err != nil {
		return out, err
	}
	c, _, err := s.readSupplier(ctx, h, p, exists && saved.Session == p.Session)
	if err != nil {
		return out, err
	}
	keys, err := c.keys(ctx)
	if err != nil {
		return out, err
	}
	var k supplierKey
	for _, item := range keys {
		if item.ID == ch.KeyID {
			k = item
			break
		}
	}
	if k.ID == 0 || k.GroupID != ch.GroupID || (k.Group != nil && k.Group.Platform != "" && k.Group.Platform != "openai") {
		return out, errors.New("上游 Key 缺失、分组已变化或不是 OpenAI，请更新列表")
	}
	all, ok := s.supplierPool(ctx, key)
	if !ok {
		return out, errors.New("本地账号目录不完整，未执行写入")
	}
	marker := "account-monitor/" + p.ID + "/" + strconv.FormatInt(ch.KeyID, 10)
	if in.Replace != 0 {
		// A missing entry in a filtered list or a temporary admin error is
		// insufficient evidence of deletion. Check the exact old ID again.
		if _, found := all[in.Replace]; found || !accountMissing(s.adminCall(ctx, key, "GET", accountPath(in.Replace), nil, nil)) {
			return out, errors.New("无法确认原账号已删除，未重建，请重新打开设置核对")
		}
	}
	if ch.Account == 0 || in.Replace != 0 {
		var recovered int64
		for id, a := range all {
			if a.Notes == marker {
				if recovered != 0 {
					return out, errors.New("有多个相同通道标记的原版账号，请先核对")
				}
				recovered = id
			}
		}
		if ch.Account != 0 && ch.Account != recovered {
			return out, errors.New("重建的账号与通道标记不符，请重新打开设置")
		}
		ch.Account = recovered
	}
	for _, v := range cfg.Suppliers {
		for _, b := range v.Channels {
			if ch.Account > 0 && b.Account == ch.Account && (v.ID != p.ID || b.KeyID != ch.KeyID) {
				return out, fmt.Errorf("账号 #%d 已绑定 %s / %s", ch.Account, v.Name, b.Name)
			}
		}
	}
	name := supplierAccountName(cfg.Naming, p, ch)
	if name == "" || utf8.RuneCountInString(name) > 200 {
		return out, errors.New("统一命名结果为空或超过 200 字，请缩短名称")
	}
	mapping := ch.modelMapping()
	credentials, extra := map[string]any{}, map[string]any{}
	// Priority stays as the administrator set it in the original console.
	body := map[string]any{"name": name, "group_ids": ch.Groups, "concurrency": ch.Limit, "load_factor": ch.Limit, "credentials": credentials}
	var current supplyAccount
	created := ch.Account == 0
	if created {
		secret := k.Secret
		if !fullSupplierKey(secret) {
			secret = strings.TrimSpace(in.Secret)
		}
		if !fullSupplierKey(secret) {
			return out, errors.New("上游未返回完整密钥，请在通道内粘贴一次")
		}
		credentials["api_key"] = secret
		body["notes"] = marker
		body["type"] = "apikey"
		body["platform"] = "openai"
	} else {
		var data struct {
			ID          int64          `json:"id"`
			Platform    string         `json:"platform"`
			Type        string         `json:"type"`
			Schedulable *bool          `json:"schedulable"`
			Credentials map[string]any `json:"credentials"`
			Extra       map[string]any `json:"extra"`
		}
		current = all[ch.Account]
		if current.ID == 0 {
			return out, fmt.Errorf("未找到本地账号 #%d，请重新打开设置核对或重建", ch.Account)
		}
		// An existing binding can change its API endpoint. New takeovers
		// must match the chosen endpoint before we write any credentials.
		bound := old.Account == ch.Account && saved.Origin == p.Origin
		actual, baseErr := supplierBase(current.Credentials.URL)
		if bound && in.ExpectedBase != "" {
			if baseErr != nil || actual != in.ExpectedBase && actual != ch.apiBase(p) {
				return out, errors.New("原版账号地址再次变化，请重新打开设置核对")
			}
		} else if !current.matches(p, ch) && !(bound && current.matches(saved, old)) {
			return out, errors.New("请核对本地 OpenAI API Key 账号和 API 请求地址")
		}
		if current.Type != "apikey" || current.Platform != "openai" || current.Schedulable == nil ||
			s.adminCall(ctx, key, "GET", accountPath(ch.Account), nil, &data) != nil {
			return out, errors.New("无法核对原版 OpenAI API Key 账号，请刷新重试")
		}
		if data.ID != ch.Account || data.Type != "apikey" || data.Platform != "openai" || data.Schedulable == nil || *data.Schedulable != *current.Schedulable || data.Credentials["base_url"] != current.Credentials.URL {
			return out, errors.New("原版账号地址已变化")
		}
		for field, value := range data.Credentials {
			credentials[field] = value
		}
		for field, value := range data.Extra {
			extra[field] = value
		}
		delete(credentials, "api_key")
		if fullSupplierKey(k.Secret) {
			credentials["api_key"] = k.Secret
		}
		// Clear the staging expiry a v0.5.84 monitor-only create could leave.
		if current.Notes == marker && current.Expires != nil && *current.Expires == 1 {
			body["expires_at"] = 0
		}
	}
	credentials["base_url"] = ch.apiBase(p)
	credentials["model_mapping"] = mapping
	if ch.Options != nil {
		applySupplierOptions(ch.Options, credentials, extra, body, created)
		body["extra"] = extra
	}
	var updated supplyAccount
	if created {
		if err = s.adminCall(ctx, key, http.MethodPost, "/admin/accounts", body, &updated); err != nil || updated.ID <= 0 {
			return out, errors.New("创建未确认，请核对管理员权限、分组及原版账号列表后重试")
		}
		ch.Account = updated.ID
		out = supplierEditResult{Account: ch.Account, Action: "已创建"}
		current = updated
		// The create request has no rate sync field; enable it right after.
		if ch.Options != nil && ch.Options.RateSync {
			sync := map[string]any{"upstream_billing_probe_enabled": true, "upstream_billing_rate_sync_enabled": true}
			if err = s.adminCall(ctx, key, http.MethodPut, accountPath(ch.Account), sync, &updated); err != nil || updated.ID != ch.Account {
				return out, errors.New("账号已创建，但未开启同步上游倍率，请再次保存")
			}
		}
	} else {
		out.Account = ch.Account
	}
	if !created {
		if err = s.adminCall(ctx, key, http.MethodPut, accountPath(ch.Account), body, &updated); err != nil || updated.ID != ch.Account {
			return out, errors.New("更新未确认，请核对分组和账号权限")
		}
		out.Action = "已更新"
	}
	var fresh supplyAccount
	if s.adminCall(ctx, key, "GET", accountPath(ch.Account), nil, &fresh) != nil || !fresh.matches(p, ch) || strings.TrimRight(fresh.Credentials.URL, "/") != ch.apiBase(p) || fresh.Name != name || !sameSupplierGroups(fresh.Groups, ch.Groups) || fresh.Concurrency != ch.Limit || !sameSupplierModels(fresh, mapping) || !sameSupplierOptions(readSupplierView(fresh), ch.Options) {
		return out, errors.New("写入后复核不一致，请检查请求地址、名称、分组、模型、并发与账号选项")
	}
	if !created && current.Schedulable != nil && !*current.Schedulable && *fresh.Schedulable {
		return out, errors.New("检测到原版开关变化，请核对人工停调状态")
	}
	if !*fresh.Schedulable {
		out.Action += "（停调）"
	}
	return out, nil
}

func sameSupplierModels(a supplyAccount, mapping map[string]string) bool {
	if len(a.Credentials.Models) != len(mapping) {
		return false
	}
	for k, v := range mapping {
		if a.Credentials.Models[k] != v {
			return false
		}
	}
	return true
}
func sameSupplierGroups(a, b []int64) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}
func (s *Service) detachSupplier(ctx context.Context, h pluginv1.HostServiceClient, key string, p SupplierConfig, ch SupplierChannel, action string) (supplierEditResult, error) {
	out := supplierEditResult{Account: ch.Account}
	var current supplyAccount
	path := accountPath(ch.Account)
	err := s.adminCall(ctx, key, "GET", path, nil, &current)
	if accountMissing(err) {
		out.Action = "账号已移除"
		return out, nil
	}
	if action == "unlink" {
		return out, errors.New("无法确认原账号已删除，未解绑，请重新核对")
	}
	if err != nil || !current.matches(p, ch) {
		return out, errors.New("原版账号或站点已变化，未解绑")
	}
	if *current.Schedulable {
		if err = s.supplierSwitch(ctx, key, ch.Account, false); err != nil {
			return out, err
		}
	}
	out.Action = "已停调保留"
	if err = writeSupplierKV(ctx, h, holdKey(p, ch), supplierBreaker{Changed: time.Now()}); err != nil {
		return out, err
	}
	if action == "delete" {
		if s.adminCall(ctx, key, http.MethodDelete, path, nil, nil) != nil {
			return out, errors.New("删除未确认，请核对原版账号")
		}
		out.Action = "已删除"
	}
	return out, nil
}
