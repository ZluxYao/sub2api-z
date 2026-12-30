package migrations

import (
	"strings"
	"testing"
)

func TestCredentialPoolMigrationEmbeddedAndIdempotent(t *testing.T) {
	raw, err := FS.ReadFile("260_credential_pool_z.sql")
	if err != nil {
		t.Fatalf("expected 260_credential_pool_z.sql to be embedded: %v", err)
	}
	sqlText := string(raw)
	for _, want := range []string{
		"CREATE TABLE IF NOT EXISTS credential_pool_settings",
		"CREATE TABLE IF NOT EXISTS credential_pool_items",
		"CREATE TABLE IF NOT EXISTS credential_pool_jobs",
		"CREATE TABLE IF NOT EXISTS credential_pool_events",
		"min_online_count",
		"password_enc",
		"totp_secret_enc",
	} {
		if !strings.Contains(sqlText, want) {
			t.Fatalf("migration missing expected fragment %q", want)
		}
	}
}
