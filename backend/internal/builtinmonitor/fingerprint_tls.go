package builtinmonitor

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	utls "github.com/refraction-networking/utls"
	"golang.org/x/net/http2"
	"golang.org/x/net/proxy"
)

// normalizeProxyURLForCodex upgrades socks5:// to socks5h:// so hostnames are
// resolved through the proxy rather than leaking local DNS, matching vm2api.
func normalizeProxyURLForCodex(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil, errors.New("代理地址无效")
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "socks5h":
	case "socks5":
		u.Scheme = "socks5h"
	default:
		return nil, errors.New("代理协议不支持")
	}
	return u, nil
}

// newRustlsCodexClientHelloSpec builds a fresh ClientHelloSpec matching official
// codex-rs (reqwest 0.12 + rustls 0.23 aws_lc_rs) on every handshake so concurrent
// TLS handshakes never share mutable extension state.
func newRustlsCodexClientHelloSpec(alpn []string) *utls.ClientHelloSpec {
	if len(alpn) == 0 {
		alpn = []string{"h2", "http/1.1"}
	}
	return &utls.ClientHelloSpec{
		TLSVersMin: utls.VersionTLS12,
		TLSVersMax: utls.VersionTLS13,
		CipherSuites: []uint16{
			utls.TLS_AES_256_GCM_SHA384,
			utls.TLS_AES_128_GCM_SHA256,
			utls.TLS_CHACHA20_POLY1305_SHA256,
			utls.TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384,
			utls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256,
			utls.TLS_ECDHE_ECDSA_WITH_CHACHA20_POLY1305_SHA256,
			utls.TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384,
			utls.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256,
			utls.TLS_ECDHE_RSA_WITH_CHACHA20_POLY1305_SHA256,
		},
		CompressionMethods: []uint8{0},
		Extensions: []utls.TLSExtension{
			&utls.SNIExtension{},
			&utls.SupportedPointsExtension{SupportedPoints: []byte{0}},
			&utls.SupportedCurvesExtension{Curves: []utls.CurveID{
				utls.X25519,
				utls.CurveP256,
				utls.CurveP384,
			}},
			&utls.SessionTicketExtension{},
			&utls.ALPNExtension{AlpnProtocols: append([]string(nil), alpn...)},
			&utls.SignatureAlgorithmsExtension{SupportedSignatureAlgorithms: []utls.SignatureScheme{
				utls.ECDSAWithP256AndSHA256,
				utls.ECDSAWithP384AndSHA384,
				utls.ECDSAWithP521AndSHA512,
				utls.Ed25519,
				utls.PSSWithSHA256,
				utls.PSSWithSHA384,
				utls.PSSWithSHA512,
				utls.PKCS1WithSHA256,
				utls.PKCS1WithSHA384,
				utls.PKCS1WithSHA512,
			}},
			&utls.ExtendedMasterSecretExtension{},
			&utls.SupportedVersionsExtension{Versions: []uint16{
				utls.VersionTLS13,
				utls.VersionTLS12,
			}},
			&utls.PSKKeyExchangeModesExtension{Modes: []uint8{utls.PskModeDHE}},
			&utls.KeyShareExtension{KeyShares: []utls.KeyShare{
				{Group: utls.X25519},
			}},
		},
	}
}

type closeIdleTransport interface {
	http.RoundTripper
	CloseIdleConnections()
}

// codexInfraCookieJar stores ONLY Cloudflare service cookies and OpenAI's __oailb
// routing cookie for https://chatgpt.com (and subdomains), scoped per account
// transport pool so accounts never cross-contaminate cookies.
type codexInfraCookieJar struct {
	mu      sync.Mutex
	cookies map[string]infraCookieEntry
}

type infraCookieEntry struct {
	name      string
	value     string
	path      string
	expiresAt time.Time
	hasExpiry bool
}

func newCodexInfraCookieJar() *codexInfraCookieJar {
	return &codexInfraCookieJar{cookies: map[string]infraCookieEntry{}}
}

