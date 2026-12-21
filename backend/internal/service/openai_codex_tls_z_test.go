package service

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestResolveCodexHTTPSTLSProfile(t *testing.T) {
	t.Setenv("SUB2API_CODEX_NATIVE_TLS_PROFILE", "")
	t.Setenv("CODEX_CA_CERTIFICATE", "")
	t.Setenv("SSL_CERT_FILE", "")

	svc := &OpenAIGatewayService{cfg: &config.Config{}}
	oauthAccount := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth}

	p := svc.resolveCodexHTTPSTLSProfile(oauthAccount)
	require.NotNil(t, p)
	require.True(t, p.H1)
	require.Contains(t, p.Name, "OpenSSL 3.6")

	t.Run("gnu_env_selects_openssl35_gnu", func(t *testing.T) {
		t.Setenv("SUB2API_CODEX_NATIVE_TLS_PROFILE", "openssl35-gnu")
		gp := svc.resolveCodexHTTPSTLSProfile(oauthAccount)
		require.NotNil(t, gp)
		require.True(t, gp.H1)
		require.Contains(t, gp.Name, "OpenSSL 3.5.5 GNU")
	})

	t.Run("codex_http_h2_enabled_selects_rustls_h2", func(t *testing.T) {
		h2Svc := &OpenAIGatewayService{
			cfg: &config.Config{
				Gateway: config.GatewayConfig{
					OpenAIWS: config.GatewayOpenAIWSConfig{
						ExactFidelityEnabled: true,
						CodexHTTPH2Enabled:   true,
					},
				},
			},
		}
		hp := h2Svc.resolveCodexHTTPSTLSProfile(oauthAccount)
		require.NotNil(t, hp)
		require.True(t, hp.H2)
		require.Contains(t, hp.Name, "rustls")
	})

	t.Run("account_extra_override_and_none", func(t *testing.T) {
		override := &Account{
			ID:       2,
			Platform: PlatformOpenAI,
			Type:     AccountTypeOAuth,
			Extra:    map[string]any{"codex_tls_profile": "rustls-h2"},
		}
		op := svc.resolveCodexHTTPSTLSProfile(override)
		require.NotNil(t, op)
		require.True(t, op.H2)

		disabled := &Account{
			ID:       3,
			Platform: PlatformOpenAI,
			Type:     AccountTypeOAuth,
			Extra:    map[string]any{"codex_tls_profile": "none"},
		}
		require.Nil(t, svc.resolveCodexHTTPSTLSProfile(disabled))
	})
}

func TestTLSFingerprintProfileServiceBuiltinExtra(t *testing.T) {
	svc := &TLSFingerprintProfileService{}
	account := &Account{
		ID:       10,
		Platform: PlatformAnthropic,
		Type:     AccountTypeOAuth,
		Extra: map[string]any{
			"enable_tls_fingerprint":  true,
			"tls_fingerprint_builtin": "nodejs24",
		},
	}
	profile := svc.ResolveTLSProfile(account)
	require.NotNil(t, profile)
	require.Contains(t, profile.Name, "Node.js 24")
}
