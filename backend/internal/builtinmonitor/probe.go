package builtinmonitor

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
)

func (s *Service) probe(parent context.Context, host pluginv1.HostServiceClient, a Account, c Config, test TestCase) Result {
	return s.probeWithLimit(parent, host, a, c, test, 512)
}

func (s *Service) probeWithLimit(parent context.Context, host pluginv1.HostServiceClient, a Account, c Config, test TestCase, answerLimit int) Result {
	if a.ID > 0 && (a.Supplier == nil || a.Supplier.Standalone) && a.isAPIKey() && !(s.builtinMode && s.builtinOpts.DoNativeAPIKeyProbe != nil) {
		return s.probeAdminAccountTest(parent, host, a, c, test, answerLimit)
	}
	c = c.forTest(test)
	started := time.Now()
	r := Result{At: started.UTC(), Model: c.Model, Reasoning: c.Reasoning, Suite: c.suiteID(test), HistoryKey: historyKey(test), Status: "error"}
	ctx, cancel := context.WithTimeout(parent, time.Duration(c.TimeoutSeconds)*time.Second)
	defer cancel()
	var secrets []string
	finish := func(message string) Result {
		if ctx.Err() == context.Canceled {
			message = "检测已取消"
			r.Status = "error"
			r.Answer = ""
			r.ResponsePreview = ""
			r.Kind503 = ""
			r.Detail = ctx.Err().Error()
		}
		for _, secret := range secrets {
			if secret != "" {
				r.Detail = strings.ReplaceAll(r.Detail, secret, "***")
				r.ResponsePreview = strings.ReplaceAll(r.ResponsePreview, secret, "***")
				if a.ID < 0 {
					r.Answer = strings.ReplaceAll(r.Answer, secret, "***")
				}
			}
		}
		r.Detail = sanitizeDetail(r.Detail)
		r.ResponsePreview = sanitizeDetail(r.ResponsePreview)
		r.Message = message
		r.DurationMS = time.Since(started).Milliseconds()
		return r
	}
	// sub2api-z built-in mode: route OpenAI API Key & OAuth probes directly in-process so probes
	// always send the actual test prompt, instructions, and reasoning effort (instead of /admin/accounts/:id/test's default "hi").
	const probeInstructions = "Answer the user's test question. Follow the requested answer format exactly."
	var resp *http.Response
	if a.ID > 0 && (a.Supplier == nil || a.Supplier.Standalone) && a.isAPIKey() && s.builtinMode && s.builtinOpts.DoNativeAPIKeyProbe != nil {
		if ctx.Err() != nil {
			return finish("检测已取消或超时，未发起请求")
		}
		use := s.beginProbeUse(a.ID, test)
		var err error
		resp, err = s.builtinOpts.DoNativeAPIKeyProbe(ctx, a.ID, c.Model, c.Reasoning, probeInstructions, test.Prompt)
		if errors.Is(err, ErrFallbackAdminAccountTest) {
			cancel()
			return s.probeAdminAccountTest(parent, host, a, c, test, answerLimit)
		}
		defer s.saveProbeUse(host, a.ID, use)
		if err != nil {
			r.Detail = err.Error()
			if ctx.Err() == context.DeadlineExceeded {
				r.Status = "timeout"
				return finish("测试超时")
			}
			if strings.Contains(err.Error(), "凭据不可用") {
				return finish("账号凭据不可用")
			}
			if strings.Contains(err.Error(), "上游地址无效") {
				return finish("测试地址无效")
			}
			return finish("网络或代理连接失败")
		}
		defer resp.Body.Close()
		decodeCompressedResponse(resp)
	} else if a.ID > 0 && a.Supplier == nil && s.builtinMode && s.builtinOpts.DoNativeOAuthProbe != nil {
		if ctx.Err() != nil {
			return finish("检测已取消或超时，未发起请求")
		}
		use := s.beginProbeUse(a.ID, test)
		defer s.saveProbeUse(host, a.ID, use)
		var err error
		resp, err = s.builtinOpts.DoNativeOAuthProbe(ctx, a.ID, c.Model, c.Reasoning, probeInstructions, test.Prompt)
		if err != nil {
			r.Detail = err.Error()
			if ctx.Err() == context.DeadlineExceeded {
				r.Status = "timeout"
				return finish("测试超时")
			}
			if strings.Contains(err.Error(), "凭据不可用") || strings.Contains(err.Error(), "no OAuth access token") {
				return finish("账号凭据不可用")
			}
			return finish("网络或代理连接失败")
		}
		defer resp.Body.Close()
		decodeCompressedResponse(resp)
	} else {
		// Supplier channel accounts are API key accounts the host does not hand
		// out; they are tested with the upstream key against the supplier.
		endpoint, token, model := s.probeURL, "", c.Model
		var headers http.Header
		var client *http.Client
		fpCfg := s.fingerprintConfig()
		resolved := fpCfg.resolveForAccount(a.ID)
		var profile *DeviceProfile
		applyCodexFP := false
		if a.ID < 0 {
			var err error
			token, err = s.siteToken(ctx, host, a.ID)
			if err != nil {
				return finish(err.Error())
			}
			endpoint, client, headers = s.siteURL()+"/responses", siteHTTP, http.Header{}
			secrets = append(secrets, token)
		} else if a.Supplier != nil {
			target, err := s.supplierTarget(ctx, host, a, c.Model)
			if err != nil {
				if target.skip {
					r.Status = "skipped"
				}
				return finish(err.Error())
			}
			endpoint, token, model, client = target.url, target.token, target.model, target.client
			r.Model = model
			secrets = append(secrets, token)
			headers = http.Header{}
		} else {
			identity, err := host.ResolveOutboundIdentity(ctx, &pluginv1.ResolveOutboundIdentityRequest{AccountId: a.ID})
			if err != nil || !identity.GetFound() || identity.AccountId != a.ID || identity.Platform != "openai" || identity.AccountType != "oauth" || identity.Token == "" {
				return finish("账号凭据不可用")
			}
			token = identity.Token
			secrets = append(secrets, identity.Token)
			for name, values := range identity.Headers {
				if strings.EqualFold(name, "Authorization") || strings.EqualFold(name, "Cookie") || strings.EqualFold(name, "Proxy-Authorization") {
					secrets = append(secrets, values.GetValues()...)
				}
			}
			if proxy, e := url.Parse(identity.ProxyUrl); e == nil && proxy.User != nil {
				secrets = append(secrets, proxy.User.String(), proxy.User.Username())
				if password, ok := proxy.User.Password(); ok {
					secrets = append(secrets, password)
				}
			}
			headers = fromHeaders(identity.Headers)
			if resolved.Active {
				applyCodexFP = true
				profile = s.fingerprints.getOrCreateForPlatform(ctx, host, a.ID, resolved.Platform)
				client, err = s.pool.accountClient(a.ID, identity.ProxyUrl, resolved.Config.TLSProfile)
			} else {
				client, err = s.pool.client(identity.ProxyUrl)
			}
			if err != nil {
				return finish("账号代理配置无效")
			}
		}
		bodyObj := map[string]any{
			"model": model, "stream": true, "store": false,
			"instructions": probeInstructions,
			"reasoning":    map[string]string{"effort": c.Reasoning},
			"input":        []any{map[string]any{"role": "user", "content": []any{map[string]string{"type": "input_text", "text": test.Prompt}}}},
		}
		var probeSessionID, probeReqID string
		if applyCodexFP {
			probeSessionID = randomUUIDv7()
			probeReqID = probeSessionID
			bodyObj["prompt_cache_key"] = probeSessionID
		}
		payload, _ := json.Marshal(bodyObj)
		probeClientFeaturesApplied := false
		if applyCodexFP && resolved.Config.ClientFeatures {
			_, orig, _ := resolved.Config.resolveIdentity(profile, headers)
			payload, _, _, _, probeClientFeaturesApplied = alignCodexRequestBody(payload, resolved.Config, profile, orig, probeSessionID, probeReqID, false)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
		if err != nil {
			return finish("测试地址无效")
		}
		if applyCodexFP {
			req.Header = http.Header{}
			applyCodexFingerprintHeaders(req.Header, headers, endpoint, resolved.Config, profile, codexHeaderHints{
				Model:          model,
				SessionID:      probeSessionID,
				RequestID:      probeReqID,
				WindowID:       probeSessionID + ":0",
				ForceResponses: true,
				Template:       resolved.Template,
			})
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "text/event-stream")
		} else {
			req.Header = headers
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "text/event-stream")
			req.Header.Set("OpenAI-Beta", "responses=experimental")
		}
		if a.ID > 0 && a.Supplier == nil && s.fpCapture.isOutboundArmed(a.ID) {
			tplName, tlsMode, installID := "", "off", ""
			if applyCodexFP {
				tlsMode = resolved.Config.TLSProfile
			}
			if resolved.Template != nil {
				tplName = resolved.Template.Name
			}
			if profile != nil {
				installID = profile.InstallationID
			}
			s.fpCapture.recordOutbound(OutboundFingerprintCapture{
				Source:                "probe",
				Endpoint:              sanitizeEndpointForCapture(endpoint),
				AccountID:             a.ID,
				FingerprintActive:     applyCodexFP,
				RuleSource:            resolved.Source,
				Platform:              resolved.Platform,
				TemplateName:          tplName,
				TLSProfile:            tlsMode,
				ClientFeaturesApplied: probeClientFeaturesApplied,
				UserAgent:             req.Header.Get("User-Agent"),
				Originator:            req.Header.Get("Originator"),
				Version:               req.Header.Get("Version"),
				InstallationID:        installID,
				Headers:               sanitizeCapturedHeaders(req.Header),
			})
		}
		if ctx.Err() != nil {
			return finish("检测已取消或超时，未发起请求")
		}
		use := s.beginProbeUse(a.ID, test)
		defer s.saveProbeUse(host, a.ID, use)
		resp, err = client.Do(req)
		if err != nil {
			r.Detail = err.Error()
			if ctx.Err() == context.DeadlineExceeded {
				r.Status = "timeout"
				return finish("测试超时")
			}
			return finish("网络或代理连接失败")
		}
		defer resp.Body.Close()
		if applyCodexFP {
			decodeCompressedResponse(resp)
		}
	}
	if resp.StatusCode != http.StatusOK {
		r.HTTPStatus = resp.StatusCode
		if resp.StatusCode == 429 {
			r.Status = "limited"
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1000))
		var code, message string
		r.Detail, code, message = httpDetail(body)
		r.ResponsePreview = probeResponseText(string(body), secrets)
		if resp.StatusCode == 503 {
			r.Kind503 = classify503(code, message)
		}
		return finish(httpMessage(resp.StatusCode))
	}
	answer, answerErr := readAnswer(resp.Body)
	if answerErr != nil {
		r.Detail = answerErr.Detail
		r.ResponsePreview = answerErr.preview(secrets)
		if ctx.Err() == context.DeadlineExceeded {
			r.Status = "timeout"
			return finish("测试超时")
		}
		r.HTTPStatus = answerErr.HTTPStatus
		if answerErr.Kind503 != "" {
			r.Kind503 = answerErr.Kind503
			return finish(httpMessage(503))
		}
		if r.HTTPStatus != 0 {
			if r.HTTPStatus == 429 {
				r.Status = "limited"
			}
			return finish(httpMessage(r.HTTPStatus))
		}
		return finish("响应不完整或不是有效的答题响应")
	}
	r.Answer = clip(answer, answerLimit)
	r.Status = "wrong"
	if test.MatchMode == "connection" || matches(answer, test) {
		r.Status = "pass"
	}
	return finish("")
}

