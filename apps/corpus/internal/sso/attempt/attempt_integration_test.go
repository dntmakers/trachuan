//go:build integration

package attempt

import (
	"context"
	"errors"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sourcegate"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestRun_OverrunLedgerCharge(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	store := ledger.New(pool)
	reservation := ledger.Reservation{ID: "overrun", Scope: "fixture:overrun", Session: "session", Route: ledger.RouteAct, Purpose: ledger.PurposeBody, MaxBytes: 10, MaxAttempts: 3, TotalBytes: 100}
	pauses := 0
	gate := fakeGate{now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), pause: func() error { pauses++; return nil }}
	permission := func(context.Context) error { return nil }
	transfer := func(context.Context) (Observation, error) {
		return Observation{Sent: true, Status: 200, WireBytes: 8, ExpandedBytes: 7, Overrun: true}, nil
	}
	err = Run(ctx, permission, store, gate, reservation, transfer)
	if !errors.Is(err, ledger.ErrBudget) || !errors.Is(err, sourcegate.ErrSourcePaused) || pauses != 1 {
		t.Fatalf("err=%v pauses=%d", err, pauses)
	}
	summary, err := store.Summary(ctx, reservation.Scope)
	if err != nil || summary.Incomplete != 0 || summary.ChargedBytes != 10 || !summary.WireBytes.IsInt64() || summary.WireBytes.Int64() != 8 || !summary.ExpandedBytes.IsInt64() || summary.ExpandedBytes.Int64() != 7 || summary.Pauses != 1 {
		t.Fatalf("summary=%+v err=%v", summary, err)
	}
	reservation.ID = "next"
	err = Run(ctx, permission, store, gate, reservation, transfer)
	if !errors.Is(err, ledger.ErrBudget) || errors.Is(err, sourcegate.ErrSourcePaused) || pauses != 1 {
		t.Fatalf("next err=%v pauses=%d", err, pauses)
	}
}

func TestRun_InterruptedLedgerCharge(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	store := ledger.New(pool)
	reservation := ledger.Reservation{ID: "attempt-a", Scope: "fixture:test", Session: "session", Route: ledger.RouteAct, Purpose: ledger.PurposeBody, MaxBytes: 100, MaxAttempts: 2, TotalBytes: 200}
	gate := fakeGate{now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	calls := 0
	transfer := func(context.Context) (Observation, error) {
		calls++
		return Observation{Sent: true, WireBytes: 20, ExpandedBytes: 30}, context.Canceled
	}
	permission := func(context.Context) error { return nil }
	err = Run(ctx, permission, store, gate, reservation, transfer)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("first run: %v", err)
	}
	gate.now = gate.now.Add(time.Minute)
	err = Run(ctx, permission, store, gate, reservation, transfer)
	if !errors.Is(err, ErrDuplicate) || calls != 1 {
		t.Fatalf("duplicate: err=%v calls=%d", err, calls)
	}
	summary, err := store.Summary(ctx, reservation.Scope)
	if err != nil || summary.Attempts != 1 || summary.ChargedBytes != 50 || summary.Incomplete != 0 {
		t.Fatalf("summary %+v err %v", summary, err)
	}
	var outcome string
	var sent bool
	var wire, expanded int64
	if err = pool.QueryRow(ctx, `SELECT outcome,sent,wire_bytes,expanded_bytes FROM sso_attempt WHERE id=$1`, reservation.ID).Scan(&outcome, &sent, &wire, &expanded); err != nil {
		t.Fatal(err)
	}
	if outcome != string(ledger.OutcomeInterrupted) || !sent || wire != 20 || expanded != 30 {
		t.Fatalf("outcome %s sent %v wire %d expanded %d", outcome, sent, wire, expanded)
	}
}
