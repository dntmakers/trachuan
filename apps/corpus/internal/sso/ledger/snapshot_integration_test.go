//go:build integration

package ledger

import (
	"context"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestLedger_FixtureSnapshot(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	l := New(pool)
	r := Reservation{ID: "snap-f01-r0", Scope: "fixture:snap", Session: "session", Route: RouteRobots, Purpose: PurposePolicy, StartedAt: time.Date(2026, 1, 1, 0, 0, 0, 123000, time.UTC), MaxBytes: 100, MaxAttempts: 30, TotalBytes: 3000}
	if created, reserveErr := l.Reserve(ctx, r); reserveErr != nil || !created {
		t.Fatalf("reserve %v %v", created, reserveErr)
	}
	snapshot, err := l.FixtureSnapshot(ctx, "snap")
	if err != nil {
		t.Fatal(err)
	}
	if !snapshot.Exists || snapshot.Scope != r.Scope || snapshot.Attempts != 1 || snapshot.ChargedBytes != 100 || len(snapshot.Rows) != 1 || snapshot.Rows[0].Reservation.ID != r.ID || snapshot.Rows[0].Completion != nil {
		t.Fatalf("snapshot %+v", snapshot)
	}
	if finishErr := l.Finish(ctx, r.ID, Completion{Sent: true, Outcome: OutcomeFailure, WireBytes: 10, ExpandedBytes: 5}); finishErr != nil {
		t.Fatal(finishErr)
	}
	snapshot, err = l.FixtureSnapshot(ctx, "snap")
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.ChargedBytes != 15 || snapshot.Sends != 1 || snapshot.WireBytes.Int64() != 10 || snapshot.ExpandedBytes.Int64() != 5 || snapshot.Rows[0].Completion == nil || snapshot.Rows[0].Completion.Outcome != OutcomeFailure {
		t.Fatalf("snapshot %+v", snapshot)
	}
}
