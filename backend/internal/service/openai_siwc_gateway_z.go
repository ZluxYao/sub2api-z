package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"runtime"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// sub2api-z: SIWC 网关出站适配（融合 ranxi2001 + open-webui-chatgpt-siwc + sub2api-no2api 最佳实战）：
// 1. 完整 19 项不支持参数清洗 + system->developer + configuration_update/reasoning_effort 提升 + tool namespace 归组；
// 2. HTTP 与 WebSocket 均采用白名单重建请求头（零 Codex/Cookie/Originator/ChatGPT-Account-Id 泄露）；
// 3. WebSocket 保留同连接 previous_response_id 续链以命中 Prompt Cache，剔除 stream/stream_id/background，
//    并过滤 response.metadata / codex.response.metadata / responsesapi.websocket_timing 内部事件；
// 4. 结构化识别 subscription_sharing_user_not_eligible (403/502) 终态资格拒登，不触发自动切号/403 扣分/删凭据。

const (
	openAISIWCResponsesEndpoint = openai.SIWCResponsesURL
	siwcNotEligibleCode         = "subscription_sharing_user_not_eligible"
	siwcNotEligibleMessage      = "ChatGPT plan usage is unavailable for the selected user, workspace, or policy. Review SIWC eligibility before trying again."
)

var siwcUnsupportedCommonFields = []string{
	"background",
	"conversation",
	"max_output_tokens",
	"max_completion_tokens",
	"max_tool_calls",
	"metadata",
	"moderation",
	"multi_agent",
	"prompt",
	"prompt_cache_retention",
	"prompt_cache_options",
	"safety_identifier",
	"temperature",
	"top_logprobs",
	"top_p",
	"truncation",
	"user",
	"client_metadata",
}

// isOpenAISIWCInternalWSEvent reports whether a WebSocket event type is an upstream internal
// metadata/timing frame that must not be forwarded to downstream clients (open-webui-chatgpt-siwc).
func isOpenAISIWCInternalWSEvent(eventType string) bool {
	switch strings.TrimSpace(eventType) {
	case "response.metadata", "codex.response.metadata", "responsesapi.websocket_timing":
		return true
	default:
		return false
	}
}

// normalizeOpenAISIWCBody sanitizes a Responses API JSON body for OpenAI's SIWC resource.
// On HTTP (websocket=false): strips previous_response_id and enforces stream=true, store=false.
// On WebSocket (websocket=true): preserves previous_response_id for same-connection Prompt Cache
// continuations, strips stream/stream_options/stream_id, and enforces store=false.
func normalizeOpenAISIWCBody(body []byte, websocket bool) ([]byte, error) {
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil || payload == nil {
		return nil, infraerrors.BadRequest("OPENAI_SIWC_INVALID_REQUEST", "Invalid Responses request")
	}
	if err := normalizeOpenAISIWCMap(payload, websocket); err != nil {
		return nil, err
	}
	return json.Marshal(payload)
}

func normalizeSIWCLocalTool(tool map[string]any) {
	if tool == nil {
		return
	}
	// 兼容 Chat Completions 嵌套写法：{"type":"function","function":{"name":...,"description":...}}
	if nested, ok := tool["function"].(map[string]any); ok && tool["type"] == "function" {
		for _, k := range []string{"name", "description", "parameters", "strict"} {
			if _, exists := tool[k]; !exists {
				if v, ok := nested[k]; ok {
					tool[k] = v
				}
			}
		}
		delete(tool, "function")
	}
	desc, _ := tool["description"].(string)
	if strings.TrimSpace(desc) == "" {
		name, _ := tool["name"].(string)
		if strings.TrimSpace(name) != "" {
			tool["description"] = strings.TrimSpace(name)
		} else {
			tool["description"] = "Function tool"
		}
	}
}

