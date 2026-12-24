package openai

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/url"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
)

func TestBuildSIWCAuthorizationURL(t *testing.T) {
	first := BuildSIWCAuthorizationURL("st-1", "nc-1", "11111111-2222-4333-8444-555555555555", "chal-1", "", "", "", "user@example.com")
	u, err := url.Parse(first)
	require.NoError(t, err)
	require.Equal(t, "https", u.Scheme)
	require.Equal(t, "auth.openai.com", u.Host)
	require.Equal(t, "/api/accounts/authorize", u.Path)
	q := u.Query()
	require.Equal(t, SIWCDynamicClientID, q.Get("client_id"))
	require.Equal(t, SIWCAgentNameHint, q.Get("agent_name_hint"))
	require.Equal(t, "urn:uuid:11111111-2222-4333-8444-555555555555", q.Get("ext_agent_host_id"))
	require.Equal(t, SIWCResource, q.Get("resource"))
	require.Equal(t, SIWCScope, q.Get("scope"))
	require.Equal(t, SIWCRedirectURI, q.Get("redirect_uri"))
	require.Equal(t, "st-1", q.Get("state"))
	require.Equal(t, "nc-1", q.Get("nonce"))
	require.Equal(t, "chal-1", q.Get("code_challenge"))
	require.Equal(t, "S256", q.Get("code_challenge_method"))
	require.Equal(t, "user@example.com", q.Get("login_hint"))
	require.Empty(t, q.Get("id_token_hint"))

	// Returning re-auth reuses issued client_id + id_token_hint and omits agent_name_hint.
	reauth := BuildSIWCAuthorizationURL("st-2", "nc-2", "urn:uuid:11111111-2222-4333-8444-555555555555", "chal-2", "", "oaiapp_issued_123", "prev-id-token", "user@example.com")
	u2, err := url.Parse(reauth)
	require.NoError(t, err)
	q2 := u2.Query()
	require.Equal(t, "oaiapp_issued_123", q2.Get("client_id"))
	require.Equal(t, "prev-id-token", q2.Get("id_token_hint"))
	require.Empty(t, q2.Get("agent_name_hint"))
}

func TestVerifySIWCIDToken_RS256AndES256(t *testing.T) {
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)

	jwksBytes, err := json.Marshal(map[string]any{
		"keys": []map[string]any{
			{
				"kty": "RSA",
				"kid": "rsa-key-1",
				"n":   base64.RawURLEncoding.EncodeToString(rsaKey.N.Bytes()),
				"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(rsaKey.E)).Bytes()),
			},
			{
				"kty": "EC",
				"kid": "ec-key-1",
				"crv": "P-256",
				"x":   base64.RawURLEncoding.EncodeToString(ecKey.X.Bytes()),
				"y":   base64.RawURLEncoding.EncodeToString(ecKey.Y.Bytes()),
			},
		},
	})
	require.NoError(t, err)

	signRSA := func(claims jwt.MapClaims) string {
		tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
		tok.Header["kid"] = "rsa-key-1"
		raw, signErr := tok.SignedString(rsaKey)
		require.NoError(t, signErr)
		return raw
	}
	signEC := func(claims jwt.MapClaims) string {
		tok := jwt.NewWithClaims(jwt.SigningMethodES256, claims)
		tok.Header["kid"] = "ec-key-1"
		raw, signErr := tok.SignedString(ecKey)
		require.NoError(t, signErr)
		return raw
	}

	now := time.Now()
	validRSA := signRSA(jwt.MapClaims{
		"iss":   SIWCIssuer,
		"aud":   "oaiapp_client_1",
		"sub":   "user-sub-1",
		"email": "alice@example.com",
		"nonce": "nonce-ok",
		"exp":   now.Add(10 * time.Minute).Unix(),
	})
	id, err := VerifySIWCIDToken(validRSA, "oaiapp_client_1", "nonce-ok", jwksBytes)
	require.NoError(t, err)
	require.Equal(t, "user-sub-1", id.Subject)
	require.Equal(t, "alice@example.com", id.Email)

	// ES256 with array audience
	validEC := signEC(jwt.MapClaims{
		"iss":   SIWCIssuer,
		"aud":   []string{"oaiapp_client_2"},
		"sub":   "user-sub-2",
		"email": "bob@example.com",
		"nonce": "nonce-ec",
		"exp":   now.Add(10 * time.Minute).Unix(),
	})
	idEC, err := VerifySIWCIDToken(validEC, "oaiapp_client_2", "nonce-ec", jwksBytes)
	require.NoError(t, err)
	require.Equal(t, "user-sub-2", idEC.Subject)

	// Wrong nonce rejected
	_, err = VerifySIWCIDToken(validRSA, "oaiapp_client_1", "wrong-nonce", jwksBytes)
	require.Error(t, err)

	// Wrong audience rejected
	_, err = VerifySIWCIDToken(validRSA, "oaiapp_other", "nonce-ok", jwksBytes)
	require.Error(t, err)

	// Expired token rejected
	expired := signRSA(jwt.MapClaims{
		"iss":   SIWCIssuer,
		"aud":   "oaiapp_client_1",
		"sub":   "user-sub-1",
		"nonce": "nonce-ok",
		"exp":   now.Add(-1 * time.Minute).Unix(),
	})
	_, err = VerifySIWCIDToken(expired, "oaiapp_client_1", "nonce-ok", jwksBytes)
	require.Error(t, err)

	// Wrong issuer rejected
	wrongIss := signRSA(jwt.MapClaims{
		"iss":   "https://evil.example.com",
		"aud":   "oaiapp_client_1",
		"sub":   "user-sub-1",
		"nonce": "nonce-ok",
		"exp":   now.Add(10 * time.Minute).Unix(),
	})
	_, err = VerifySIWCIDToken(wrongIss, "oaiapp_client_1", "nonce-ok", jwksBytes)
	require.Error(t, err)
}

