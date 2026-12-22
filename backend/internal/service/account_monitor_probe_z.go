package service

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
)

// sub2api-z: 原生账号智商测题执行器。
// OpenAI OAuth 账号复用 sub2api-z 原生 codexwire + Linux Codex CLI 指纹通道，
// OpenAI API Key 账号直接读取后端凭据/代理与映射，支持 Responses 与 Chat Completions，零凭据泄露。

const monitorPreviewMaxRunes = 1600

type monitorProbeOutcome struct {
	AnswerText      string
	HTTPStatus      int
	DurationMs      int
	Error           string
	ResponsePreview string
}

type MonitorProbeRunner interface {
	ProbePrompt(ctx context.Context, account *Account, modelID, reasoningEffort, prompt string, timeout time.Duration) monitorProbeOutcome
}

type nativeAccountMonitorProbeRunner struct {
	accountRepo         AccountRepository
	httpUpstream        HTTPUpstream
	openAIGateway       *OpenAIGatewayService
	openAITokenProvider *OpenAITokenProvider
}

func newNativeAccountMonitorProbeRunner(
	accountRepo AccountRepository,
	httpUpstream HTTPUpstream,
	openAIGateway *OpenAIGatewayService,
	openAITokenProvider *OpenAITokenProvider,
) MonitorProbeRunner {
	return &nativeAccountMonitorProbeRunner{
		accountRepo:         accountRepo,
		httpUpstream:        httpUpstream,
		openAIGateway:       openAIGateway,
		openAITokenProvider: openAITokenProvider,
	}
}

