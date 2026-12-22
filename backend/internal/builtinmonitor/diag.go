package builtinmonitor

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"time"

	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
)

// The host discards plugin stderr, so crashes and recovered panics are kept in
// the plugin's own log: crash output goes to a temp file first (written by the Go
// runtime even for fatal errors) and is imported into KV on the next start.

const (
	diagNamespace = "diagnostics"
	diagLimit     = 300
	diagMaxAge    = 30 * 24 * time.Hour
	diagDetailMax = 32 * 1024
	// Crash/restart entries are kept apart from routine warnings so a flood of
	// probe failures can never push them out.
	diagCriticalLimit  = 100
	diagCriticalMaxAge = 90 * 24 * time.Hour
)

func criticalKind(kind string) bool {
	switch kind {
	case "start", "crash", "panic", "exit", "health":
		return true
	}
	return false
}

// DiagEntry is one plugin log line. Detail holds stack traces; never secrets.
type DiagEntry struct {
	At      time.Time `json:"at"`
	Level   string    `json:"level"` // info, warn, error
	Kind    string    `json:"kind"`  // start, crash, panic
	Message string    `json:"message"`
	Detail  string    `json:"detail,omitempty"`
}

type diagLog struct {
	mu      sync.Mutex
	entries []DiagEntry
	loaded  bool
	dirty   bool
	started time.Time
}

var crashLog struct {
	dir      string
	file     *os.File
	previous []DiagEntry // crash reports left by earlier processes
}

// SetupCrashLog runs once in main before serving. Failure only loses crash capture.
func SetupCrashLog() {
	dir := filepath.Join(os.TempDir(), "sub2api-account-monitor")
	if os.MkdirAll(dir, 0o700) != nil {
		return
	}
	crashLog.dir = dir
	names, _ := filepath.Glob(filepath.Join(dir, "crash-*.log"))
	for _, name := range names {
		info, err := os.Stat(name)
		if err != nil {
			continue
		}
		if info.Size() == 0 {
			// Empty files belong to processes that exited normally (or are still draining).
			if time.Since(info.ModTime()) > 24*time.Hour {
				_ = os.Remove(name)
			}
			continue
		}
		data, err := os.ReadFile(name)
		if err != nil {
			continue
		}
		crashLog.previous = append(crashLog.previous, DiagEntry{At: info.ModTime().UTC(), Level: "error", Kind: "crash",
			Message: "上次插件进程异常退出：" + crashSummary(string(data)), Detail: clipTail(string(data), diagDetailMax)})
		_ = os.Remove(name)
	}
	crashLog.previous = append(crashLog.previous, previousExits(dir)...)
	f, err := os.OpenFile(filepath.Join(dir, fmt.Sprintf("crash-%d.log", os.Getpid())), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return
	}
	if debug.SetCrashOutput(f, debug.CrashOptions{}) == nil {
		crashLog.file = f
	} else {
		f.Close()
	}
}

// Heartbeat: every few seconds the process writes alive-<pid>.json. A clean
// stop (host shutdown request) renames it to stopped-<pid>.json. On the next
// start a leftover alive file means the process was killed without Go crash
// output (SIGKILL after a failed health check, OOM killer, host restart).
type heartbeat struct {
	PID         int       `json:"pid"`
	Version     string    `json:"version"`
	Started     time.Time `json:"started"`
	At          time.Time `json:"at"`
	HeapMB      float64   `json:"heap_mb"`
	SysMB       float64   `json:"sys_mb"`
	Goroutines  int       `json:"goroutines"`
	SlowestLock float64   `json:"slowest_health_s"` // longest wait for the service lock in Health this process
	Stopped     bool      `json:"stopped,omitempty"`
}

var heartbeatState struct {
	sync.Mutex
	started time.Time
	slowest time.Duration
}

func heartbeatPath(name string, pid int) string {
	return filepath.Join(crashLog.dir, fmt.Sprintf("%s-%d.json", name, pid))
}

