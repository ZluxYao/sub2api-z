package builtinmonitor

// Capture is deliberately independent of forwarding: no host calls, request JSON parsing,
// request-body compression or unbounded allocations occur on the transport path.
import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Context503Config struct {
	Enabled    bool `json:"enabled"`
	Capture403 bool `json:"capture_403"`
	// MaxBodyKB bounds the in-memory copy of one request after base64 blobs are
	// removed. Larger requests keep the first quarter and the most recent rest.
	MaxBodyKB int `json:"max_body_kb"`
	// MaxTextKB bounds the stored request text; oldest input items are dropped first.
	MaxTextKB        int `json:"max_text_kb"`
	HeadKB           int `json:"head_kb,omitempty"` // before v0.5.38; accepted and ignored
	TailKB           int `json:"tail_kb,omitempty"` // before v0.5.38; accepted and ignored
	MaxCompressedKB  int `json:"max_compressed_kb"`
	InflightBudgetMB int `json:"inflight_budget_mb"`
	QueueSize        int `json:"queue_size"`
	KeepDays         int `json:"keep_days"`
	MaxRecords       int `json:"max_records"`
	MaxStoreMB       int `json:"max_store_mb"`
}

func defaultContext503() Context503Config {
	return Context503Config{Enabled: false, Capture403: true, MaxBodyKB: 8192, MaxTextKB: 2048, MaxCompressedKB: 2048, InflightBudgetMB: 96, QueueSize: 64, KeepDays: 7, MaxRecords: 1000, MaxStoreMB: 64}
}
func (c Context503Config) validate() error {
	if c.MaxBodyKB < 256 || c.MaxBodyKB > 32768 || c.MaxTextKB < 64 || c.MaxTextKB > 8192 || c.HeadKB < 0 || c.HeadKB > 256 || c.TailKB < 0 || c.TailKB > 256 || c.MaxCompressedKB < 1 || c.MaxCompressedKB > 8192 || c.InflightBudgetMB < 8 || c.InflightBudgetMB > 512 || c.QueueSize < 1 || c.QueueSize > 256 || c.KeepDays < 1 || c.KeepDays > 90 || c.MaxRecords < 1 || c.MaxRecords > 1000 || c.MaxStoreMB < 1 || c.MaxStoreMB > 512 {
		return errors.New("请求内容配置超出范围：单请求暂存 256–32768 KiB，保存文字 64–8192 KiB，压缩 1–8192 KiB，内存 8–512 MiB，存储 1–512 MiB，队列 1–256，保留 1–90 天、1–1000 条")
	}
	return nil
}

type ctx503State struct {
	inflight   atomic.Int64
	skipped    atomic.Uint64
	busy       atomic.Uint64
	failed     atomic.Uint64
	early      atomic.Uint64
	once       sync.Once
	queue      chan *capture503
	queued     atomic.Int64
	mu         sync.Mutex // storage only; never taken by Forward
	loaded     bool
	index      []Context503Meta
	storeError string
	attempts   map[int64]time.Time // detail retry fairness; pruned after thirty minutes
}

const (
	captureBase     = 24*1024 + b64Run // response/SSE window + base64 run buffer, reserved up front
	b64Run          = 2048             // a run this long inside a JSON string is treated as binary
	captureMinChunk = 64 * 1024
)

var b64Placeholder = []byte("…〔已省略图片或二进制 base64〕…")

type capture503 struct {
	mu         sync.Mutex
	s          *Service
	cfg        Context503Config
	nocharge   bool // worker-side decompression; not on the forwarding path
	buf        []byte
	limit      int // effective buffer size; smaller than MaxBodyKB when the budget ran out
	reserved   int64
	total      int64
	ring       bool
	head, pos  int
	compressed bool
	abandoned  bool
	done       bool
	// streaming filter state (request JSON text)
	inStr, esc, dropping bool
	pend                 []byte
	omitted              int
	meta                 Context503Meta
	headers              map[string]string
	response             []byte // at most 8 KiB
	window               []byte // at most 16 KiB, SSE line parser across chunks
	dropLine             bool
	event                string
	firstDelta           time.Time
	hit                  bool
	// pending: a non-2xx status other than 503/403. The host turns upstream
	// overload answers (often HTTP 400 + server_is_overloaded) into a client 503,
	// so the body decides at finish whether this request is kept.
	pending bool
}

func isB64(b byte) bool {
	return b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '+' || b == '/' || b == '=' || b == '-' || b == '_'
}

