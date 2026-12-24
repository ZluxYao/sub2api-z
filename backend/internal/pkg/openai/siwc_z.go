package openai

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// sub2api-z: Sign in with ChatGPT (SIWC) 协议常量、动态注册授权 URL、
// OIDC JWKS 验签（RS256/PS256/ES256）、direct scope 校验与 earliest_refresh_at 解析。
const (
	OAuthFlowSIWC        = "siwc"
	SIWCDynamicClientID  = "dynamic_agent_client"
	SIWCAgentNameHint    = "OpenClaw"
	SIWCIssuer           = "https://auth.openai.com"
	SIWCAuthorizeURL     = SIWCIssuer + "/api/accounts/authorize"
	SIWCTokenURL         = SIWCIssuer + "/api/accounts/oauth/token"
	SIWCJWKSURL          = SIWCIssuer + "/.well-known/jwks.json"
	SIWCResource         = "https://api.openai.com/v1"
	SIWCResponsesURL     = SIWCResource + "/responses"
	SIWCDirectTokenScope = "chatgpt.tokens.use.direct"
	SIWCScope            = "openid profile email offline_access resource.invoke " + SIWCDirectTokenScope
	SIWCRedirectURI      = "http://127.0.0.1:1455/auth/callback"
)

// SIWCIdentity holds verified OpenID Connect identity claims from OpenAI's SIWC ID token.
type SIWCIdentity struct {
	jwt.RegisteredClaims
	Nonce string `json:"nonce"`
	Email string `json:"email"`
}

// GenerateSIWCNonce generates a high-entropy base64url OIDC nonce.
func GenerateSIWCNonce() (string, error) {
	b, err := GenerateRandomBytes(32)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// GenerateSIWCHostID generates a canonical UUIDv4 device/host ID for ext_agent_host_id.
func GenerateSIWCHostID() string {
	return strings.ToLower(uuid.NewString())
}

// CanonicalSIWCHostID formats a host/device ID into the documented urn:uuid:<uuid> form.
func CanonicalSIWCHostID(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "urn:uuid:" + GenerateSIWCHostID()
	}
	if strings.HasPrefix(strings.ToLower(trimmed), "urn:uuid:") {
		return "urn:uuid:" + strings.ToLower(strings.TrimSpace(trimmed[len("urn:uuid:"):]))
	}
	return "urn:uuid:" + strings.ToLower(trimmed)
}

// BuildSIWCAuthorizationURL builds the Sign in with ChatGPT authorization URL.
// First-time sign-in uses client_id=dynamic_agent_client + agent_name_hint.
// Returning re-authorization reuses the previously issued client_id + optional id_token_hint.
func BuildSIWCAuthorizationURL(state, nonce, deviceID, codeChallenge, redirectURI, existingClientID, idTokenHint, loginHint string) string {
	if strings.TrimSpace(redirectURI) == "" {
		redirectURI = SIWCRedirectURI
	}
	clientID := strings.TrimSpace(existingClientID)
	if clientID == "" {
		clientID = SIWCDynamicClientID
	}
	params := url.Values{
		"client_id":             {clientID},
		"response_type":         {"code"},
		"redirect_uri":          {redirectURI},
		"resource":              {SIWCResource},
		"scope":                 {SIWCScope},
		"state":                 {state},
		"nonce":                 {nonce},
		"ext_agent_host_id":     {CanonicalSIWCHostID(deviceID)},
		"code_challenge":        {codeChallenge},
		"code_challenge_method": {"S256"},
	}
	if clientID == SIWCDynamicClientID {
		params.Set("agent_name_hint", SIWCAgentNameHint)
	} else if trimmedHint := strings.TrimSpace(idTokenHint); trimmedHint != "" {
		params.Set("id_token_hint", trimmedHint)
	}
	if trimmedEmail := strings.TrimSpace(loginHint); trimmedEmail != "" {
		params.Set("login_hint", trimmedEmail)
	}
	return fmt.Sprintf("%s?%s", SIWCAuthorizeURL, params.Encode())
}

