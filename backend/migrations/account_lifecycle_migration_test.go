package migrations

import (
	"strings"
	"testing"
)

func TestAccountLifecycleMigrationPresentAndIdempotent(t *testing.T) {
	raw, err := FS.ReadFile("255_account_lifecycle.sql")
	if err != nil {
		t.Fatalf("read 255_account_lifecycle.sql: %v", err)
	}
	sqlText := string(raw)
	for _, want := range []string{
		"CREATE TABLE IF NOT EXISTS account_lifecycle_profiles",
		"CREATE TABLE IF NOT EXISTS account_lifecycle_daily_stats",
		"CREATE TABLE IF NOT EXISTS account_lifecycle_events",
		"CREATE TABLE IF NOT EXISTS account_lifecycle_sync_state",
		"idx_account_lifecycle_profiles_stage",
		"idx_account_lifecycle_profiles_email",
		"idx_account_lifecycle_daily_stats_date",
		"idx_account_lifecycle_events_account_time",
	} {
		if !strings.Contains(sqlText, want) {
			t.Fatalf("expected migration 255 to contain %q", want)
		}
	}
}
