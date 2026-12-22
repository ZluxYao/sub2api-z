package builtinmonitor

import (
	"encoding/json"
	"strings"
)

// Only failed probes produce a preview. Do not retain a full successful SSE stream.
const maxProbePreviewBytes = 64 << 10

func (e *answerError) preview(secrets []string) string {
	event := probeResponseText(e.raw, secrets)
	partial := probeResponseText(e.partial, secrets)
	if partial == "" {
		return event
	}
	if event == "" || event == partial {
		return partial
	}
	// Leave room for the event which explains why a long answer stopped.
	return clip(partial, 900) + "\n\n最后事件\n" + event
}

func probeResponseText(raw string, secrets []string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	// Redact before clipping, including known credentials split across text deltas.
	clean := func(s string) string {
		for _, secret := range secrets {
			if secret != "" {
				s = strings.ReplaceAll(s, secret, "***")
			}
		}
		return sanitizeDetail(s, -1)
	}
	if len(raw) > maxProbePreviewBytes {
		raw = raw[:maxProbePreviewBytes]
	}
	if raw[0] != '{' && raw[0] != '[' {
		return clean(strings.ToValidUTF8(raw, "�"))
	}
	var value any
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&value) != nil {
		// Damaged JSON can still contain useful upstream error text.
		if strings.Contains(raw, "encrypted_content") || strings.Contains(raw, "reasoning") || strings.Contains(raw, "\"instructions\"") {
			return ""
		}
		return clean(strings.ToValidUTF8(raw, "�"))
	}
	var scrub func(any) any
	scrub = func(v any) any {
		switch x := v.(type) {
		case string:
			return clean(x)
		case []any:
			for i := range x {
				x[i] = scrub(x[i])
			}
		case map[string]any:
			kind, _ := x["type"].(string)
			if kind == "reasoning" || strings.HasPrefix(kind, "response.reasoning") {
				return map[string]any{"type": kind}
			}
			for key, val := range x {
				switch strings.ToLower(key) {
				case "authorization", "proxy-authorization", "cookie", "set-cookie", "chatgpt-account-id",
					"access_token", "refresh_token", "id_token", "api_key", "api-key", "apikey", "token", "password",
					"encrypted_content", "reasoning", "reasoning_content", "input", "instructions", "tools":
					delete(x, key)
				default:
					x[key] = scrub(val)
				}
			}
		}
		return v
	}
	data, _ := json.Marshal(scrub(value))
	return string(data)
}
