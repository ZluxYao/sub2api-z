package builtinmonitor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// adminAccount is the subset of the official admin account DTO used for moves.
type adminAccount struct {
	ID             int64   `json:"id"`
	Name           string  `json:"name"`
	Status         string  `json:"status"`
	Platform       string  `json:"platform"`
	Type           string  `json:"type"`
	GroupIDs       []int64 `json:"group_ids"`
	Schedulable    *bool   `json:"schedulable"`
	ParentID       int64   `json:"parent_account_id"`
	QuotaDimension string  `json:"quota_dimension"`
	ParentPlanType string  `json:"parent_plan_type"`
	ParentEmail    string  `json:"parent_email"`
	Credentials    struct {
		PlanType string `json:"plan_type"`
		Email    string `json:"email"`
	} `json:"credentials"`
	Extra struct {
		EmailAddress string `json:"email_address"`
		Email        string `json:"email"`
	} `json:"extra"`
}

func (a adminAccount) plan() string {
	for _, v := range []string{a.Credentials.PlanType, a.ParentPlanType} {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
func (a adminAccount) email() string {
	for _, v := range []string{a.Extra.EmailAddress, a.Extra.Email, a.Credentials.Email, a.ParentEmail} {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

type adminError struct {
	status  int
	message string
}

func (e *adminError) Error() string { return e.message }

// The admin API is the host's own loopback API; the key never leaves this machine.
func (s *Service) adminBase() string {
	if s.adminVerifyURL != "" {
		return strings.TrimSuffix(s.adminVerifyURL, "/admin/plugins")
	}
	return "http://127.0.0.1:8080/api/v1"
}

func (s *Service) adminCall(ctx context.Context, key, method, path string, body, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.adminBase()+path, reader)
	if err != nil {
		return err
	}
	key = s.resolveBuiltinAdminCredential(ctx, key)
	if strings.HasPrefix(key, "Bearer ") {
		req.Header.Set("Authorization", key)
		req.Header.Set("X-Admin-UI-Request", "1")
	} else if key != "" {
		req.Header.Set("x-api-key", key)
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := s.adminClient
	if client == nil {
		client = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("redirect refused") }}
	}
	resp, err := client.Do(req)
	if err != nil {
		return &adminError{0, "无法连接本机原版后台"}
	}
	defer resp.Body.Close()
	var envelope struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Reason  string          `json:"reason"`
		Data    json.RawMessage `json:"data"`
	}
	decodeErr := json.NewDecoder(io.LimitReader(resp.Body, 8*1024*1024)).Decode(&envelope)
	switch {
	case resp.StatusCode == 401:
		return &adminError{401, "管理员 Key 无效或已失效"}
	case resp.StatusCode == 403:
		return &adminError{403, "管理员 Key 缺少此操作权限（" + method + " " + strings.SplitN(path, "?", 2)[0] + "）"}
	case resp.StatusCode != 200 || decodeErr != nil || envelope.Code != 0:
		message := strings.TrimSpace(envelope.Message)
		if envelope.Reason == "OPS_DISABLED" || strings.Contains(strings.ToLower(message), "monitoring") {
			message = "官方运维监控未开启，无法读取上游错误记录"
		}
		if message == "" {
			message = fmt.Sprintf("原版后台返回 HTTP %d", resp.StatusCode)
		}
		return &adminError{resp.StatusCode, clip(message, 200)}
	}
	if out != nil && json.Unmarshal(envelope.Data, out) != nil {
		return &adminError{resp.StatusCode, "原版后台返回格式无效"}
	}
	return nil
}

func (s *Service) adminAccount(ctx context.Context, key string, id int64) (adminAccount, error) {
	var a adminAccount
	err := s.adminCall(ctx, key, http.MethodGet, "/admin/accounts/"+strconv.FormatInt(id, 10), nil, &a)
	if err == nil && a.ID != id {
		err = &adminError{0, "原版后台返回的账号不匹配"}
	}
	return a, err
}

// adminPlans reads plan types and emails for the visible OpenAI OAuth accounts.
func (s *Service) adminPlans(ctx context.Context, key string) (map[int64]string, map[int64]string, error) {
	plans, emails := map[int64]string{}, map[int64]string{}
	for page := 1; page <= 20; page++ {
		var data struct {
			Items []adminAccount `json:"items"`
			Pages int            `json:"pages"`
		}
		query := url.Values{"platform": {"openai"}, "type": {"oauth"}, "lite": {"1"}, "sort_by": {"id"}, "sort_order": {"asc"}, "page_size": {"100"}, "page": {strconv.Itoa(page)}}
		if err := s.adminCall(ctx, key, http.MethodGet, "/admin/accounts?"+query.Encode(), nil, &data); err != nil {
			return nil, nil, err
		}
		for _, a := range data.Items {
			plans[a.ID] = a.plan()
			emails[a.ID] = a.email()
		}
		if len(data.Items) == 0 || page >= data.Pages {
			break
		}
	}
	return plans, emails, nil
}

type upstreamRow struct {
	ID         int64     `json:"id"`
	CreatedAt  time.Time `json:"created_at"`
	StatusCode int       `json:"status_code"`
	AccountID  *int64    `json:"account_id"`
	Message    string    `json:"message"`
	Code       string    `json:"code"`
	ErrorCode  string    `json:"error_code"`
	Kind503    string    `json:"-"`
}

// admin503s lists recent provider-side 503 records, including recovered attempts.
func (s *Service) admin503s(ctx context.Context, key string, since, until time.Time) ([]upstreamRow, error) {
	return s.adminUpstreamErrors(ctx, key, "503", since, until)
}

func (s *Service) adminUpstreamErrors(ctx context.Context, key, codes string, since, until time.Time) ([]upstreamRow, error) {
	var out []upstreamRow
	for page := 1; page <= 5; page++ {
		var data struct {
			Items []upstreamRow `json:"items"`
			Pages int           `json:"pages"`
		}
		query := url.Values{"platform": {"openai"}, "status_codes": {codes}, "view": {"all"}, "start_time": {since.UTC().Format(time.RFC3339Nano)},
			"end_time": {until.UTC().Format(time.RFC3339Nano)}, "page": {strconv.Itoa(page)}, "page_size": {"200"}, "sort_by": {"created_at"}, "sort_order": {"desc"}}
		if err := s.adminCall(ctx, key, http.MethodGet, "/admin/ops/upstream-errors?"+query.Encode(), nil, &data); err != nil {
			return nil, err
		}
		for i := range data.Items {
			row := &data.Items[i]
			if row.StatusCode != 503 {
				continue
			}
			code := row.ErrorCode
			if code == "" {
				code = row.Code
			}
			row.Kind503 = classify503(code, row.Message)
		}
		out = append(out, data.Items...)
		if len(data.Items) == 0 || page >= data.Pages {
			break
		}
	}
	return out, nil
}
