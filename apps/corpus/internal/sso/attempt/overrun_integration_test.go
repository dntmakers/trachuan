//go:build integration

package attempt

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sourcegate"
	"danny.vn/trachuan/apps/corpus/internal/sso/admission"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"github.com/jackc/pgx/v5/pgxpool"
)

func overrunSession(t *testing.T) (*admission.Session, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := admission.Initialize(dir); err != nil {
		t.Fatal(err)
	}
	session, err := admission.Open(dir, admission.Config{RPS: 1, Concurrency: 1, Profile: "serial"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := session.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	return session, dir
}

func TestFinish_IndependentOverrun(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	store := ledger.New(pool)
	for _, tc := range []struct {
		name           string
		wire, expanded int64
		status         int
		transferErr    error
		want           ledger.Outcome
	}{
		{"expansion", 1, 3, 200, nil, ledger.OutcomeFailure},
		{"wire", 7, 0, 200, context.Canceled, ledger.OutcomeFailure},
		{"framing", 0, 0, 200, admission.ErrWindowClosed, ledger.OutcomeFailure},
		{"denial", 1, 2, 403, context.Canceled, ledger.OutcomeDenied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := ledger.Reservation{ID: tc.name, Scope: "fixture:" + tc.name, Session: "session", Route: ledger.RouteAct, Purpose: ledger.PurposeBody, MaxBytes: 100, MaxAttempts: 2, TotalBytes: 200}
			pauses := 0
			session, dir := overrunSession(t)
			gate := fakeGate{now: time.Now(), pause: func() error { pauses++; return session.Pause() }}
			obs := Observation{Sent: true, Status: tc.status, WireBytes: tc.wire, ExpandedBytes: tc.expanded, Overrun: true}
			err := Run(ctx, func(context.Context) error { return nil }, store, gate, r, func(context.Context) (Observation, error) { return obs, tc.transferErr })
			if !errors.Is(err, ledger.ErrBudget) || !errors.Is(err, sourcegate.ErrSourcePaused) || pauses != 1 {
				t.Fatalf("error=%v pauses=%d", err, pauses)
			}
			var outcome string
			var wire, expanded, elapsed int64
			var paused, overrun, sent bool
			var status *int32
			if err = pool.QueryRow(ctx, `SELECT outcome,wire_bytes,expanded_bytes,elapsed_ns,paused,overrun,sent,status FROM sso_attempt WHERE id=$1`, r.ID).Scan(&outcome, &wire, &expanded, &elapsed, &paused, &overrun, &sent, &status); err != nil {
				t.Fatal(err)
			}
			if outcome != string(tc.want) || wire != tc.wire || expanded != tc.expanded || !paused || !overrun {
				t.Fatalf("outcome=%s wire=%d expanded=%d paused=%v overrun=%v", outcome, wire, expanded, paused, overrun)
			}
			summary, e := store.Summary(ctx, r.Scope)
			if e != nil || summary.ChargedBytes != 100 || !summary.Overrun {
				t.Fatalf("summary=%+v err=%v", summary, e)
			}
			c := ledger.Completion{Sent: sent, Status: status, Outcome: tc.want, Elapsed: time.Duration(elapsed), WireBytes: wire, ExpandedBytes: expanded, Paused: paused, Overrun: true}
			if e = store.Finish(ctx, r.ID, c); e != nil {
				t.Fatal(e)
			}
			c.Overrun = false
			if e = store.Finish(ctx, r.ID, c); !errors.Is(e, ledger.ErrConflict) {
				t.Fatalf("bit conflict: %v", e)
			}
			statusAfter, statusErr := admission.Inspect(dir)
			if statusErr != nil || !statusAfter.Paused {
				t.Fatalf("session status=%+v error=%v", statusAfter, statusErr)
			}
			if e = session.Resume(true); e != nil {
				t.Fatal(e)
			}
			r.ID += "-next"
			r.StartedAt = time.Now().UTC().Truncate(time.Microsecond)
			if _, e = store.Reserve(ctx, r); !errors.Is(e, ledger.ErrBudget) {
				t.Fatalf("blocked scope: %v", e)
			}
		})
	}
}

func TestFinish_StaleOverrun(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var runID int64
	if err = pool.QueryRow(ctx, `INSERT INTO run(country,rel,state,generation,snapshot) VALUES ('sg','20990101','running',2,'{}') RETURNING id`).Scan(&runID); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch,generation) VALUES ($1,'fetch',$2,'pending',0,2)`, runID, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	store := ledger.New(pool)
	r := ledger.Reservation{ID: "stale", Scope: fmt.Sprintf("run:%d", runID), RunID: runID, Generation: 2, Stage: "fetch", Item: strings.Repeat("a", 64), Session: "session", Route: ledger.RouteAct, Purpose: ledger.PurposeBody, MaxBytes: 100, MaxAttempts: 2, TotalBytes: 200}
	pauses := 0
	session, dir := overrunSession(t)
	gate := fakeGate{now: time.Now(), pause: func() error { pauses++; return session.Pause() }}
	err = Run(ctx, func(context.Context) error { return nil }, store, gate, r, func(context.Context) (Observation, error) {
		if _, e := pool.Exec(ctx, `UPDATE run SET generation=3 WHERE id=$1`, runID); e != nil {
			t.Fatal(e)
		}
		if _, e := pool.Exec(ctx, `UPDATE run_item SET generation=3 WHERE run_id=$1`, runID); e != nil {
			t.Fatal(e)
		}
		obs := Observation{Sent: true, Status: 403, WireBytes: 1, Overrun: true}
		return obs, errors.Join(admission.ErrWindowClosed, context.Canceled)
	})
	if !errors.Is(err, sourcegate.ErrSourcePaused) || !errors.Is(err, ledger.ErrBudget) || pauses != 1 {
		t.Fatalf("error=%v pauses=%d", err, pauses)
	}
	statusAfter, statusErr := admission.Inspect(dir)
	if statusErr != nil || !statusAfter.Paused {
		t.Fatalf("session status=%+v error=%v", statusAfter, statusErr)
	}
	summary, e := store.Summary(ctx, r.Scope)
	if e != nil || !summary.Overrun || summary.ChargedBytes != 100 {
		t.Fatalf("summary=%+v error=%v", summary, e)
	}
	var generation int
	var state, outcome string
	var bit bool
	if e = pool.QueryRow(ctx, `SELECT generation,state FROM run WHERE id=$1`, runID).Scan(&generation, &state); e != nil || generation != 3 || state != "running" {
		t.Fatalf("generation=%d state=%s error=%v", generation, state, e)
	}
	var itemState string
	var itemGeneration int
	var artifactID *int64
	if e = pool.QueryRow(ctx, `SELECT state,generation,artifact_id FROM run_item WHERE run_id=$1`, runID).Scan(&itemState, &itemGeneration, &artifactID); e != nil || itemState != "pending" || itemGeneration != 3 || artifactID != nil {
		t.Fatalf("item state=%s generation=%d artifact=%v error=%v", itemState, itemGeneration, artifactID, e)
	}
	if e = pool.QueryRow(ctx, `SELECT outcome,overrun FROM sso_attempt WHERE id=$1`, r.ID).Scan(&outcome, &bit); e != nil || outcome != "denied" || !bit {
		t.Fatalf("outcome=%s overrun=%v error=%v", outcome, bit, e)
	}
	r.ID = "new"
	r.Generation = 3
	r.StartedAt = time.Now().UTC().Truncate(time.Microsecond)
	if _, e = store.Reserve(ctx, r); !errors.Is(e, ledger.ErrBudget) {
		t.Fatalf("stale scope not blocked: %v", e)
	}
}
