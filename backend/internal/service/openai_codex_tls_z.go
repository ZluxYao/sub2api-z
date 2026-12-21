package service

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/codexwire"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
)

// sub2api-z: Codex 底层 TLS / HTTP 传输指纹选择辅助方法（独立文件，保持官方文件最小侵入）

var codexSourceBuildUAPattern = regexp.MustCompile(`^([a-z][a-z0-9_-]*)/0\.0\.0 \(([^();]+); ([A-Za-z0-9_+-]+)\) ([^()]+?)(?: \(([a-z][a-z0-9_-]*); 0\.0\.0\))?$`)

func isCodexOAuthAccount(account *Account) bool {
	return account != nil && account.Platform == PlatformOpenAI && account.Type == AccountTypeOAuth
}

// IsCodexSourceBuildHTTPIdentity reports whether the outbound headers belong to
// a source-built Codex CLI (CARGO_PKG_VERSION=0.0.0) that advertises zstd,gzip.
func IsCodexSourceBuildHTTPIdentity(headers http.Header) bool {
	if headers == nil || len(headers.Values("User-Agent")) != 1 || len(headers.Values("Originator")) != 1 {
		return false
	}
	versions := headers.Values("Version")
	if len(versions) > 1 || (len(versions) == 1 && versions[0] != "0.0.0") {
		return false
	}
	ua := headers.Get("User-Agent")
	originator := headers.Get("Originator")
	if len(ua) == 0 || len(ua) > 512 {
		return false
	}
	for _, c := range ua {
		if c < 0x20 || c > 0x7e {
			return false
		}
	}
	parts := codexSourceBuildUAPattern.FindStringSubmatch(ua)
	if parts == nil || !codexSourceBuildClient(parts[1]) || originator != parts[1] || (parts[5] != "" && !codexSourceBuildClient(parts[5])) {
		return false
	}
	return true
}

func codexSourceBuildClient(name string) bool {
	switch name {
	case "codex_cli_rs", "codex-tui", "codex_exec", "codex_vscode", "codex_vscode_copilot", "codex_app", "codex_chatgpt_desktop", "codex_atlas", "codex_sdk_ts":
		return true
	default:
		return false
	}
}

func (s *OpenAIGatewayService) isOpenAIWSExactFidelityEnabled() bool {
	return s != nil && s.cfg != nil && s.cfg.Gateway.OpenAIWS.ExactFidelityEnabled
}

// isCodexHTTPH2Enabled reports whether Codex HTTP egress emulates custom-CA
// rustls-h2 multiplexing. Default false: official Linux Codex CLI uses OpenSSL + HTTP/1.1.
func (s *OpenAIGatewayService) isCodexHTTPH2Enabled() bool {
	return s != nil && s.cfg != nil && s.cfg.Gateway.OpenAIWS.CodexHTTPH2Enabled
}

// resolveCodexHTTPSTLSProfile resolves the TLS ClientHello profile for the Codex HTTP lane.
// Account extras codex_tls_profile / tls_fingerprint_builtin take precedence; "none" returns nil.
func (s *OpenAIGatewayService) resolveCodexHTTPSTLSProfile(account *Account) *tlsfingerprint.Profile {
	if account != nil {
		if name := strings.TrimSpace(firstNonEmpty(account.GetExtraString("codex_tls_profile"), account.GetExtraString("tls_fingerprint_builtin"))); name != "" {
			if name == "none" {
				return nil
			}
			if profile := tlsfingerprint.BuiltinProfile(name); profile != nil {
				return profile
			}
		}
	}
	if s.isCodexHTTPH2Enabled() || (isCodexOAuthAccount(account) && codexwire.CodexCustomCAConfigured()) {
		return tlsfingerprint.BuiltinProfile("rustls-h2")
	}
	return codexwire.NativeHTTPProfile()
}

func (s *OpenAIGatewayService) doOpenAIHTTPTransport(request *http.Request, proxyURL string, account, credentialAccount *Account) (*http.Response, error) {
	if business := codexBusinessHTTPAccount(credentialAccount); business || CodexBusinessHTTPFromContext(request.Context()) {
		original := request
		request = request.Clone(WithCodexBusinessHTTP(request.Context(), business))
		defer func() {
			if request.GetBody == nil {
				original.GetBody = nil
			}
		}()
	}
	if credentialAccount != nil && credentialAccount.IsOpenAI() && credentialAccount.UsesOpenAICodexProtocol() && s.isOpenAIWSExactFidelityEnabled() {
		profile := s.resolveCodexHTTPSTLSProfile(credentialAccount)
		if isCodexOAuthAccount(credentialAccount) {
			var err error
			profile, err = codexwire.WithCodexCustomCA(profile)
			if err != nil {
				return nil, err
			}
		}
		if profile != nil {
			return s.httpUpstream.DoWithTLS(request, proxyURL, account.ID, account.Concurrency, profile)
		}
	}
	return s.httpUpstream.Do(request, proxyURL, account.ID, account.Concurrency)
}
