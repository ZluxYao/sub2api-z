package builtinmonitor

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

type Context503Meta struct {
	Key               string    `json:"key"`
	At                time.Time `json:"at"`
	AccountID         int64     `json:"account_id"`
	AccountName       string    `json:"account_name"`
	Model             string    `json:"model"`
	Method            string    `json:"method"`
	Path              string    `json:"path"`
	Stream            bool      `json:"stream"`
	BodyBytes         int64     `json:"body_bytes"`
	StoredBytes       int       `json:"stored_bytes"`
	DecodedBytes      int64     `json:"decoded_bytes"`
	Truncated         bool      `json:"truncated"`
	Encoding          string    `json:"encoding"`
	Source            string    `json:"source"`
	Kind503           string    `json:"kind503"`
	UpstreamRequestID string    `json:"upstream_request_id"`
	Association       string    `json:"association"`
	UserID            int64     `json:"user_id"`
	UserEmail         string    `json:"user_email"`
	APIKeyID          int64     `json:"api_key_id"`
	APIKeyName        string    `json:"api_key_name"`
	LogID             int64     `json:"log_id"`
	Preview           string    `json:"preview"`
	Note              string    `json:"note,omitempty"`
	Status            int       `json:"status,omitempty"`          // 503 or 403; 0 in records before v0.5.38 (503)
	UpstreamStatus    int       `json:"upstream_status,omitempty"` // real upstream status when it was not 503 (e.g. 400 overloaded)
	Kind403           string    `json:"kind403,omitempty"`         // cyber_policy, banned, region, cloudflare, other
	Omitted           int       `json:"omitted,omitempty"`         // base64 blobs (images, files) removed
	Parts             int       `json:"parts,omitempty"`           // extra KV values holding a large record
	TextBytes         int       `json:"text_bytes,omitempty"`
}
type Context503Summary struct {
	Model              string              `json:"model"`
	Instructions       string              `json:"instructions"`
	InstructionsLength int                 `json:"instructions_length"`
	Tools              []string            `json:"tools"`
	InputCount         int                 `json:"input_count"`
	Roles              map[string]int      `json:"roles"`
	LastUser           string              `json:"last_user"`
	Recent             []Context503Message `json:"recent"`
	Reasoning          string              `json:"reasoning_effort"`
	PromptCacheKey     string              `json:"prompt_cache_key"`
	PreviousResponseID string              `json:"previous_response_id"`
	Partial            bool                `json:"partial"`
	// Messages is the full request text in order (images removed). Oldest items
	// are dropped first when it exceeds the configured text limit.
	Messages []Context503Message `json:"messages,omitempty"`
	Dropped  int                 `json:"dropped,omitempty"`
}
type Context503Message struct {
	Role string `json:"role"`
	Text string `json:"text"`
}
type Context503Record struct {
	Context503Meta
	Headers map[string]string `json:"headers"`
	Summary Context503Summary `json:"summary"`
	Error   string            `json:"upstream_error"`
	Raw     string            `json:"raw"`
}