func isAllowedCodexInfraCookieName(name string) bool {
	switch strings.TrimSpace(name) {
	case "__cf_bm", "__cflb", "__cfruid", "__cfseq", "__cfwaitingroom",
		"__oailb", "_cfuvid", "cf_clearance", "cf_ob_info", "cf_use_ob":
		return true
	}
	return strings.HasPrefix(strings.TrimSpace(name), "cf_chl_")
}

func isAllowedChatGPTCookieURL(u *url.URL) bool {
	if u == nil || !strings.EqualFold(u.Scheme, "https") {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	return host == "chatgpt.com" || strings.HasSuffix(host, ".chatgpt.com")
}

func cookiePathMatches(reqPath, cookiePath string) bool {
	if cookiePath == "" || cookiePath == "/" {
		return true
	}
	if reqPath == "" {
		reqPath = "/"
	}
	if reqPath == cookiePath {
		return true
	}
	if strings.HasPrefix(reqPath, cookiePath) {
		if strings.HasSuffix(cookiePath, "/") || reqPath[len(cookiePath)] == '/' {
			return true
		}
	}
	return false
}

func (j *codexInfraCookieJar) applyToRequest(req *http.Request) {
	if j == nil || req == nil || !isAllowedChatGPTCookieURL(req.URL) {
		return
	}
	now := time.Now()
	j.mu.Lock()
	var pairs []string
	present := map[string]bool{}
	for k, c := range j.cookies {
		if c.hasExpiry && !c.expiresAt.After(now) {
			delete(j.cookies, k)
			continue
		}
		if !cookiePathMatches(req.URL.Path, c.path) {
			continue
		}
		pairs = append(pairs, c.name+"="+c.value)
		present[c.name] = true
	}
	j.mu.Unlock()
	if len(pairs) == 0 {
		return
	}
	existing := strings.TrimSpace(req.Header.Get("Cookie"))
	if existing != "" {
		var merged []string
		for _, part := range strings.Split(existing, ";") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if name, _, ok := strings.Cut(part, "="); ok && present[strings.TrimSpace(name)] {
				continue
			}
			merged = append(merged, part)
		}
		merged = append(merged, pairs...)
		req.Header.Set("Cookie", strings.Join(merged, "; "))
	} else {
		req.Header.Set("Cookie", strings.Join(pairs, "; "))
	}
}

func (j *codexInfraCookieJar) ingestResponse(u *url.URL, resp *http.Response) {
	if j == nil || resp == nil || !isAllowedChatGPTCookieURL(u) {
		return
	}
	setCookies := resp.Cookies()
	if len(setCookies) == 0 {
		return
	}
	now := time.Now()
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, c := range setCookies {
		if c == nil || !isAllowedCodexInfraCookieName(c.Name) || len(c.Value) > 4096 {
			continue
		}
		path := c.Path
		if path == "" {
			path = "/"
		}
		key := c.Name + "\x00" + path
		if c.MaxAge < 0 || (!c.Expires.IsZero() && !c.Expires.After(now)) {
			delete(j.cookies, key)
			continue
		}
		if len(j.cookies) >= 32 {
			if _, exists := j.cookies[key]; !exists {
				continue
			}
		}
		entry := infraCookieEntry{name: c.Name, value: c.Value, path: path}
		if c.MaxAge > 0 {
			entry.expiresAt = now.Add(time.Duration(c.MaxAge) * time.Second)
			entry.hasExpiry = true
		} else if !c.Expires.IsZero() {
			entry.expiresAt = c.Expires
			entry.hasExpiry = true
		}
		j.cookies[key] = entry
	}
}

type cookieJarTransport struct {
	base closeIdleTransport
	jar  *codexInfraCookieJar
}

func (c *cookieJarTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	outReq := req
	if c.jar != nil && req != nil && isAllowedChatGPTCookieURL(req.URL) {
		clone := req.Clone(req.Context())
		c.jar.applyToRequest(clone)
		outReq = clone
	}
	resp, err := c.base.RoundTrip(outReq)
	if err == nil && c.jar != nil && outReq != nil {
		c.jar.ingestResponse(outReq.URL, resp)
	}
	return resp, err
}

