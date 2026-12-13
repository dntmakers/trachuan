//go:build integration

package ledger

import (
	"context"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestLedger_ReserveAndFinish(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	l := New(pool)
	r := Reservation{ID: "a", Scope: "fixture:test", Session: "session", Route: RouteAct, Purpose: PurposeBody, StartedAt: time.Now().UTC().Truncate(time.Microsecond), MaxBytes: 100, MaxAttempts: 1, TotalBytes: 100}
	if created, reserveErr := l.Reserve(ctx, r); reserveErr != nil || !created {
		t.Fatalf("reserve: created=%v err=%v", created, reserveErr)
	}
	if created, reserveErr := l.Reserve(ctx, r); reserveErr != nil || created {
		t.Fatalf("exact replay: created=%v err=%v", created, reserveErr)
	}
	s, err := l.Summary(ctx, r.Scope)
	if err != nil || s.Attempts != 1 || s.ChargedBytes != 100 || s.Incomplete != 1 || s.UncertainBytes != 100 {
		t.Fatalf("summary=%+v err=%v", s, err)
	}
	f := Completion{Sent: true, Outcome: OutcomeSuccess, WireBytes: 20, ExpandedBytes: 30, Elapsed: time.Second}
	if finishErr := l.Finish(ctx, r.ID, f); finishErr != nil {
		t.Fatal(finishErr)
	}
	if finishErr := l.Finish(ctx, r.ID, f); finishErr != nil {
		t.Fatalf("exact completion replay: %v", finishErr)
	}
	f.WireBytes++
	if finishErr := l.Finish(ctx, r.ID, f); finishErr == nil {
		t.Fatal("conflicting completion accepted")
	}
	s, err = l.Summary(ctx, r.Scope)
	if err != nil || s.Attempts != 1 || s.ChargedBytes != 50 || s.Incomplete != 0 || s.UncertainBytes != 0 || s.Sends != 1 || s.WireBytes.String() != "20" || s.ExpandedBytes.String() != "30" {
		t.Fatalf("summary=%+v err=%v", s, err)
	}
}

func TestMigration_HasLedgerIndexes(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	for _, tc := range []struct{ name, key, predicate string }{
		{"sso_attempt_incomplete_scope_idx", "(scope)", "(outcome IS NULL)"},
		{"sso_attempt_run_id_idx", "(run_id)", "(run_id IS NOT NULL)"},
	} {
		var definition, predicate string
		queryErr := pool.QueryRow(ctx, `SELECT pg_get_indexdef(indexrelid),pg_get_expr(indpred,indrelid) FROM pg_index WHERE indexrelid=to_regclass($1)`, tc.name).Scan(&definition, &predicate)
		if queryErr != nil || !strings.Contains(definition, tc.key) || predicate != tc.predicate {
			t.Fatalf("index %s definition=%q predicate=%q err=%v", tc.name, definition, predicate, queryErr)
		}
	}
}

func TestMigration_CreatesAttemptLedger(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('sso_attempt') IS NOT NULL`).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if !exists {
		t.Fatal("sso_attempt table is missing")
	}
}