func ctxBytes(s string, n int) string {
	s = strings.ToValidUTF8(s, "�")
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
func ctxClean(s string, n int) string { return ctxBytes(sanitizeDetail(s, -1), n) }
func gzip503(v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	if _, err = w.Write(b); err != nil {
		return nil, err
	}
	if err = w.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
func ungzip503(b []byte, v any) error {
	r, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return err
	}
	defer r.Close()
	raw, err := io.ReadAll(io.LimitReader(r, 4*1024*1024+1))
	if err != nil {
		return err
	}
	if len(raw) > 64*1024*1024 {
		return fmt.Errorf("请求内容超出解压限制")
	}
	return json.Unmarshal(raw, v)
}
func (c *capture503) parts() ([]byte, []byte) {
	if c.buf == nil {
		return nil, nil
	}
	if c.compressed || !c.ring {
		return append([]byte{}, c.buf...), nil
	}
	h := append([]byte{}, c.buf[:c.head]...)
	ring := c.buf[c.head:]
	t := make([]byte, 0, len(ring))
	t = append(t, ring[c.pos:]...)
	t = append(t, ring[:c.pos]...)
	return h, t
}
func (c *capture503) record() *Context503Record {
	r := &Context503Record{Context503Meta: c.meta, Headers: c.headers}
	r.Method = ctxClean(r.Method, 16)
	r.Path = ctxClean(r.Path, 1024)
	r.Encoding = ctxClean(r.Encoding, 64)
	r.Key = fmt.Sprintf("c.%d.%d", c.meta.At.UnixNano(), c.meta.AccountID)
	h, t := c.parts()
	if c.compressed {
		if c.abandoned {
			r.Note = "压缩请求过大未保存（" + c.meta.Encoding + "）"
			h = nil
		} else if c.meta.Encoding != "gzip" {
			r.Note = "无法解压：不支持 " + c.meta.Encoding
			h = nil
		} else {
			reader, err := gzip.NewReader(bytes.NewReader(h))
			h = nil
			if err == nil {
				// Bound decompression CPU as well as retained memory; zip bombs cannot hold a worker indefinitely.
				// Worker-side: not charged to the forwarding budget, bounded by MaxBodyKB.
				plain := &capture503{s: c.s, cfg: c.cfg, nocharge: true, limit: c.cfg.MaxBodyKB * 1024, pend: make([]byte, 0, b64Run)}
				var scratch [32 * 1024]byte
				limit := int64(32 << 20)
				for plain.total <= limit {
					n, e := reader.Read(scratch[:])
					if n > 0 {
						plain.total += int64(n)
						plain.filter(scratch[:n])
					}
					if e != nil {
						if e != io.EOF {
							err = e
						}
						break
					}
				}
				reader.Close()
				r.DecodedBytes = plain.total
				if plain.total > limit {
					r.Note = "解压内容超过 32 MiB 安全上限，原文未保存"
					r.Truncated = true
				} else if err == nil {
					plain.flushFilter()
					h, t = plain.parts()
					r.Truncated = plain.ring
					r.Omitted += plain.omitted
				}
			}
			if err != nil {
				r.Note = "无法解压：gzip 数据损坏"
				h = nil
				t = nil
			}
		}
	} else {
		r.DecodedBytes = c.total
	}
	r.Summary = summarize503(h, t, r.Truncated, c.cfg.MaxTextKB*1024)
	for _, m := range r.Summary.Messages {
		r.TextBytes += len(m.Text)
	}
	r.Model = r.Summary.Model
	r.Preview = clip(r.Summary.LastUser, 80)
	if r.Source == "http" {
		_, code, msg := httpDetail(c.response)
		if r.Status == 403 {
			r.Kind403 = classify403(code, msg, string(c.response))
		} else if r.UpstreamStatus != 0 {
			r.Kind503 = "overloaded"
		} else {
			r.Kind503 = classify503(code, msg)
		}
	}
	r.Error = ctxClean(string(c.response), 4096)
	if len(h)+len(t) > 0 {
		if r.Truncated {
			r.Raw = ctxClean(string(h), len(h)*3) + "\n…〔中间内容超过单请求暂存上限，未保存〕…\n" + ctxClean(string(t), len(t)*3)
		} else {
			raw := append(h, t...)
			r.Raw = sanitizeJSON503(raw)
		}
		// The readable text lives in Summary.Messages; raw JSON is kept up to the same limit.
		if limit := c.cfg.MaxTextKB * 1024; len(r.Raw) > limit {
			r.Raw = ctxBytes(r.Raw, limit) + "\n…〔原文超过保存上限，后续省略；完整文字见消息列表〕…"
		}
	}
	return r
}
func sanitizeJSON503(raw []byte) string {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return ctxClean(string(raw), len(raw)*3)
	}
	var walk func(any) any
	walk = func(x any) any {
		switch a := x.(type) {
		case string:
			return sanitizeDetail(a, -1)
		case []any:
			for i := range a {
				a[i] = walk(a[i])
			}
		case map[string]any:
			for k, v := range a {
				switch strings.ToLower(k) {
				case "authorization", "proxy-authorization", "cookie", "set-cookie", "chatgpt-account-id", "access_token", "refresh_token", "api_key", "apikey", "token", "password":
					a[k] = "***"
				default:
					a[k] = walk(v)
				}
			}
		}
		return x
	}
	b, _ := json.Marshal(walk(v))
	return string(b)
}

var partialFields503 = regexp.MustCompile(`"(model|instructions|prompt_cache_key|previous_response_id|effort)"\s*:\s*("(?:[^"\\]|\\.)*")`)

