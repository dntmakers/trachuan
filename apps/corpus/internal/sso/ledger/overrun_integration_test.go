//go:build integration

package ledger

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestLedger_ReplayedReservationTimestamp(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	l := New(pool)
	r := Reservation{ID: "id", Scope: "fixture:replay", Session: "session", Route: RouteAct, Purpose: PurposeBody, StartedAt: time.Now().UTC().Truncate(time.Microsecond), MaxBytes: 10, MaxAttempts: 2, TotalBytes: 20}
	if created, reserveErr := l.Reserve(ctx, r); reserveErr != nil || !created {
		t.Fatalf("created=%v err=%v", created, reserveErr)
	}
	original := r.StartedAt
	r.StartedAt = original.Add(time.Second)
	if created, reserveErr := l.Reserve(ctx, r); reserveErr != nil || created {
		t.Fatalf("advanced replay created=%v err=%v", created, reserveErr)
	}
	var stored time.Time
	if queryErr := pool.QueryRow(ctx, `SELECT started_at FROM sso_attempt WHERE id=$1`, r.ID).Scan(&stored); queryErr != nil || !stored.Equal(original) {
		t.Fatalf("start=%v err=%v", stored, queryErr)
	}
	r.StartedAt = original.Add(-time.Second)
	if _, reserveErr := l.Reserve(ctx, r); !errors.Is(reserveErr, ErrConflict) {
		t.Fatalf("earlier replay: %v", reserveErr)
	}
	r.StartedAt = original.Add(time.Second)
	r.Purpose = PurposeControl
	if _, reserveErr := l.Reserve(ctx, r); !errors.Is(reserveErr, ErrConflict) {
		t.Fatalf("conflicting replay: %v", reserveErr)
	}
}

func TestLedger_RejectsSuccessfulOverrun(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	l := New(pool)
	r := Reservation{ID: "id", Scope: "fixture:success", Session: "session", Route: RouteAct, Purpose: PurposeBody, StartedAt: time.Now().UTC().Truncate(time.Microsecond), MaxBytes: 1, MaxAttempts: 1, TotalBytes: 1}
	if _, reserveErr := l.Reserve(ctx, r); reserveErr != nil {
		t.Fatal(reserveErr)
	}
	if finishErr := l.Finish(ctx, r.ID, Completion{Sent: true, Outcome: OutcomeSuccess, WireBytes: 2}); !errors.Is(finishErr, ErrBudget) {
		t.Fatalf("successful overrun: %v", finishErr)
	}
	s, summaryErr := l.Summary(ctx, r.Scope)
	if summaryErr != nil || s.Incomplete != 1 || s.ChargedBytes != 1 {
		t.Fatalf("summary=%+v err=%v", s, summaryErr)
	}
}

func TestLedger_ConcurrentOverrunsPreserveLargeTotals(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	l := New(pool)
	r := Reservation{ID: "first", Scope: "fixture:large", Session: "session", Route: RouteAct, Purpose: PurposeBody, StartedAt: time.Now().UTC().Truncate(time.Microsecond), MaxBytes: 1, MaxAttempts: 2, TotalBytes: 2}
	if _, reserveErr := l.Reserve(ctx, r); reserveErr != nil {
		t.Fatal(reserveErr)
	}
	r.ID = "second"
	if _, reserveErr := l.Reserve(ctx, r); reserveErr != nil {
		t.Fatal(reserveErr)
	}
	c := Completion{Sent: true, Outcome: OutcomeFailure, WireBytes: math.MaxInt64, Paused: true, Overrun: true}
	results := make(chan error, 2)
	for _, id := range []string{"first", "second"} {
		go func() { results <- l.Finish(ctx, id, c) }()
	}
	for range 2 {
		if finishErr := <-results; finishErr != nil {
			t.Fatal(finishErr)
		}
	}
	s, summaryErr := l.Summary(ctx, r.Scope)
	if summaryErr != nil || !s.Overrun || s.WireBytes.String() != "18446744073709551614" || s.ChargedBytes != 2 {
		t.Fatalf("summary=%+v err=%v", s, summaryErr)
	}
}

func TestLedger_OverrunExhaustsScope(t *testing.T) {
	for _, outcome := range []Outcome{OutcomeFailure, OutcomeDenied} {
		t.Run(string(outcome), func(t *testing.T) {
			ctx := context.Background()
			pool, err := pgxpool.New(ctx, testdb.New(t))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(pool.Close)
			l := New(pool)
			r := Reservation{ID: "id", Scope: "fixture:overrun", Session: "session", Route: RouteAct, Purpose: PurposeBody, StartedAt: time.Now().UTC().Truncate(time.Microsecond), MaxBytes: 10, MaxAttempts: 3, TotalBytes: 100}
			if _, reserveErr := l.Reserve(ctx, r); reserveErr != nil {
				t.Fatal(reserveErr)
			}
			c := Completion{Sent: true, Outcome: outcome, WireBytes: 8, ExpandedBytes: 7, Paused: true, Overrun: true}
			if finishErr := l.Finish(ctx, r.ID, c); finishErr != nil {
				t.Fatal(finishErr)
			}
			if finishErr := l.Finish(ctx, r.ID, c); finishErr != nil {
				t.Fatalf("replay: %v", finishErr)
			}
			var wire, expanded int64
			var gotOutcome string
			if queryErr := pool.QueryRow(ctx, `SELECT wire_bytes,expanded_bytes,outcome FROM sso_attempt WHERE id=$1`, r.ID).Scan(&wire, &expanded, &gotOutcome); queryErr != nil || wire != 8 || expanded != 7 || gotOutcome != string(outcome) {
				t.Fatalf("wire=%d expanded=%d outcome=%s err=%v", wire, expanded, gotOutcome, queryErr)
			}
			s, summaryErr := l.Summary(ctx, r.Scope)
			if summaryErr != nil || s.Incomplete != 0 || s.ChargedBytes != 10 || s.WireBytes.String() != "8" || s.ExpandedBytes.String() != "7" || !s.Overrun {
				t.Fatalf("summary=%+v err=%v", s, summaryErr)
			}
			var overrun bool
			if queryErr := pool.QueryRow(ctx, `SELECT overrun FROM sso_budget WHERE scope=$1`, r.Scope).Scan(&overrun); queryErr != nil || !overrun {
				t.Fatalf("overrun=%v err=%v", overrun, queryErr)
			}
			if created, reserveErr := l.Reserve(ctx, r); reserveErr != nil || created {
				t.Fatalf("overrun replay created=%v err=%v", created, reserveErr)
			}
			r.ID = "next"
			if _, reserveErr := l.Reserve(ctx, r); !errors.Is(reserveErr, ErrBudget) {
				t.Fatalf("overrun reservation: %v", reserveErr)
			}
		})
	}
}
