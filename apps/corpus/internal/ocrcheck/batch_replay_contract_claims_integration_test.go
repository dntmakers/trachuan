//go:build integration

package ocrcheck

import (
	"context"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
	"danny.vn/trachuan/internal/testwait"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const boundSubmission = "f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0"

func pollUntil(t *testing.T, ctx context.Context, check func() (bool, error), done <-chan error) {
	t.Helper()
	for {
		ok, err := check()
		if err != nil {
			t.Fatal(err)
		}
		if ok {
			return
		}
		select {
		case result := <-done:
			t.Fatalf("an applier finished before the expected wait: %v", result)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		default:
		}
	}
}

func batchLockWaiters(ctx context.Context, pool *pgxpool.Pool, n int) func() (bool, error) {
	return func() (bool, error) {
		var waiting int
		err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_catalog.pg_locks WHERE locktype = 'advisory' AND classid = 22 AND objid = hashtext('batch_synthetic')::oid AND objsubid = 2 AND NOT granted AND database = (SELECT oid FROM pg_catalog.pg_database WHERE datname = current_database())`).Scan(&waiting)
		return waiting == n, err
	}
}

func holdBatchLock(t *testing.T, ctx context.Context, pool *pgxpool.Pool) pgx.Tx {
	t.Helper()
	holder, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Rollback(context.Background()) })
	if _, err = holder.Exec(ctx, `SELECT pg_advisory_xact_lock(22, hashtext('batch_synthetic'))`); err != nil {
		t.Fatal(err)
	}
	return holder
}

func TestJournalReplay_CreateAttachWaitsForTheBatchLock(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	f := newGatedRun(t, 2)
	f.begin(t)
	f.publishCreate(t, f.allocateCreate(t), 200, createReceiptBody)
	holder := holdBatchLock(t, ctx, f.pool)
	done := make(chan error, 1)
	go func() {
		_, runErr := f.r.Run(ctx, nil, f.options())
		done <- runErr
	}()
	pollUntil(t, ctx, batchLockWaiters(ctx, f.pool, 1), done)
	if got := f.states(t); got != "preparing:-,preparing:-" {
		t.Fatalf("members attached under a held batch lock: %s", got)
	}
	if err := holder.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := f.states(t); got != "submitted:batch_synthetic,submitted:batch_synthetic" {
		t.Fatalf("members %s", got)
	}
}

func TestJournalClaims_CreateAndBindingAttachOneSubmissionInEitherOrder(t *testing.T) {
	for _, createFirst := range []bool{false, true} {
		name := "binding then Create"
		if createFirst {
			name = "Create then binding"
		}
		t.Run(name, func(t *testing.T) {
			ctx := testwait.Context(t, context.Background())
			f := newGatedRun(t, 4)
			if _, err := f.g.BeginBatch(ctx, replayIntents(f.texts[:2]), options().CheckerID(), journalSubmission, replayAccount, time.Now()); err != nil {
				t.Fatal(err)
			}
			if _, err := f.g.BeginBatch(ctx, replayIntents(f.texts[2:]), options().CheckerID(), boundSubmission, replayAccount, time.Now()); err != nil {
				t.Fatal(err)
			}
			create := f.publishCreate(t, f.allocateCreate(t), 200, createReceiptBody)
			holder := holdBatchLock(t, ctx, f.pool)
			createDone, bindDone := make(chan error, 1), make(chan error, 1)
			applyCreate := func() {
				_, err := f.g.ApplyCreateCapture(ctx, f.inv, create, time.Now())
				createDone <- err
			}
			bind := func() {
				_, err := f.g.BeginBinding(ctx, f.inv, boundSubmission, "batch_synthetic", replayAccount)
				bindDone <- err
			}
			first, second := bind, applyCreate
			if createFirst {
				first, second = applyCreate, bind
			}
			go first()
			pollUntil(t, ctx, batchLockWaiters(ctx, f.pool, 1), nil)
			go second()
			pollUntil(t, ctx, batchLockWaiters(ctx, f.pool, 2), nil)
			if err := holder.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			createErr, bindErr := <-createDone, <-bindDone
			winner, loser := bindErr, createErr
			if createFirst {
				winner, loser = createErr, bindErr
			}
			if winner != nil || loser == nil || !strings.Contains(loser.Error(), "belongs to another submission; operator reconciliation required") {
				t.Fatalf("winner error %v, loser error %v", winner, loser)
			}
			calls := f.calls(t)
			replay, _, err := f.g.BatchReplay(ctx, boundSubmission)
			if err != nil {
				t.Fatal(err)
			}
			if createFirst && (f.states(t) != "submitted:batch_synthetic,submitted:batch_synthetic" || calls[0].Disposition != "applied" || replay.CandidateJobID != "") {
				t.Fatalf("Create first: members %s call %+v candidate %q", f.states(t), calls[0], replay.CandidateJobID)
			}
			if !createFirst && (f.states(t) != "preparing:-,preparing:-" || calls[0].Disposition != "pending" || replay.CandidateJobID != "batch_synthetic") {
				t.Fatalf("binding first: members %s call %+v candidate %q", f.states(t), calls[0], replay.CandidateJobID)
			}
		})
	}
}

func TestJournalRun_ReconcileRefusesBeforeAnyClientOrWrite(t *testing.T) {
	f := newGatedRun(t, 2)
	attempts := f.begin(t)
	f.publishCreate(t, f.allocateCreate(t), 200, createReceiptBody)
	f.r.Now = func() time.Time { return attempts[0].CreatedAt.Add(time.Hour) }
	o := options()
	o.Reconcile = true
	if _, err := f.r.Run(context.Background(), nil, o); err == nil || !strings.Contains(err.Error(), "candidate binding") {
		t.Fatalf("format 2 reconciliation: %v", err)
	}
	if f.clients != 0 || f.calls(t)[0].Disposition != "pending" || f.states(t) != "preparing:-,preparing:-" {
		t.Fatalf("clients %d calls %+v members %s", f.clients, f.calls(t), f.states(t))
	}
}

func TestJournalRun_EndedSnapshotNeedsTheFrozenAccount(t *testing.T) {
	f := newGatedRun(t, 2)
	f.submitted(t)
	id, _ := f.publishGet(t, "ended")
	c, err := batchapi.ReadResponseCapture(f.roots.OCR, batchCaptureDir+"/"+id+".json", batchapi.OCRCaptures)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.g.ApplyGetCapture(context.Background(), f.inv, c, time.Now()); err != nil {
		t.Fatal(err)
	}
	f.client.account = strings.Repeat("9", 32)
	f.client.Results = []BatchResult{{CustomID: "unused", Type: "succeeded"}}
	if _, err = f.r.Run(context.Background(), nil, f.options()); err == nil || !strings.Contains(err.Error(), "another provider account") {
		t.Fatalf("ended snapshot with another account: %v", err)
	}
	if got := f.states(t); got != "submitted:batch_synthetic,submitted:batch_synthetic" || f.client.gets != 0 {
		t.Fatalf("members %s gets %d", got, f.client.gets)
	}
}

func TestJournalReplay_BeginWithoutACreateCall(t *testing.T) {
	f := newGatedRun(t, 2)
	attempts := f.begin(t)
	summary, err := f.r.Run(context.Background(), nil, f.options())
	if err != nil || summary.Pending != 2 || f.client.creates != 0 || len(f.calls(t)) != 0 || f.states(t) != "preparing:-,preparing:-" {
		t.Fatalf("summary %+v creates %d calls %+v members %s error %v", summary, f.client.creates, f.calls(t), f.states(t), err)
	}
	f.r.Now = func() time.Time { return attempts[0].CreatedAt.Add(25 * time.Hour) }
	o := options()
	o.Abandon = journalSubmission
	if summary, err = f.r.Run(context.Background(), nil, o); err != nil || summary.Abandoned != 2 {
		t.Fatalf("abandonment %+v error %v", summary, err)
	}
	if got := f.states(t); got != "abandoned:-,abandoned:-" {
		t.Fatalf("members %s", got)
	}
}
