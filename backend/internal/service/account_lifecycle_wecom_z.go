package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
)

// sub2api-z: 企业微信群机器人每日运营日报（基于账号生命周期聚合数据，零新增迁移）。

const (
	wecomReportConfigStateKey = "wecom_daily_report_config_v1"
	wecomReportStatusStateKey = "wecom_daily_report_status_v1"
	wecomReportMaxBytes          = 3950
	wecomReportModeStandardBrief = "standard_brief"
	wecomReportModeExecutive     = "executive"
	wecomReportModeOpsDetail     = "ops_detail"
	wecomReportModeCustom        = "custom"
)

var (
	wecomSendTimeRegexp     = regexp.MustCompile(`^([01][0-9]|2[0-3]):([0-5][0-9])$`)
	wecomEmailRedactRegexp  = regexp.MustCompile(`(?i)[a-z0-9._%+\-]+@[a-z0-9.\-]+\.[a-z]{2,}`)
	wecomSecretRedactRegexp = regexp.MustCompile(`(?i)\b(sk-[a-z0-9_\-]{8,}|bearer\s+[a-z0-9._\-]+|req_[a-z0-9_\-]+|[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})\b`)
	wecomSpaceCollapse      = regexp.MustCompile(`\s+`)
)

// WeComDailyReportConfig persists the WeCom webhook and schedule parameters.
type WeComDailyReportConfig struct {
	Enabled           bool       `json:"enabled"`
	WebhookURL        string     `json:"webhook_url"`
	SendTime          string     `json:"send_time"`           // "HH:MM" in Asia/Shanghai (default "09:00")
	ExpiringDays      int        `json:"expiring_days"`       // default 3
	UpgradeStreakDays int        `json:"upgrade_streak_days"` // default 7
	IncludePanorama   bool       `json:"include_panorama"`    // default true: attach 30-day paid pool panorama PNG
	ReportMode        string     `json:"report_mode"`         // "executive" (default) | "ops_detail" | "custom"
	CustomTemplate    string     `json:"custom_template"`     // Markdown template with {{var}} placeholders when ReportMode == "custom"
	ArmedAt           *time.Time `json:"armed_at,omitempty"`  // UTC time when scheduled sending was armed/updated (prevents immediate blast on save)
}

// WeComTemplateVarMeta describes one insertable placeholder variable for the custom template editor.
type WeComTemplateVarMeta struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Category string `json:"category"`
}

// WeComPoolQuotaSummary mirrors the 4 normal-channel 7-day quota metrics in /account-monitor/ header bar.
type WeComPoolQuotaSummary struct {
	UseLimit           bool    `json:"use_limit"`
	MaxUnlimited       float64 `json:"max_unlimited"`
	MaxLimited         float64 `json:"max_limited"`
	RemainingUnlimited float64 `json:"remaining_unlimited"`
	RemainingLimited   float64 `json:"remaining_limited"`
	PricedCount        int     `json:"priced_count"`
	NormalChannelTotal int     `json:"normal_channel_total"`
}

// WeComDailyReportStatus tracks last delivery timestamp, date dedupe key, and error.
type WeComDailyReportStatus struct {
	LastSentDate string     `json:"last_sent_date"`
	LastSentAt   *time.Time `json:"last_sent_at"`
	LastError    string     `json:"last_error"`
}

// WeComDailyReportConfigView is returned to the admin UI (webhook URL is masked).
type WeComDailyReportConfigView struct {
	Enabled           bool                   `json:"enabled"`
	HasWebhook        bool                   `json:"has_webhook"`
	MaskedWebhookURL  string                 `json:"masked_webhook_url"`
	SendTime          string                 `json:"send_time"`
	ExpiringDays      int                    `json:"expiring_days"`
	UpgradeStreakDays int                    `json:"upgrade_streak_days"`
	IncludePanorama   bool                   `json:"include_panorama"`
	ReportMode        string                 `json:"report_mode"`
	CustomTemplate    string                 `json:"custom_template"`
	Status            WeComDailyReportStatus `json:"status"`
	PreviewMarkdown   string                 `json:"preview_markdown"`
	PreviewDate       string                 `json:"preview_date"`
	TemplateVars      map[string]string      `json:"template_vars"`
	TemplatePresets   map[string]string      `json:"template_presets"`
	AvailableVars     []WeComTemplateVarMeta `json:"available_vars"`
}

// UpdateWeComDailyReportInput represents admin updates to WeCom daily report settings.
type UpdateWeComDailyReportInput struct {
	Enabled           *bool   `json:"enabled"`
	WebhookURL        *string `json:"webhook_url"`
	ClearWebhook      bool    `json:"clear_webhook"`
	SendTime          *string `json:"send_time"`
	ExpiringDays      *int    `json:"expiring_days"`
	UpgradeStreakDays *int    `json:"upgrade_streak_days"`
	IncludePanorama   *bool   `json:"include_panorama"`
	ReportMode        *string `json:"report_mode"`
	CustomTemplate    *string `json:"custom_template"`
}

// WeComDailyReportAccountBrief is a compact account reference for alerts/top lists.
type WeComDailyReportAccountBrief struct {
	AccountID   int64   `json:"account_id"`
	AccountName string  `json:"account_name"`
	PlanType    string  `json:"plan_type"`
	Value       float64 `json:"value"` // e.g., error count, streak days, or days until expiry
	Detail      string  `json:"detail"`
}

// WeComDailyReportErrorReason summarizes a top normalized error reason for executive visibility (no account emails).
type WeComDailyReportErrorReason struct {
	StatusCode int     `json:"status_code"`
	Summary    string  `json:"summary"`
	Count      int64   `json:"count"`
	SharePct   float64 `json:"share_pct"`
}