func (r *nativeAccountMonitorProbeRunner) ProbePrompt(
	ctx context.Context,
	account *Account,
	modelID, reasoningEffort, prompt string,
	timeout time.Duration,
) monitorProbeOutcome {
	started := time.Now()
	if account == nil {
		return monitorProbeOutcome{Error: "account is nil"}
	}
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	testModelID := strings.TrimSpace(modelID)
	if testModelID == "" {
		testModelID = openai.DefaultTestModel
	}
	testModelID = account.GetMappedModel(testModelID)

	var (
		authToken   string
		apiURL      string
		isOAuth     bool
		useChatComp bool
	)

	if account.IsOAuth() {
		isOAuth = true
		if r.openAITokenProvider != nil {
			if tok, err := r.openAITokenProvider.GetAccessToken(probeCtx, account); err == nil && strings.TrimSpace(tok) != "" {
				authToken = strings.TrimSpace(tok)
			}
		}
		if authToken == "" {
			authToken = strings.TrimSpace(account.GetOpenAIAccessToken())
		}
		if authToken == "" {
			return monitorProbeOutcome{DurationMs: int(time.Since(started).Milliseconds()), Error: "no OAuth access token available"}
		}
		apiURL = chatgptCodexAPIURL
	} else if account.Type == AccountTypeAPIKey {
		authToken = strings.TrimSpace(account.GetOpenAIProtocolAPIKey())
		if authToken == "" {
			return monitorProbeOutcome{DurationMs: int(time.Since(started).Milliseconds()), Error: "no API key available"}
		}
		baseURL := strings.TrimSpace(account.GetOpenAIBaseURL())
		if baseURL == "" {
			baseURL = "https://api.openai.com"
		}
		baseURL = strings.TrimRight(baseURL, "/")
		if !openai_compat.ShouldUseResponsesAPI(account.Extra) {
			useChatComp = true
			if strings.HasSuffix(baseURL, "/v1") {
				apiURL = baseURL + "/chat/completions"
			} else {
				apiURL = baseURL + "/v1/chat/completions"
			}
		} else {
			apiURL = buildOpenAIResponsesURLForPlatform(account.Platform, baseURL)
		}
	} else {
		return monitorProbeOutcome{DurationMs: int(time.Since(started).Milliseconds()), Error: fmt.Sprintf("unsupported account type: %s", account.Type)}
	}

	upstreamModel := testModelID
	if isOAuth {
		upstreamModel = normalizeOpenAIModelForUpstream(account, testModelID)
	}

	var payload map[string]any
	if useChatComp {
		payload = map[string]any{
			"model": upstreamModel,
			"messages": []map[string]any{
				{"role": "user", "content": prompt},
			},
			"stream": true,
		}
	} else {
		payload = map[string]any{
			"model": upstreamModel,
			"input": []map[string]any{
				{
					"role": "user",
					"content": []map[string]any{
						{"type": "input_text", "text": prompt},
					},
				},
			},
			"stream": true,
		}
		if isOAuth {
			payload["store"] = false
			payload["instructions"] = openai.DefaultInstructions
		} else if !isOfficialOpenAIModelsBaseURL(apiURL) {
			payload["instructions"] = openai.DefaultInstructions
		}
		if effort := strings.TrimSpace(reasoningEffort); effort != "" {
			payload["reasoning"] = map[string]any{"effort": effort}
		}
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return monitorProbeOutcome{DurationMs: int(time.Since(started).Milliseconds()), Error: "marshal probe payload: " + err.Error()}
	}

	req, err := http.NewRequestWithContext(probeCtx, http.MethodPost, apiURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return monitorProbeOutcome{DurationMs: int(time.Since(started).Milliseconds()), Error: "create request: " + err.Error()}
	}
	req.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(bodyBytes)), nil
	}
	req = req.WithContext(WithHTTPUpstreamProfile(req.Context(), HTTPUpstreamProfileOpenAI))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+authToken)

	if isOAuth {
		req.Host = "chatgpt.com"
		req.Header.Set("accept", "text/event-stream")
		req.Header.Set("OpenAI-Beta", "responses=experimental")
		canonical := resolveCodexOutboundIdentity("")
		req.Header.Set("Originator", canonical.originator)
		if customUA := strings.TrimSpace(account.GetOpenAIUserAgent()); customUA != "" {
			req.Header.Set("User-Agent", customUA)
		} else {
			req.Header.Set("User-Agent", canonical.userAgent)
		}
		setOpenAIChatGPTAccountHeaders(req.Header, account)
		enforceCodexIdentityHeadersWithUA(req.Header, account.GetOpenAIUserAgent())
	} else if !isOfficialOpenAIModelsBaseURL(apiURL) {
		applyOpenAICodexProbeHeaders(req.Header)
	}
	account.ApplyHeaderOverrides(req.Context(), req.Header)

	proxyURL := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxyURL = account.Proxy.URL()
	}

	var resp *http.Response
	if isOAuth && r.openAIGateway != nil {
		resp, err = r.openAIGateway.doOpenAIHTTPTransport(req, proxyURL, account, account)
	} else if r.httpUpstream != nil {
		resp, err = r.httpUpstream.Do(req, proxyURL, account.ID, account.Concurrency)
	} else {
		return monitorProbeOutcome{DurationMs: int(time.Since(started).Milliseconds()), Error: "HTTP upstream unavailable"}
	}
	if err != nil {
		return monitorProbeOutcome{
			DurationMs: int(time.Since(started).Milliseconds()),
			Error:      "request failed: " + err.Error(),
		}
	}
	defer func() { _ = resp.Body.Close() }()

	// Update passive OpenAI Codex quota snapshot headers on OAuth responses.
	if isOAuth && r.accountRepo != nil {
		if updates, uErr := extractOpenAICodexProbeUpdates(resp); uErr == nil && len(updates) > 0 {
			_ = r.accountRepo.UpdateExtra(probeCtx, account.ID, updates)
		}
	}

	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		preview := sanitizeMonitorPreview(string(raw))
		return monitorProbeOutcome{
			HTTPStatus:      resp.StatusCode,
			DurationMs:      int(time.Since(started).Milliseconds()),
			Error:           fmt.Sprintf("HTTP %d", resp.StatusCode),
			ResponsePreview: preview,
		}
	}

	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "text/event-stream") {
		text, streamStatus, streamErr, preview := readMonitorSSEStream(resp.Body)
		st := resp.StatusCode
		if streamStatus > 0 {
			st = streamStatus
		}
		return monitorProbeOutcome{
			AnswerText:      strings.TrimSpace(text),
			HTTPStatus:      st,
			DurationMs:      int(time.Since(started).Milliseconds()),
			Error:           streamErr,
			ResponsePreview: preview,
		}
	}

	// Non-streaming JSON / plain text fallback.
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 128<<10))
	if readErr != nil {
		return monitorProbeOutcome{
			HTTPStatus: resp.StatusCode,
			DurationMs: int(time.Since(started).Milliseconds()),
			Error:      "read response: " + readErr.Error(),
		}
	}
	text, parseErr := extractMonitorJSONAnswer(raw)
	if parseErr != "" {
		return monitorProbeOutcome{
			HTTPStatus:      resp.StatusCode,
			DurationMs:      int(time.Since(started).Milliseconds()),
			Error:           parseErr,
			ResponsePreview: sanitizeMonitorPreview(string(raw)),
		}
	}
	return monitorProbeOutcome{
		AnswerText: strings.TrimSpace(text),
		HTTPStatus: resp.StatusCode,
		DurationMs: int(time.Since(started).Milliseconds()),
	}
}

