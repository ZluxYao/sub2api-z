package builtinmonitor

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
)

type accountTransportKey struct {
	accountID  int64
	proxy      string
	tlsProfile string
}

type transportPool struct {
	mu             sync.Mutex
	entries        map[string]*http.Transport
	order          []string
	accountEntries map[accountTransportKey]closeIdleTransport
	accountOrder   []accountTransportKey
	rootCAs        *x509.CertPool
}

func newTransportPool() *transportPool {
	return &transportPool{
		entries:        map[string]*http.Transport{},
		accountEntries: map[accountTransportKey]closeIdleTransport{},
	}
}

func (p *transportPool) accountClient(accountID int64, proxy string, tlsProfile string) (*http.Client, error) {
	if tlsProfile == "" {
		tlsProfile = tlsProfileRustls
	}
	key := accountTransportKey{accountID: accountID, proxy: strings.TrimSpace(proxy), tlsProfile: tlsProfile}
	p.mu.Lock()
	defer p.mu.Unlock()
	t := p.accountEntries[key]
	if t == nil {
		built, err := buildCodexTransport(key.proxy, key.tlsProfile, p.rootCAs)
		if err != nil {
			return nil, err
		}
		if len(p.accountOrder) >= 256 {
			oldest := p.accountOrder[0]
			if prev := p.accountEntries[oldest]; prev != nil {
				prev.CloseIdleConnections()
			}
			delete(p.accountEntries, oldest)
			p.accountOrder = p.accountOrder[1:]
		}
		p.accountEntries[key] = built
		p.accountOrder = append(p.accountOrder, key)
		t = built
	}
	return &http.Client{Transport: t, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, nil
}

func (p *transportPool) evictAccount(accountID int64) {
	if p == nil || accountID <= 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	kept := p.accountOrder[:0]
	for _, k := range p.accountOrder {
		if k.accountID == accountID {
			if t := p.accountEntries[k]; t != nil {
				t.CloseIdleConnections()
			}
			delete(p.accountEntries, k)
			continue
		}
		kept = append(kept, k)
	}
	p.accountOrder = kept
}
func (p *transportPool) client(proxy string) (*http.Client, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	t := p.entries[proxy]
	if t == nil {
		t = &http.Transport{DialContext: (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext, ForceAttemptHTTP2: true, MaxIdleConns: 32, MaxIdleConnsPerHost: 8, IdleConnTimeout: 90 * time.Second, TLSHandshakeTimeout: 15 * time.Second, ResponseHeaderTimeout: 120 * time.Second, ExpectContinueTimeout: time.Second}
		// Forward is a byte-preserving transport: do not silently decompress a
		// response and alter its Content-Encoding/Content-Length headers.
		t.DisableCompression = true
		if proxy != "" {
			u, err := url.Parse(proxy)
			if err != nil || u.Host == "" {
				return nil, errors.New("代理地址无效")
			}
			switch u.Scheme {
			case "http", "https", "socks5", "socks5h":
			default:
				return nil, errors.New("代理协议不支持")
			}
			t.Proxy = http.ProxyURL(u)
		}
		if len(p.order) >= 64 {
			key := p.order[0]
			p.entries[key].CloseIdleConnections()
			delete(p.entries, key)
			p.order = p.order[1:]
		}
		p.entries[proxy] = t
		p.order = append(p.order, proxy)
	}
	return &http.Client{Transport: t, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, nil
}
func fromHeaders(headers map[string]*pluginv1.HeaderValues) http.Header {
	out := http.Header{}
	for k, v := range headers {
		if v != nil {
			for _, value := range v.Values {
				out.Add(k, value)
			}
		}
	}
	return out
}
func toHeaders(headers http.Header) map[string]*pluginv1.HeaderValues {
	out := map[string]*pluginv1.HeaderValues{}
	for k, v := range headers {
		out[k] = &pluginv1.HeaderValues{Values: append([]string{}, v...)}
	}
	return out
}

// Forward preserves HTTP status, duplicate headers and streaming bodies. Once Do
// begins, failures conservatively report request_sent=true to prevent replay.
func (s *Service) Forward(stream pluginv1.TransportPlugin_ForwardServer) (err error) {
	defer s.guard("出站转发", func() { err = errors.New("插件转发内部错误") })
	fail := func(message string, sent bool) error {
		return stream.Send(&pluginv1.ForwardResponse{Frame: &pluginv1.ForwardResponse_Error{Error: &pluginv1.ForwardResponseError{Code: "MONITOR_TRANSPORT", Message: message, RequestSent: sent}}})
	}
	first, err := stream.Recv()
	if err != nil {
		return err
	}
	start := first.GetStart()
	if start == nil || start.Platform != "openai" || start.AccountType != "oauth" {
		return fail("请求元数据无效", false)
	}
	fpCfg := s.fingerprintConfig()
	resolved := fpCfg.resolveForAccount(start.AccountId)
	var client *http.Client
	var profile *DeviceProfile
	if resolved.Active {
		profile = s.fingerprints.getOrCreateForPlatform(stream.Context(), s.hostClient(), start.AccountId, resolved.Platform)
		client, err = s.pool.accountClient(start.AccountId, start.ProxyUrl, resolved.Config.TLSProfile)
	} else {
		client, err = s.pool.client(start.ProxyUrl)
	}
	if err != nil {
		return fail("代理配置无效", false)
	}
	ctx, cancel := context.WithCancel(stream.Context())
	defer cancel()
	srcHeaders := fromHeaders(start.Headers)
	switched := resolved.Active && resolved.Config.PurifyOnSwitch && s.switches.isCrossAccount(srcHeaders.Get("X-Codex-Turn-State"), start.AccountId, time.Now())

	shouldAlignBody := resolved.Active && resolved.Config.ClientFeatures && start.HasBody &&
		classifyCodexEndpoint(start.Url) == codexEndpointResponses &&
		strings.TrimSpace(srcHeaders.Get("Content-Encoding")) == "" &&
		(start.ContentLength <= 0 || start.ContentLength <= codexMaxClientMetadataBodyBytes)

	var body io.Reader
	var contentLength = start.ContentLength
	var hints codexHeaderHints
	hints.Switched = switched
	// Never forward sub2api's internal "<timestamp>-<accountID>" start.RequestId as
	// X-Client-Request-Id or client_metadata.turn_id; only accept valid UUIDs.
	if looksLikeUUID(start.RequestId) {
		hints.RequestID = start.RequestId
	}
	hints.Template = resolved.Template
	bodyClientFeaturesApplied := false
	hadIncomingAcceptEncoding := strings.TrimSpace(srcHeaders.Get("Accept-Encoding")) != ""

	var reader *io.PipeReader
	var writer *io.PipeWriter
	startBodyPump := func(firstChunk []byte, alreadyEOF bool) {
		if alreadyEOF {
			if len(firstChunk) > 0 {
				body = bytes.NewReader(firstChunk)
			}
			return
		}
		reader, writer = io.Pipe()
		if len(firstChunk) > 0 {
			body = io.MultiReader(bytes.NewReader(firstChunk), reader)
		} else {
			body = reader
		}
		go func() {
			defer s.guard("出站转发读取", func() { writer.CloseWithError(errors.New("插件转发内部错误")); cancel() })
			for {
				frame, err := stream.Recv()
				if err != nil {
					writer.CloseWithError(io.ErrUnexpectedEOF)
					cancel()
					return
				}
				switch f := frame.Frame.(type) {
				case *pluginv1.ForwardRequest_BodyChunk:
					if !start.HasBody {
						writer.CloseWithError(errors.New("unexpected body"))
						cancel()
						return
					}
					if _, err = writer.Write(f.BodyChunk); err != nil {
						return
					}
				case *pluginv1.ForwardRequest_BodyEnd:
					if !f.BodyEnd {
						writer.CloseWithError(io.ErrUnexpectedEOF)
						cancel()
						return
					}
					writer.Close()
					return
				default:
					writer.CloseWithError(errors.New("invalid frame"))
					cancel()
					return
				}
			}
		}()
	}

	if shouldAlignBody {
		var buf bytes.Buffer
		exceeded := false
		for {
			frame, recvErr := stream.Recv()
			if recvErr != nil {
				return recvErr
			}
			switch f := frame.Frame.(type) {
			case *pluginv1.ForwardRequest_BodyChunk:
				buf.Write(f.BodyChunk)
				if buf.Len() > codexMaxClientMetadataBodyBytes {
					exceeded = true
				}
			case *pluginv1.ForwardRequest_BodyEnd:
				if !f.BodyEnd {
					return fail("请求体未正常结束", false)
				}
				raw := buf.Bytes()
				_, originator, _ := resolved.Config.resolveIdentity(profile, srcHeaders)
				sessionID := firstNonEmpty(
					strings.TrimSpace(srcHeaders.Get("Session-Id")),
					strings.TrimSpace(srcHeaders.Get("Session_id")),
					strings.TrimSpace(srcHeaders.Get("Conversation_id")),
				)
				aligned, model, tier, cacheKey, modified := alignCodexRequestBody(
					raw, resolved.Config, profile, originator, sessionID, hints.RequestID, isCodexGuardianSampler(srcHeaders),
				)
				bodyClientFeaturesApplied = modified
				hints.Model = model
				hints.ServiceTier = tier
				if hints.SessionID == "" {
					hints.SessionID = cacheKey
				}
				if modified {
					contentLength = int64(len(aligned))
				} else {
					contentLength = int64(len(raw))
				}
				body = bytes.NewReader(aligned)
				goto bodyReady
			default:
				return fail("请求帧无效", false)
			}
			if exceeded {
				startBodyPump(buf.Bytes(), false)
				goto bodyReady
			}
		}
	} else {
		startBodyPump(nil, !start.HasBody)
	}
bodyReady:
	if reader != nil {
		defer reader.Close()
	}
	if writer != nil {
		defer writer.Close()
	}

	req, err := http.NewRequestWithContext(ctx, start.Method, start.Url, body)
	if err != nil || (req.URL.Scheme != "https" && req.URL.Scheme != "http") {
		return fail("请求 URL 无效", false)
	}
	req.Host = start.Host
	if resolved.Active {
		req.Header = http.Header{}
		applyCodexFingerprintHeaders(req.Header, srcHeaders, start.Url, resolved.Config, profile, hints)
	} else {
		req.Header = srcHeaders
	}
	if s.fpCapture.isOutboundArmed(start.AccountId) {
		tplName, tlsMode, installID := "", "off", ""
		if resolved.Active {
			tlsMode = resolved.Config.TLSProfile
		}
		if resolved.Template != nil {
			tplName = resolved.Template.Name
		}
		if profile != nil {
			installID = profile.InstallationID
		}
		s.fpCapture.recordOutbound(OutboundFingerprintCapture{
			Source:                "forward",
			Endpoint:              sanitizeEndpointForCapture(start.Url),
			AccountID:             start.AccountId,
			FingerprintActive:     resolved.Active,
			RuleSource:            resolved.Source,
			Platform:              resolved.Platform,
			TemplateName:          tplName,
			TLSProfile:            tlsMode,
			Switched:              switched,
			ClientFeaturesApplied: bodyClientFeaturesApplied,
			UserAgent:             req.Header.Get("User-Agent"),
			Originator:            req.Header.Get("Originator"),
			Version:               req.Header.Get("Version"),
			InstallationID:        installID,
			Headers:               sanitizeCapturedHeaders(req.Header),
		})
	}
	if start.HasBody {
		req.ContentLength = contentLength
	}
	capture := s.begin503(start.Method, req.URL.Path, start.AccountId, req.Header)
	defer capture.finish()
	if capture != nil && start.HasBody && req.Body != nil {
		req.Body = io.NopCloser(capture503Reader{Reader: req.Body, c: capture})
	}
	// Only once request headers reach the upstream can it act on the request.
	// Before that (proxy/DNS/TCP/TLS failure) the host may safely fail over.
	var wrote atomic.Bool
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{WroteHeaders: func() { wrote.Store(true) }}))
	started := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		if stream.Context().Err() != nil {
			return stream.Context().Err() // host/client went away; not an upstream fault
		}
		return fail(transportFailure(err, start.ProxyUrl, wrote.Load()), wrote.Load())
	}
	defer resp.Body.Close()
	if !hadIncomingAcceptEncoding && resolved.Active && strings.TrimSpace(req.Header.Get("Accept-Encoding")) != "" {
		decodeCompressedResponse(resp)
	}
	if resolved.Active && resolved.Config.PurifyOnSwitch {
		if ts := resp.Header.Get("X-Codex-Turn-State"); ts != "" {
			s.switches.record(ts, start.AccountId, time.Now())
		}
	}
	capture.responseStart(resp)
	err = stream.Send(&pluginv1.ForwardResponse{Frame: &pluginv1.ForwardResponse_Start{Start: &pluginv1.ForwardResponseStart{StatusCode: int32(resp.StatusCode), Status: resp.Status, Protocol: resp.Proto, ProtocolMajor: int32(resp.ProtoMajor), ProtocolMinor: int32(resp.ProtoMinor), Headers: toHeaders(resp.Header), ContentLength: resp.ContentLength}}})
	if err != nil {
		return err
	}
	buf := make([]byte, 32*1024)
	var received int64
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			received += int64(n)
			capture.responseChunk(buf[:n])
			if err := stream.Send(&pluginv1.ForwardResponse{Frame: &pluginv1.ForwardResponse_BodyChunk{BodyChunk: append([]byte{}, buf[:n]...)}}); err != nil {
				return err
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return fail("读取上游响应失败", true)
		}
	}
	return stream.Send(&pluginv1.ForwardResponse{Frame: &pluginv1.ForwardResponse_End{End: &pluginv1.ForwardResponseEnd{BytesReceived: received, DurationMs: time.Since(started).Milliseconds()}}})
}

