package service

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/codexwire"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	openaiwsv2 "github.com/Wei-Shaw/sub2api/internal/service/openai_ws_v2"
	coderws "github.com/coder/websocket"
)

// sub2api-z: Codex CLI rustls WebSocket 线协议保真拨号器（对齐官方 Codex CLI WS 通道）

type codexWireClientConn struct {
	conn *codexwire.WSConn
}

var _ openAIWSClientConn = (*codexWireClientConn)(nil)
var _ openaiwsv2.FrameConn = (*codexWireClientConn)(nil)
var _ openAIWSReaderLoopCapable = (*codexWireClientConn)(nil)
var _ openAIWSIdlePingCapable = (*codexWireClientConn)(nil)
var _ openAIWSUpstreamPingCounter = (*codexWireClientConn)(nil)
var _ openAIWSForceCloser = (*codexWireClientConn)(nil)

func (c *codexWireClientConn) WriteJSON(ctx context.Context, value any) error {
	if c == nil || c.conn == nil {
		return errOpenAIWSConnClosed
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return c.conn.WriteJSON(ctx, value)
}

func (c *codexWireClientConn) ReadMessage(ctx context.Context) ([]byte, error) {
	if c == nil || c.conn == nil {
		return nil, errOpenAIWSConnClosed
	}
	if ctx == nil {
		ctx = context.Background()
	}
	payload, err := c.conn.ReadMessage(ctx)
	if err != nil {
		return nil, mapCodexWireReadError(err)
	}
	return payload, nil
}

func (c *codexWireClientConn) ReadFrame(ctx context.Context) (coderws.MessageType, []byte, error) {
	if c == nil || c.conn == nil {
		return coderws.MessageText, nil, errOpenAIWSConnClosed
	}
	if ctx == nil {
		ctx = context.Background()
	}
	opcode, payload, err := c.conn.ReadFrame(ctx)
	if err != nil {
		return coderws.MessageText, nil, mapCodexWireReadError(err)
	}
	if opcode == 2 {
		return coderws.MessageBinary, payload, nil
	}
	return coderws.MessageText, payload, nil
}

func (c *codexWireClientConn) WriteFrame(ctx context.Context, msgType coderws.MessageType, payload []byte) error {
	if c == nil || c.conn == nil {
		return errOpenAIWSConnClosed
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if msgType == coderws.MessageBinary {
		return c.conn.WriteMessageBinary(ctx, payload)
	}
	return c.conn.WriteMessage(ctx, payload)
}

func (c *codexWireClientConn) Ping(ctx context.Context) error {
	if c == nil || c.conn == nil {
		return errOpenAIWSConnClosed
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return c.conn.Ping(ctx)
}

func (*codexWireClientConn) RequiresReaderLoop() bool { return true }

func (*codexWireClientConn) SupportsIdlePingWithoutReader() bool { return false }

func (c *codexWireClientConn) UpstreamPingCount() int64 {
	if c == nil || c.conn == nil {
		return 0
	}
	return c.conn.UpstreamPingCount()
}

func (c *codexWireClientConn) Close() error {
	if c == nil || c.conn == nil {
		return nil
	}
	_ = c.conn.CloseNow()
	return nil
}

func (c *codexWireClientConn) CloseNow() error {
	if c == nil || c.conn == nil {
		return nil
	}
	_ = c.conn.CloseNow()
	return nil
}

func mapCodexWireReadError(err error) error {
	var peerErr *codexwire.ErrClosedByPeer
	if errors.As(err, &peerErr) && peerErr != nil {
		return coderws.CloseError{
			Code:   coderws.StatusCode(peerErr.Code),
			Reason: peerErr.Reason,
		}
	}
	if errors.Is(err, codexwire.ErrClosed) {
		return errOpenAIWSConnClosed
	}
	return err
}

// codexWireTLSProfileName resolves the ClientHello profile for the codex WS lane.
// Account extras may override ("codex_tls_profile": "rustls"|"nodejs24"|"none").
func codexWireTLSProfileName(account *Account) string {
	if account != nil {
		if name := strings.TrimSpace(account.GetExtraString("codex_tls_profile")); name != "" {
			return name
		}
	}
	return "rustls"
}

// dialOpenAIWSForAccount routes Codex OAuth WebSocket connections through codexwire
// (rustls ClientHello + Codex CLI handshake header order) when enabled, while keeping
// injected test mock dialers and non-Codex/plaintext-proxy routes on fallback.
func dialOpenAIWSForAccount(ctx context.Context, cfg *config.Config, req openAIWSAcquireRequest, headers http.Header, fallback openAIWSClientDialer) (openAIWSClientConn, int, http.Header, error) {
	// Respect custom/mock dialers injected by tests rather than bypassing them.
	if fallback != nil {
		if _, isDefault := fallback.(*coderOpenAIWSClientDialer); !isDefault {
			return fallback.Dial(ctx, req.WSURL, headers, req.ProxyURL)
		}
	}
	target, _ := url.Parse(req.WSURL)
	plaintextProxy := target != nil && (target.Scheme == "ws" || target.Scheme == "http") && strings.TrimSpace(req.ProxyURL) != ""
	if plaintextProxy || cfg == nil || !cfg.Gateway.OpenAIWS.ExactFidelityEnabled || req.Account == nil || !req.Account.IsOpenAI() || !req.Account.UsesOpenAICodexProtocol() {
		return fallback.Dial(ctx, req.WSURL, headers, req.ProxyURL)
	}

	ordered, leftover := codexwire.SplitCodexWSHeaders(headers)
	ordered = append(ordered, leftover...)

	var profile *tlsfingerprint.Profile
	if name := codexWireTLSProfileName(req.Account); name != "none" {
		profile = tlsfingerprint.BuiltinProfile(name)
		if profile == nil {
			profile = tlsfingerprint.BuiltinProfile("rustls")
		}
	}
	if isCodexOAuthAccount(req.Account) {
		var err error
		profile, err = codexwire.WithCodexCustomCA(profile)
		if err != nil {
			return nil, 0, nil, err
		}
	}
	timeout := 15 * time.Second
	if cfg.Gateway.OpenAIWS.DialTimeoutSeconds > 0 {
		timeout = time.Duration(cfg.Gateway.OpenAIWS.DialTimeoutSeconds) * time.Second
	}
	wsConn, res, err := codexwire.DialWS(ctx, req.WSURL, ordered, req.ProxyURL, codexwire.DialOptions{
		TLSProfile:       profile,
		HandshakeTimeout: timeout,
	})
	if err != nil {
		status := 0
		var respHeaders http.Header
		var body []byte
		if res != nil {
			status = res.StatusCode
			respHeaders = res.Headers
			body = res.Body
		}
		return nil, status, respHeaders, &openAIWSHandshakeError{Body: body, Err: err}
	}
	return &codexWireClientConn{conn: wsConn}, 0, res.Headers, nil
}
