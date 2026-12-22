package builtinmonitor

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type adminAuthCtxKey struct{}

func withManualAdminAuth(ctx context.Context, bearer string) context.Context {
	bearer = strings.TrimSpace(bearer)
	if bearer == "" {
		return ctx
	}
	return context.WithValue(ctx, adminAuthCtxKey{}, bearer)
}

func manualAdminAuthFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(adminAuthCtxKey{}).(string)
	return strings.TrimSpace(v)
}

func (s *Service) configuredAdminKey() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.config.Dispatch == nil {
		return ""
	}
	return strings.TrimSpace(s.config.Dispatch.AdminKey)
}

type adminAPIKeyRow struct {
	ID                     int64      `json:"id"`
	Name                   string     `json:"name"`
	Status                 string     `json:"status"`
	Platform               string     `json:"platform"`
	Type                   string     `json:"type"`
	GroupIDs               []int64    `json:"group_ids"`
	Schedulable            *bool      `json:"schedulable"`
	ParentID               int64      `json:"parent_account_id"`
	QuotaDimension         string     `json:"quota_dimension"`
	LastUsedAt             *time.Time `json:"last_used_at"`
	AutoPauseOnExpired     bool       `json:"auto_pause_on_expired"`
	ExpiresAt              *int64     `json:"expires_at"`
	RateLimitResetAt       *time.Time `json:"rate_limit_reset_at"`
	OverloadUntil          *time.Time `json:"overload_until"`
	TempUnschedulableUntil *time.Time `json:"temp_unschedulable_until"`
}

func (r adminAPIKeyRow) toAccount(now time.Time) (Account, bool) {
	if r.ID <= 0 || r.Platform != "openai" || r.Type != "apikey" || r.Status != "active" || r.ParentID > 0 || r.QuotaDimension == "spark" {
		return Account{}, false
	}
	blocked := false
	if r.AutoPauseOnExpired && r.ExpiresAt != nil && *r.ExpiresAt > 0 && time.Unix(*r.ExpiresAt, 0).Before(now) {
		blocked = true
	}
	for _, until := range []*time.Time{r.RateLimitResetAt, r.OverloadUntil, r.TempUnschedulableUntil} {
		if until != nil && until.After(now) {
			blocked = true
		}
	}
	schedFlag := r.Schedulable != nil && *r.Schedulable
	schedulable := schedFlag && !blocked
	var schedPtr *bool
	if r.Schedulable != nil {
		v := *r.Schedulable
		schedPtr = &v
	}
	var lastUsed *time.Time
	if r.LastUsedAt != nil && !r.LastUsedAt.IsZero() {
		t := *r.LastUsedAt
		lastUsed = &t
	}
	return Account{
		ID:              r.ID,
		AccountType:     "apikey",
		Name:            clip(r.Name, 120),
		GroupIDs:        append([]int64(nil), r.GroupIDs...),
		Schedulable:     schedulable,
		ScheduleEnabled: schedPtr,
		manualPauseOnly: r.Schedulable != nil && !*r.Schedulable && !blocked,
		probeAllowed:    !blocked,
		LastUsedAt:      lastUsed,
	}, true
}

// adminAPIKeyAccounts reads active, non-shadow OpenAI API Key accounts from the
// host loopback admin API, excluding any IDs in exclude (e.g. supplier channels).
func (s *Service) adminAPIKeyAccounts(ctx context.Context, key string, exclude map[int64]bool) ([]Account, error) {
	now := time.Now()
	var out []Account
	for page := 1; page <= 20; page++ {
		var data struct {
			Items []adminAPIKeyRow `json:"items"`
			Pages int              `json:"pages"`
		}
		query := url.Values{
			"platform":   {"openai"},
			"type":       {"apikey"},
			"lite":       {"1"},
			"sort_by":    {"id"},
			"sort_order": {"asc"},
			"page_size":  {"100"},
			"page":       {strconv.Itoa(page)},
		}
		if err := s.adminCall(ctx, key, http.MethodGet, "/admin/accounts?"+query.Encode(), nil, &data); err != nil {
			return nil, err
		}
		for _, item := range data.Items {
			if exclude[item.ID] {
				continue
			}
			if acc, ok := item.toAccount(now); ok {
				out = append(out, acc)
			}
		}
		if len(data.Items) == 0 || page >= data.Pages {
			break
		}
	}
	return out, nil
}