func (c *cookieJarTransport) CloseIdleConnections() {
	if c != nil && c.base != nil {
		c.base.CloseIdleConnections()
	}
}

// codexUTLSTransport performs per-account isolated HTTP/2 + HTTP/1.1 requests
// with custom uTLS ClientHello fingerprints (official codex-rs rustls or Chrome)
// across direct, HTTP/HTTPS CONNECT, and SOCKS5H proxies.
type codexUTLSTransport struct {
	proxyURL   *url.URL
	tlsProfile string
	rootCAs    *x509.CertPool
	dialer     *net.Dialer

	plainHTTP *http.Transport
	h1TLS     *http.Transport
	h2        *http2.Transport

	mu          sync.Mutex
	h2Conns     map[string]*http2.ClientConn
	preferH1    map[string]bool
	idleTimeout time.Duration
}

func buildCodexTransport(proxyRaw string, tlsProfile string, rootCAs *x509.CertPool) (closeIdleTransport, error) {
	proxyURL, err := normalizeProxyURLForCodex(proxyRaw)
	if err != nil {
		return nil, err
	}
	jar := newCodexInfraCookieJar()
	dialer := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	if tlsProfile == tlsProfileOff {
		t := &http.Transport{
			DialContext:           dialer.DialContext,
			ForceAttemptHTTP2:     true,
			MaxIdleConns:          16,
			MaxIdleConnsPerHost:   8,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   15 * time.Second,
			ResponseHeaderTimeout: 120 * time.Second,
			ExpectContinueTimeout: time.Second,
			DisableCompression:    true,
		}
		if rootCAs != nil {
			t.TLSClientConfig = &tls.Config{RootCAs: rootCAs}
		}
		if proxyURL != nil {
			t.Proxy = http.ProxyURL(proxyURL)
		}
		return &cookieJarTransport{base: t, jar: jar}, nil
	}

	ct := &codexUTLSTransport{
		proxyURL:    proxyURL,
		tlsProfile:  tlsProfile,
		rootCAs:     rootCAs,
		dialer:      dialer,
		h2Conns:     map[string]*http2.ClientConn{},
		preferH1:    map[string]bool{},
		idleTimeout: 90 * time.Second,
	}
	ct.plainHTTP = &http.Transport{
		DialContext:           dialer.DialContext,
		MaxIdleConns:          16,
		MaxIdleConnsPerHost:   8,
		IdleConnTimeout:       90 * time.Second,
		ResponseHeaderTimeout: 120 * time.Second,
		ExpectContinueTimeout: time.Second,
		DisableCompression:    true,
	}
	if proxyURL != nil {
		ct.plainHTTP.Proxy = http.ProxyURL(proxyURL)
	}
	ct.h1TLS = &http.Transport{
		DialTLSContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return ct.dialUTLS(ctx, network, addr, []string{"http/1.1"})
		},
		MaxIdleConns:          16,
		MaxIdleConnsPerHost:   8,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 120 * time.Second,
		ExpectContinueTimeout: time.Second,
		DisableCompression:    true,
	}
	ct.h2 = &http2.Transport{
		DisableCompression: true,
		ReadIdleTimeout:    30 * time.Second,
		PingTimeout:        15 * time.Second,
	}
	return &cookieJarTransport{base: ct, jar: jar}, nil
}

