//go:build integration

package admission_test

import (
	"context"
	"os"
	"testing"
	"testing/synctest"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sso/admission"
	"danny.vn/trachuan/apps/corpus/internal/sso/attempt"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestSession_RealLedger(t *testing.T) {
	ctx := context.Background()
	pool, poolErr := pgxpool.New(ctx, testdb.New(t))
	if poolErr != nil {
		t.Fatal(poolErr)
	}
	t.Cleanup(pool.Close)
	if pingErr := pool.Ping(ctx); pingErr != nil {
		t.Fatal(pingErr)
	}
	dir := t.TempDir()
	if chmodErr := os.Chmod(dir, 0700); chmodErr != nil {
		t.Fatal(chmodErr)
	}
	store := ledger.New(pool)
	reservation := ledger.Reservation{ID: "admission-attempt", Scope: "fixture:admission", Session: "session", Route: ledger.RouteAct, Purpose: ledger.PurposeBody, MaxBytes: 100, MaxAttempts: 1, TotalBytes: 100}
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(19*time.Hour + 2*time.Second) //nolint:forbidigo // Advance the synthetic clock into the collection window.
		if initErr := admission.Initialize(dir); initErr != nil {
			t.Fatal(initErr)
		}
		session, err := admission.Open(dir, admission.Config{RPS: 1, Concurrency: 1, Profile: "serial"})
		if err != nil {
			t.Fatal(err)
		}
		admission.EnableSyntheticClock(session)
		time.Sleep(2 * time.Second) //nolint:forbidigo // Advance past the synthetic handoff interval.
		err = attempt.Run(ctx, func(context.Context) error { return nil }, store, session, reservation, func(ctx context.Context) (attempt.Observation, error) {
			if startErr := admission.Start(ctx, func() error { return nil }); startErr != nil {
				return attempt.Observation{}, startErr
			}
			return attempt.Observation{Sent: true, Status: 200, WireBytes: 20, ExpandedBytes: 30}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := session.Close(); err != nil {
			t.Fatal(err)
		}
	})
	summary, err := store.Summary(ctx, reservation.Scope)
	if err != nil || summary.Attempts != 1 || summary.ChargedBytes != 50 || summary.Incomplete != 0 {
		t.Fatalf("summary %+v error %v", summary, err)
	}
	var sent bool
	var status int
	var outcome string
	if err := pool.QueryRow(ctx, `SELECT sent,status,outcome FROM sso_attempt WHERE id=$1`, reservation.ID).Scan(&sent, &status, &outcome); err != nil {
		t.Fatal(err)
	}
	if !sent || status != 200 || outcome != string(ledger.OutcomeSuccess) {
		t.Fatalf("sent=%v status=%d outcome=%s", sent, status, outcome)
	}
}