// HasSIWCDirectScope reports whether the granted OAuth scope allows ChatGPT plan inference.
func HasSIWCDirectScope(scope string) bool {
	return slices.Contains(strings.Fields(scope), SIWCDirectTokenScope)
}

// ValidateSIWCTokenResponse rejects incomplete grants or grants missing direct plan usage permission.
// Authorization code exchanges must explicitly include refresh_token, id_token and direct scope.
// Refresh responses may omit scope/refresh_token/id_token to retain prior values, but any returned
// scope must still include chatgpt.tokens.use.direct.
func ValidateSIWCTokenResponse(token *TokenResponse, grantType string) error {
	if token == nil || strings.TrimSpace(token.AccessToken) == "" {
		return errors.New("SIWC token response is missing access_token")
	}
	if token.ExpiresIn <= 0 {
		return errors.New("SIWC token response requires positive expires_in")
	}
	if token.TokenType != "" && !strings.EqualFold(strings.TrimSpace(token.TokenType), "Bearer") {
		return errors.New("SIWC token response has unsupported token_type")
	}
	isAuthCode := grantType == "authorization_code"
	if isAuthCode && strings.TrimSpace(token.RefreshToken) == "" {
		return errors.New("SIWC authorization response requires refresh_token")
	}
	if isAuthCode && strings.TrimSpace(token.IDToken) == "" {
		return errors.New("SIWC authorization response requires id_token")
	}
	if strings.TrimSpace(token.Scope) == "" {
		if isAuthCode {
			return fmt.Errorf("SIWC grant is missing %s", SIWCDirectTokenScope)
		}
	} else if !HasSIWCDirectScope(token.Scope) {
		return fmt.Errorf("SIWC grant does not permit %s", SIWCDirectTokenScope)
	}
	return nil
}

// ParseSIWCEarliestRefreshAt parses OpenAI's earliest_refresh_at token response field
// (accepting unix timestamp numbers, numeric strings, or RFC3339 timestamps).
func ParseSIWCEarliestRefreshAt(raw any) int64 {
	if raw == nil {
		return 0
	}
	switch v := raw.(type) {
	case int64:
		if v > 0 {
			return v
		}
	case int:
		if v > 0 {
			return int64(v)
		}
	case float64:
		if v > 0 {
			return int64(v)
		}
	case json.Number:
		if n, err := v.Int64(); err == nil && n > 0 {
			return n
		}
		if f, err := v.Float64(); err == nil && f > 0 {
			return int64(f)
		}
	case string:
		text := strings.TrimSpace(v)
		if text == "" {
			return 0
		}
		if n, err := strconv.ParseInt(text, 10, 64); err == nil && n > 0 {
			return n
		}
		if f, err := strconv.ParseFloat(text, 64); err == nil && f > 0 {
			return int64(f)
		}
		if ts, err := time.Parse(time.RFC3339, text); err == nil && ts.Unix() > 0 {
			return ts.Unix()
		}
		if ts, err := time.Parse(time.RFC3339Nano, text); err == nil && ts.Unix() > 0 {
			return ts.Unix()
		}
	}
	return 0
}

type siwcJWKS struct {
	Keys []siwcJWK `json:"keys"`
}