func previousExits(dir string) []DiagEntry {
	var out []DiagEntry
	for _, pattern := range []string{"alive-*.json", "stopped-*.json"} {
		names, _ := filepath.Glob(filepath.Join(dir, pattern))
		for _, name := range names {
			data, err := os.ReadFile(name)
			_ = os.Remove(name)
			var h heartbeat
			if err != nil || json.Unmarshal(data, &h) != nil || h.PID == os.Getpid() {
				continue
			}
			state := fmt.Sprintf("最后心跳 %s · 内存 %.0f MiB（向系统申请 %.0f MiB）· 协程 %d · 健康检查最长等待 %.1f 秒 · 运行了 %s",
				h.At.In(who503Zone).Format("2006-01-02 15:04:05"), h.HeapMB, h.SysMB, h.Goroutines, h.SlowestLock, h.At.Sub(h.Started).Round(time.Second))
			if h.Stopped {
				out = append(out, DiagEntry{At: h.At, Level: "info", Kind: "exit", Message: fmt.Sprintf("上次进程 %d（v%s）由宿主正常停止（插件更新、停用、修改配置或宿主重启）", h.PID, h.Version), Detail: state})
				continue
			}
			why := "没有 Go 崩溃输出，进程是被外部直接结束的。常见原因：宿主健康检查 5 秒无响应后重启插件、系统内存不足（OOM）被杀、宿主进程或容器重启。"
			if h.SlowestLock >= 4 {
				why += " 本进程健康检查曾等待 " + fmt.Sprintf("%.1f", h.SlowestLock) + " 秒，接近宿主 5 秒超时，很可能是健康检查超时被重启。"
			}
			out = append(out, DiagEntry{At: h.At, Level: "error", Kind: "exit", Message: fmt.Sprintf("上次进程 %d（v%s）异常结束：%s", h.PID, h.Version, why), Detail: state})
		}
	}
	return out
}

func writeHeartbeat(stopped bool) {
	if crashLog.dir == "" {
		return
	}
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	heartbeatState.Lock()
	h := heartbeat{PID: os.Getpid(), Version: Version, Started: heartbeatState.started, At: time.Now().UTC(), HeapMB: float64(m.HeapAlloc) / (1 << 20), SysMB: float64(m.Sys) / (1 << 20), Goroutines: runtime.NumGoroutine(), SlowestLock: heartbeatState.slowest.Seconds(), Stopped: stopped}
	heartbeatState.Unlock()
	data, _ := json.Marshal(h)
	alive := heartbeatPath("alive", h.PID)
	tmp := alive + ".tmp"
	if os.WriteFile(tmp, data, 0o600) != nil {
		return
	}
	if stopped {
		_ = os.Rename(tmp, heartbeatPath("stopped", h.PID))
		_ = os.Remove(alive)
		return
	}
	_ = os.Rename(tmp, alive)
}

// StartHeartbeat runs once in main; MarkStopped after Serve returns normally.
func StartHeartbeat() {
	heartbeatState.Lock()
	heartbeatState.started = time.Now().UTC()
	heartbeatState.Unlock()
	writeHeartbeat(false)
	go func() {
		for range time.Tick(5 * time.Second) {
			writeHeartbeat(false)
		}
	}()
}
func MarkStopped() { writeHeartbeat(true) }

// noteHealthWait records how long Health waited for the service lock. The
// host restarts the plugin when Health does not answer within 5 seconds.
func (s *Service) noteHealthWait(d time.Duration) {
	heartbeatState.Lock()
	slower := d > heartbeatState.slowest
	if slower {
		heartbeatState.slowest = d
	}
	heartbeatState.Unlock()
	if d >= 2*time.Second && slower {
		s.logDiag("warn", "health", fmt.Sprintf("健康检查等待内部锁 %.1f 秒（宿主 5 秒无响应会重启插件）", d.Seconds()), "")
	}
}

// crashSummary picks the panic/fatal line from Go crash output.
func crashSummary(text string) string {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "panic:") || strings.HasPrefix(line, "fatal error:") {
			return clip(line, 300)
		}
	}
	return "未识别的崩溃输出"
}

func clipTail(text string, max int) string {
	if len(text) <= max {
		return text
	}
	return text[:max] + "\n…（已截断）"
}

func (s *Service) logDiag(level, kind, message, detail string) {
	l := &s.diag
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = append(l.entries, DiagEntry{At: time.Now().UTC(), Level: level, Kind: kind, Message: clip(message, 500), Detail: clipTail(detail, diagDetailMax)})
	l.trimLocked()
	l.dirty = true
}

