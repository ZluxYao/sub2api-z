package config

// GatewayCodexWireConfig controls Codex CLI wire-profile emulation. Every key
// here is read only for OpenAI OAuth accounts (isCodexOAuthAccount); SetupToken,
// API-key, and non-OpenAI platform accounts ignore the whole section.
type GatewayCodexWireConfig struct {
	// Profile pins the wire profile: auto (default), stable, or main.
	// auto follows the synced Codex version (>=0.164 uses main).
	Profile string `mapstructure:"profile"`
	// Strict rejects requests when the synced Codex version is newer than the
	// latest known wire profile instead of logging a warning and continuing.
	Strict bool `mapstructure:"strict"`
	// MapOrderJitter randomizes client_metadata key order per request to mirror
	// Rust HashMap iteration order. Production viper defaults to true.
	MapOrderJitter *bool `mapstructure:"map_order_jitter"`
	// StreamIdleTimeoutSeconds overrides gateway.stream_data_interval_timeout
	// for OpenAI OAuth Codex SSE streams (default 300s).
	StreamIdleTimeoutSeconds int `mapstructure:"stream_idle_timeout_seconds"`
}

// CodexWireMapOrderJitterEnabled reports whether client_metadata key order is
// jittered. A hand-built Config (tests/tools) keeps the legacy fixed order;
// viper sets gateway.codex_wire.map_order_jitter=true in production.
func (c GatewayConfig) CodexWireMapOrderJitterEnabled() bool {
	return c.CodexWire.MapOrderJitter != nil && *c.CodexWire.MapOrderJitter
}

// CodexFullSynthesisEnabled reports whether generic clients on OAuth Codex
// accounts are rebuilt into the full Codex request shape. A hand-built Config
// keeps legacy behavior; viper sets gateway.codex_full_synthesis=true.
func (c GatewayConfig) CodexFullSynthesisEnabled() bool {
	return c.CodexFullSynthesis != nil && *c.CodexFullSynthesis
}