func (ct *codexUTLSTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req == nil || req.URL == nil {
		return nil, errors.New("请求 URL 无效")
	}
	if !strings.EqualFold(req.URL.Scheme, "https") {
		return ct.plainHTTP.RoundTrip(req)
	}
	addr := canonicalHTTPSAddr(req.URL)

	ct.mu.Lock()
	h1Only := ct.preferH1[addr]
	existing := ct.h2Conns[addr]
	ct.mu.Unlock()

	if h1Only {
		return ct.h1TLS.RoundTrip(req)
	}
	if existing != nil && existing.CanTakeNewRequest() {
		resp, err := existing.RoundTrip(req)
		if !errors.Is(err, http2.ErrNoCachedConn) {
			return resp, err
		}
	}

	uconn, err := ct.dialUTLS(req.Context(), "tcp", addr, []string{"h2", "http/1.1"})
	if err != nil {
		return nil, err
	}
	if uconn.ConnectionState().NegotiatedProtocol == "h2" {
		cc, err := ct.h2.NewClientConn(uconn)
		if err != nil {
			_ = uconn.Close()
			return nil, err
		}
		var retire *http2.ClientConn
		ct.mu.Lock()
		old := ct.h2Conns[addr]
		if old == nil || !old.CanTakeNewRequest() {
			ct.h2Conns[addr] = cc
			retire = old
		} else {
			// Another goroutine already installed a healthy pooled h2 conn;
			// serve this request on cc and retire it cleanly once idle.
			retire = cc
		}
		ct.mu.Unlock()
		if retire != nil && retire != cc {
			go func(c *http2.ClientConn) { _ = c.Shutdown(context.Background()) }(retire)
		}
		resp, rtErr := cc.RoundTrip(req)
		if retire == cc {
			go func(c *http2.ClientConn) { _ = c.Shutdown(context.Background()) }(cc)
		}
		return resp, rtErr
	}

	// Upstream negotiated HTTP/1.1 (no h2 ALPN): serve this request on the
	// already-handshaken uTLS conn via a one-shot DialTLSContext and cache h1 preference.
	ct.mu.Lock()
	ct.preferH1[addr] = true
	ct.mu.Unlock()
	var used sync.Once
	oneshot := &http.Transport{
		DialTLSContext: func(ctx context.Context, network, a string) (net.Conn, error) {
			var c net.Conn
			used.Do(func() { c = uconn })
			if c != nil {
				return c, nil
			}
			return ct.dialUTLS(ctx, network, a, []string{"http/1.1"})
		},
		DisableKeepAlives:     true,
		ResponseHeaderTimeout: 120 * time.Second,
		ExpectContinueTimeout: time.Second,
		DisableCompression:    true,
	}
	resp, err := oneshot.RoundTrip(req)
	if err != nil {
		_ = uconn.Close()
	}
	return resp, err
}

func (ct *codexUTLSTransport) CloseIdleConnections() {
	if ct == nil {
		return
	}
	if ct.plainHTTP != nil {
		ct.plainHTTP.CloseIdleConnections()
	}
	if ct.h1TLS != nil {
		ct.h1TLS.CloseIdleConnections()
	}
	ct.mu.Lock()
	conns := make([]*http2.ClientConn, 0, len(ct.h2Conns))
	for k, cc := range ct.h2Conns {
		conns = append(conns, cc)
		delete(ct.h2Conns, k)
	}
	ct.mu.Unlock()
	for _, cc := range conns {
		_ = cc.Shutdown(context.Background())
	}
}

func (ct *codexUTLSTransport) dialUTLS(ctx context.Context, network, addr string, alpn []string) (*utls.UConn, error) {
	rawConn, err := ct.dialRaw(ctx, network, addr)
	if err != nil {
		return nil, err
	}
	hostname := addr
	if h, _, splitErr := net.SplitHostPort(addr); splitErr == nil {
		hostname = h
	}
	cfg := &utls.Config{
		ServerName: hostname,
		RootCAs:    ct.rootCAs,
		NextProtos: alpn,
	}
	var uconn *utls.UConn
	if ct.tlsProfile == tlsProfileChrome {
		if len(alpn) == 1 && alpn[0] == "http/1.1" {
			uconn = utls.UClient(rawConn, cfg, utls.HelloChrome_Auto)
			if spec, specErr := utls.UTLSIdToSpec(utls.HelloChrome_Auto); specErr == nil {
				for _, ext := range spec.Extensions {
					if a, ok := ext.(*utls.ALPNExtension); ok {
						a.AlpnProtocols = []string{"http/1.1"}
					}
				}
				uconn = utls.UClient(rawConn, cfg, utls.HelloCustom)
				if applyErr := uconn.ApplyPreset(&spec); applyErr != nil {
					_ = rawConn.Close()
					return nil, applyErr
				}
			}
		} else {
			uconn = utls.UClient(rawConn, cfg, utls.HelloChrome_Auto)
		}
	} else {
		uconn = utls.UClient(rawConn, cfg, utls.HelloCustom)
		if applyErr := uconn.ApplyPreset(newRustlsCodexClientHelloSpec(alpn)); applyErr != nil {
			_ = rawConn.Close()
			return nil, applyErr
		}
	}
	hsCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := uconn.HandshakeContext(hsCtx); err != nil {
		_ = rawConn.Close()
		return nil, fmt.Errorf("tls handshake: %w", err)
	}
	return uconn, nil
}

