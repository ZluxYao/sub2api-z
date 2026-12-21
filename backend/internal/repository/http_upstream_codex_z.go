package repository

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/codexwire"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// sub2api-z: Codex CLI HTTP/1.1 & HTTP/2 保真出站辅助实现（独立文件，保持 http_upstream.go 最小侵入）

// appendCodexResponseEncoding advertises zstd,gzip response decoders for source-build
// Codex CLI requests after application headers and before transport framing headers.
func appendCodexResponseEncoding(req *http.Request, ordered []codexwire.HeaderKV) []codexwire.HeaderKV {
	path := strings.TrimRight(req.URL.Path, "/")
	switch {
	case req.Method == http.MethodGet && strings.HasSuffix(path, "/codex/models"):
	case req.Method == http.MethodPost && (strings.HasSuffix(path, "/codex/responses") || path == "/oauth/token"):
	default:
		return ordered
	}
	if !service.IsCodexSourceBuildHTTPIdentity(req.Header) {
		return ordered
	}
	for _, field := range ordered {
		if field.Name == "range" || field.Name == "accept-encoding" {
			return ordered
		}
	}
	return append(ordered, codexwire.HeaderKV{Name: "accept-encoding", Value: "zstd,gzip"})
}

// doCodexH1Uncontrolled routes a codex-lane request through the raw HTTP/1.1
// client: OpenSSL-profile ClientHello without ALPN, hyper h1 header order and
// casing, and one fresh connection per request — matching official Linux Codex CLI.
func (s *httpUpstreamService) doCodexH1Uncontrolled(req *http.Request, proxyURL string, profile *tlsfingerprint.Profile, upstreamProfile service.HTTPUpstreamProfile) (*http.Response, error) {
	body, err := readReplayableBody(req)
	if err != nil {
		return nil, err
	}
	ordered := codexwire.OrderCodexHTTPHeadersForPath(req.URL.Path, req.Header)
	ordered = appendCodexResponseEncoding(req, ordered)
	filtered := ordered[:0]
	for _, kv := range ordered {
		// Framing headers are written by the transport after the user headers.
		if strings.EqualFold(kv.Name, "content-length") || strings.EqualFold(kv.Name, "transfer-encoding") || strings.EqualFold(kv.Name, "host") {
			continue
		}
		filtered = append(filtered, kv)
	}
	headerTimeout := defaultResponseHeaderTimeout
	if upstreamProfile == service.HTTPUpstreamProfileOpenAI {
		headerTimeout = 0
		if s.cfg != nil && s.cfg.Gateway.OpenAIResponseHeaderTimeout > 0 {
			headerTimeout = time.Duration(s.cfg.Gateway.OpenAIResponseHeaderTimeout) * time.Second
		}
	}
	ctx, cancel := context.WithCancel(req.Context())
	resp, err := codexwire.DoHTTP1(ctx, req.Method, req.URL.String(), filtered, body, proxyURL, codexwire.HTTP1Options{
		TLSProfile:            profile,
		DialTimeout:           defaultUpstreamDialTimeout + 5*time.Second,
		ResponseHeaderTimeout: headerTimeout,
	})
	if err != nil {
		cancel()
		return nil, err
	}
	decompressResponseBody(resp)
	resp.Request = req
	resp.Body = &cancelOnCloseBody{ReadCloser: resp.Body, cancel: cancel}
	return resp, nil
}

// readReplayableBody reads req's body, preferring GetBody so a retry can
// replay the same bytes, and restores req.Body.
func readReplayableBody(req *http.Request) ([]byte, error) {
	if req.Body == nil || req.Body == http.NoBody {
		return nil, nil
	}
	if req.GetBody != nil {
		if rc, err := req.GetBody(); err == nil {
			body, rerr := io.ReadAll(rc)
			_ = rc.Close()
			if rerr == nil {
				return body, nil
			}
		}
	}
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	req.Body = io.NopCloser(bytes.NewReader(body))
	return body, nil
}

