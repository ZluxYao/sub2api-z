package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
)

// sub2api-z: OpenAI OAuth 保号护栏全局配置（总开关 + 四档套餐默认阈值 + 全局公共参数）
//
// 持久化复用既有 settings 表（单条 JSON，零新增 SQL 迁移）；
// 运行期通过进程内 atomic.Pointer 无锁读取，保证 ResolveOpenAIOAuthProtection 热路径零 DB 往返。

const SettingKeyOpenAIOAuthProtectionConfig = "openai_oauth_protection_config"

// OpenAIOAuthProtectionTierPreset 单档套餐默认保号参数。
type OpenAIOAuthProtectionTierPreset struct {
	RecommendedConcurrency int `json:"recommended_concurrency"`
	MaxSessions            int `json:"max_sessions"`
	BaseRPM                int `json:"base_rpm"`
}

// OpenAIOAuthProtectionGlobalConfig 描述全局 OpenAI OAuth 保号护栏设置。
type OpenAIOAuthProtectionGlobalConfig struct {
	Enabled                   bool                            `json:"enabled"`
	SessionIdleTimeoutMinutes int                             `json:"session_idle_timeout_minutes"`
	RPMSoftRatioPercent       int                             `json:"rpm_soft_ratio_percent"`
	BurstConcurrencyThreshold int                             `json:"burst_concurrency_threshold"`
	Plus                      OpenAIOAuthProtectionTierPreset `json:"plus"`
	Team                      OpenAIOAuthProtectionTierPreset `json:"team"`
	Pro                       OpenAIOAuthProtectionTierPreset `json:"pro"`
	Pro500                    OpenAIOAuthProtectionTierPreset `json:"pro500"`
}

var openAIOAuthProtectionGlobalConfig atomic.Pointer[OpenAIOAuthProtectionGlobalConfig]

func init() {
	def := DefaultOpenAIOAuthProtectionGlobalConfig()
	openAIOAuthProtectionGlobalConfig.Store(&def)
}

// DefaultOpenAIOAuthProtectionGlobalConfig 返回内置默认全局保号护栏配置。
// 默认活跃会话数均 >= 推荐并发，避免并发流因会话槽位不足而提前触发分流/挤压。
func DefaultOpenAIOAuthProtectionGlobalConfig() OpenAIOAuthProtectionGlobalConfig {
	return OpenAIOAuthProtectionGlobalConfig{
		Enabled:                   true,
		SessionIdleTimeoutMinutes: openAIOAuthDefaultSessionIdleMinutes,
		RPMSoftRatioPercent:       openAIOAuthDefaultRPMSoftRatioPercent,
		BurstConcurrencyThreshold: openAIOAuthBurstConcurrencyThreshold,
		Plus: OpenAIOAuthProtectionTierPreset{
			RecommendedConcurrency: openAIOAuthPresetPlusConcurrency,
			MaxSessions:            openAIOAuthPresetPlusMaxSessions,
			BaseRPM:                openAIOAuthPresetPlusBaseRPM,
		},
		Team: OpenAIOAuthProtectionTierPreset{
			RecommendedConcurrency: openAIOAuthPresetTeamConcurrency,
			MaxSessions:            openAIOAuthPresetTeamMaxSessions,
			BaseRPM:                openAIOAuthPresetTeamBaseRPM,
		},
		Pro: OpenAIOAuthProtectionTierPreset{
			RecommendedConcurrency: openAIOAuthPresetProConcurrency,
			MaxSessions:            openAIOAuthPresetProMaxSessions,
			BaseRPM:                openAIOAuthPresetProBaseRPM,
		},
		Pro500: OpenAIOAuthProtectionTierPreset{
			RecommendedConcurrency: openAIOAuthPresetPro500Concurrency,
			MaxSessions:            openAIOAuthPresetPro500MaxSessions,
			BaseRPM:                openAIOAuthPresetPro500BaseRPM,
		},
	}
}

// normalizeOpenAIOAuthTierPreset 归一化单档套餐预设：允许显式 0（表示无上限/不限制）。
func normalizeOpenAIOAuthTierPreset(in, _ OpenAIOAuthProtectionTierPreset) OpenAIOAuthProtectionTierPreset {
	out := in
	if out.RecommendedConcurrency < 0 {
		out.RecommendedConcurrency = 0
	} else if out.RecommendedConcurrency > 1000 {
		out.RecommendedConcurrency = 1000
	}
	if out.MaxSessions < 0 {
		out.MaxSessions = 0
	} else if out.MaxSessions > 200 {
		out.MaxSessions = 200
	}
	if out.BaseRPM < 0 {
		out.BaseRPM = 0
	} else if out.BaseRPM > 10000 {
		out.BaseRPM = 10000
	}
	return out
}

