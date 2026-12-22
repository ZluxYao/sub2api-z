package builtinmonitor

import (
	"errors"
	"math"
	"strings"
)

// AddAccountConfig contains OAuth dialog defaults. Supplier API-key accounts
// are managed separately on explicit save through the official admin API.
type AddAccountConfig struct {
	GroupIDs              []int64 `json:"group_ids"`
	ProxyID               int64   `json:"proxy_id"`
	Concurrency           int     `json:"concurrency"`
	Priority              int     `json:"priority"`
	PriorityByPlan        bool    `json:"priority_by_plan"`
	RateMultiplier        float64 `json:"rate_multiplier"`
	WSMode                string  `json:"ws_mode"`
	AutoPauseOnExpired    bool    `json:"auto_pause_on_expired"`
	AutoName              bool    `json:"auto_name"`
	PlanModels            bool    `json:"plan_models"`
	FingerprintMode       string  `json:"fingerprint_mode,omitempty"`
	FingerprintPlatform   string  `json:"fingerprint_platform,omitempty"`
	FingerprintTemplateID string  `json:"fingerprint_template_id,omitempty"`
}

func (a *AddAccountConfig) validate() error {
	if a == nil {
		return nil
	}
	if len(a.GroupIDs) > 100 {
		return errors.New("添加账号：默认分组最多 100 个")
	}
	seen := map[int64]bool{}
	for _, id := range a.GroupIDs {
		if id <= 0 || seen[id] {
			return errors.New("添加账号：默认分组无效或重复")
		}
		seen[id] = true
	}
	switch {
	case a.ProxyID < 0:
		return errors.New("添加账号：代理无效")
	case a.Concurrency < 1 || a.Concurrency > 10000:
		return errors.New("添加账号：并发须为 1–10000")
	case a.Priority < 0 || a.Priority > 100000:
		return errors.New("添加账号：优先级须为 0–100000")
	case math.IsNaN(a.RateMultiplier) || a.RateMultiplier < 0 || a.RateMultiplier > 1000:
		return errors.New("添加账号：费率倍数须为 0–1000")
	}
	switch a.WSMode {
	case "off", "ctx_pool", "passthrough", "http_bridge":
	default:
		return errors.New("添加账号：WS mode 无效")
	}
	a.FingerprintMode = strings.ToLower(strings.TrimSpace(a.FingerprintMode))
	switch a.FingerprintMode {
	case "", fingerprintModeInherit, fingerprintModeOn, fingerprintModeOff:
	default:
		return errors.New("添加账号：默认设备指纹模式无效")
	}
	a.FingerprintPlatform = strings.ToLower(strings.TrimSpace(a.FingerprintPlatform))
	switch a.FingerprintPlatform {
	case "", fingerprintPlatformLinux, fingerprintPlatformMacOS, fingerprintPlatformWindows:
	default:
		return errors.New("添加账号：默认设备指纹平台无效")
	}
	a.FingerprintTemplateID = strings.TrimSpace(a.FingerprintTemplateID)
	if len(a.FingerprintTemplateID) > 64 {
		return errors.New("添加账号：默认设备指纹模板 ID 无效")
	}
	return nil
}
