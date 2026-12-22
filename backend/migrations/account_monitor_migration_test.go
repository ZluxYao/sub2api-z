package migrations

import (
	"strings"
	"testing"
)

func TestAccountMonitorMigrationPresentAndSeeded(t *testing.T) {
	raw, err := FS.ReadFile("256_account_monitor.sql")
	if err != nil {
		t.Fatalf("read 256_account_monitor.sql: %v", err)
	}
	sqlText := string(raw)
	for _, want := range []string{
		"CREATE TABLE IF NOT EXISTS account_monitor_config",
		"CREATE TABLE IF NOT EXISTS account_monitor_questions",
		"CREATE TABLE IF NOT EXISTS account_monitor_policies",
		"CREATE TABLE IF NOT EXISTS account_monitor_account_state",
		"CREATE TABLE IF NOT EXISTS account_monitor_runs",
		"CREATE TABLE IF NOT EXISTS account_monitor_dispatch_logs",
		"Ciallo 暗号",
		"糖果推理",
		"tibo探针",
	} {
		if !strings.Contains(sqlText, want) {
			t.Fatalf("expected migration 256 to contain %q", want)
		}
	}

	builtinRaw, err := FS.ReadFile("257_builtin_account_monitor.sql")
	if err != nil {
		t.Fatalf("read 257_builtin_account_monitor.sql: %v", err)
	}
	if !strings.Contains(string(builtinRaw), "CREATE TABLE IF NOT EXISTS account_monitor_builtin_config") {
		t.Fatalf("expected migration 257 to create account_monitor_builtin_config")
	}
}