// Some upstream failures encode an HTTP status as a number in response.status.
type responseStatus string

func (s *responseStatus) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err == nil {
		*s = responseStatus(value)
		return nil
	}
	var number json.Number
	if err := json.Unmarshal(data, &number); err != nil {
		return err
	}
	*s = responseStatus(number.String())
	return nil
}

type responseOutput struct {
	Type              string         `json:"type"`
	Status            responseStatus `json:"status"`
	Error             upstreamError  `json:"error"`
	IncompleteDetails struct {
		Reason string `json:"reason"`
	} `json:"incomplete_details"`
	Output []struct {
		Type    string `json:"type"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	} `json:"output"`
}

// Only a completed Responses event is gradeable. Partial text, reasoning tokens,
// error events and abrupt EOF must never be counted as wrong or passing answers.
func readAnswer(body io.Reader) (result string, failure *answerError) {
	scanner := bufio.NewScanner(io.LimitReader(body, 16*1024*1024))
	scanner.Buffer(make([]byte, 4096), 2*1024*1024)
	var data []string
	var answer, plain strings.Builder
	var lastEvent string
	events, lastType := 0, "none"
	// Keep ungraded output separate. Never turn an incomplete stream into an answer.
	defer func() {
		if failure == nil {
			return
		}
		failure.partial = answer.String()
		switch {
		case len(data) > 0:
			failure.raw = strings.Join(data, "\n")
		case events == 0:
			failure.raw = plain.String()
		default:
			failure.raw = lastEvent
		}
	}()
	streamError := func(kind, reason string) *answerError {
		return &answerError{Kind: kind, Detail: fmt.Sprintf("%s; events=%d; last_type=%s; delta_length=%d", reason, events, lastType, answer.Len())}
	}
	process := func() (string, bool, *answerError) {
		if len(data) == 0 {
			return "", false, nil
		}
		raw := strings.Join(data, "\n")
		data = nil
		events++
		if raw == "[DONE]" {
			lastType = "[DONE]"
			return "", false, nil
		}
		lastEvent = raw
		var event struct {
			Type     string         `json:"type"`
			Delta    string         `json:"delta"`
			Response responseOutput `json:"response"`
			Error    upstreamError  `json:"error"`
			Code     string         `json:"code"`
			Message  string         `json:"message"`
		}
		if json.Unmarshal([]byte(raw), &event) != nil {
			return "", false, &answerError{Kind: "invalid_event", Detail: "invalid event: " + clip(sanitizeDetail(raw), 300)}
		}
		lastType = event.Type
		switch event.Type {
		case "response.output_text.delta":
			lastEvent = "" // The joined text is more useful than its final token.
			answer.WriteString(event.Delta)
			if answer.Len() > 1024*1024 {
				return "", false, streamError("answer_too_large", "answer too large")
			}
		case "response.completed":
			if event.Response.Status != "" && event.Response.Status != "completed" {
				return "", false, incompleteError(event.Type, event.Response)
			}
			var final strings.Builder
			for _, output := range event.Response.Output {
				if output.Type == "message" {
					for _, part := range output.Content {
						if part.Type == "output_text" {
							final.WriteString(part.Text)
						}
					}
				}
			}
			text := final.String()
			if text == "" {
				text = answer.String()
			}
			if strings.TrimSpace(text) == "" {
				return "", false, &answerError{Kind: "empty_answer", Detail: "completed 但没有输出文本; output types: " + outputTypes(event.Response)}
			}
			return text, true, nil
		case "response.failed":
			return "", false, streamFailure("response_failed", event.Type, event.Response.Error, raw)
		case "response.incomplete":
			return "", false, incompleteError(event.Type, event.Response)
		case "error":
			if event.Error.Code == "" {
				event.Error.Code = event.Code
			}
			if event.Error.Message == "" {
				event.Error.Message = event.Message
			}
			return "", false, streamFailure("error", event.Type, event.Error, raw)
		}
		return "", false, nil
	}
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			if text, done, err := process(); done || err != nil {
				return text, err
			}
			continue
		}
		if strings.HasPrefix(line, "data:") {
			data = append(data, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		} else if events == 0 && len(data) == 0 && plain.Len() < maxProbePreviewBytes {
			// A proxy may send plain text, JSON or an HTML error page under HTTP 200.
			plain.WriteString(line[:min(len(line), maxProbePreviewBytes-plain.Len())])
			plain.WriteByte('\n')
		}
	}
	if scanner.Err() != nil {
		return "", streamError("stream_error", "scanner error: "+scanner.Err().Error())
	}
	if text, done, err := process(); done || err != nil {
		return text, err
	}
	return "", streamError("unexpected_eof", "stream ended before completion (EOF)")
}

// answerError keeps upstream diagnostics separate from the stable scheduling messages.
type answerError struct {
	HTTPStatus   int
	Kind         string
	Detail       string
	Kind503      string
	raw, partial string
}

func (e *answerError) Error() string { return e.Detail }

type upstreamError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func errorDetail(kind string, e upstreamError) string {
	parts := []string{}
	if e.Code != "" {
		parts = append(parts, e.Code)
	}
	if e.Message != "" {
		parts = append(parts, e.Message)
	}
	if len(parts) == 0 {
		return kind
	}
	return kind + ": " + strings.Join(parts, " - ")
}
func incompleteError(kind string, r responseOutput) *answerError {
	return &answerError{Kind: "incomplete_response", Detail: fmt.Sprintf("%s: status=%s; reason=%s", kind, r.Status, r.IncompleteDetails.Reason)}
}
func outputTypes(r responseOutput) string {
	types, seen := []string{}, map[string]bool{}
	for _, out := range r.Output {
		if !seen[out.Type] {
			types = append(types, out.Type)
			seen[out.Type] = true
		}
	}
	if len(types) == 0 {
		return "none"
	}
	return strings.Join(types, ", ")
}
func httpDetail(body []byte) (detail, code, message string) {
	var v struct {
		Error   upstreamError   `json:"error"`
		Code    string          `json:"code"`
		Message string          `json:"message"`
		Detail  json.RawMessage `json:"detail"`
	}
	if json.Unmarshal(body, &v) == nil {
		if v.Error.Code == "" {
			v.Error.Code = v.Code
		}
		if v.Error.Message == "" {
			v.Error.Message = v.Message
		}
		parts := []string{}
		if v.Error.Message != "" {
			parts = append(parts, v.Error.Message)
		}
		if v.Error.Code != "" {
			parts = append(parts, v.Error.Code)
		}
		if len(v.Detail) > 0 && string(v.Detail) != "null" {
			var detail string
			if json.Unmarshal(v.Detail, &detail) != nil {
				detail = string(v.Detail)
			}
			parts = append(parts, detail)
		}
		if len(parts) > 0 {
			return strings.Join(parts, " - "), v.Error.Code, v.Error.Message
		}
	}
	return strings.ToValidUTF8(string(body), "�"), "", strings.ToValidUTF8(string(body), "�")
}

var detailSecrets = []*regexp.Regexp{
	// Header/JSON credential values, including truncated or escaped values.
	regexp.MustCompile(`(?im)(?:authorization|proxy-authorization|cookie|set-cookie)["']?\s*[:=]\s*[^\r\n]+`),
	regexp.MustCompile(`(?i)["']?(?:access_token|refresh_token|api[_-]?key|token|password)["']?\s*[:=]\s*(?:"[^"\r\n]*(?:"|$)|'[^'\r\n]*(?:'|$)|[^\s,;&}]+)`),
	regexp.MustCompile(`(?i)bearer\s+[^\s"'<> ,;]+`),
	regexp.MustCompile(`sk-[A-Za-z0-9_-]+`),
	regexp.MustCompile(`[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}(?:\.[A-Za-z0-9_-]*)?`),
	regexp.MustCompile(`[^\s/:@"'<>]+:[^\s/@"'<>]*@`),
}

// Keywords each pattern needs; a pattern is skipped when its keyword is absent
// (lowercased text), so large request bodies are not scanned six times.
var detailHints = [][]string{{"authorization", "cookie"}, {"token", "password", "api_key", "api-key", "apikey"}, {"bearer"}, {"sk-"}, nil, {"@"}}

func sanitizeDetail(detail string, limits ...int) string {
	lower := strings.ToLower(detail)
	for i, pattern := range detailSecrets {
		if i == 4 {
			detail = maskDotted(detail) // same result as the regex, much faster
			continue
		}
		hit := false
		for _, h := range detailHints[i] {
			if strings.Contains(lower, h) {
				hit = true
				break
			}
		}
		if hit {
			detail = pattern.ReplaceAllString(detail, "***")
		}
	}
	// clip includes an ellipsis; reserve one character for a strict 2000 limit.
	if len(limits) > 0 && limits[0] < 0 {
		return detail
	}
	if len([]rune(detail)) > 2000 {
		return clip(detail, 1999)
	}
	return detail
}

func isTokenByte(b byte) bool {
	return b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '_' || b == '-'
}

// maskDotted replaces JWT-like values: [A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}(\.[A-Za-z0-9_-]*)?
// with the same leftmost-greedy matches as detailSecrets[4].
func maskDotted(s string) string {
	if !strings.Contains(s, ".") {
		return s
	}
	var b strings.Builder
	last, i := 0, 0
	run := func(k int) int {
		for k < len(s) && isTokenByte(s[k]) {
			k++
		}
		return k
	}
	for i < len(s) {
		if !isTokenByte(s[i]) {
			i++
			continue
		}
		j := run(i)
		if j-i >= 10 && j < len(s) && s[j] == '.' {
			k := run(j + 1)
			if k-j-1 >= 10 {
				end := k
				if end < len(s) && s[end] == '.' {
					end = run(end + 1)
				}
				b.WriteString(s[last:i])
				b.WriteString("***")
				last, i = end, end
				continue
			}
			i = j + 1 // a match may still start in the second run
			continue
		}
		i = j
	}
	if last == 0 {
		return s
	}
	b.WriteString(s[last:])
	return b.String()
}
