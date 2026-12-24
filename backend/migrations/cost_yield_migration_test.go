package migrations

import (
	"strings"
	"testing"
)

func TestCostYieldMigrationPresentAndIdempotent(t *testing.T) {
	raw, err := FS.ReadFile("259_cost_yield_ledger.sql")
	if err != nil {
		t.Fatalf("read 259_cost_yield_ledger.sql: %v", err)
	}
	sqlText := string(raw)
	for _, want := range []string{
		"CREATE TABLE IF NOT EXISTS cost_yield_settings",
		"CREATE TABLE IF NOT EXISTS cost_ledger_entries",
		"CREATE TABLE IF NOT EXISTS cost_ledger_items",
		"idx_cost_ledger_entries_month",
		"idx_cost_ledger_entries_scope",
		"idx_cost_ledger_items_entry",
		"idx_cost_ledger_items_scope",
	} {
		if !strings.Contains(sqlText, want) {
			t.Fatalf("expected migration 259 to contain %q", want)
		}
	}
}