func (ct *codexUTLSTransport) dialRaw(ctx context.Context, network, addr string) (net.Conn, error) {
	if ct.proxyURL == nil {
		return ct.dialer.DialContext(ctx, network, addr)
	}
	scheme := strings.ToLower(ct.proxyURL.Scheme)
	switch scheme {
	case "socks5", "socks5h":
		var auth *proxy.Auth
		if ct.proxyURL.User != nil {
			pw, _ := ct.proxyURL.User.Password()
			auth = &proxy.Auth{User: ct.proxyURL.User.Username(), Password: pw}
		}
		d, err := proxy.SOCKS5("tcp", ct.proxyURL.Host, auth, ct.dialer)
		if err != nil {
			return nil, fmt.Errorf("socks5 proxy: %w", err)
		}
		if cd, ok := d.(proxy.ContextDialer); ok {
			return cd.DialContext(ctx, network, addr)
		}
		return d.Dial(network, addr)
	case "http", "https":
		return ct.dialHTTPConnect(ctx, addr, scheme == "https")
	default:
		return nil, errors.New("代理协议不支持")
	}
}

func (ct *codexUTLSTransport) dialHTTPConnect(ctx context.Context, targetAddr string, proxyTLS bool) (net.Conn, error) {
	proxyAddr := ct.proxyURL.Host
	if _, _, err := net.SplitHostPort(proxyAddr); err != nil {
		if proxyTLS {
			proxyAddr = net.JoinHostPort(proxyAddr, "443")
		} else {
			proxyAddr = net.JoinHostPort(proxyAddr, "80")
		}
	}
	conn, err := ct.dialer.DialContext(ctx, "tcp", proxyAddr)
	if err != nil {
		return nil, fmt.Errorf("proxyconnect: %w", err)
	}
	if proxyTLS {
		host, _, _ := net.SplitHostPort(proxyAddr)
		tlsConn := tls.Client(conn, &tls.Config{ServerName: host, RootCAs: ct.rootCAs})
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("proxyconnect tls handshake: %w", err)
		}
		conn = tlsConn
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	var reqBuf strings.Builder
	reqBuf.WriteString("CONNECT ")
	reqBuf.WriteString(targetAddr)
	reqBuf.WriteString(" HTTP/1.1\r\nHost: ")
	reqBuf.WriteString(targetAddr)
	reqBuf.WriteString("\r\n")
	if ct.proxyURL.User != nil {
		pw, _ := ct.proxyURL.User.Password()
		cred := base64.StdEncoding.EncodeToString([]byte(ct.proxyURL.User.Username() + ":" + pw))
		reqBuf.WriteString("Proxy-Authorization: Basic ")
		reqBuf.WriteString(cred)
		reqBuf.WriteString("\r\n")
	}
	reqBuf.WriteString("\r\n")
	if _, err := io.WriteString(conn, reqBuf.String()); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("proxyconnect: %w", err)
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("proxyconnect: %w", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_ = conn.Close()
		return nil, fmt.Errorf("proxyconnect: status %s", resp.Status)
	}
	_ = conn.SetDeadline(time.Time{})
	if br.Buffered() > 0 {
		return &bufferedConn{Conn: conn, r: br}, nil
	}
	return conn, nil
}

type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (b *bufferedConn) Read(p []byte) (int, error) { return b.r.Read(p) }

func canonicalHTTPSAddr(u *url.URL) string {
	host := u.Host
	if _, _, err := net.SplitHostPort(host); err == nil {
		return host
	}
	return net.JoinHostPort(host, "443")
}