func text503(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []any:
		var b strings.Builder
		for _, a := range x {
			if m, ok := a.(map[string]any); ok {
				if t, ok := m["text"].(string); ok {
					b.WriteString(t)
					b.WriteByte('\n')
				}
			}
		}
		return strings.TrimSuffix(b.String(), "\n")
	}
	return ""
}
func summarize503(h, t []byte, truncated bool, textLimit int) Context503Summary {
	out := Context503Summary{Tools: []string{}, Roles: map[string]int{}, Recent: []Context503Message{}, Messages: []Context503Message{}, Partial: truncated}
	raw := append(append([]byte{}, h...), t...)
	var v map[string]any
	if !truncated && json.Unmarshal(raw, &v) == nil {
		out.Model, _ = v["model"].(string)
		out.Instructions, _ = v["instructions"].(string)
		out.InstructionsLength = utf8.RuneCountInString(out.Instructions)
		out.PromptCacheKey, _ = v["prompt_cache_key"].(string)
		out.PreviousResponseID, _ = v["previous_response_id"].(string)
		if r, ok := v["reasoning"].(map[string]any); ok {
			out.Reasoning, _ = r["effort"].(string)
		}
		if tools, ok := v["tools"].([]any); ok {
			for _, a := range tools {
				if m, ok := a.(map[string]any); ok {
					name, _ := m["name"].(string)
					if f, ok := m["function"].(map[string]any); ok {
						name, _ = f["name"].(string)
					}
					if name == "" {
						name, _ = m["type"].(string)
					}
					out.Tools = append(out.Tools, name)
				}
			}
		}
		input := v["input"]
		if input == nil {
			input = v["messages"]
		}
		if str, ok := input.(string); ok {
			addMessage503(&out, "user", str)
		} else if list, ok := input.([]any); ok {
			for _, a := range list {
				if m, ok := a.(map[string]any); ok {
					if role, txt := item503(m); role != "" {
						addMessage503(&out, role, txt)
					}
				}
			}
			out.InputCount = len(list)
		}
	} else {
		out.Partial = true
		for _, part := range [][]byte{h, t} {
			for _, m := range partialFields503.FindAllSubmatch(part, -1) {
				var str string
				json.Unmarshal(m[2], &str)
				switch string(m[1]) {
				case "model":
					if out.Model == "" {
						out.Model = str
					}
				case "instructions":
					out.Instructions = str
					out.InstructionsLength = utf8.RuneCountInString(str)
				case "prompt_cache_key":
					out.PromptCacheKey = str
				case "previous_response_id":
					out.PreviousResponseID = str
				case "effort":
					out.Reasoning = str
				}
			}
			// Independently parse complete nested objects, including a final user message
			// when the tail begins inside a discarded string/object. Each object decoded once.
			for i := 0; i < len(part); i++ {
				if part[i] != '{' {
					continue
				}
				var m map[string]any
				dec := json.NewDecoder(bytes.NewReader(part[i:]))
				if dec.Decode(&m) != nil {
					continue
				}
				if role, txt := item503(m); role != "" {
					addMessage503(&out, role, txt)
					i += int(dec.InputOffset()) - 1
				} else if name, ok := m["name"].(string); ok {
					out.Tools = append(out.Tools, name)
				}
			}
		}
	}
	out.Model = ctxClean(out.Model, 128)
	// Full text: sanitize each message, then drop the oldest until it fits.
	total := len(out.Instructions)
	for i := range out.Messages {
		out.Messages[i].Text = sanitizeDetail(out.Messages[i].Text, -1)
		total += len(out.Messages[i].Text)
	}
	for total > textLimit && len(out.Messages) > 1 {
		total -= len(out.Messages[0].Text)
		out.Messages = out.Messages[1:]
		out.Dropped++
	}
	if total > textLimit && len(out.Messages) == 1 {
		out.Messages[0].Text = ctxBytes(out.Messages[0].Text, max(textLimit-len(out.Instructions), textLimit/2))
	}
	out.Instructions = ctxBytes(sanitizeDetail(out.Instructions, -1), min(textLimit/2, 256*1024))
	out.LastUser = ctxClean(out.LastUser, min(textLimit, 256*1024))
	out.Reasoning = ctxClean(out.Reasoning, 64)
	out.PromptCacheKey = ctxClean(out.PromptCacheKey, 256)
	out.PreviousResponseID = ctxClean(out.PreviousResponseID, 256)
	if len(out.Tools) > 100 {
		out.Tools = out.Tools[:100]
	}
	for i := range out.Tools {
		out.Tools[i] = ctxClean(out.Tools[i], 128)
	}
	return out
}
func addMessage503(s *Context503Summary, role, txt string) {
	role = ctxClean(role, 32)
	s.InputCount++
	s.Roles[role]++
	if role == "user" {
		s.LastUser = txt
	}
	s.Messages = append(s.Messages, Context503Message{role, txt})
	s.Recent = append(s.Recent, Context503Message{role, clip(sanitizeDetail(txt, -1), 200)})
	if len(s.Recent) > 5 {
		s.Recent = s.Recent[len(s.Recent)-5:]
	}
}

