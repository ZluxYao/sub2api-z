package builtinmonitor

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

// The login origin is part of the encrypted session identity. Only a channel
// key and its inference requests can be sent to this separate API base.
func (ch SupplierChannel) apiBase(p SupplierConfig) string {
	if ch.BaseURL != "" {
		return ch.BaseURL
	}
	return p.Origin
}

var errSupplierBase = errors.New("API 请求地址须为公网 HTTPS 地址，可带路径，不能含账号、参数或片段")

func supplierBase(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 1024 || u.Scheme != "https" || u.User != nil || u.Hostname() == "" ||
		strings.ContainsAny(raw, "?#\\ \t\r\n") || strings.ContainsAny(u.Path, "\\?#\r\n\x00") {
		return "", errSupplierBase
	}
	root, err := supplierOrigin("https://" + u.Host)
	if err != nil {
		return "", err
	}
	for _, segment := range strings.Split(u.Path, "/") {
		if segment == "." || segment == ".." {
			return "", errSupplierBase
		}
	}
	// Use the same path representation as the original OpenAI gateway.
	u.RawPath = ""
	return root + strings.TrimRight(u.EscapedPath(), "/"), nil
}

// Keep versioned bases (/v1, /v4, /v1beta, etc.) and full Responses URLs
// consistent with the host's buildOpenAIEndpointURL.
var supplierVersion = regexp.MustCompile(`(?i)/v[0-9]+(\.[0-9]+|(alpha|beta|preview)[^/]*)?$`)

func supplierResponsesURL(base string) string {
	_, path, _ := strings.Cut(strings.TrimPrefix(base, "https://"), "/")
	if strings.HasSuffix("/"+path, "/responses") {
		return base
	}
	if supplierVersion.MatchString("/" + path) {
		return base + "/responses"
	}
	return base + "/v1/responses"
}