// charge reserves n more bytes of the global in-flight budget.
func (c *capture503) charge(n int64) bool {
	if c.nocharge {
		return true
	}
	limit := int64(c.cfg.InflightBudgetMB) << 20
	for {
		v := c.s.ctx503.inflight.Load()
		if v+n > limit {
			return false
		}
		if c.s.ctx503.inflight.CompareAndSwap(v, v+n) {
			c.reserved += n
			return true
		}
	}
}

// grow makes room for n bytes. When the budget is exhausted the current
// capacity becomes the limit and the copy keeps head + most recent tail.
func (c *capture503) grow(n int) {
	if n <= cap(c.buf) {
		return
	}
	next := max(cap(c.buf)*2, captureMinChunk)
	next = min(max(next, n), c.limit)
	if !c.charge(int64(next - cap(c.buf))) {
		c.limit = max(cap(c.buf), 1) // budget pressure: keep head + recent tail of what fits
		return
	}
	nb := make([]byte, len(c.buf), next)
	copy(nb, c.buf)
	c.buf = nb
}

// sink stores filtered request bytes: linear until the limit, then head + ring.
func (c *capture503) sink(p []byte) {
	if c.abandoned || len(p) == 0 {
		return
	}
	if !c.ring {
		if len(c.buf)+len(p) <= c.limit {
			c.grow(len(c.buf) + len(p))
		}
		if len(c.buf)+len(p) <= cap(c.buf) {
			c.buf = append(c.buf, p...)
			return
		}
		if cap(c.buf) < 4096 {
			// Not even a minimal copy fits in the budget: give up on this request.
			c.abandoned = true
			c.buf = nil
			c.s.ctx503.skipped.Add(1)
			return
		}
		n := cap(c.buf) - len(c.buf)
		c.buf = append(c.buf, p[:n]...)
		p = p[n:]
		c.limit = len(c.buf)
		c.ring = true
		c.head = c.limit / 4
		c.pos = 0
	}
	tn := len(c.buf) - c.head
	if len(p) >= tn {
		copy(c.buf[c.head:], p[len(p)-tn:])
		c.pos = 0
		return
	}
	n := copy(c.buf[c.head+c.pos:], p)
	copy(c.buf[c.head:], p[n:])
	c.pos = (c.pos + len(p)) % tn
}

// filter removes long base64 runs inside JSON strings (images, files,
// encrypted reasoning) while keeping all other text byte for byte. Text is
// copied in contiguous segments; only a run in progress at a chunk boundary
// is held back in pend (always < b64Run bytes).
func (c *capture503) filter(p []byte) {
	start, run := 0, -1
	if len(c.pend) > 0 {
		run = 0 // the held-back run continues into this chunk
	}
	for i := 0; i < len(p); i++ {
		b := p[i]
		if !c.inStr {
			if b == '"' {
				c.inStr = true
			}
			continue
		}
		if c.esc {
			c.esc = false
			continue
		}
		if isB64(b) {
			if c.dropping {
				start = i + 1
				continue
			}
			if run < 0 {
				run = i
			}
			if len(c.pend)+i-run+1 >= b64Run {
				if n := len(c.pend); n > 0 {
					c.sink(c.pend[:min(32, n)])
					if n < 32 {
						c.sink(p[:32-n])
					}
				} else {
					c.sink(p[start : run+32])
				}
				c.sink(b64Placeholder)
				c.pend = c.pend[:0]
				c.dropping = true
				c.omitted++
				start, run = i+1, -1
			}
			continue
		}
		if c.dropping {
			c.dropping = false
			start = i
		} else if len(c.pend) > 0 {
			c.sink(c.pend) // precedes p[start:], nothing from p sunk yet
			c.pend = c.pend[:0]
		}
		run = -1
		if b == '\\' {
			c.esc = true
		} else if b == '"' {
			c.inStr = false
		}
	}
	switch {
	case c.dropping:
	case run >= 0:
		c.sink(p[start:run])
		c.pend = append(c.pend, p[run:]...)
	default:
		c.sink(p[start:])
	}
}
func (c *capture503) flushFilter() {
	if len(c.pend) > 0 {
		c.sink(c.pend)
		c.pend = c.pend[:0]
	}
}

