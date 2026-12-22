package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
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
	wecomReportMaxBytes       = 3950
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
	ArmedAt           *time.Time `json:"armed_at,omitempty"`  // UTC time when scheduled sending was armed/updated (prevents immediate blast on save)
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
	Status            WeComDailyReportStatus `json:"status"`
	PreviewMarkdown   string                 `json:"preview_markdown"`
	PreviewDate       string                 `json:"preview_date"`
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
	PaidActiveTotal int64
	PlanCounts      map[string]int64
	NormalCount     int64
	MildCount       int64
	DegradedCount   int64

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

// BuildWeComDailyReportMarkdown renders a concise, leadership-friendly WeCom Markdown daily summary (zero emails).
func BuildWeComDailyReportMarkdown(data *WeComDailyReportData) string {
	if data == nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "### Sub2API 昨日运营日报（%s）\n\n", data.ReportDate)

	// 1. Yesterday's production & reliability (3 crisp lines)
	b.WriteString("**一、产出与稳定性**\n")
	fmt.Fprintf(&b, "> 官方产额：<font color=\"info\">**%s**</font> · 总 Token：**%s** · 缓存命中：**%s**\n",
		formatWeComMoneyComma(data.StandardCost),
		formatCompactTokensWeCom(data.TotalTokens),
		formatWeComPercent(data.CacheHitRate),
	)
	fmt.Fprintf(&b, "> 请求总量：**%s**（成功 %s · 报错 <font color=\"warning\">%s</font>）\n",
		formatWeComIntComma(data.TotalAttempts),
		formatWeComIntComma(data.SuccessRequests),
		formatWeComIntComma(data.ErrorTotal),
	)
	fmt.Fprintf(&b, "> 有效成功率（不含429）：<font color=\"info\">**%s**</font> · 上游总成功率：**%s**\n\n",
		formatWeComPercent(data.EffectiveSuccessRate),
		formatWeComPercent(data.TotalSuccessRate),
	)

	// 2. Pool health & changes (4 crisp lines, zero emails)
	b.WriteString("**二、号池健康与变更**\n")
	if planText := formatWeComPlanBreakdown(data.PlanCounts); planText != "" {
		fmt.Fprintf(&b, "> 在役付费：**%d** 个（%s）\n", data.PaidActiveTotal, planText)
	} else {
		fmt.Fprintf(&b, "> 在役付费：**%d** 个\n", data.PaidActiveTotal)
	}
	normalPctText := ""
	if data.PaidActiveTotal > 0 {
		normalPctText = fmt.Sprintf("（%.1f%%）", float64(data.NormalCount)*100.0/float64(data.PaidActiveTotal))
	}
	fmt.Fprintf(&b, "> 当前智商：正常 <font color=\"info\">**%d**</font>%s · 微降智 **%d** · 降智 <font color=\"warning\">**%d**</font>\n",
		data.NormalCount, normalPctText, data.MildCount, data.DegradedCount,
	)
	fmt.Fprintf(&b, "> 昨日变化：新增降智 **%d** · 恢复正常 **%d** · 到期转 Free **%d**\n",
		data.YesterdayNewDegraded, data.YesterdayRecovered, data.YesterdayExpiredToFree,
	)
	expDays := data.ExpiringDays
	if expDays <= 0 {
		expDays = 3
	}
	upDays := data.UpgradeStreakDays
	if upDays <= 0 {
		upDays = 7
	}
	expDetail := ""
	if data.ExpiringCount > 0 {
		if planSub := formatWeComPlanBreakdownPlain(data.ExpiringPlanCounts); planSub != "" {
			expDetail = fmt.Sprintf("（%s）", planSub)
		}
	}
	expNumFmt := fmt.Sprintf("**%d**", data.ExpiringCount)
	if data.ExpiringCount > 0 {
		expNumFmt = fmt.Sprintf("<font color=\"warning\">**%d**</font>", data.ExpiringCount)
	}
	upNumFmt := fmt.Sprintf("**%d**", data.UpgradeCount)
	if data.UpgradeCount > 0 {
		upNumFmt = fmt.Sprintf("<font color=\"info\">**%d**</font>", data.UpgradeCount)
	}
	fmt.Fprintf(&b, "> 待关注：%d天内到期 %s 个%s · 可升级 Plus（≥%d天正常）%s 个\n\n",
		expDays, expNumFmt, expDetail, upDays, upNumFmt,
	)

	// 3. Major error reasons (Top 3 actual error content, zero account names/emails)
	b.WriteString("**三、主要报错（昨日 Top 3）**\n")
	if data.ErrorTotal == 0 {
		b.WriteString("> <font color=\"info\">昨日无上游报错</font>\n")
	} else {
		reasons := data.TopErrorReasons
		if len(reasons) == 0 {
			reasons = synthesizeFallbackErrorReasons(data)
		}
		if len(reasons) > 3 {
			reasons = reasons[:3]
		}
		for _, r := range reasons {
			codeLabel := "异常"
			if r.StatusCode > 0 {
				codeLabel = fmt.Sprintf("%d", r.StatusCode)
			}
			share := r.SharePct
			if share <= 0 && data.ErrorTotal > 0 {
				share = float64(r.Count) * 100.0 / float64(data.ErrorTotal)
			}
			fmt.Fprintf(&b, "> `%s` %s：**%s** 次（%.1f%%）\n",
				codeLabel,
				r.Summary,
				formatWeComIntComma(r.Count),
				share,
			)
		}
	}

	out := strings.TrimRight(b.String(), "\n")
	// Enforce WeCom 4096-byte UTF-8 ceiling safely.
	if len(out) > wecomReportMaxBytes {
		runes := []rune(out)
		for len(string(runes)) > wecomReportMaxBytes-16 && len(runes) > 0 {
			runes = runes[:len(runes)-1]
		}
		out = string(runes) + "\n> ...(已截断)"
	}
	return out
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
	if data, dErr := s.repo.GetWeComDailyReportData(ctx, yDay, cfg.ExpiringDays, cfg.UpgradeStreakDays); dErr == nil && data != nil {
		preview = BuildWeComDailyReportMarkdown(data)
	}
	return &WeComDailyReportConfigView{
		Enabled:           cfg.Enabled,
		HasWebhook:        cfg.WebhookURL != "",
		MaskedWebhookURL:  MaskWeComWebhookURL(cfg.WebhookURL),
		SendTime:          cfg.SendTime,
		ExpiringDays:      cfg.ExpiringDays,
		UpgradeStreakDays: cfg.UpgradeStreakDays,
		IncludePanorama:   cfg.IncludePanorama,
		Status:            st,
		PreviewMarkdown:   preview,
		PreviewDate:       yDay.Format("2006-01-02"),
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
func (s *AccountLifecycleService) SendWeComDailyReportNow(ctx context.Context, overrideWebhookURL string, expiringDays, upgradeStreakDays int, includePanorama *bool) (string, error) {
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
	yDay := yesterdayDateInBizTZ(time.Now())
	data, err := s.repo.GetWeComDailyReportData(ctx, yDay, expiringDays, upgradeStreakDays)
	if err != nil {
		return "", err
	}
	md := BuildWeComDailyReportMarkdown(data)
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
	data, err := s.repo.GetWeComDailyReportData(ctx, yDay, cfg.ExpiringDays, cfg.UpgradeStreakDays)
	if err != nil {
		st.LastError = err.Error()
		s.saveWeComStatus(ctx, st)
		slog.Warn("wecom_daily_report_query_failed", "error", err)
		return
	}
	md := BuildWeComDailyReportMarkdown(data)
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
