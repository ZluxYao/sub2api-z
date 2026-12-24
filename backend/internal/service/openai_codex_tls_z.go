package service

import (
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/codexwire"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
)

// sub2api-z: Codex 底层 TLS / HTTP 传输指纹选择辅助方法（独立文件，保持官方文件最小侵入）

func isCodexOAuthAccount(account *Account) bool {
	return account != nil && !account.IsOpenAISIWC() && (account.Platform == PlatformOpenAI || account.Platform == "") && account.Type == AccountTypeOAuth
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