func (s *Service) begin503(method, path string, account int64, h http.Header) (c *capture503) {
	defer s.guard("503 请求暂存", func() {
		if c != nil {
			c.release()
		}
		c = nil
	})
	s.mu.Lock()
	cfg := s.config.Context503
	s.mu.Unlock()
	if !cfg.Enabled {
		return nil
	}
	compressed := h.Get("Content-Encoding") != "" && !strings.EqualFold(h.Get("Content-Encoding"), "identity")
	c = &capture503{s: s, cfg: cfg, compressed: compressed, limit: cfg.MaxBodyKB * 1024, meta: Context503Meta{At: time.Now().UTC(), AccountID: account, Method: method, Path: path, Encoding: strings.ToLower(h.Get("Content-Encoding")), Association: "unmatched"}, headers: map[string]string{}}
	if compressed {
		c.limit = cfg.MaxCompressedKB * 1024
	}
	// Reserve the fixed response/SSE space first; the request copy is charged as it grows.
	if !c.charge(captureBase) {
		s.ctx503.skipped.Add(1)
		return nil
	}
	c.pend = make([]byte, 0, b64Run)
	for _, k := range []string{"content-type", "content-encoding", "user-agent", "originator", "session_id", "version", "openai-beta"} {
		if v := h.Get(k); v != "" {
			c.headers[k] = ctxClean(ctxBytes(v, 4096), 512)
		}
	}
	return c
}
func (c *capture503) request(p []byte) {
	if c == nil {
		return
	}
	defer c.s.guard("503 请求复制", func() { c.release() })
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.done {
		return
	}
	c.total += int64(len(p))
	if c.abandoned {
		return
	}
	if c.compressed {
		// Compressed bodies cannot be filtered or split; keep them whole up to the limit.
		if c.total > int64(c.limit) {
			c.abandoned = true
			c.buf = nil
			return
		}
		c.grow(len(c.buf) + len(p))
		if len(c.buf)+len(p) > cap(c.buf) {
			c.abandoned = true
			c.buf = nil
			return
		}
		c.buf = append(c.buf, p...)
		return
	}
	c.filter(p)
}
func (c *capture503) responseStart(resp *http.Response) {
	if c == nil {
		return
	}
	defer c.s.guard("503 响应识别", func() { c.release() })
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.done {
		return
	}
	c.meta.At = time.Now().UTC()
	c.meta.UpstreamRequestID = ctxClean(strings.TrimSpace(resp.Header.Get("x-request-id")), 128)
	c.meta.Stream = strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream")
	if resp.StatusCode == 503 || resp.StatusCode == 403 && c.cfg.Capture403 {
		c.hit = true
		c.meta.Source = "http"
		c.meta.Status = resp.StatusCode
		if resp.StatusCode == 503 {
			c.meta.Kind503 = "other"
		}
		c.response = make([]byte, 0, 8192)
		return
	}
	if resp.StatusCode >= 400 {
		c.pending = true
		c.meta.Source = "http"
		c.meta.UpstreamStatus = resp.StatusCode
		c.response = make([]byte, 0, 8192)
		return
	}
	if resp.StatusCode != 200 || !c.meta.Stream || (resp.Header.Get("Content-Encoding") != "" && resp.Header.Get("Content-Encoding") != "identity") {
		c.releaseLocked()
	} else {
		c.window = make([]byte, 0, 16*1024)
	}
}
func (c *capture503) responseChunk(p []byte) {
	if c == nil {
		return
	}
	defer c.s.guard("503 流识别", func() { c.release() })
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.done {
		return
	}
	if c.hit || c.pending {
		if c.meta.Source == "http" {
			n := min(len(p), 8192-len(c.response))
			c.response = append(c.response, p[:n]...)
		}
		return
	}
	if !c.firstDelta.IsZero() && time.Since(c.firstDelta) > 30*time.Second {
		c.s.ctx503.early.Add(1)
		c.releaseLocked()
		return
	}
	// Only short SSE lines are inspected. Large output/tool/image lines are skipped
	// until newline, rather than retaining normal response text.
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		n := len(p)
		if i >= 0 {
			n = i + 1
		}
		if !c.dropLine {
			if len(c.window)+n > 16*1024 {
				c.window = c.window[:0]
				c.dropLine = true
			} else {
				c.window = append(c.window, p[:n]...)
			}
		}
		p = p[n:]
		if i < 0 {
			break
		}
		if !c.dropLine {
			c.inspectLine(bytes.TrimSpace(c.window))
		}
		c.window = c.window[:0]
		c.dropLine = false
		if c.hit {
			return
		}
	}
}
func (c *capture503) inspectLine(line []byte) {
	if bytes.HasPrefix(line, []byte("event:")) {
		c.event = strings.TrimSpace(string(line[6:]))
		return
	}
	if len(line) == 0 {
		c.event = ""
		return
	}
	if !bytes.HasPrefix(line, []byte("data:")) {
		return
	}
	raw := bytes.TrimSpace(line[5:])
	var e struct {
		Type     string        `json:"type"`
		Code     string        `json:"code"`
		Message  string        `json:"message"`
		Error    upstreamError `json:"error"`
		Response struct {
			Error upstreamError `json:"error"`
		} `json:"response"`
	}
	if json.Unmarshal(raw, &e) != nil {
		return
	}
	typ := e.Type
	if typ == "" {
		typ = c.event
	}
	if typ == "response.output_text.delta" && c.firstDelta.IsZero() {
		c.firstDelta = time.Now()
	}
	if typ != "error" && typ != "response.failed" {
		return
	}
	u := e.Error
	if u.Code == "" && u.Message == "" {
		u = e.Response.Error
	}
	if u.Code == "" {
		u.Code = e.Code
	}
	if u.Message == "" {
		u.Message = e.Message
	}
	f := streamFailure("stream_error", typ, u, string(raw))
	if f.Kind503 == "" {
		return
	}
	c.hit = true
	c.meta.At = time.Now().UTC()
	c.meta.Kind503 = f.Kind503
	c.meta.Status = 503
	c.meta.Source = "stream"
	c.response = append([]byte{}, raw[:min(len(raw), 8192)]...)
}
func (c *capture503) releaseLocked() {
	if c.done {
		return
	}
	c.done = true
	c.buf = nil
	c.pend = nil
	c.window = nil
	c.response = nil
	c.headers = nil
	if !c.nocharge {
		c.s.ctx503.inflight.Add(-c.reserved)
	}
	c.reserved = 0
}
func (c *capture503) release() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.releaseLocked()
}
func (c *capture503) finish() {
	if c == nil {
		return
	}
	defer c.s.guard("503 请求入队", func() { c.release() })
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.done {
		return
	}
	if c.pending && !c.hit {
		if hostCapacityShed503(c.response) {
			c.hit = true
			c.meta.Status = 503 // what the client and the official 503 log see
			c.meta.Kind503 = "overloaded"
		}
	}
	if !c.hit {
		c.releaseLocked()
		return
	}
	c.flushFilter()
	c.meta.BodyBytes = c.total
	c.meta.Truncated = c.abandoned || c.ring
	c.meta.Omitted = c.omitted
	c.window = nil
	// Queue changes take effect per enqueue; physical channel capacity is fixed 256.
	c.s.ctx503.once.Do(func() { c.s.ctx503.queue = make(chan *capture503, 256); go c.s.context503Worker() })
	if c.s.ctx503.queued.Add(1) > int64(c.cfg.QueueSize) {
		c.s.ctx503.queued.Add(-1)
		c.s.ctx503.busy.Add(1)
		c.releaseLocked()
		return
	}
	select {
	case c.s.ctx503.queue <- c:
		c.done = true // ownership transferred; worker releases
	default:
		c.s.ctx503.queued.Add(-1)
		c.s.ctx503.busy.Add(1)
		c.releaseLocked()
	}
}