func (l *diagLog) trimLocked() {
	sort.SliceStable(l.entries, func(i, j int) bool { return l.entries[i].At.Before(l.entries[j].At) })
	now := time.Now()
	normal, critical := 0, 0
	for _, e := range l.entries {
		if criticalKind(e.Kind) {
			critical++
		} else {
			normal++
		}
	}
	kept := l.entries[:0:0]
	for _, e := range l.entries {
		if criticalKind(e.Kind) {
			if critical > diagCriticalLimit || e.At.Before(now.Add(-diagCriticalMaxAge)) {
				critical--
				continue
			}
		} else if normal > diagLimit || e.At.Before(now.Add(-diagMaxAge)) {
			normal--
			continue
		}
		kept = append(kept, e)
	}
	l.entries = kept
	// Size budget: drop routine entries first, crash/restart entries last.
	for len(l.entries) > 1 {
		data, _ := json.Marshal(l.entries)
		if len(data) <= logValueBudget {
			break
		}
		drop := 0
		for i, e := range l.entries {
			if !criticalKind(e.Kind) {
				drop = i
				break
			}
		}
		l.entries = append(l.entries[:drop:drop], l.entries[drop+1:]...)
	}
}

// guard is deferred directly in background work. It records a panic with its stack
// and keeps the process alive only when the service lock is not left held;
// otherwise it re-panics so the host restarts a clean process (the crash file and
// the entry written here still explain why).
func (s *Service) guard(where string, after func()) {
	value := recover()
	if value == nil {
		return
	}
	stack := string(debug.Stack())
	s.logDiag("error", "panic", fmt.Sprintf("%s内部错误：%v", where, value), stack)
	s.flushDiag()
	if !s.lockFree(2 * time.Second) {
		panic(value)
	}
	if after != nil {
		after()
	}
}

func (s *Service) lockFree(wait time.Duration) bool {
	deadline := time.Now().Add(wait)
	for {
		if s.mu.TryLock() {
			s.mu.Unlock()
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// startDiag runs once the host KV is reachable.
func (s *Service) startDiag(host pluginv1.HostServiceClient) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var stored []DiagEntry
	if v, err := host.KVGet(ctx, &pluginv1.KVGetRequest{Namespace: diagNamespace, Key: "log"}); err == nil && v.GetFound() {
		_ = json.Unmarshal(v.Value, &stored)
	}
	l := &s.diag
	l.mu.Lock()
	l.entries = append(append(stored, crashLog.previous...), l.entries...)
	crashLog.previous = nil
	l.started = time.Now().UTC()
	l.entries = append(l.entries, DiagEntry{At: l.started, Level: "info", Kind: "start", Message: fmt.Sprintf("插件已启动 v%s（进程 %d）", Version, os.Getpid())})
	l.trimLocked()
	l.loaded, l.dirty = true, true
	l.mu.Unlock()
	s.flushDiag()
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			s.flushDiag()
		}
	}()
}

func (s *Service) flushDiag() {
	s.diag.mu.Lock()
	host := s.diagHost
	if host == nil || !s.diag.loaded || !s.diag.dirty {
		s.diag.mu.Unlock()
		return
	}
	data, _ := json.Marshal(s.diag.entries)
	s.diag.dirty = false
	s.diag.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := host.KVSet(ctx, &pluginv1.KVSetRequest{Namespace: diagNamespace, Key: "log", Value: data}); err != nil {
		s.diag.mu.Lock()
		s.diag.dirty = true
		s.diag.mu.Unlock()
	}
}

// DiagView is returned by GET api/diagnostics (administrator only), newest first.
type DiagView struct {
	Version      string      `json:"version"`
	PID          int         `json:"pid"`
	StartedAt    *time.Time  `json:"started_at,omitempty"`
	CrashCapture bool        `json:"crash_capture"`
	Entries      []DiagEntry `json:"entries"`
}

func (s *Service) diagnostics() DiagView {
	l := &s.diag
	l.mu.Lock()
	defer l.mu.Unlock()
	view := DiagView{Version: Version, PID: os.Getpid(), CrashCapture: crashLog.file != nil, Entries: make([]DiagEntry, 0, len(l.entries))}
	if !l.started.IsZero() {
		at := l.started
		view.StartedAt = &at
	}
	for i := len(l.entries) - 1; i >= 0; i-- {
		view.Entries = append(view.Entries, l.entries[i])
	}
	return view
}