func TestValidateSIWCTokenResponseAndHelpers(t *testing.T) {
	require.NoError(t, ValidateSIWCTokenResponse(&TokenResponse{
		AccessToken:  "at",
		RefreshToken: "rt",
		IDToken:      "id",
		TokenType:    "Bearer",
		ExpiresIn:    3600,
		Scope:        SIWCScope,
	}, "authorization_code"))

	require.Error(t, ValidateSIWCTokenResponse(&TokenResponse{
		AccessToken:  "at",
		RefreshToken: "rt",
		IDToken:      "id",
		ExpiresIn:    3600,
		Scope:        "openid profile email",
	}, "authorization_code"))

	// Refresh may omit scope/id_token/refresh_token
	require.NoError(t, ValidateSIWCTokenResponse(&TokenResponse{
		AccessToken: "at-new",
		ExpiresIn:   3600,
	}, "refresh_token"))

	// Refresh with scope must still include direct permission
	require.Error(t, ValidateSIWCTokenResponse(&TokenResponse{
		AccessToken: "at-new",
		ExpiresIn:   3600,
		Scope:       "openid profile",
	}, "refresh_token"))

	require.Equal(t, int64(1799999999), ParseSIWCEarliestRefreshAt(float64(1799999999)))
	require.Equal(t, int64(1799999999), ParseSIWCEarliestRefreshAt("1799999999"))
	require.Equal(t, int64(1798761600), ParseSIWCEarliestRefreshAt("2027-01-01T00:00:00Z"))
	require.Equal(t, int64(0), ParseSIWCEarliestRefreshAt(""))

	// IDTokenClaims UnmarshalJSON supports both string and array aud
	var c1 IDTokenClaims
	require.NoError(t, json.Unmarshal([]byte(`{"sub":"s1","aud":"oaiapp_single","nonce":"n1"}`), &c1))
	require.Equal(t, []string{"oaiapp_single"}, c1.Aud)
	require.Equal(t, "n1", c1.Nonce)

	var c2 IDTokenClaims
	require.NoError(t, json.Unmarshal([]byte(`{"sub":"s2","aud":["a1","a2"]}`), &c2))
	require.Equal(t, []string{"a1", "a2"}, c2.Aud)

	// SessionStore.Take consumes atomically
	store := NewSessionStore()
	defer store.Stop()
	store.Set("sid-1", &OAuthSession{State: "st", CreatedAt: time.Now()})
	got, ok := store.Take("sid-1")
	require.True(t, ok)
	require.Equal(t, "st", got.State)
	_, ok2 := store.Take("sid-1")
	require.False(t, ok2)
}
