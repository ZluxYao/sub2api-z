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

var wecomSendTimeRegexp = regexp.MustCompile(`^([01][0-9]|2[0-3]):([0-5][0-9])$`)

// WeComDailyReportConfig persists the WeCom webhook and schedule parameters.
type WeComDailyReportConfig struct {
	Enabled           bool   `json:"enabled"`
	WebhookURL        string `json:"webhook_url"`
	SendTime          string `json:"send_time"`           // "HH:MM" in Asia/Shanghai (default "09:00")
	ExpiringDays      int    `json:"expiring_days"`       // default 3
	UpgradeStreakDays int    `json:"upgrade_streak_days"` // default 7
	IncludePanorama   bool   `json:"include_panorama"`    // default true: attach 30-day paid pool panorama PNG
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
	YesterdayNewDegraded  int64
	YesterdayRecovered    int64
	YesterdayExpiredToFree int64

	// Actionable lists
	ExpiringDays      int
	ExpiringCount     int64
	ExpiringTop       []WeComDailyReportAccountBrief
	UpgradeStreakDays int
	UpgradeCount      int64
	UpgradeTop        []WeComDailyReportAccountBrief
	TopErrorAccounts  []WeComDailyReportAccountBrief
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

// BuildWeComDailyReportMarkdown renders a compact, mobile-friendly WeCom Markdown daily summary.
func BuildWeComDailyReportMarkdown(data *WeComDailyReportData) string {
	if data == nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "### Sub2API 昨日运营日报（%s）\n\n", data.ReportDate)

	// 1. Yesterday's production & reliability
	b.WriteString("**一、昨日产出与请求**\n")
	fmt.Fprintf(&b, "> 官方产额：<font color=\"info\">**$%.2f**</font>（实扣 $%.2f）\n", data.StandardCost, data.UserCost)
	fmt.Fprintf(&b, "> 总 Token：**%s** · 缓存命中率：**%s**\n", formatCompactTokensWeCom(data.TotalTokens), formatWeComPercent(data.CacheHitRate))
	fmt.Fprintf(&b, "> 总请求数：**%s**（成功 %s · 报错 <font color=\"warning\">%s</font>，非429报错 %s）\n",
		formatWeComIntComma(data.TotalAttempts),
		formatWeComIntComma(data.SuccessRequests),
		formatWeComIntComma(data.ErrorTotal),
		formatWeComIntComma(data.Non429Errors),
	)
	fmt.Fprintf(&b, "> 有效成功率（不含429）：<font color=\"info\">**%s**</font> · 上游总成功率：**%s**\n\n",
		formatWeComPercent(data.EffectiveSuccessRate),
		formatWeComPercent(data.TotalSuccessRate),
	)

	// 2. Pool & IQ distribution
	b.WriteString("**二、号池与智商分布**\n")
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
	planParts := make([]string, 0, len(planOrder))
	for _, p := range planOrder {
		if cnt := data.PlanCounts[p.key]; cnt > 0 {
			planParts = append(planParts, fmt.Sprintf("%s: **%d**", p.label, cnt))
		}
	}
	if len(planParts) > 0 {
		fmt.Fprintf(&b, "> 在役付费：**%d** 个（%s）\n", data.PaidActiveTotal, strings.Join(planParts, " · "))
	} else {
		fmt.Fprintf(&b, "> 在役付费：**%d** 个\n", data.PaidActiveTotal)
	}
	fmt.Fprintf(&b, "> 智商分布：正常 <font color=\"info\">**%d**</font> · 微降智 <font color=\"warning\">**%d**</font> · 降智 <font color=\"warning\">**%d**</font>\n",
		data.NormalCount, data.MildCount, data.DegradedCount,
	)
	fmt.Fprintf(&b, "> 昨日变化：新增降智 **%d** · 恢复正常 **%d** · 到期转 Free **%d**\n\n",
		data.YesterdayNewDegraded, data.YesterdayRecovered, data.YesterdayExpiredToFree,
	)

	// 3. Major error breakdown
	b.WriteString("**三、主要报错（昨日）**\n")
	if data.ErrorTotal == 0 {
		b.WriteString("> <font color=\"info\">昨日无上游报错</font>\n\n")
	} else {
		errParts := make([]string, 0, 6)
		for _, item := range []struct {
			label string
			cnt   int64
		}{
			{"503", data.Error503},
			{"5xx", data.Error5xx},
			{"429", data.Error429},
			{"403", data.Error403},
			{"401", data.Error401},
			{"其他", data.ErrorOther},
		} {
			if item.cnt > 0 {
				errParts = append(errParts, fmt.Sprintf("`%s`: **%s**", item.label, formatWeComIntComma(item.cnt)))
			}
		}
		if len(errParts) > 0 {
			fmt.Fprintf(&b, "> 分布：%s\n", strings.Join(errParts, " · "))
		}
		if len(data.TopErrorAccounts) > 0 {
			topParts := make([]string, 0, len(data.TopErrorAccounts))
			for _, acct := range data.TopErrorAccounts {
				topParts = append(topParts, fmt.Sprintf("`%s`(%s)", truncateLifecycleText(acct.AccountName, 26), acct.Detail))
			}
			fmt.Fprintf(&b, "> 报错最多：%s\n", strings.Join(topParts, "、"))
		}
		b.WriteString("\n")
	}

	// 4. Expiring & upgrade candidates
	b.WriteString("**四、待关注提醒**\n")
	expDays := data.ExpiringDays
	if expDays <= 0 {
		expDays = 3
	}
	if data.ExpiringCount == 0 {
		fmt.Fprintf(&b, "> 即将到期（%d天内）：**0** 个\n", expDays)
	} else {
		names := make([]string, 0, len(data.ExpiringTop))
		for _, a := range data.ExpiringTop {
			names = append(names, fmt.Sprintf("`%s`(%s)", truncateLifecycleText(a.AccountName, 24), a.Detail))
		}
		suffix := ""
		if len(names) > 0 {
			suffix = "：" + strings.Join(names, "、")
			if data.ExpiringCount > int64(len(names)) {
				suffix += " 等"
			}
		}
		fmt.Fprintf(&b, "> 即将到期（%d天内）：<font color=\"warning\">**%d**</font> 个%s\n", expDays, data.ExpiringCount, suffix)
	}

	upDays := data.UpgradeStreakDays
	if upDays <= 0 {
		upDays = 7
	}
	if data.UpgradeCount == 0 {
		fmt.Fprintf(&b, "> 可升级候选（连续正常≥%d天 Plus）：**0** 个\n", upDays)
	} else {
		names := make([]string, 0, len(data.UpgradeTop))
		for _, a := range data.UpgradeTop {
			names = append(names, fmt.Sprintf("`%s`(%s)", truncateLifecycleText(a.AccountName, 24), a.Detail))
		}
		suffix := ""
		if len(names) > 0 {
			suffix = "：" + strings.Join(names, "、")
			if data.UpgradeCount > int64(len(names)) {
				suffix += " 等"
			}
		}
		fmt.Fprintf(&b, "> 可升级候选（连续正常≥%d天 Plus）：<font color=\"info\">**%d**</font> 个%s\n", upDays, data.UpgradeCount, suffix)
	}

	out := b.String()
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

func (s *AccountLifecycleService) maybeSendScheduledWeComReport(now time.Time) {
	ctx, cancel := context.WithTimeout(s.ctx, 45*time.Second)
	defer cancel()

	cfg, err := s.loadWeComConfig(ctx)
	if err != nil || !cfg.Enabled || cfg.WebhookURL == "" {
		return
	}
	loc := timezone.Location()
	localNow := now.In(loc)
	todayKey := localNow.Format("2006-01-02")
	currentHHMM := localNow.Format("15:04")
	if currentHHMM < cfg.SendTime {
		return
	}
	st := s.loadWeComStatus(ctx)
	if st.LastSentDate == todayKey {
		return
	}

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
