package service

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/tidwall/gjson"
)

// sub2api-z: Codex 请求体合成、顶层键序保真与 OAuth 扩展头白名单辅助函数（独立文件，保持原版文件最小侵入）

const OpenAIContextLengthExceededMessage = "Your input exceeds the context window of this model. Please adjust your input and try again."

var codexResponsesOfficialTopLevelKeyOrder = []string{
	"model", "stream", "service_tier", "instructions", "input", "tools",
	"tool_choice", "parallel_tool_calls", "reasoning", "store",
	"stream_options", "include", "prompt_cache_key", "text",
	"client_metadata", "access_programs",
}

// restoreOpenAIUpstreamJSONTopLevelOrder rebuilds the top level of encoded so
// keys present in original keep their position, and newly added keys follow
// the official ResponsesApiRequest serde declaration order.
func restoreOpenAIUpstreamJSONTopLevelOrder(original, encoded []byte) []byte {
	originalOrder := openAIUpstreamJSONTopLevelKeys(original)
	if len(originalOrder) == 0 {
		return encoded
	}
	type member struct {
		keyToken string
		raw      string
	}
	encodedMembers := make(map[string]member)
	encodedOrder := make([]string, 0, 16)
	root := gjson.ParseBytes(encoded)
	if root.Type != gjson.JSON || !root.IsObject() {
		return encoded
	}
	root.ForEach(func(key, value gjson.Result) bool {
		if key.Type != gjson.String {
			return false
		}
		token := key.Raw
		if !strings.HasPrefix(token, `"`) {
			marshaled, err := json.Marshal(key.String())
			if err != nil {
				return false
			}
			token = string(marshaled)
		}
		if _, duplicate := encodedMembers[key.String()]; duplicate {
			return false
		}
		encodedMembers[key.String()] = member{keyToken: token, raw: value.Raw}
		encodedOrder = append(encodedOrder, key.String())
		return true
	})
	if len(encodedMembers) == 0 {
		return encoded
	}

	ordered := make([]string, 0, len(encodedOrder))
	placed := make(map[string]bool, len(encodedOrder))
	appendKey := func(name string) {
		if placed[name] {
			return
		}
		if _, ok := encodedMembers[name]; !ok {
			return
		}
		placed[name] = true
		ordered = append(ordered, name)
	}
	for _, name := range originalOrder {
		appendKey(name)
	}
	for _, name := range codexResponsesOfficialTopLevelKeyOrder {
		appendKey(name)
	}
	for _, name := range encodedOrder {
		appendKey(name)
	}
	if len(ordered) != len(encodedOrder) {
		return encoded
	}

	var buf bytes.Buffer
	buf.Grow(len(encoded) + 16)
	buf.WriteByte('{')
	for i, name := range ordered {
		if i > 0 {
			buf.WriteByte(',')
		}
		item := encodedMembers[name]
		buf.WriteString(item.keyToken)
		buf.WriteByte(':')
		buf.WriteString(item.raw)
	}
	buf.WriteByte('}')
	out := buf.Bytes()
	if !gjson.ValidBytes(out) {
		return encoded
	}
	return out
}

var codexOAuthExtraClientHeaders = map[string]bool{
	"session-id":                            true,
	"thread-id":                             true,
	"x-openai-subagent":                     true,
	"x-codex-parent-thread-id":              true,
	"x-openai-memgen-request":               true,
	"x-responsesapi-include-timing-metrics": true,
	"x-codex-inference-call-id":             true,
}

func allowOpenAIClientHeader(lowerKey string, allow map[string]bool, account *Account) bool {
	if allow[lowerKey] {
		return true
	}
	return isCodexOAuthAccount(account) && codexOAuthExtraClientHeaders[lowerKey]
}

func openAIUpstreamJSONTopLevelKeys(body []byte) []string {
	root := gjson.ParseBytes(body)
	if root.Type != gjson.JSON || !root.IsObject() {
		return nil
	}
	seen := make(map[string]bool, 16)
	keys := make([]string, 0, 16)
	root.ForEach(func(key, _ gjson.Result) bool {
		if key.Type != gjson.String || seen[key.String()] {
			return true
		}
		seen[key.String()] = true
		keys = append(keys, key.String())
		return true
	})
	return keys
}

func openAIRequestBodyHasToolsMap(reqBody map[string]any) bool {
	if tools, ok := reqBody["tools"].([]any); ok && len(tools) > 0 {
		return true
	}
	input, _ := reqBody["input"].([]any)
	for _, raw := range input {
		item, ok := raw.(map[string]any)
		if !ok || item["type"] != "additional_tools" {
			continue
		}
		if tools, ok := item["tools"].([]any); ok && len(tools) > 0 {
			return true
		}
	}
	return false
}

func codexInputMapCarriesBaseInstructions(reqBody map[string]any) bool {
	input, ok := reqBody["input"].([]any)
	if !ok {
		return false
	}
	for _, raw := range input {
		var item map[string]any
		switch v := raw.(type) {
		case map[string]any:
			item = v
		case json.RawMessage:
			if err := json.Unmarshal(v, &item); err != nil {
				continue
			}
		default:
			continue
		}
		if item["role"] != "developer" {
			continue
		}
		meta, _ := item["internal_chat_message_metadata_passthrough"].(map[string]any)
		kinds, _ := meta["content_item_kinds"].([]any)
		for _, k := range kinds {
			if k == "model.base_instructions" {
				return true
			}
		}
	}
	return false
}

// codexWSInstructionsItemID 按 instructions 内容派生确定性 msg_ UUIDv5 id。
func codexWSInstructionsItemID(instructions string) string {
	sum := sha256.Sum256([]byte(instructions))
	sum[6] = (sum[6] & 0x0f) | 0x50 // version 5
	sum[8] = (sum[8] & 0x3f) | 0x80 // variant 10
	return "msg_" + fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		sum[0:4], sum[4:6], sum[6:8], sum[8:10], sum[10:16])
}

func ensureCodexBaseInstructionsFirst(input []any) ([]any, bool) {
	if len(input) < 2 {
		return input, false
	}
	baseIndex := -1
	for i, raw := range input {
		item, ok := raw.(map[string]any)
		if ok {
			if isCodexBaseInstructionsItem(item) {
				baseIndex = i
				break
			}
			continue
		}
		rawMessage, ok := raw.(json.RawMessage)
		if !ok {
			continue
		}
		var decoded map[string]any
		if err := json.Unmarshal(rawMessage, &decoded); err != nil {
			continue
		}
		if isCodexBaseInstructionsItem(decoded) {
			baseIndex = i
			break
		}
	}
	if baseIndex <= 0 {
		return input, false
	}
	reordered := make([]any, 0, len(input))
	reordered = append(reordered, input[baseIndex])
	reordered = append(reordered, input[:baseIndex]...)
	reordered = append(reordered, input[baseIndex+1:]...)
	return reordered, true
}

func ensureCodexBaseInstructionsFirstInBody(reqBody map[string]any) bool {
	if reqBody == nil {
		return false
	}
	input, ok := reqBody["input"].([]any)
	if !ok {
		return false
	}
	reordered, moved := ensureCodexBaseInstructionsFirst(input)
	if moved {
		reqBody["input"] = reordered
	}
	return moved
}