type capture503Reader struct {
	io.Reader
	c *capture503
}

func (r capture503Reader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if n > 0 {
		r.c.request(p[:n])
	}
	return n, err
}

// hostCapacityShed503 mirrors the host's isOpenAIRequestScopedCapacityShed:
// error code server_is_overloaded / slow_down, or the provider's "servers are
// (currently) overloaded" message. Only these become a client 503.
func hostCapacityShed503(body []byte) bool {
	var v struct {
		Error    upstreamError `json:"error"`
		Message  string        `json:"message"`
		Response struct {
			Error upstreamError `json:"error"`
		} `json:"response"`
	}
	msgs := []string{}
	if json.Unmarshal(body, &v) == nil {
		for _, code := range []string{v.Error.Code, v.Response.Error.Code} {
			if c := strings.ToLower(strings.TrimSpace(code)); c == "server_is_overloaded" || c == "slow_down" {
				return true
			}
		}
		msgs = append(msgs, v.Error.Message, v.Response.Error.Message, v.Message)
	} else {
		msgs = append(msgs, string(body))
	}
	for _, m := range msgs {
		l := strings.ToLower(m)
		if strings.Contains(l, "server is overloaded") || strings.Contains(l, "servers are overloaded") || strings.Contains(l, "servers are currently overloaded") {
			return true
		}
	}
	return false
}