// WeComDailyReportData aggregates all yesterday metrics + current pool health for WeCom delivery.
type WeComDailyReportData struct {
	ReportDate string // YYYY-MM-DD (yesterday in Asia/Shanghai)

	// Yesterday's production & reliability
	StandardCost         float64
	AccountCost          float64
	UserCost             float64
	TodayDate            string  // YYYY-MM-DD (today in Asia/Shanghai)
	TodayStandardCost    float64 // Today's real-time official output (Asia/Shanghai 00:00 -> now)
	TodayUserCost        float64 // Today's real-time actual billed cost
	TotalTokens          int64
	InputTokens          int64
	OutputTokens         int64
	CacheCreationTokens  int64
	CacheReadTokens      int64
	CacheHitRate         *float64
	SuccessRequests      int64
	ErrorTotal           int64
	Error401             int64
	Error403             int64
	Error429             int64
	Error503             int64
	Error5xx             int64
	ErrorOther           int64
	Non429Errors         int64
	TotalAttempts        int64
	EffectiveSuccessRate *float64
	TotalSuccessRate     *float64

	// Pool & IQ distribution (current snapshot)
	PaidActiveTotal  int64
	PlanCounts       map[string]int64
	NormalCount      int64
	MildCount        int64
	DegradedCount    int64
	ProTotalCount    int64
	ProNormalCount   int64
	ProDegradedCount int64
	PlusTotalCount   int64
	PlusNormalCount  int64
	PlusDegradedCount int64
	PoolQuota        *WeComPoolQuotaSummary

	// Yesterday's state changes
	YesterdayNewDegraded   int64
	YesterdayRecovered     int64
	YesterdayExpiredToFree int64

	// Executive actionable summary (counts & top error reasons — no raw emails in report)
	ExpiringDays       int
	ExpiringCount      int64
	ExpiringPlanCounts map[string]int64
	ExpiringTop        []WeComDailyReportAccountBrief
	UpgradeStreakDays  int
	UpgradeCount       int64
	UpgradeTop         []WeComDailyReportAccountBrief
	TopErrorAccounts   []WeComDailyReportAccountBrief
	TopErrorReasons    []WeComDailyReportErrorReason
}

func defaultWeComDailyReportConfig() WeComDailyReportConfig {
	return WeComDailyReportConfig{
		Enabled:           false,
		WebhookURL:        "",
		SendTime:          "09:00",
		ExpiringDays:      3,
		UpgradeStreakDays: 7,
		IncludePanorama:   true,
		ReportMode:        wecomReportModeExecutive,
		CustomTemplate:    "",
	}
}

func normalizeWeComReportMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case wecomReportModeStandardBrief:
		return wecomReportModeStandardBrief
	case wecomReportModeOpsDetail:
		return wecomReportModeOpsDetail
	case wecomReportModeCustom:
		return wecomReportModeCustom
	default:
		return wecomReportModeExecutive
	}
}

func normalizeWeComDailyReportConfig(cfg WeComDailyReportConfig) (WeComDailyReportConfig, error) {
	cfg.WebhookURL = strings.TrimSpace(cfg.WebhookURL)
	cfg.SendTime = strings.TrimSpace(cfg.SendTime)
	if cfg.SendTime == "" {
		cfg.SendTime = "09:00"
	}
	if !wecomSendTimeRegexp.MatchString(cfg.SendTime) {
		return cfg, errors.New("推送时间格式须为 HH:MM（00:00–23:59）")
	}
	if cfg.ExpiringDays <= 0 {
		cfg.ExpiringDays = 3
	}
	if cfg.ExpiringDays > 30 {
		return cfg, errors.New("即将到期提醒天数须为 1–30")
	}
	if cfg.UpgradeStreakDays <= 0 {
		cfg.UpgradeStreakDays = 7
	}
	if cfg.UpgradeStreakDays > 90 {
		return cfg, errors.New("可升级连续正常天数须为 1–90")
	}
	cfg.ReportMode = normalizeWeComReportMode(cfg.ReportMode)
	if len([]rune(cfg.CustomTemplate)) > 3500 {
		return cfg, errors.New("自定义日报模版过长（最多 3500 字）")
	}
	if cfg.ReportMode == wecomReportModeCustom && strings.TrimSpace(cfg.CustomTemplate) == "" {
		return cfg, errors.New("选择「自定义模版」模式时，请填写模版内容或先载入一套预设模版")
	}
	if cfg.WebhookURL != "" {
		if err := ValidateWeComWebhookURL(cfg.WebhookURL); err != nil {
			return cfg, err
		}
	}
	if cfg.Enabled && cfg.WebhookURL == "" {
		return cfg, errors.New("开启企微日报推送前，请先填写企业微信机器人 Webhook 地址")
	}
	return cfg, nil
}

// ValidateWeComWebhookURL validates that the configured webhook URL is a safe HTTPS endpoint.
func ValidateWeComWebhookURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return errors.New("Webhook 地址不能为空")
	}
	if len(raw) > 512 {
		return errors.New("Webhook 地址过长")
	}
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Host == "" {
		return errors.New("Webhook 地址须为合法的 https:// 链接")
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || host == "127.0.0.1" || host == "::1" || strings.HasSuffix(host, ".local") {
		return errors.New("不允许使用本机回环地址作为 Webhook")
	}
	if ip := net.ParseIP(host); ip != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast()) {
		return errors.New("不允许使用内网或回环 IP 作为 Webhook")
	}
	return nil
}

// MaskWeComWebhookURL redacts the secret key query parameter while keeping host/prefix readable.
func MaskWeComWebhookURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "***"
	}
	q := u.Query()
	if key := q.Get("key"); key != "" {
		masked := "****"
		if len(key) > 8 {
			masked = key[:4] + "****" + key[len(key)-4:]
		}
		return fmt.Sprintf("%s://%s%s?key=%s", u.Scheme, u.Host, u.Path, masked)
	}
	return fmt.Sprintf("%s://%s%s", u.Scheme, u.Host, u.Path)
}

func formatCompactTokensWeCom(n int64) string {
	if n >= 1_000_000_000 {
		return fmt.Sprintf("%.2fB", float64(n)/1_000_000_000)
	}
	if n >= 1_000_000 {
		return fmt.Sprintf("%.2fM", float64(n)/1_000_000)
	}
	if n >= 1_000 {
		return fmt.Sprintf("%.1fK", float64(n)/1_000)
	}
	return fmt.Sprintf("%d", n)
}

func formatWeComPercent(p *float64) string {
	if p == nil {
		return "—"
	}
	return fmt.Sprintf("%.2f%%", *p)
}