func normalizeOpenAISIWCMap(payload map[string]any, websocket bool) error {
	for _, key := range siwcUnsupportedCommonFields {
		delete(payload, key)
	}
	if websocket {
		delete(payload, "stream")
		delete(payload, "stream_options")
		delete(payload, "stream_id")
	} else {
		delete(payload, "previous_response_id")
		payload["stream"] = true
	}
	payload["store"] = false

	// Lift legacy flat reasoning_effort into reasoning.effort (open-webui-chatgpt-siwc).
	if rawEffort, has := payload["reasoning_effort"]; has {
		delete(payload, "reasoning_effort")
		if effort, ok := rawEffort.(string); ok && strings.TrimSpace(effort) != "" {
			reasoning, _ := payload["reasoning"].(map[string]any)
			if reasoning == nil {
				reasoning = map[string]any{}
			}
			reasoning["effort"] = strings.TrimSpace(effort)
			payload["reasoning"] = reasoning
		}
	}

	if instructions, ok := payload["instructions"].(string); ok && strings.TrimSpace(instructions) == "" {
		delete(payload, "instructions")
	}

	if text, ok := payload["input"].(string); ok {
		payload["input"] = []any{
			map[string]any{"type": "message", "role": "user", "content": text},
		}
	}
	if payload["input"] == nil {
		payload["input"] = []any{}
	}
	if items, ok := payload["input"].([]any); ok {
		kept := make([]any, 0, len(items))
		for _, raw := range items {
			if item, ok := raw.(map[string]any); ok {
				if item["type"] == "configuration_update" {
					if update, ok := item["reasoning"].(map[string]any); ok {
						if effort, ok := update["effort"].(string); ok && strings.TrimSpace(effort) != "" {
							reasoning, _ := payload["reasoning"].(map[string]any)
							if reasoning == nil {
								reasoning = map[string]any{}
							}
							reasoning["effort"] = strings.TrimSpace(effort)
							payload["reasoning"] = reasoning
						}
					}
					continue
				}
				if item["role"] == "system" {
					item["role"] = "developer"
				}
			}
			kept = append(kept, raw)
		}
		payload["input"] = kept
	}

	if rawTools, exists := payload["tools"]; exists && rawTools != nil {
		tools, ok := rawTools.([]any)
		if !ok {
			return infraerrors.BadRequest("OPENAI_SIWC_INVALID_REQUEST", "Invalid SIWC tools declaration")
		}
		normalizedTools := make([]any, 0, len(tools))
		for _, raw := range tools {
			tool, ok := raw.(map[string]any)
			if !ok {
				return infraerrors.BadRequest("OPENAI_SIWC_INVALID_REQUEST", "Invalid SIWC tool declaration")
			}
			switch tool["type"] {
			case "function", "custom":
				// 保持客户端原样扁平工具声明，不再强行包裹无 description 的合成 namespace:functions
				normalizeSIWCLocalTool(tool)
				normalizedTools = append(normalizedTools, tool)
			case "namespace":
				children, _ := tool["tools"].([]any)
				for _, child := range children {
					entry, ok := child.(map[string]any)
					if !ok || (entry["type"] != "function" && entry["type"] != "custom") {
						return infraerrors.BadRequest("OPENAI_SIWC_UNSUPPORTED_TOOL", "SIWC namespaces support function/custom tools only")
					}
					normalizeSIWCLocalTool(entry)
				}
				desc, _ := tool["description"].(string)
				if strings.TrimSpace(desc) == "" {
					nsName, _ := tool["name"].(string)
					if strings.TrimSpace(nsName) != "" {
						tool["description"] = "Tools in " + strings.TrimSpace(nsName) + " namespace"
					} else {
						tool["description"] = "Function tools"
					}
				}
				normalizedTools = append(normalizedTools, tool)
			case "web_search", "web_search_preview", "web_search_preview_2025_03_11", "tool_search":
				normalizedTools = append(normalizedTools, tool)
			default:
				return infraerrors.BadRequest("OPENAI_SIWC_UNSUPPORTED_TOOL", "SIWC does not support this hosted tool; select Codex or use function/custom tools")
			}
		}
		payload["tools"] = normalizedTools
	}

	return nil
}

func validSIWCSessionHeaderValue(raw string) bool {
	if len(raw) == 0 || len(raw) > 256 {
		return false
	}
	for _, r := range raw {
		if r < 0x21 || r > 0x7e {
			return false
		}
	}
	return true
}

func resolveSIWCIsolatedSessionID(c *gin.Context, account *Account) string {
	if c == nil || c.Request == nil {
		return ""
	}
	var raw string
	count := 0
	for _, name := range []string{"Session-Id", "session_id"} {
		for _, value := range c.Request.Header.Values(name) {
			count++
			raw = value
		}
	}
	if count != 1 || !validSIWCSessionHeaderValue(raw) {
		return ""
	}
	return isolateOpenAIUpstreamSessionID(getAPIKeyIDFromContext(c), codexAccountIdentitySource(c, account), raw)
}

func siwcUserAgent(account *Account) string {
	return account.GetSIWCAgentName() + " (" + runtime.GOOS + "; " + runtime.GOARCH + ")"
}

// applyOpenAISIWCHTTPHeaders reconstructs req.Header from a strict allowlist at the send boundary,
// eliminating any Codex/Cookie/Originator/ChatGPT-Account-Id header leakage.
func applyOpenAISIWCHTTPHeaders(req *http.Request, c *gin.Context, account *Account, token string) {
	if req == nil {
		return
	}
	req.Host = ""
	req.Header = make(http.Header)
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(token))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("User-Agent", siwcUserAgent(account))
	req.Header.Set("X-Client-Request-Id", uuid.NewString())
	if sessionID := resolveSIWCIsolatedSessionID(c, account); sessionID != "" {
		req.Header.Set("session_id", sessionID)
	}
}

// applyOpenAISIWCWSHeaders reconstructs WebSocket handshake headers from a strict allowlist.
func applyOpenAISIWCWSHeaders(c *gin.Context, account *Account, token string) http.Header {
	headers := make(http.Header)
	headers.Set("Authorization", "Bearer "+strings.TrimSpace(token))
	headers.Set("User-Agent", siwcUserAgent(account))
	headers.Set("X-Client-Request-Id", uuid.NewString())
	if sessionID := resolveSIWCIsolatedSessionID(c, account); sessionID != "" {
		headers.Set("session_id", sessionID)
	}
	return headers
}