type siwcJWK struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	N   string `json:"n"`
	E   string `json:"e"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

// VerifySIWCIDToken cryptographically validates an OpenAI SIWC OIDC ID token against JWKS.
// Supports RS256, PS256, and ES256; enforces issuer, issued client audience, expiry, subject, and nonce.
func VerifySIWCIDToken(raw, clientID, expectedNonce string, jwksBytes []byte) (*SIWCIdentity, error) {
	if strings.TrimSpace(raw) == "" || strings.TrimSpace(clientID) == "" {
		return nil, errors.New("SIWC ID token or client_id is missing")
	}
	var keySet siwcJWKS
	if err := json.Unmarshal(jwksBytes, &keySet); err != nil || len(keySet.Keys) == 0 {
		return nil, errors.New("invalid OpenAI signing keys")
	}

	claims := new(SIWCIdentity)
	_, err := jwt.ParseWithClaims(
		raw,
		claims,
		func(t *jwt.Token) (any, error) {
			kid, _ := t.Header["kid"].(string)
			for _, k := range keySet.Keys {
				if kid != "" && k.Kid != kid {
					continue
				}
				switch k.Kty {
				case "RSA":
					pub, err := parseRSAPublicJWK(k)
					if err == nil {
						return pub, nil
					}
				case "EC":
					pub, err := parseECPublicJWK(k)
					if err == nil {
						return pub, nil
					}
				}
			}
			return nil, errors.New("OpenAI signing key unavailable")
		},
		jwt.WithValidMethods([]string{"RS256", "PS256", "ES256"}),
		jwt.WithIssuer(SIWCIssuer),
		jwt.WithAudience(strings.TrimSpace(clientID)),
		jwt.WithExpirationRequired(),
	)
	if err != nil {
		return nil, fmt.Errorf("SIWC ID token verification failed: %w", err)
	}
	if strings.TrimSpace(claims.Subject) == "" {
		return nil, errors.New("SIWC ID token missing subject")
	}
	if expectedNonce != "" && subtle.ConstantTimeCompare([]byte(claims.Nonce), []byte(expectedNonce)) != 1 {
		return nil, errors.New("SIWC ID token nonce mismatch")
	}
	return claims, nil
}

func parseRSAPublicJWK(k siwcJWK) (*rsa.PublicKey, error) {
	nBytes, err := base64.RawURLEncoding.DecodeString(k.N)
	if err != nil || len(nBytes) < 256 {
		return nil, errors.New("invalid RSA modulus")
	}
	eBytes, err := base64.RawURLEncoding.DecodeString(k.E)
	if err != nil || len(eBytes) == 0 || len(eBytes) > 4 {
		return nil, errors.New("invalid RSA exponent")
	}
	exponent := new(big.Int).SetBytes(eBytes).Int64()
	if exponent < 3 || exponent > 2147483647 {
		return nil, errors.New("RSA exponent out of range")
	}
	return &rsa.PublicKey{N: new(big.Int).SetBytes(nBytes), E: int(exponent)}, nil
}

func parseECPublicJWK(k siwcJWK) (*ecdsa.PublicKey, error) {
	var curve elliptic.Curve
	switch k.Crv {
	case "P-256":
		curve = elliptic.P256()
	case "P-384":
		curve = elliptic.P384()
	case "P-521":
		curve = elliptic.P521()
	default:
		return nil, errors.New("unsupported EC curve")
	}
	xBytes, err := base64.RawURLEncoding.DecodeString(k.X)
	if err != nil || len(xBytes) == 0 {
		return nil, errors.New("invalid EC X coordinate")
	}
	yBytes, err := base64.RawURLEncoding.DecodeString(k.Y)
	if err != nil || len(yBytes) == 0 {
		return nil, errors.New("invalid EC Y coordinate")
	}
	x := new(big.Int).SetBytes(xBytes)
	y := new(big.Int).SetBytes(yBytes)
	if !curve.IsOnCurve(x, y) {
		return nil, errors.New("EC key point not on curve")
	}
	return &ecdsa.PublicKey{Curve: curve, X: x, Y: y}, nil
}

// UnmarshalJSON allows OIDC aud claims to be either a single string (common in dynamic SIWC clients)
// or a string array (legacy Codex OAuth).
func (c *IDTokenClaims) UnmarshalJSON(data []byte) error {
	type claimsAlias IDTokenClaims
	var decoded struct {
		*claimsAlias
		Audience json.RawMessage `json:"aud"`
	}
	decoded.claimsAlias = (*claimsAlias)(c)
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	if len(decoded.Audience) == 0 || string(decoded.Audience) == "null" {
		return nil
	}
	var single string
	if json.Unmarshal(decoded.Audience, &single) == nil {
		c.Aud = []string{single}
		return nil
	}
	return json.Unmarshal(decoded.Audience, &c.Aud)
}