// adminLookupAPIKeyAccount reads a single standalone OpenAI API Key account
// using a verified administrator Bearer token (for manual tests when no
// background dispatch admin key is configured).
func (s *Service) adminLookupAPIKeyAccount(ctx context.Context, bearer string, id int64, exclude map[int64]bool) (Account, bool) {
	if id <= 0 || exclude[id] || !strings.HasPrefix(bearer, "Bearer ") {
		return Account{}, false
	}
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, s.adminBase()+"/admin/accounts/"+strconv.FormatInt(id, 10), nil)
	if err != nil {
		return Account{}, false
	}
	req.Header.Set("Authorization", bearer)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Admin-UI-Request", "1")
	client := s.adminClient
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("redirect refused") }}
	}
	resp, err := client.Do(req)
	if err != nil {
		return Account{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Account{}, false
	}
	var envelope struct {
		Code int            `json:"code"`
		Data adminAPIKeyRow `json:"data"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1024*1024)).Decode(&envelope) != nil || envelope.Code != 0 {
		return Account{}, false
	}
	if envelope.Data.ID != id {
		return Account{}, false
	}
	return envelope.Data.toAccount(time.Now())
}

var adminTestHTTPStatusRe = regexp.MustCompile(`(?i)\b(?:API returned|HTTP)\s+([45]\d\d)\b`)

func redactAdminSecrets(text string, secrets []string) string {
	for _, secret := range secrets {
		if secret != "" {
			text = strings.ReplaceAll(text, secret, "***")
		}
	}
	return sanitizeDetail(text)
}

// probeAdminAccountTest executes an OpenAI API Key probe through the host's
// loopback POST /api/v1/admin/accounts/:id/test SSE endpoint so the plugin
// never needs to store or read the raw upstream API key.
func (s *Service) probeAdminAccountTest(ctx context.Context, host interface { /* unused */
}, a Account, c Config, test TestCase, answerLimit int) Result {
	_ = host
	c = c.forTest(test)
	started := time.Now()
	r := Result{At: started.UTC(), Status: "error", Model: c.Model, Reasoning: c.Reasoning, Suite: c.suiteID(test), HistoryKey: historyKey(test)}
	finish := func(message string) Result {
		r.Message = message
		r.DurationMS = time.Since(started).Milliseconds()
		return r
	}

	adminKey := s.resolveBuiltinAdminCredential(ctx, s.configuredAdminKey())
	manualBearer := manualAdminAuthFromContext(ctx)
	if adminKey == "" && !strings.HasPrefix(manualBearer, "Bearer ") {
		return finish("无法获取内置管理员凭据，请稍后重试或在页面手动触发")
	}

	var secrets []string
	if adminKey != "" {
		secrets = append(secrets, adminKey)
	}
	if manualBearer != "" {
		secrets = append(secrets, manualBearer, strings.TrimPrefix(manualBearer, "Bearer "))
	}

	ctx, cancel := context.WithTimeout(ctx, time.Duration(c.TimeoutSeconds)*time.Second)
	defer cancel()

	prompt := test.Prompt
	if test.MatchMode != "connection" {
		prompt = "Answer the user's test question. Follow the requested answer format exactly.\n\n" + test.Prompt
	}
	payload, _ := json.Marshal(map[string]string{
		"model_id": c.Model,
		"prompt":   prompt,
	})
	endpoint := s.adminBase() + "/admin/accounts/" + strconv.FormatInt(a.ID, 10) + "/test"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return finish("测试地址无效")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if adminKey != "" {
		if strings.HasPrefix(adminKey, "Bearer ") {
			req.Header.Set("Authorization", adminKey)
			req.Header.Set("X-Admin-UI-Request", "1")
		} else {
			req.Header.Set("x-api-key", adminKey)
		}
	} else {
		req.Header.Set("Authorization", manualBearer)
		req.Header.Set("X-Admin-UI-Request", "1")
	}

	client := s.adminClient
	if client == nil {
		client = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("redirect refused") }}
	}
	if ctx.Err() != nil {
		return finish("检测已取消或超时，未发起请求")
	}
	use := s.beginProbeUse(a.ID, test)
	defer func() {
		if h := s.hostClient(); h != nil {
			s.saveProbeUse(h, a.ID, use)
		}
	}()

	resp, err := client.Do(req)
	if err != nil {
		r.Detail = clip(redactAdminSecrets(err.Error(), secrets), 300)
		if ctx.Err() == context.DeadlineExceeded {
			r.Status = "timeout"
			return finish("测试超时")
		}
		return finish("无法连接本机原版测试接口")
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		r.HTTPStatus = resp.StatusCode
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1000))
		r.Detail, _, _ = httpDetail(body)
		r.ResponsePreview = probeResponseText(string(body), secrets)
		if resp.StatusCode == 401 || resp.StatusCode == 403 {
			return finish("原版测试接口认证失败，请检查管理员 Key 或登录态")
		}
		if resp.StatusCode == 429 {
			r.Status = "limited"
		}
		return finish(httpMessage(resp.StatusCode))
	}

	// Parse host AccountTestService SSE events ({type: "content"|"test_complete"|"error", ...}).
	var answer strings.Builder
	completed := false
	var streamErr string
	reader := bufio.NewReaderSize(io.LimitReader(resp.Body, 4*1024*1024), 16*1024)
	for {
		line, readErr := reader.ReadString('\n')
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "data:") {
			dataStr := strings.TrimSpace(strings.TrimPrefix(trimmed, "data:"))
			if dataStr != "" && dataStr != "[DONE]" {
				var ev struct {
					Type    string `json:"type"`
					Text    string `json:"text"`
					Success bool   `json:"success"`
					Error   string `json:"error"`
				}
				if json.Unmarshal([]byte(dataStr), &ev) == nil {
					switch ev.Type {
					case "content":
						if ev.Text != "" {
							answer.WriteString(ev.Text)
						}
					case "test_complete":
						if ev.Success {
							completed = true
						} else if ev.Error != "" {
							streamErr = ev.Error
						}
					case "error":
						if ev.Error != "" {
							streamErr = ev.Error
						} else {
							streamErr = "上游返回错误"
						}
					}
				}
			}
		}
		if readErr != nil {
			if readErr == io.EOF {
				break
			}
			if ctx.Err() == context.DeadlineExceeded {
				r.Status = "timeout"
				r.Detail = "读取原版测试流超时"
				return finish("测试超时")
			}
			r.Detail = clip(redactAdminSecrets(readErr.Error(), secrets), 300)
			return finish("读取原版测试响应中断")
		}
		if completed || streamErr != "" {
			break
		}
	}

	if streamErr != "" {
		cleanErr := redactAdminSecrets(streamErr, secrets)
		r.Detail = clip(cleanErr, 300)
		r.ResponsePreview = probeResponseText(cleanErr, secrets)
		if m := adminTestHTTPStatusRe.FindStringSubmatch(cleanErr); len(m) == 2 {
			if code, convErr := strconv.Atoi(m[1]); convErr == nil {
				r.HTTPStatus = code
				if code == 429 {
					r.Status = "limited"
				}
				if code == 503 {
					r.Kind503 = classify503("", cleanErr)
				}
				return finish(httpMessage(code))
			}
		}
		return finish("上游测试失败")
	}

	text := strings.TrimSpace(answer.String())
	if !completed {
		r.Detail = "原版测试流未收到完成事件"
		r.ResponsePreview = probeResponseText(text, secrets)
		return finish("响应不完整或不是有效的答题响应")
	}
	if text == "" {
		r.Detail = "模型返回为空"
		return finish("模型没有返回有效内容")
	}
	if answerLimit <= 0 {
		answerLimit = 400
	}
	r.Answer = clip(text, answerLimit)
	if test.MatchMode == "connection" {
		r.Status = "pass"
		return finish("连接正常")
	}
	if matches(text, test) {
		r.Status = "pass"
		return finish("回答正常")
	}
	r.Status = "wrong"
	return finish("回答不符合预期")
}
