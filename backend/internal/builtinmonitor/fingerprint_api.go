package builtinmonitor

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
)

type fingerprintProfileView struct {
	AccountID            int64                        `json:"account_id"`
	Enabled              bool                         `json:"enabled"`
	GlobalEnabled        bool                         `json:"global_enabled"`
	RuleSource           string                       `json:"rule_source"`
	Platform             string                       `json:"platform"`
	TemplateID           string                       `json:"template_id,omitempty"`
	TemplateName         string                       `json:"template_name,omitempty"`
	Rule                 AccountFingerprintRule       `json:"rule"`
	TLSProfile           string                       `json:"tls_profile"`
	ClientFeatures       bool                         `json:"client_features"`
	PurifyOnSwitch       bool                         `json:"purify_on_switch"`
	PreviewUserAgent     string                       `json:"preview_user_agent"`
	PreviewOriginator    string                       `json:"preview_originator"`
	PreviewVersion       string                       `json:"preview_version"`
	Profile              *DeviceProfile               `json:"profile"`
	OutboundCaptureArmed bool                         `json:"outbound_capture_armed"`
	OutboundCaptures     []OutboundFingerprintCapture `json:"outbound_captures,omitempty"`
}

func (s *Service) buildFingerprintProfileView(accountID int64, resolved ResolvedFingerprint, profile *DeviceProfile) fingerprintProfileView {
	ua, orig, ver := resolved.Config.resolveIdentity(profile, nil)
	tplID, tplName := "", ""
	if resolved.Template != nil {
		tplID = resolved.Template.ID
		tplName = resolved.Template.Name
	}
	armed, captures := s.fpCapture.outboundView(accountID)
	return fingerprintProfileView{
		AccountID:            accountID,
		Enabled:              resolved.Active,
		GlobalEnabled:        s.fingerprintConfig().Enabled,
		RuleSource:           resolved.Source,
		Platform:             resolved.Platform,
		TemplateID:           tplID,
		TemplateName:         tplName,
		Rule:                 resolved.Rule,
		TLSProfile:           resolved.Config.TLSProfile,
		ClientFeatures:       resolved.Config.ClientFeatures,
		PurifyOnSwitch:       resolved.Config.PurifyOnSwitch,
		PreviewUserAgent:     ua,
		PreviewOriginator:    orig,
		PreviewVersion:       ver,
		Profile:              profile,
		OutboundCaptureArmed: armed,
		OutboundCaptures:     captures,
	}
}

func (s *Service) serveFingerprint(w http.ResponseWriter, r *http.Request, path string, fail func(int, string)) {
	parts := strings.Split(path, "/")
	if len(parts) < 2 || parts[0] != "fingerprint" {
		fail(404, "未找到指纹接口")
		return
	}

	// Capture session management endpoints (admin-authenticated).
	if parts[1] == "capture" {
		s.serveFingerprintCaptureAdmin(w, r, parts[2:], fail)
		return
	}

	accountID, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || accountID <= 0 {
		fail(400, "账号 ID 无效")
		return
	}
	cfg := s.fingerprintConfig()
	resolved := cfg.resolveForAccount(accountID)
	host := s.hostClient()

	if len(parts) == 2 && r.Method == http.MethodGet {
		profile := s.fingerprints.getOrCreateForPlatform(r.Context(), host, accountID, resolved.Platform)
		_ = json.NewEncoder(w).Encode(s.buildFingerprintProfileView(accountID, resolved, profile))
		return
	}
	if len(parts) == 3 && parts[2] == "reset" && r.Method == http.MethodPost {
		profile, resetErr := s.fingerprints.resetForPlatform(r.Context(), host, accountID, resolved.Platform)
		if resetErr != nil {
			fail(503, resetErr.Error())
			return
		}
		s.pool.evictAccount(accountID)
		_ = json.NewEncoder(w).Encode(s.buildFingerprintProfileView(accountID, resolved, profile))
		return
	}
	if len(parts) == 3 && parts[2] == "outbound-capture" && r.Method == http.MethodPost {
		var req struct {
			Enabled bool `json:"enabled"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024))
		dec.DisallowUnknownFields()
		if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF {
			fail(400, "出站捕捉参数无效")
			return
		}
		s.fpCapture.setOutboundArmed(accountID, req.Enabled)
		profile := s.fingerprints.getOrCreateForPlatform(r.Context(), host, accountID, resolved.Platform)
		_ = json.NewEncoder(w).Encode(s.buildFingerprintProfileView(accountID, resolved, profile))
		return
	}
	fail(404, "未找到指纹接口")
}

func (s *Service) serveFingerprintCaptureAdmin(w http.ResponseWriter, r *http.Request, tail []string, fail func(int, string)) {
	if len(tail) == 0 && r.Method == http.MethodGet {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"sessions": s.fpCapture.listSessions(),
		})
		return
	}
	if len(tail) == 1 && tail[0] == "start" && r.Method == http.MethodPost {
		var req struct {
			Label      string `json:"label"`
			TargetKey  string `json:"target_key"`
			TTLMinutes int    `json:"ttl_minutes"`
			MaxHits    int    `json:"max_hits"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024))
		dec.DisallowUnknownFields()
		if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF {
			fail(400, "捕捉任务参数无效")
			return
		}
		sess, err := s.fpCapture.startSession(req.Label, req.TargetKey, req.TTLMinutes, req.MaxHits)
		if err != nil {
			fail(400, err.Error())
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"session":  sess,
			"sessions": s.fpCapture.listSessions(),
		})
		return
	}
	if len(tail) == 1 && tail[0] == "stop" && r.Method == http.MethodPost {
		var req struct {
			ID     string `json:"id"`
			Remove bool   `json:"remove"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024))
		dec.DisallowUnknownFields()
		if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF || strings.TrimSpace(req.ID) == "" {
			fail(400, "缺少捕捉任务 ID")
			return
		}
		if !s.fpCapture.stopSession(req.ID, req.Remove) {
			fail(404, "未找到捕捉任务")
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"sessions": s.fpCapture.listSessions(),
		})
		return
	}
	if len(tail) == 1 && tail[0] == "clear" && r.Method == http.MethodPost {
		var req struct {
			ID string `json:"id"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024))
		dec.DisallowUnknownFields()
		if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF || strings.TrimSpace(req.ID) == "" {
			fail(400, "缺少捕捉任务 ID")
			return
		}
		if !s.fpCapture.clearSessionHits(req.ID) {
			fail(404, "未找到捕捉任务")
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"sessions": s.fpCapture.listSessions(),
		})
		return
	}
	fail(404, "未找到捕捉接口")
}
