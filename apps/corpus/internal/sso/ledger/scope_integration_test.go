//go:build integration

package ledger

import (
	"context"
	"errors"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestLedger_EmptyAndInvalidScopes(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	l := New(pool)
	for _, scope := range []string{"fixture:new", "trial:new", "run:123"} {
		s, summaryErr := l.Summary(ctx, scope)
		if summaryErr != nil || s.Attempts != 0 || s.ChargedBytes != 0 || s.Incomplete != 0 || s.Overrun || s.WireBytes.Sign() != 0 || s.ExpandedBytes.Sign() != 0 {
			t.Fatalf("scope=%s summary=%+v err=%v", scope, s, summaryErr)
		}
	}
	for _, scope := range []string{"", "fixture:", "trial:A", "run:0", "run:01", "run:99999999999999999999", "fixture:http://host"} {
		if _, summaryErr := l.Summary(ctx, scope); summaryErr == nil {
			t.Fatalf("invalid scope %q accepted", scope)
		}
	}
}

func TestLedger_CompletionValidationBeforeTransaction(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	low, high := int32(99), int32(600)
	for _, c := range []Completion{{Sent: true, Outcome: "unknown"}, {Sent: true, Outcome: OutcomeSuccess, Status: &low}, {Sent: true, Outcome: OutcomeSuccess, Status: &high}} {
		finishErr := New(pool).Finish(cancelled, "id", c)
		if finishErr == nil || errors.Is(finishErr, context.Canceled) {
			t.Fatalf("completion=%+v err=%v", c, finishErr)
		}
	}
	minimum, maximum := int32(100), int32(599)
	for _, status := range []*int32{nil, &minimum, &maximum} {
		finishErr := New(pool).Finish(cancelled, "id", Completion{Sent: true, Outcome: OutcomeSuccess, Status: status})
		if !errors.Is(finishErr, context.Canceled) {
			t.Fatalf("valid status=%v err=%v", status, finishErr)
		}
	}
}