func readMonitorSSEStream(body io.Reader) (answerText string, errStatus int, errMsg string, preview string) {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64*1024), 2*1024*1024)

	var textBuf strings.Builder
	var lastEvent string
	var completedText string

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		lastEvent = data

		var ev map[string]any
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			continue
		}
		evType, _ := ev["type"].(string)

		switch evType {
		case "response.output_text.delta":
			if delta, ok := ev["delta"].(string); ok {
				textBuf.WriteString(delta)
			}
		case "response.output_text.done":
			if txt, ok := ev["text"].(string); ok && txt != "" && textBuf.Len() == 0 {
				textBuf.WriteString(txt)
			}
		case "response.completed":
			if respObj, ok := ev["response"].(map[string]any); ok {
				if extracted := extractResponsesOutputText(respObj); extracted != "" {
					completedText = extracted
				}
			}
		case "response.failed", "error":
			statusCode, msg := extractMonitorStreamError(ev)
			return textBuf.String(), statusCode, msg, sanitizeMonitorPreview(data)
		default:
			// Chat Completions streaming delta support (choices[0].delta.content).
			if choices, ok := ev["choices"].([]any); ok && len(choices) > 0 {
				if first, ok := choices[0].(map[string]any); ok {
					if delta, ok := first["delta"].(map[string]any); ok {
						if content, ok := delta["content"].(string); ok {
							textBuf.WriteString(content)
						}
					}
				}
			}
			// Error object without type field.
			if errObj, ok := ev["error"].(map[string]any); ok && len(errObj) > 0 {
				statusCode, msg := extractMonitorStreamError(ev)
				return textBuf.String(), statusCode, msg, sanitizeMonitorPreview(data)
			}
		}
	}

	if err := scanner.Err(); err != nil {
		return textBuf.String(), 0, "stream read error: " + err.Error(), sanitizeMonitorPreview(lastEvent)
	}

	finalText := strings.TrimSpace(textBuf.String())
	if finalText == "" {
		finalText = strings.TrimSpace(completedText)
	}
	if finalText == "" {
		return "", 0, "empty model response", sanitizeMonitorPreview(lastEvent)
	}
	return finalText, 0, "", ""
}

func extractMonitorJSONAnswer(raw []byte) (string, string) {
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return strings.TrimSpace(string(raw)), ""
	}
	if _, hasErr := obj["error"]; hasErr {
		_, msg := extractMonitorStreamError(obj)
		return "", msg
	}
	if txt := extractResponsesOutputText(obj); txt != "" {
		return txt, ""
	}
	if choices, ok := obj["choices"].([]any); ok && len(choices) > 0 {
		if first, ok := choices[0].(map[string]any); ok {
			if msg, ok := first["message"].(map[string]any); ok {
				if content, ok := msg["content"].(string); ok && strings.TrimSpace(content) != "" {
					return strings.TrimSpace(content), ""
				}
			}
		}
	}
	return "", "empty model response"
}

func extractResponsesOutputText(obj map[string]any) string {
	if s, ok := obj["output_text"].(string); ok && strings.TrimSpace(s) != "" {
		return strings.TrimSpace(s)
	}
	output, ok := obj["output"].([]any)
	if !ok {
		return ""
	}
	var sb strings.Builder
	for _, item := range output {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		contentList, ok := m["content"].([]any)
		if !ok {
			continue
		}
		for _, c := range contentList {
			cm, ok := c.(map[string]any)
			if !ok {
				continue
			}
			if txt, ok := cm["text"].(string); ok {
				sb.WriteString(txt)
			}
		}
	}
	return strings.TrimSpace(sb.String())
}

func extractMonitorStreamError(ev map[string]any) (int, string) {
	code := 0
	msg := "upstream error"
	checkMap := func(m map[string]any) {
		if m == nil {
			return
		}
		if s, ok := m["message"].(string); ok && strings.TrimSpace(s) != "" {
			msg = strings.TrimSpace(s)
		}
		if v, ok := m["status"].(float64); ok && int(v) >= 400 {
			code = int(v)
		}
		if v, ok := m["status_code"].(float64); ok && int(v) >= 400 {
			code = int(v)
		}
		if v, ok := m["code"].(float64); ok && int(v) >= 400 && int(v) < 600 {
			code = int(v)
		}
		if s, ok := m["code"].(string); ok {
			switch strings.TrimSpace(s) {
			case "503", "service_unavailable", "server_overloaded":
				if code == 0 {
					code = 503
				}
			case "429", "rate_limit_exceeded":
				if code == 0 {
					code = 429
				}
			case "401", "invalid_api_key", "unauthorized":
				if code == 0 {
					code = 401
				}
			case "403", "forbidden":
				if code == 0 {
					code = 403
				}
			}
		}
	}
	if errMap, ok := ev["error"].(map[string]any); ok {
		checkMap(errMap)
	}
	if respMap, ok := ev["response"].(map[string]any); ok {
		if errMap, ok := respMap["error"].(map[string]any); ok {
			checkMap(errMap)
		}
	}
	return code, truncateLifecycleText(msg, 300)
}

func sanitizeMonitorPreview(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	var parsed map[string]any
	if json.Unmarshal([]byte(trimmed), &parsed) == nil {
		for _, k := range []string{"access_token", "refresh_token", "api_key", "authorization", "instructions", "input", "reasoning"} {
			delete(parsed, k)
		}
		if clean, err := json.Marshal(parsed); err == nil {
			trimmed = string(clean)
		}
	}
	return truncateLifecycleText(trimmed, monitorPreviewMaxRunes)
}