// A record is split into 200 KiB KV values; this caps one record's compressed size.
const maxRecord503 = 8 << 20
const part503 = 200 * 1024

func encodeRecord503(r *Context503Record) ([]byte, error) {
	for stage := 0; stage < 4; stage++ {
		b, err := gzip503(r)
		if err != nil {
			return nil, err
		}
		if len(b) <= maxRecord503 {
			return b, nil
		}
		switch stage {
		case 0:
			r.Raw = ""
			r.Truncated = true
			r.Note = "原文超过单条存储上限，已移除"
		case 1:
			r.Summary = Context503Summary{Model: r.Model, Partial: true}
			r.Preview = ""
		case 2:
			r.Error = ""
			r.Headers = nil
		}
	}
	return nil, fmt.Errorf("503 请求元数据超过存储上限")
}

// item503 turns one Responses/Chat input item into readable text. Images and
// files become a short marker; tool calls keep name and arguments/output.
func item503(m map[string]any) (string, string) {
	str := func(k string) string { v, _ := m[k].(string); return v }
	typ := str("type")
	if role := str("role"); role != "" {
		txt := parts503(m["content"])
		if calls, ok := m["tool_calls"].([]any); ok { // chat completions
			for _, c := range calls {
				if cm, ok := c.(map[string]any); ok {
					if f, ok := cm["function"].(map[string]any); ok {
						name, _ := f["name"].(string)
						args, _ := f["arguments"].(string)
						txt += "\n〔调用工具 " + name + "〕" + args
					}
				}
			}
		}
		return role, strings.TrimPrefix(txt, "\n")
	}
	switch typ {
	case "function_call", "custom_tool_call":
		args := str("arguments")
		if args == "" {
			args = str("input")
		}
		return "tool_call", "〔调用工具 " + str("name") + "〕" + args
	case "function_call_output", "custom_tool_call_output":
		if o := str("output"); o != "" {
			return "tool_output", o
		}
		return "tool_output", parts503(m["output"])
	case "local_shell_call", "shell_call":
		b, _ := json.Marshal(m["action"])
		return "tool_call", "〔shell〕" + string(b)
	case "reasoning":
		return "reasoning", parts503(m["summary"])
	case "message":
		return "user", parts503(m["content"])
	}
	return "", ""
}

func parts503(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []any:
		var b strings.Builder
		for _, a := range x {
			m, ok := a.(map[string]any)
			if !ok {
				continue
			}
			t, _ := m["type"].(string)
			if txt, ok := m["text"].(string); ok {
				b.WriteString(txt)
			} else if strings.Contains(t, "image") {
				b.WriteString("〔图片〕")
			} else if strings.Contains(t, "file") || strings.Contains(t, "audio") {
				b.WriteString("〔" + t + "〕")
			} else {
				continue
			}
			b.WriteByte('\n')
		}
		return strings.TrimSuffix(b.String(), "\n")
	}
	return ""
}

// classify403 names the usual reasons an upstream answers 403.
func classify403(code, msg, body string) string {
	all := strings.ToLower(code + " " + msg + " " + ctxBytes(body, 2048))
	switch {
	case strings.Contains(all, "cyber_policy"):
		return "cyber_policy"
	case strings.Contains(all, "deactivated") || strings.Contains(all, "banned") || strings.Contains(all, "suspended") || strings.Contains(all, "account_disabled"):
		return "banned"
	case strings.Contains(all, "unsupported_country") || strings.Contains(all, "country") || strings.Contains(all, "region"):
		return "region"
	case strings.Contains(all, "cloudflare") || strings.Contains(all, "just a moment") || strings.Contains(all, "cf-ray") || strings.Contains(all, "<html"):
		return "cloudflare"
	}
	return "other"
}