// NormalizeOpenAIOAuthProtectionGlobalConfig 归一化并夹紧全局保号护栏配置。
func NormalizeOpenAIOAuthProtectionGlobalConfig(in OpenAIOAuthProtectionGlobalConfig) OpenAIOAuthProtectionGlobalConfig {
	def := DefaultOpenAIOAuthProtectionGlobalConfig()
	out := in

	if out.SessionIdleTimeoutMinutes <= 0 {
		out.SessionIdleTimeoutMinutes = def.SessionIdleTimeoutMinutes
	} else if out.SessionIdleTimeoutMinutes > 120 {
		out.SessionIdleTimeoutMinutes = 120
	}

	if out.RPMSoftRatioPercent <= 0 {
		out.RPMSoftRatioPercent = def.RPMSoftRatioPercent
	} else if out.RPMSoftRatioPercent < 50 {
		out.RPMSoftRatioPercent = 50
	} else if out.RPMSoftRatioPercent > 95 {
		out.RPMSoftRatioPercent = 95
	}

	if out.BurstConcurrencyThreshold < 0 {
		out.BurstConcurrencyThreshold = 0
	} else if out.BurstConcurrencyThreshold > 1000 {
		out.BurstConcurrencyThreshold = 1000
	}

	out.Plus = normalizeOpenAIOAuthTierPreset(out.Plus, def.Plus)
	out.Team = normalizeOpenAIOAuthTierPreset(out.Team, def.Team)
	out.Pro = normalizeOpenAIOAuthTierPreset(out.Pro, def.Pro)
	out.Pro500 = normalizeOpenAIOAuthTierPreset(out.Pro500, def.Pro500)
	return out
}

// GetOpenAIOAuthProtectionGlobalConfig 无锁读取当前生效的全局保号护栏配置。
func GetOpenAIOAuthProtectionGlobalConfig() OpenAIOAuthProtectionGlobalConfig {
	if ptr := openAIOAuthProtectionGlobalConfig.Load(); ptr != nil {
		return *ptr
	}
	return DefaultOpenAIOAuthProtectionGlobalConfig()
}

// SetOpenAIOAuthProtectionGlobalConfig 归一化并原子更新运行期全局保号护栏配置。
func SetOpenAIOAuthProtectionGlobalConfig(cfg OpenAIOAuthProtectionGlobalConfig) OpenAIOAuthProtectionGlobalConfig {
	normalized := NormalizeOpenAIOAuthProtectionGlobalConfig(cfg)
	openAIOAuthProtectionGlobalConfig.Store(&normalized)
	return normalized
}

// PresetForTier 返回指定规范化套餐等级对应的预设阈值。
func (c OpenAIOAuthProtectionGlobalConfig) PresetForTier(tier string) OpenAIOAuthProtectionTierPreset {
	switch tier {
	case "pro500":
		return c.Pro500
	case "pro":
		return c.Pro
	case "team":
		return c.Team
	default:
		return c.Plus
	}
}

// LoadOpenAIOAuthProtectionConfig 启动时从 settings 表加载全局保号护栏配置到内存。
func (s *SettingService) LoadOpenAIOAuthProtectionConfig(ctx context.Context) error {
	_, err := s.GetOpenAIOAuthProtectionConfig(ctx)
	return err
}

// GetOpenAIOAuthProtectionConfig 读取持久化的全局保号护栏配置，并同步刷新进程内缓存。
func (s *SettingService) GetOpenAIOAuthProtectionConfig(ctx context.Context) (*OpenAIOAuthProtectionGlobalConfig, error) {
	if s == nil || s.settingRepo == nil {
		cfg := GetOpenAIOAuthProtectionGlobalConfig()
		return &cfg, nil
	}
	raw, err := s.settingRepo.GetValue(ctx, SettingKeyOpenAIOAuthProtectionConfig)
	if err != nil {
		if errors.Is(err, ErrSettingNotFound) {
			cfg := SetOpenAIOAuthProtectionGlobalConfig(DefaultOpenAIOAuthProtectionGlobalConfig())
			return &cfg, nil
		}
		return nil, fmt.Errorf("get openai oauth protection config: %w", err)
	}
	if strings.TrimSpace(raw) == "" {
		cfg := SetOpenAIOAuthProtectionGlobalConfig(DefaultOpenAIOAuthProtectionGlobalConfig())
		return &cfg, nil
	}
	// 以默认值为底反序列化，确保未来或历史旧配置缺字段时仍继承合理默认值（含 Enabled/Pro500）。
	parsed := DefaultOpenAIOAuthProtectionGlobalConfig()
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		cfg := SetOpenAIOAuthProtectionGlobalConfig(DefaultOpenAIOAuthProtectionGlobalConfig())
		return &cfg, nil
	}
	cfg := SetOpenAIOAuthProtectionGlobalConfig(parsed)
	return &cfg, nil
}

// UpdateOpenAIOAuthProtectionConfig 持久化全局保号护栏配置并立即热生效。
func (s *SettingService) UpdateOpenAIOAuthProtectionConfig(ctx context.Context, cfg OpenAIOAuthProtectionGlobalConfig) (*OpenAIOAuthProtectionGlobalConfig, error) {
	normalized := NormalizeOpenAIOAuthProtectionGlobalConfig(cfg)
	if s != nil && s.settingRepo != nil {
		encoded, err := json.Marshal(normalized)
		if err != nil {
			return nil, fmt.Errorf("marshal openai oauth protection config: %w", err)
		}
		if err := s.settingRepo.Set(ctx, SettingKeyOpenAIOAuthProtectionConfig, string(encoded)); err != nil {
			return nil, fmt.Errorf("save openai oauth protection config: %w", err)
		}
		if s.onUpdate != nil {
			s.onUpdate()
		}
	}
	applied := SetOpenAIOAuthProtectionGlobalConfig(normalized)
	return &applied, nil
}
