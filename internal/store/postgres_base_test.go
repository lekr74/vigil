package store

import (
	"strings"
	"testing"
)

func TestRebindPostgresPlaceholders(t *testing.T) {
	query := "SELECT * FROM hosts WHERE hostname = ? AND display_name = ? AND tags LIKE '%?%'"
	got := rebindPostgresPlaceholders(query)

	if !strings.Contains(got, "hostname = $1") {
		t.Fatalf("first placeholder not rebound: %s", got)
	}
	if !strings.Contains(got, "display_name = $2") {
		t.Fatalf("second placeholder not rebound: %s", got)
	}
	if !strings.Contains(got, "tags LIKE '%?%'") {
		t.Fatalf("placeholder inside quotes should be preserved: %s", got)
	}
}

func TestTranslatePostgresSQLDatetime(t *testing.T) {
	query := `UPDATE active_checks SET next_run_at = datetime('now', ? || ' seconds') WHERE id = ?`
	got := translatePostgresSQL(query)

	if !strings.Contains(got, "CURRENT_TIMESTAMP + (($1)::bigint * INTERVAL '1 second')") {
		t.Fatalf("datetime translation missing: %s", got)
	}
	if !strings.Contains(got, "WHERE id = $2") {
		t.Fatalf("placeholder rebinding missing: %s", got)
	}
}

func TestTranslatePostgresSQLInsertIgnore(t *testing.T) {
	query := `INSERT OR IGNORE INTO sentinel_exclusions (sentinel_id, check_id) VALUES (?, ?)`
	got := translatePostgresSQL(query)

	if !strings.HasPrefix(got, "INSERT INTO sentinel_exclusions") {
		t.Fatalf("insert prefix not translated: %s", got)
	}
	if !strings.Contains(got, "ON CONFLICT DO NOTHING") {
		t.Fatalf("conflict handling missing: %s", got)
	}
}