// transportFailure names the failing stage and keeps the sanitized cause, so
// Ops logs show whether the proxy, TLS or the upstream itself failed.
func transportFailure(err error, proxy string, sent bool) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err // drop the upstream URL
	}
	raw := err.Error()
	lower := strings.ToLower(raw)
	var ne net.Error
	timeout := errors.As(err, &ne) && ne.Timeout()
	stage := "上游连接失败"
	switch {
	case strings.Contains(lower, "awaiting response headers"):
		stage = "等待上游响应头超时（120 秒）"
	case strings.Contains(lower, "proxyconnect") || strings.Contains(lower, "socks"):
		stage = "代理连接失败"
	case strings.Contains(lower, "tls handshake"):
		stage = "TLS 握手失败"
		if timeout {
			stage = "TLS 握手超时"
		}
	case strings.Contains(lower, "dial tcp") || strings.Contains(lower, "no such host"):
		stage = "连接上游失败"
	case sent:
		stage = "上游未返回响应头即断开"
	}
	if timeout && !strings.Contains(stage, "超时") {
		stage += "（超时）"
	}
	if u, e := url.Parse(proxy); e == nil && u.User != nil {
		if pw, ok := u.User.Password(); ok && pw != "" {
			raw = strings.ReplaceAll(raw, pw, "***")
		}
		if name := u.User.Username(); name != "" {
			raw = strings.ReplaceAll(raw, name, "***")
		}
	}
	state := "请求未发出"
	if sent {
		state = "请求已发出"
	}
	return stage + "，" + state + ": " + sanitizeDetail(clip(raw, 300))
}