func formatWeComIntComma(v int64) string {
	neg := v < 0
	if neg {
		v = -v
	}
	s := fmt.Sprintf("%d", v)
	n := len(s)
	if n <= 3 {
		if neg {
			return "-" + s
		}
		return s
	}
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	rem := n % 3
	if rem > 0 {
		b.WriteString(s[:rem])
		if n > rem {
			b.WriteByte(',')
		}
	}
	for i := rem; i < n; i += 3 {
		if i > rem {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

func formatWeComMoneyComma(v float64) string {
	neg := v < 0
	if neg {
		v = -v
	}
	whole := int64(v)
	frac := fmt.Sprintf("%.2f", v-float64(whole))
	if len(frac) >= 2 && frac[0] == '1' {
		// Handle rounding carry like 99.999 -> 100.00
		whole++
		frac = "0.00"
	}
	dotPart := ".00"
	if idx := strings.IndexByte(frac, '.'); idx >= 0 {
		dotPart = frac[idx:]
	}
	prefix := "$"
	if neg {
		prefix = "-$"
	}
	return prefix + formatWeComIntComma(whole) + dotPart
}

// SanitizeWeComErrorReason normalizes an ops_error_logs message into a concise, privacy-safe executive summary.
func SanitizeWeComErrorReason(statusCode int, rawMsg, providerCode, errorType string) string {
	msg := strings.TrimSpace(rawMsg)
	// Attempt to unwrap JSON {"error":{"message":"..."}} or {"message":"..."}
	if strings.HasPrefix(msg, "{") {
		var parsed map[string]any
		if json.Unmarshal([]byte(msg), &parsed) == nil {
			if errObj, ok := parsed["error"].(map[string]any); ok {
				if inner, ok := errObj["message"].(string); ok && strings.TrimSpace(inner) != "" {
					msg = inner
				}
			} else if inner, ok := parsed["message"].(string); ok && strings.TrimSpace(inner) != "" {
				msg = inner
			} else if inner, ok := parsed["detail"].(string); ok && strings.TrimSpace(inner) != "" {
				msg = inner
			}
		}
	}
	// Strip HTML pages (e.g. Cloudflare 502/503 HTML)
	lower := strings.ToLower(msg)
	if strings.Contains(lower, "<html") || strings.Contains(lower, "<!doctype") {
		msg = ""
	}
	// Strip emails, tokens, UUIDs, request IDs
	msg = wecomEmailRedactRegexp.ReplaceAllString(msg, "")
	msg = wecomSecretRedactRegexp.ReplaceAllString(msg, "")
	// Strip common noisy prefixes like "upstream error: status 502: "
	if idx := strings.Index(msg, "\n"); idx >= 0 {
		msg = msg[:idx]
	}
	msg = wecomSpaceCollapse.ReplaceAllString(strings.TrimSpace(msg), " ")
	msg = strings.Trim(msg, ":-,;()[] ")

	// Map well-known error messages to crisp Chinese executive descriptions
	l := strings.ToLower(msg + " " + providerCode + " " + errorType)
	switch {
	case strings.Contains(l, "bad gateway") || statusCode == 502:
		if msg == "" || strings.Contains(strings.ToLower(msg), "bad gateway") {
			return "上游网关异常（Bad Gateway）"
		}
	case strings.Contains(l, "service unavailable") || strings.Contains(l, "overloaded") || strings.Contains(l, "high demand"):
		return "上游服务过载 / 暂不可用"
	case strings.Contains(l, "gateway timeout") || strings.Contains(l, "context deadline") || strings.Contains(l, "timeout") || statusCode == 504:
		return "上游响应超时"
	case strings.Contains(l, "rate limit") || strings.Contains(l, "too many requests") || strings.Contains(l, "usage limit") || strings.Contains(l, "quota"):
		return "触发上游限流 / 额度受限"
	case strings.Contains(l, "invalid_api_key") || strings.Contains(l, "unauthorized") || strings.Contains(l, "token expired") || strings.Contains(l, "invalid_grant") || statusCode == 401:
		return "账号鉴权失效 / Token 过期"
	case strings.Contains(l, "cloudflare") || strings.Contains(l, "cf-mitigated") || strings.Contains(l, "access denied") || strings.Contains(l, "forbidden"):
		return "上游风控拦截 / 访问受限"
	case strings.Contains(l, "connection reset") || strings.Contains(l, "eof") || strings.Contains(l, "broken pipe") || strings.Contains(l, "ws "):
		return "上游连接中断"
	}

	if msg == "" {
		return defaultWeComStatusReason(statusCode)
	}
	return truncateLifecycleText(msg, 40)
}

func defaultWeComStatusReason(code int) string {
	switch {
	case code == 502:
		return "上游网关异常（Bad Gateway）"
	case code == 503:
		return "上游服务过载 / 暂不可用"
	case code == 504:
		return "上游响应超时"
	case code >= 500:
		return "上游服务内部错误"
	case code == 429:
		return "触发限流 / 额度受限"
	case code == 401:
		return "鉴权失效 / Token 过期"
	case code == 403:
		return "上游风控 / 访问受限"
	case code == 400:
		return "请求参数异常"
	default:
		return "上游请求异常"
	}
}

func formatWeComPlanBreakdown(counts map[string]int64) string {
	if len(counts) == 0 {
		return ""
	}
	planOrder := []struct {
		key   string
		label string
	}{
		{"pro500", "Pro 500"},
		{"pro200", "Pro 200"},
		{"pro100", "Pro 100"},
		{"plus", "Plus"},
		{"team", "Team"},
		{"go", "Go"},
		{"enterprise", "Enterprise"},
		{"edu", "Edu"},
	}
	parts := make([]string, 0, len(planOrder))
	for _, p := range planOrder {
		if cnt := counts[p.key]; cnt > 0 {
			parts = append(parts, fmt.Sprintf("%s: **%d**", p.label, cnt))
		}
	}
	return strings.Join(parts, " · ")
}

func formatWeComPlanBreakdownPlain(counts map[string]int64) string {
	if len(counts) == 0 {
		return ""
	}
	planOrder := []struct {
		key   string
		label string
	}{
		{"pro500", "Pro 500"},
		{"pro200", "Pro 200"},
		{"pro100", "Pro 100"},
		{"plus", "Plus"},
		{"team", "Team"},
		{"go", "Go"},
		{"enterprise", "Enterprise"},
		{"edu", "Edu"},
	}
	parts := make([]string, 0, len(planOrder))
	for _, p := range planOrder {
		if cnt := counts[p.key]; cnt > 0 {
			parts = append(parts, fmt.Sprintf("%s: %d", p.label, cnt))
		}
	}
	return strings.Join(parts, " · ")
}

func formatQuotaMoneyWeCom(v float64) string {
	if v < 0 {
		v = 0
	}
	if v >= 10000 {
		return fmt.Sprintf("$%.1fK", v/1000.0)
	}
	if v >= 100 {
		return "$" + formatWeComIntComma(int64(math.Round(v)))
	}
	return fmt.Sprintf("$%.2f", v)
}

// WeComTemplatePresets returns the built-in Markdown presets keyed by report_mode.
func WeComTemplatePresets() map[string]string {
	return map[string]string{
		wecomReportModeStandardBrief: strings.TrimSpace(`
### Sub2API 规范日报（{{today_date}}）

> Pro号：**{{pro_total_count}}**（正常 <font color="info">{{pro_normal_count}}</font> · 降智 <font color="warning">{{pro_degraded_count}}</font>）
> Plus号：**{{plus_total_count}}**（正常 <font color="info">{{plus_normal_count}}</font> · 降智 <font color="warning">{{plus_degraded_count}}</font>）
> 今日产出：<font color="info">**{{today_standard_cost}}**</font>
`),
		wecomReportModeExecutive: strings.TrimSpace(`
### Sub2API 昨日运营日报（{{date}}）

**一、产出与稳定性**
> 官方产额：<font color="info">**{{standard_cost}}**</font> · 总 Token：**{{total_tokens}}** · 缓存命中：**{{cache_hit_rate}}**
> 请求总量：**{{total_requests}}**（成功 {{success_requests}} · 报错 <font color="warning">{{error_total}}</font>）
> 有效成功率（不含429）：<font color="info">**{{effective_success_rate}}**</font> · 上游总成功率：**{{total_success_rate}}**

**二、号池健康与 7 天额度**
> 在役付费：**{{paid_active_total}}** 个{{plan_breakdown_parens}}
> 当前智商：正常 <font color="info">**{{normal_count}}**</font>（{{normal_rate}}）· 微降智 **{{mild_count}}** · 降智 <font color="warning">**{{degraded_count}}**</font>
> 7天额度：{{quota_summary_line}}
> 昨日变化：新增降智 **{{new_degraded}}** · 恢复正常 **{{recovered}}** · 到期转 Free **{{expired_to_free}}**
> 待关注：{{expiring_days}}天内到期 **{{expiring_count}}** 个{{expiring_plan_parens}} · 可升级 Plus（≥{{upgrade_days}}天正常）**{{upgrade_count}}** 个

**三、主要报错（昨日 Top 3）**
{{top_errors_block}}
`),
		wecomReportModeOpsDetail: strings.TrimSpace(`
### Sub2API 昨日运营与号池详报（{{date}}）

**一、产出与请求明细**
> 官方产额：<font color="info">**{{standard_cost}}**</font> · 实扣金额：**{{user_cost}}**
> 总 Token：**{{total_tokens}}** · 缓存命中率：**{{cache_hit_rate}}**
> 请求总量：**{{total_requests}}**（成功 {{success_requests}} · 总报错 <font color="warning">{{error_total}}</font> · 非429报错 {{non429_errors}}）
> 有效成功率（不含429）：<font color="info">**{{effective_success_rate}}**</font> · 上游总成功率：**{{total_success_rate}}**

**二、7 天正常通道额度容量**
> 不限最大额度：**{{quota_max_unlimited}}** · 按限制最大额度：**{{quota_max_limited}}**
> 剩余可用（不限）：**{{quota_remaining_unlimited}}** · 剩余可用（按限制）：<font color="info">**{{quota_remaining_limited}}**</font>

**三、号池结构与变更**
> 在役付费：**{{paid_active_total}}** 个{{plan_breakdown_parens}}
> 当前智商：正常 <font color="info">**{{normal_count}}**</font>（{{normal_rate}}）· 微降智 **{{mild_count}}** · 降智 <font color="warning">**{{degraded_count}}**</font>
> 昨日变化：新增降智 **{{new_degraded}}** · 恢复正常 **{{recovered}}** · 到期转 Free **{{expired_to_free}}**
> 待关注：{{expiring_days}}天内到期 **{{expiring_count}}** 个{{expiring_plan_parens}} · 可升级 Plus（≥{{upgrade_days}}天正常）**{{upgrade_count}}** 个

**四、主要报错（昨日 Top 3）**
{{top_errors_block}}
`),
	}
}

// WeComAvailableTemplateVars returns grouped template variable metadata for the frontend editor.
func WeComAvailableTemplateVars() []WeComTemplateVarMeta {
	return []WeComTemplateVarMeta{
		{Key: "today_date", Label: "今日日期", Category: "output"},
		{Key: "today_standard_cost", Label: "今日产出", Category: "output"},
		{Key: "today_user_cost", Label: "今日实扣", Category: "output"},
		{Key: "date", Label: "昨日日期", Category: "output"},
		{Key: "standard_cost", Label: "官方产额", Category: "output"},
		{Key: "user_cost", Label: "实扣金额", Category: "output"},
		{Key: "total_tokens", Label: "总 Token", Category: "output"},
		{Key: "cache_hit_rate", Label: "缓存命中率", Category: "output"},
		{Key: "total_requests", Label: "总请求数", Category: "output"},
		{Key: "success_requests", Label: "成功请求数", Category: "output"},
		{Key: "error_total", Label: "总报错数", Category: "output"},
		{Key: "non429_errors", Label: "非429报错数", Category: "output"},
		{Key: "effective_success_rate", Label: "有效成功率", Category: "output"},
		{Key: "total_success_rate", Label: "上游总成功率", Category: "output"},

		{Key: "pro_normal_count", Label: "正常Pro号", Category: "pool"},
		{Key: "pro_degraded_count", Label: "降智Pro号", Category: "pool"},
		{Key: "pro_total_count", Label: "Pro总数", Category: "pool"},
		{Key: "plus_normal_count", Label: "正常Plus号", Category: "pool"},
		{Key: "plus_degraded_count", Label: "降智Plus号", Category: "pool"},
		{Key: "plus_total_count", Label: "Plus总数", Category: "pool"},
		{Key: "paid_active_total", Label: "在役付费总数", Category: "pool"},
		{Key: "plan_breakdown", Label: "套餐分布", Category: "pool"},
		{Key: "normal_count", Label: "正常账号数", Category: "pool"},
		{Key: "normal_rate", Label: "正常率", Category: "pool"},
		{Key: "mild_count", Label: "微降智数", Category: "pool"},
		{Key: "degraded_count", Label: "降智数", Category: "pool"},
		{Key: "new_degraded", Label: "昨日新增降智", Category: "pool"},
		{Key: "recovered", Label: "昨日恢复正常", Category: "pool"},
		{Key: "expired_to_free", Label: "昨日到期转Free", Category: "pool"},

		{Key: "quota_max_unlimited", Label: "不限最大额度", Category: "quota"},
		{Key: "quota_max_limited", Label: "按限制最大额度", Category: "quota"},
		{Key: "quota_remaining_unlimited", Label: "剩余可用(不限)", Category: "quota"},
		{Key: "quota_remaining_limited", Label: "剩余可用(按限制)", Category: "quota"},
		{Key: "quota_summary_line", Label: "7天额度汇总行", Category: "quota"},

		{Key: "expiring_days", Label: "到期提醒天数", Category: "alerts"},
		{Key: "expiring_count", Label: "即将到期数", Category: "alerts"},
		{Key: "expiring_plan_breakdown", Label: "到期套餐构成", Category: "alerts"},
		{Key: "upgrade_days", Label: "升级达标天数", Category: "alerts"},
		{Key: "upgrade_count", Label: "可升级Plus数", Category: "alerts"},
		{Key: "top_errors_block", Label: "Top3报错内容块", Category: "alerts"},
	}
}

// BuildWeComTemplateVars builds the complete placeholder substitution map from yesterday's aggregated data.
func BuildWeComTemplateVars(data *WeComDailyReportData) map[string]string {
	vars := map[string]string{
		"today_date":                "—",
		"today_standard_cost":       "$0.00",
		"today_user_cost":           "$0.00",
		"date":                      "—",
		"standard_cost":             "$0.00",
		"user_cost":                 "$0.00",
		"total_tokens":              "0",
		"cache_hit_rate":            "—",
		"total_requests":            "0",
		"success_requests":          "0",
		"error_total":               "0",
		"non429_errors":             "0",
		"effective_success_rate":    "—",
		"total_success_rate":        "—",
		"paid_active_total":         "0",
		"plan_breakdown":            "暂无",
		"plan_breakdown_parens":     "",
		"normal_count":              "0",
		"normal_rate":               "0.0%",
		"mild_count":                "0",
		"degraded_count":            "0",
		"pro_total_count":           "0",
		"pro_normal_count":          "0",
		"pro_degraded_count":        "0",
		"plus_total_count":          "0",
		"plus_normal_count":         "0",
		"plus_degraded_count":       "0",
		"new_degraded":              "0",
		"recovered":                 "0",
		"expired_to_free":           "0",
		"quota_max_unlimited":       "—",
		"quota_max_limited":         "—",
		"quota_remaining_unlimited": "—",
		"quota_remaining_limited":   "—",
		"quota_summary_line":        "未设置（在「账号检测 → 检测设置 → 批量设置」配置套餐 7 天额度）",
		"expiring_days":             "3",
		"expiring_count":            "0",
		"expiring_plan_breakdown":   "—",
		"expiring_plan_parens":      "",
		"upgrade_days":              "7",
		"upgrade_count":             "0",
		"top_errors_block":          `> <font color="info">昨日无上游报错</font>`,
	}
	if data == nil {
		return vars
	}
	expDays := data.ExpiringDays
	if expDays <= 0 {
		expDays = 3
	}
	upDays := data.UpgradeStreakDays
	if upDays <= 0 {
		upDays = 7
	}
	planText := formatWeComPlanBreakdown(data.PlanCounts)
	planParens := ""
	if planText != "" {
		planParens = fmt.Sprintf("（%s）", planText)
	}
	normalRate := "0.0%"
	if data.PaidActiveTotal > 0 {
		normalRate = fmt.Sprintf("%.1f%%", float64(data.NormalCount)*100.0/float64(data.PaidActiveTotal))
	}
	expPlan := formatWeComPlanBreakdownPlain(data.ExpiringPlanCounts)
	expParens := ""
	if data.ExpiringCount > 0 && expPlan != "" {
		expParens = fmt.Sprintf("（%s）", expPlan)
	}

	todayDate := strings.TrimSpace(data.TodayDate)
	if todayDate == "" {
		todayDate = time.Now().In(timezone.Location()).Format("2006-01-02")
	}
	vars["today_date"] = todayDate
	vars["today_standard_cost"] = formatWeComMoneyComma(data.TodayStandardCost)
	vars["today_user_cost"] = formatWeComMoneyComma(data.TodayUserCost)
	vars["date"] = data.ReportDate
	vars["standard_cost"] = formatWeComMoneyComma(data.StandardCost)
	vars["user_cost"] = formatWeComMoneyComma(data.UserCost)
	vars["total_tokens"] = formatCompactTokensWeCom(data.TotalTokens)
	vars["cache_hit_rate"] = formatWeComPercent(data.CacheHitRate)
	vars["total_requests"] = formatWeComIntComma(data.TotalAttempts)
	vars["success_requests"] = formatWeComIntComma(data.SuccessRequests)
	vars["error_total"] = formatWeComIntComma(data.ErrorTotal)
	vars["non429_errors"] = formatWeComIntComma(data.Non429Errors)
	vars["effective_success_rate"] = formatWeComPercent(data.EffectiveSuccessRate)
	vars["total_success_rate"] = formatWeComPercent(data.TotalSuccessRate)
	vars["paid_active_total"] = fmt.Sprintf("%d", data.PaidActiveTotal)
	if planText != "" {
		vars["plan_breakdown"] = planText
	}
	vars["plan_breakdown_parens"] = planParens
	vars["normal_count"] = fmt.Sprintf("%d", data.NormalCount)
	vars["normal_rate"] = normalRate
	vars["mild_count"] = fmt.Sprintf("%d", data.MildCount)
	vars["degraded_count"] = fmt.Sprintf("%d", data.DegradedCount)
	vars["pro_total_count"] = fmt.Sprintf("%d", data.ProTotalCount)
	vars["pro_normal_count"] = fmt.Sprintf("%d", data.ProNormalCount)
	vars["pro_degraded_count"] = fmt.Sprintf("%d", data.ProDegradedCount)
	vars["plus_total_count"] = fmt.Sprintf("%d", data.PlusTotalCount)
	vars["plus_normal_count"] = fmt.Sprintf("%d", data.PlusNormalCount)
	vars["plus_degraded_count"] = fmt.Sprintf("%d", data.PlusDegradedCount)
	vars["new_degraded"] = fmt.Sprintf("%d", data.YesterdayNewDegraded)
	vars["recovered"] = fmt.Sprintf("%d", data.YesterdayRecovered)
	vars["expired_to_free"] = fmt.Sprintf("%d", data.YesterdayExpiredToFree)
	vars["expiring_days"] = fmt.Sprintf("%d", expDays)
	vars["expiring_count"] = fmt.Sprintf("%d", data.ExpiringCount)
	if expPlan != "" {
		vars["expiring_plan_breakdown"] = expPlan
	}
	vars["expiring_plan_parens"] = expParens
	vars["upgrade_days"] = fmt.Sprintf("%d", upDays)
	vars["upgrade_count"] = fmt.Sprintf("%d", data.UpgradeCount)

	if q := data.PoolQuota; q != nil && q.PricedCount > 0 {
		maxU := formatQuotaMoneyWeCom(q.MaxUnlimited)
		maxL := formatQuotaMoneyWeCom(q.MaxLimited)
		remU := formatQuotaMoneyWeCom(q.RemainingUnlimited)
		remL := formatQuotaMoneyWeCom(q.RemainingLimited)
		vars["quota_max_unlimited"] = maxU
		vars["quota_max_limited"] = maxL
		vars["quota_remaining_unlimited"] = remU
		vars["quota_remaining_limited"] = remL
		if q.UseLimit {
			vars["quota_summary_line"] = fmt.Sprintf(
				"不限最大 **%s** · 按限最大 **%s** · 剩余(不限) **%s** · 剩余(按限) <font color=\"info\">**%s**</font>",
				maxU, maxL, remU, remL,
			)
		} else {
			vars["quota_summary_line"] = fmt.Sprintf(
				"7天最大 **%s** · 剩余可用 <font color=\"info\">**%s**</font>",
				maxU, remL,
			)
		}
	}

	if data.ErrorTotal > 0 {
		reasons := data.TopErrorReasons
		if len(reasons) == 0 {
			reasons = synthesizeFallbackErrorReasons(data)
		}
		if len(reasons) > 3 {
			reasons = reasons[:3]
		}
		var eb strings.Builder
		for i, r := range reasons {
			if i > 0 {
				eb.WriteByte('\n')
			}
			codeLabel := "异常"
			if r.StatusCode > 0 {
				codeLabel = fmt.Sprintf("%d", r.StatusCode)
			}
			share := r.SharePct
			if share <= 0 && data.ErrorTotal > 0 {
				share = float64(r.Count) * 100.0 / float64(data.ErrorTotal)
			}
			fmt.Fprintf(&eb, "> `%s` %s：**%s** 次（%.1f%%）",
				codeLabel,
				r.Summary,
				formatWeComIntComma(r.Count),
				share,
			)
		}
		if eb.Len() > 0 {
			vars["top_errors_block"] = eb.String()
		}
	}
	return vars
}

// RenderWeComTemplate substitutes {{key}} placeholders and safely enforces WeCom's 4096-byte UTF-8 ceiling.
func RenderWeComTemplate(tpl string, vars map[string]string) string {
	out := tpl
	for k, v := range vars {
		out = strings.ReplaceAll(out, "{{"+k+"}}", v)
	}
	out = strings.TrimSpace(out)
	if len(out) > wecomReportMaxBytes {
		runes := []rune(out)
		for len(string(runes)) > wecomReportMaxBytes-16 && len(runes) > 0 {
			runes = runes[:len(runes)-1]
		}
		out = string(runes) + "\n> ...(已截断)"
	}
	return out
}

// BuildWeComDailyReportMarkdownWithMode renders yesterday's report according to the chosen preset or custom template.
func BuildWeComDailyReportMarkdownWithMode(data *WeComDailyReportData, mode, customTemplate string) string {
	if data == nil {
		return ""
	}
	vars := BuildWeComTemplateVars(data)
	presets := WeComTemplatePresets()
	normMode := normalizeWeComReportMode(mode)
	tpl := presets[wecomReportModeExecutive]
	switch normMode {
	case wecomReportModeStandardBrief:
		tpl = presets[wecomReportModeStandardBrief]
	case wecomReportModeOpsDetail:
		tpl = presets[wecomReportModeOpsDetail]
	case wecomReportModeCustom:
		if strings.TrimSpace(customTemplate) != "" {
			tpl = customTemplate
		}
	}
	return RenderWeComTemplate(tpl, vars)
}

// BuildWeComDailyReportMarkdown renders the default concise leadership WeCom Markdown daily summary (zero emails).
func BuildWeComDailyReportMarkdown(data *WeComDailyReportData) string {
	return BuildWeComDailyReportMarkdownWithMode(data, wecomReportModeExecutive, "")
}

func synthesizeFallbackErrorReasons(data *WeComDailyReportData) []WeComDailyReportErrorReason {
	if data == nil || data.ErrorTotal <= 0 {
		return nil
	}
	type bucket struct {
		code int
		desc string
		cnt  int64
	}
	buckets := []bucket{
		{503, "上游服务过载 / 暂不可用", data.Error503},
		{502, "上游 5xx 网关 / 内部错误", data.Error5xx},
		{429, "触发限流 / 额度受限", data.Error429},
		{403, "上游风控 / 访问受限", data.Error403},
		{401, "鉴权失效 / Token 过期", data.Error401},
		{0, "其他上游请求异常", data.ErrorOther},
	}
	sort.Slice(buckets, func(i, j int) bool { return buckets[i].cnt > buckets[j].cnt })
	out := make([]WeComDailyReportErrorReason, 0, 3)
	for _, bk := range buckets {
		if bk.cnt <= 0 {
			continue
		}
		out = append(out, WeComDailyReportErrorReason{
			StatusCode: bk.code,
			Summary:    bk.desc,
			Count:      bk.cnt,
			SharePct:   float64(bk.cnt) * 100.0 / float64(data.ErrorTotal),
		})
		if len(out) >= 3 {
			break
		}
	}
	return out
}

// SendWeComMarkdown posts a Markdown message to a WeCom group bot webhook.
func SendWeComMarkdown(ctx context.Context, webhookURL, markdown string) error {
	if err := ValidateWeComWebhookURL(webhookURL); err != nil {
		return err
	}
	payload := map[string]any{
		"msgtype": "markdown",
		"markdown": map[string]string{
			"content": markdown,
		},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhookURL, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	client := &http.Client{Timeout: 12 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("发送企微 Webhook 失败: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("企微返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var wecomResp struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if json.Unmarshal(body, &wecomResp) == nil && wecomResp.ErrCode != 0 {
		return fmt.Errorf("企微返回错误 (%d): %s", wecomResp.ErrCode, wecomResp.ErrMsg)
	}
	return nil
}

func (s *AccountLifecycleService) loadWeComConfig(ctx context.Context) (WeComDailyReportConfig, error) {
	cfg := defaultWeComDailyReportConfig()
	if s == nil || s.repo == nil {
		return cfg, nil
	}
	raw, err := s.repo.GetSyncState(ctx, wecomReportConfigStateKey)
	if err != nil || strings.TrimSpace(raw) == "" {
		return cfg, nil
	}
	_ = json.Unmarshal([]byte(raw), &cfg)
	if cfg.SendTime == "" {
		cfg.SendTime = "09:00"
	}
	if cfg.ExpiringDays <= 0 {
		cfg.ExpiringDays = 3
	}
	if cfg.UpgradeStreakDays <= 0 {
		cfg.UpgradeStreakDays = 7
	}
	cfg.ReportMode = normalizeWeComReportMode(cfg.ReportMode)
	return cfg, nil
}

func (s *AccountLifecycleService) loadWeComStatus(ctx context.Context) WeComDailyReportStatus {
	var st WeComDailyReportStatus
	if s == nil || s.repo == nil {
		return st
	}
	raw, err := s.repo.GetSyncState(ctx, wecomReportStatusStateKey)
	if err != nil || strings.TrimSpace(raw) == "" {
		return st
	}
	_ = json.Unmarshal([]byte(raw), &st)
	return st
}

func (s *AccountLifecycleService) saveWeComStatus(ctx context.Context, st WeComDailyReportStatus) {
	if s == nil || s.repo == nil {
		return
	}
	if raw, err := json.Marshal(st); err == nil {
		_ = s.repo.SetSyncState(ctx, wecomReportStatusStateKey, string(raw))
	}
}

func yesterdayDateInBizTZ(now time.Time) time.Time {
	loc := timezone.Location()
	local := now.In(loc)
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	return today.AddDate(0, 0, -1)
}

func (s *AccountLifecycleService) loadWeComReportData(ctx context.Context, reportDate time.Time, expiringDays, upgradeStreakDays int) (*WeComDailyReportData, error) {
	data, err := s.repo.GetWeComDailyReportData(ctx, reportDate, expiringDays, upgradeStreakDays)
	if err != nil || data == nil {
		return data, err
	}
	if data.PoolQuota == nil && s.quotaSummaryProvider != nil {
		data.PoolQuota = s.quotaSummaryProvider(ctx)
	}
	return data, nil
}

// GetWeComDailyReportConfig returns masked config, delivery status, and live preview of yesterday's report.
func (s *AccountLifecycleService) GetWeComDailyReportConfig(ctx context.Context) (*WeComDailyReportConfigView, error) {
	if s == nil || s.repo == nil {
		return nil, fmt.Errorf("account lifecycle repository unavailable")
	}
	cfg, err := s.loadWeComConfig(ctx)
	if err != nil {
		return nil, err
	}
	st := s.loadWeComStatus(ctx)
	yDay := yesterdayDateInBizTZ(time.Now())
	preview := ""
	var vars map[string]string
	if data, dErr := s.loadWeComReportData(ctx, yDay, cfg.ExpiringDays, cfg.UpgradeStreakDays); dErr == nil && data != nil {
		vars = BuildWeComTemplateVars(data)
		preview = BuildWeComDailyReportMarkdownWithMode(data, cfg.ReportMode, cfg.CustomTemplate)
	} else {
		vars = BuildWeComTemplateVars(nil)
	}
	return &WeComDailyReportConfigView{
		Enabled:           cfg.Enabled,
		HasWebhook:        cfg.WebhookURL != "",
		MaskedWebhookURL:  MaskWeComWebhookURL(cfg.WebhookURL),
		SendTime:          cfg.SendTime,
		ExpiringDays:      cfg.ExpiringDays,
		UpgradeStreakDays: cfg.UpgradeStreakDays,
		IncludePanorama:   cfg.IncludePanorama,
		ReportMode:        cfg.ReportMode,
		CustomTemplate:    cfg.CustomTemplate,
		Status:            st,
		PreviewMarkdown:   preview,
		PreviewDate:       yDay.Format("2006-01-02"),
		TemplateVars:      vars,
		TemplatePresets:   WeComTemplatePresets(),
		AvailableVars:     WeComAvailableTemplateVars(),
	}, nil
}

// UpdateWeComDailyReportConfig validates and persists the WeCom daily report settings.
func (s *AccountLifecycleService) UpdateWeComDailyReportConfig(ctx context.Context, in *UpdateWeComDailyReportInput) (*WeComDailyReportConfigView, error) {
	if s == nil || s.repo == nil {
		return nil, fmt.Errorf("account lifecycle repository unavailable")
	}
	if in == nil {
		return nil, errors.New("empty config payload")
	}
	cfg, _ := s.loadWeComConfig(ctx)
	prevEnabled := cfg.Enabled
	prevSendTime := cfg.SendTime
	if in.Enabled != nil {
		cfg.Enabled = *in.Enabled
	}
	if in.ClearWebhook {
		cfg.WebhookURL = ""
	} else if in.WebhookURL != nil && strings.TrimSpace(*in.WebhookURL) != "" {
		cfg.WebhookURL = strings.TrimSpace(*in.WebhookURL)
	}
	if in.SendTime != nil {
		cfg.SendTime = strings.TrimSpace(*in.SendTime)
	}
	if in.ExpiringDays != nil {
		cfg.ExpiringDays = *in.ExpiringDays
	}
	if in.UpgradeStreakDays != nil {
		cfg.UpgradeStreakDays = *in.UpgradeStreakDays
	}
	if in.IncludePanorama != nil {
		cfg.IncludePanorama = *in.IncludePanorama
	}
	if in.ReportMode != nil {
		cfg.ReportMode = *in.ReportMode
	}
	if in.CustomTemplate != nil {
		cfg.CustomTemplate = *in.CustomTemplate
	}
	normalized, err := normalizeWeComDailyReportConfig(cfg)
	if err != nil {
		return nil, err
	}
	// Never trigger an immediate scheduled send upon saving/enabling if today's SendTime already passed.
	if normalized.Enabled {
		if !prevEnabled || prevSendTime != normalized.SendTime || normalized.ArmedAt == nil {
			nowUTC := time.Now().UTC()
			normalized.ArmedAt = &nowUTC
		}
	} else {
		normalized.ArmedAt = nil
	}
	raw, err := json.Marshal(normalized)
	if err != nil {
		return nil, err
	}
	if err := s.repo.SetSyncState(ctx, wecomReportConfigStateKey, string(raw)); err != nil {
		return nil, err
	}
	return s.GetWeComDailyReportConfig(ctx)
}

// SendWeComDailyReportNow renders yesterday's report and pushes it immediately (used by manual test button).
func (s *AccountLifecycleService) SendWeComDailyReportNow(ctx context.Context, overrideWebhookURL string, expiringDays, upgradeStreakDays int, includePanorama *bool, overrideMode, overrideCustomTpl string) (string, error) {
	if s == nil || s.repo == nil {
		return "", fmt.Errorf("account lifecycle repository unavailable")
	}
	cfg, _ := s.loadWeComConfig(ctx)
	targetURL := strings.TrimSpace(overrideWebhookURL)
	if targetURL == "" {
		targetURL = cfg.WebhookURL
	}
	if err := ValidateWeComWebhookURL(targetURL); err != nil {
		return "", err
	}
	if expiringDays <= 0 {
		expiringDays = cfg.ExpiringDays
	}
	if upgradeStreakDays <= 0 {
		upgradeStreakDays = cfg.UpgradeStreakDays
	}
	attachImage := cfg.IncludePanorama
	if includePanorama != nil {
		attachImage = *includePanorama
	}
	mode := cfg.ReportMode
	if strings.TrimSpace(overrideMode) != "" {
		mode = normalizeWeComReportMode(overrideMode)
	}
	customTpl := cfg.CustomTemplate
	if mode == wecomReportModeCustom && strings.TrimSpace(overrideCustomTpl) != "" {
		customTpl = overrideCustomTpl
	}
	yDay := yesterdayDateInBizTZ(time.Now())
	data, err := s.loadWeComReportData(ctx, yDay, expiringDays, upgradeStreakDays)
	if err != nil {
		return "", err
	}
	md := BuildWeComDailyReportMarkdownWithMode(data, mode, customTpl)
	if err := SendWeComMarkdown(ctx, targetURL, md); err != nil {
		return md, err
	}
	if attachImage {
		if pngBytes, _, pErr := s.RenderPanoramaImage(ctx, panoramaDefaultDays); pErr == nil && len(pngBytes) > 0 {
			if imgErr := SendWeComImage(ctx, targetURL, pngBytes); imgErr != nil {
				return md, fmt.Errorf("文字日报已发送，但全景图发送失败: %w", imgErr)
			}
		}
	}
	return md, nil
}

func (s *AccountLifecycleService) runWeComReportLoop() {
	defer s.wg.Done()
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-s.ctx.Done():
			return
		case now := <-ticker.C:
			s.maybeSendScheduledWeComReport(now)
		}
	}
}

func shouldFireScheduledWeComReport(cfg WeComDailyReportConfig, st WeComDailyReportStatus, now time.Time) bool {
	if !cfg.Enabled || strings.TrimSpace(cfg.WebhookURL) == "" {
		return false
	}
	parts := strings.Split(strings.TrimSpace(cfg.SendTime), ":")
	if len(parts) != 2 {
		return false
	}
	var hh, mm int
	if _, err := fmt.Sscanf(cfg.SendTime, "%d:%d", &hh, &mm); err != nil {
		return false
	}
	loc := timezone.Location()
	localNow := now.In(loc)
	todayKey := localNow.Format("2006-01-02")
	if st.LastSentDate == todayKey {
		return false
	}
	scheduledAt := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), hh, mm, 0, 0, loc)
	// Must be at or after today's scheduled time, and within a 15-minute window (never blasts hours late).
	if localNow.Before(scheduledAt) || localNow.Sub(scheduledAt) > 15*time.Minute {
		return false
	}
	// If the user armed/updated the schedule at or after today's scheduledAt, do NOT send immediately; wait until tomorrow.
	if cfg.ArmedAt != nil && !cfg.ArmedAt.In(loc).Before(scheduledAt) {
		return false
	}
	return true
}

func (s *AccountLifecycleService) maybeSendScheduledWeComReport(now time.Time) {
	ctx, cancel := context.WithTimeout(s.ctx, 45*time.Second)
	defer cancel()

	cfg, err := s.loadWeComConfig(ctx)
	if err != nil {
		return
	}
	st := s.loadWeComStatus(ctx)
	if !shouldFireScheduledWeComReport(cfg, st, now) {
		return
	}
	loc := timezone.Location()
	todayKey := now.In(loc).Format("2006-01-02")

	// Ensure yesterday's rollup is fresh before building the report.
	_, _ = s.Sync(ctx, false)

	yDay := yesterdayDateInBizTZ(now)
	data, err := s.loadWeComReportData(ctx, yDay, cfg.ExpiringDays, cfg.UpgradeStreakDays)
	if err != nil {
		st.LastError = err.Error()
		s.saveWeComStatus(ctx, st)
		slog.Warn("wecom_daily_report_query_failed", "error", err)
		return
	}
	md := BuildWeComDailyReportMarkdownWithMode(data, cfg.ReportMode, cfg.CustomTemplate)
	if err := SendWeComMarkdown(ctx, cfg.WebhookURL, md); err != nil {
		st.LastError = err.Error()
		s.saveWeComStatus(ctx, st)
		slog.Warn("wecom_daily_report_send_failed", "error", err)
		return
	}
	var imgErrMsg string
	if cfg.IncludePanorama {
		if pngBytes, _, pErr := s.RenderPanoramaImage(ctx, panoramaDefaultDays); pErr == nil && len(pngBytes) > 0 {
			if imgErr := SendWeComImage(ctx, cfg.WebhookURL, pngBytes); imgErr != nil {
				imgErrMsg = imgErr.Error()
				slog.Warn("wecom_daily_report_panorama_send_failed", "error", imgErr)
			}
		}
	}
	sentAt := time.Now().UTC()
	st.LastSentDate = todayKey
	st.LastSentAt = &sentAt
	st.LastError = imgErrMsg
	s.saveWeComStatus(ctx, st)
	slog.Info("wecom_daily_report_sent", "date", data.ReportDate, "paid_active", data.PaidActiveTotal, "with_panorama", cfg.IncludePanorama)
}