// prepareOpenAISIWCHTTPRequest validates unsupported subpaths, normalizes the JSON body,
// updates req.Body/ContentLength/GetBody, and rebuilds strict SIWC HTTP headers.
func prepareOpenAISIWCHTTPRequest(req *http.Request, c *gin.Context, account *Account, body []byte, token string) ([]byte, error) {
	if suffix := openAIResponsesRequestPathSuffix(c); suffix != "" {
		return nil, infraerrors.BadRequest("OPENAI_SIWC_UNSUPPORTED_ENDPOINT", "SIWC supports /v1/responses only; compact and other subpaths are unavailable")
	}
	normalized, err := normalizeOpenAISIWCBody(body, false)
	if err != nil {
		return nil, err
	}
	if req.Body != nil {
		_ = req.Body.Close()
	}
	req.Body = io.NopCloser(bytes.NewReader(normalized))
	req.ContentLength = int64(len(normalized))
	req.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(normalized)), nil
	}
	applyOpenAISIWCHTTPHeaders(req, c, account, token)
	return normalized, nil
}

// isOpenAISIWCEligibilityRejectionBody checks whether an upstream HTTP status + JSON body
// indicates OpenAI's terminal subscription_sharing_user_not_eligible rejection.
func isOpenAISIWCEligibilityRejectionBody(status int, body []byte) bool {
	if status != http.StatusForbidden && status != http.StatusBadGateway {
		return false
	}
	var payload struct {
		Error struct {
			Code          string `json:"code"`
			Type          string `json:"type"`
			Message       string `json:"message"`
			UpstreamError struct {
				Code string `json:"code"`
				Type string `json:"type"`
			} `json:"upstream_error"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &payload) != nil {
		return false
	}
	e := payload.Error
	if e.Code == siwcNotEligibleCode || e.Type == siwcNotEligibleCode ||
		e.UpstreamError.Code == siwcNotEligibleCode || e.UpstreamError.Type == siwcNotEligibleCode {
		return true
	}
	return status == http.StatusForbidden && strings.EqualFold(strings.TrimSpace(e.Message), "User is not eligible for subscription sharing.")
}

// isOpenAISIWCEligibilityRejection detects OpenAI's terminal subscription_sharing_user_not_eligible
// rejection (403, or 502 wrapper retaining structured upstream_error).
func isOpenAISIWCEligibilityRejection(account *Account, status int, body []byte) bool {
	if !account.IsOpenAISIWC() {
		return false
	}
	return isOpenAISIWCEligibilityRejectionBody(status, body)
}

// writeOpenAISIWCEligibilityRejection ends the current request cleanly without failover,
// cooldown, 403 strike, credential deletion, or silent fallback to Codex.
func writeOpenAISIWCEligibilityRejection(c *gin.Context, account *Account, resp *http.Response) error {
	if c != nil {
		MarkResponseCommitted(c)
		statusCode := http.StatusForbidden
		reqID := ""
		if resp != nil {
			statusCode = resp.StatusCode
			reqID = resp.Header.Get("x-request-id")
		}
		setOpsUpstreamError(c, statusCode, siwcNotEligibleCode, "")
		c.Set(OpsUpstreamErrorDetailKey, "")
		if account != nil {
			appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
				ProxyID:            opsUpstreamProxyID(account),
				ProxyName:          opsUpstreamProxyName(account),
				Platform:           account.Platform,
				AccountID:          account.ID,
				AccountName:        account.Name,
				UpstreamStatusCode: statusCode,
				UpstreamRequestID:  reqID,
				Kind:               "siwc_eligibility",
				Message:            siwcNotEligibleCode,
			})
		}
		errPayload, _ := json.Marshal(gin.H{
			"error": gin.H{
				"type":    "upstream_error",
				"code":    siwcNotEligibleCode,
				"message": siwcNotEligibleMessage,
			},
		})
		if !writeOpenAICompactSSEBridge(c, http.StatusBadGateway, errPayload) {
			c.Data(http.StatusBadGateway, "application/json; charset=utf-8", errPayload)
		}
	}
	return errors.New("SIWC eligibility rejected: " + siwcNotEligibleCode)
}

// recoverEmptyWSResponseOutput backfills response.output from collected response.output_item.done
// items when SIWC emits a terminal response.completed with an empty output array.
func recoverEmptyWSResponseOutput(finalResponse []byte, doneItems *responsesStreamOutputItems) []byte {
	if len(finalResponse) == 0 || doneItems == nil || !doneItems.HasItems() {
		return finalResponse
	}
	output := gjson.GetBytes(finalResponse, "output")
	if output.Exists() && output.IsArray() && len(output.Array()) >= doneItems.Count() && len(output.Array()) > 0 {
		return finalResponse
	}
	reconstructed, ok := doneItems.BuildOutput()
	if !ok {
		return finalResponse
	}
	updated, err := sjson.SetRawBytes(finalResponse, "output", reconstructed)
	if err != nil {
		return finalResponse
	}
	return updated
}
