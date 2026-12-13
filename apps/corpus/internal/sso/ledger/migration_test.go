package ledger

import (
	"os"
	"strings"
	"testing"
)

func TestMigration_DeclaresLedgerIndexes(t *testing.T) {
	data, err := os.ReadFile("../../../migrations/00023_sso_attempt.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, index := range []string{"sso_attempt_incomplete_scope_idx", "sso_attempt_run_id_idx"} {
		if !strings.Contains(string(data), index) {
			t.Errorf("migration missing index %s", index)
		}
	}
}
