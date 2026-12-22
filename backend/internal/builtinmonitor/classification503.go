package builtinmonitor

import (
	"encoding/json"
	"regexp"
	"strconv"
)

var overloadPhrase = regexp.MustCompile(`(?i)(?:^|[^a-z])overload(?:ed)?(?:$|[^a-z])|过载`)

func classify503(code, message string) string {
	if code == "server_is_overloaded" || overloadPhrase.MatchString(message) {
		return "overloaded"
	}
	return "other"
}

func kind503Name(kind string) string {
	if kind == "overloaded" {
		return "过载"
	}
	return "其他"
}

// Inspect only error/response status fields, never unrelated output content.
func eventHTTPStatus(raw []byte) int {
	var v map[string]json.RawMessage
	if json.Unmarshal(raw, &v) != nil {
		return 0
	}
	for _, key := range []string{"status", "status_code", "http_status", "http_status_code"} {
		var status responseStatus
		if v[key] != nil && json.Unmarshal(v[key], &status) == nil && len(status) == 3 {
			if code, err := strconv.Atoi(string(status)); err == nil && code >= 400 && code <= 599 {
				return code
			}
		}
	}
	for _, key := range []string{"error", "response"} {
		if code := eventHTTPStatus(v[key]); code != 0 {
			return code
		}
	}
	return 0
}

func streamFailure(kind, eventType string, e upstreamError, raw string) *answerError {
	result := &answerError{Kind: kind, Detail: errorDetail(eventType, e)}
	category := classify503(e.Code, e.Message)
	result.HTTPStatus = eventHTTPStatus([]byte(raw))
	if result.HTTPStatus == 503 || result.HTTPStatus == 0 && category == "overloaded" {
		result.Kind503 = category
	}
	return result
}
