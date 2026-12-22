package builtinmonitor

import (
	"context"
	"encoding/json"
	"io/fs"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

)

const WebPath = "/account-monitor/"
const DefaultWebAddress = "127.0.0.1:17731"

type WebStatus struct {
	Address string `json:"address"`
	Ready   bool   `json:"ready"`
	Error   string `json:"error,omitempty"`
}

// WebHandler serves only bundled static assets. It never serves account data,
// accepts credentials, proxies APIs, or bypasses the host's administrator checks.
// Service.webHandler adds authenticated manual-run APIs; this handler is static only.
func WebHandler() http.Handler {
	assets, _ := fs.Sub(embeddedUI, "ui")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; font-src 'self'; frame-ancestors 'self'; base-uri 'none'; form-action 'none'")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if r.URL.Path == strings.TrimSuffix(WebPath, "/") {
			// Drop any credential-bearing query rather than copying it to Location.
			w.Header().Set("Location", WebPath)
			w.WriteHeader(http.StatusTemporaryRedirect)
			return
		}
		if !strings.HasPrefix(r.URL.Path, WebPath) {
			http.NotFound(w, r)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, WebPath)
		var data []byte
		var err error
		switch name {
		case "", "index.html":
			name = "index.html"
			data, err = fs.ReadFile(assets, name)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
		case "healthz":
			data, err = json.Marshal(map[string]string{"plugin": ID, "version": Version})
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
		case "assets/defaults.js":
			data, err = json.Marshal(DefaultConfig())
			data = append(append([]byte("window.MONITOR_DEFAULTS = "), data...), []byte(";\n")...)
			w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		default:
			// No directory listing, source files, dot files, or arbitrary filesystem paths.
			if !strings.HasPrefix(name, "assets/") || strings.Contains(strings.TrimPrefix(name, "assets/"), "/") || strings.Contains(name, "..") {
				http.NotFound(w, r)
				return
			}
			if strings.HasSuffix(name, ".js") {
				w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
			} else if strings.HasSuffix(name, ".css") {
				w.Header().Set("Content-Type", "text/css; charset=utf-8")
			} else {
				http.NotFound(w, r)
				return
			}
			data, err = fs.ReadFile(assets, name)
		}
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		if r.Method != http.MethodHead {
			_, _ = w.Write(data)
		}
	})
}

// StartWeb is called only by the real plugin process, not by New or unit tests.
// On updates, the previous process may still own the port briefly. Retry without
// affecting transport health or starting a second scheduler.
func (s *Service) StartWeb(ctx context.Context, address string) {
	if address == "" {
		address = DefaultWebAddress
	}
	if address == "off" {
		return
	}
	s.mu.Lock()
	s.manualRoot = ctx
	s.mu.Unlock()
	s.setWebStatus(WebStatus{Address: address})
	go func() {
		defer s.setWebStatus(WebStatus{Address: address})
		for ctx.Err() == nil {
			listener, err := net.Listen("tcp", address)
			if err == nil {
				server := &http.Server{Handler: s.webHandler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 32 * 1024}
				s.setWebStatus(WebStatus{Address: address, Ready: true})
				stop := context.AfterFunc(ctx, func() { _ = server.Close() })
				_ = server.Serve(listener)
				stop()
				_ = listener.Close()
			}
			if ctx.Err() != nil {
				return
			}
			s.setWebStatus(WebStatus{Address: address, Error: "独立网页端口暂不可用，请检查端口占用；插件将自动重试。"})
			timer := time.NewTimer(5 * time.Second)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}()
}
func (s *Service) setWebStatus(status WebStatus) { s.mu.Lock(); s.webStatus = &status; s.mu.Unlock() }