// codexH2 懒初始化 Codex HTTP/2 保真客户端池。
func (s *httpUpstreamService) codexH2() *codexwire.H2Pool {
	s.codexH2Once.Do(func() {
		s.codexH2Pool = codexwire.NewH2Pool(codexwire.H2Options{
			Timeout: defaultUpstreamDialTimeout + 5*time.Second,
		})
	})
	return s.codexH2Pool
}

// doCodexH2Uncontrolled routes a codex-lane request through the hyper/h2
// faithful client: rustls-h2 ClientHello, h2 preface/SETTINGS, hpack encoding
// and stream multiplexing matching the official Codex reqwest+hyper stack.
func (s *httpUpstreamService) doCodexH2Uncontrolled(req *http.Request, proxyURL string, accountID int64, profile *tlsfingerprint.Profile) (*http.Response, error) {
	var body []byte
	if req.Body != nil {
		if req.GetBody != nil {
			rc, err := req.GetBody()
			if err == nil {
				body, _ = io.ReadAll(rc)
				_ = rc.Close()
			}
		}
		if body == nil {
			b, err := io.ReadAll(req.Body)
			if err != nil {
				return nil, err
			}
			body = b
			req.Body = io.NopCloser(bytes.NewReader(body))
		}
	}
	ordered := codexwire.OrderCodexHTTPHeadersForPath(req.URL.Path, req.Header)
	ordered = appendCodexResponseEncoding(req, ordered)
	// Framing headers are owned by the transport; content-length is emitted
	// from the actual body length (skip_value_index -> literal-not-indexed).
	filtered := ordered[:0]
	for _, kv := range ordered {
		if strings.EqualFold(kv.Name, "content-length") || strings.EqualFold(kv.Name, "transfer-encoding") || strings.EqualFold(kv.Name, "host") {
			continue
		}
		filtered = append(filtered, kv)
	}
	ordered = filtered
	// Hyper does not advertise a body for an empty GET/HEAD (e.g. /codex/models).
	if len(body) > 0 || (req.Method != http.MethodGet && req.Method != http.MethodHead) {
		ordered = append(ordered, codexwire.HeaderKV{Name: "content-length", Value: strconv.Itoa(len(body))})
	}

	ctx, cancel := context.WithCancel(req.Context())
	var pool *codexwire.H2Pool
	closeRequest := cancel
	var stopOwnedAbort func() bool
	if service.CodexBusinessHTTPFromContext(req.Context()) {
		// Auth and quota clients own separate persistent pools. Business API
		// and models calls instead own one fresh connection/HPACK lifetime per
		// request.
		pool = codexwire.NewH2Pool(codexwire.H2Options{Timeout: defaultUpstreamDialTimeout + 5*time.Second})
		stopOwnedAbort = context.AfterFunc(ctx, pool.CloseAll)
		closeRequest = func() { stopOwnedAbort(); cancel(); pool.CloseAll() }
	} else {
		pool = s.codexH2()
	}
	resp, err := pool.Do(ctx, req.Method, req.URL.String(), ordered, body, proxyURL, strconv.FormatInt(accountID, 10), profile)
	if err != nil {
		closeRequest()
		return nil, err
	}
	var complete func() bool
	if respBody, ok := resp.Body.(interface{ ResponseComplete() bool }); ok {
		complete = respBody.ResponseComplete
	}
	decompressResponseBody(resp)
	resp.Request = req
	if stopOwnedAbort != nil {
		resp.Body = &codexOwnedH2Body{ReadCloser: resp.Body, ctx: ctx, cancel: cancel, stopAbort: stopOwnedAbort, pool: pool, complete: complete}
	} else if complete != nil {
		resp.Body = &codexPooledH2Body{cancelOnCloseBody: cancelOnCloseBody{ReadCloser: resp.Body, cancel: closeRequest}, complete: complete}
	} else {
		resp.Body = &cancelOnCloseBody{ReadCloser: resp.Body, cancel: closeRequest}
	}
	return resp, nil
}
