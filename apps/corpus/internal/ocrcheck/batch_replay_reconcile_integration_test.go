//go:build integration

package ocrcheck

import (
	"context"
	"strings"
	"testing"
	"time"
)

func (f *gatedRun) submittedBeforeTheGate(t *testing.T, submission, batch string) {
	t.Helper()
	ctx := context.Background()
	tx, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err = tx.Exec(ctx, `SELECT set_config('trachuan.batch_response_contract', '2', true)`); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE ocr_check_attempt SET state = 'submitted', batch_id = $2 WHERE submission_id = $1`, submission, batch); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

func (f *gatedRun) legacy(t *testing.T, checker, submission string, texts int) []Attempt {
	t.Helper()
	attempts, err := f.g.Begin(context.Background(), replayIntents(f.texts[:texts]), checker, "batch", submission, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return attempts
}

func (f *gatedRun) uncertain(t *testing.T, submission string) {
	t.Helper()
	if err := f.g.Uncertain(context.Background(), submission); err != nil {
		t.Fatal(err)
	}
}

func (f *gatedRun) provable(t *testing.T, submission string, listed bool) {
	t.Helper()
	catalog, err := f.g.SubmissionCatalog(context.Background(), submission)
	if err != nil {
		t.Fatal(err)
	}
	f.client.Results = nil
	for _, id := range catalog.CustomIDs {
		f.client.Results = append(f.client.Results, BatchResult{CustomID: id, Type: "succeeded"})
	}
	f.client.Batches = nil
	if listed {
		f.client.Batches = []Batch{{ID: "batch_synthetic", Ended: true, CreatedAt: catalog.createdAt()}}
	}
	f.client.status = "ended"
}

func (f *gatedRun) reconcile(t *testing.T) (Summary, error) {
	t.Helper()
	o := options()
	o.Reconcile = true
	return f.r.Run(context.Background(), nil, o)
}

func (f *gatedRun) bound(t *testing.T, members int) {
	t.Helper()
	r, _, err := f.g.BatchReplay(context.Background(), journalSubmission)
	if err != nil || r.BindingPending || r.ProviderJobID != "batch_synthetic" || r.ProcessingStatus != "ended" {
		t.Fatalf("replay %+v error %v", r, err)
	}
	want := strings.TrimSuffix(strings.Repeat("submitted:batch_synthetic,", members), ",")
	if got := f.states(t); got != want {
		t.Fatalf("members %s", got)
	}
}

func TestJournalReconcile_BindsEveryUnresolvedKind(t *testing.T) {
	for _, tc := range []struct {
		name    string
		prepare func(*testing.T, *gatedRun)
		listed  bool
	}{
		{"legacy uncertain by discovery", func(t *testing.T, f *gatedRun) {
			f.legacy(t, options().CheckerID(), journalSubmission, 2)
			f.uncertain(t, journalSubmission)
		}, true},
		{"legacy submitted by its recorded batch", func(t *testing.T, f *gatedRun) {
			f.legacy(t, options().CheckerID(), journalSubmission, 2)
			f.submittedBeforeTheGate(t, journalSubmission, "batch_synthetic")
		}, true},
		{"unusable Create by its capture hint", func(t *testing.T, f *gatedRun) {
			f.begin(t)
			published := f.publishCreate(t, f.allocateCreate(t), 200, `{"id":"batch_synthetic"}`)
			if outcome, err := f.g.ApplyCreateCapture(context.Background(), f.inv, published, time.Now()); err != nil || outcome.Disposition != "unusable" {
				t.Fatalf("create %+v error %v", outcome, err)
			}
			f.uncertain(t, journalSubmission)
		}, true},
		{"interrupted Create by discovery", func(t *testing.T, f *gatedRun) {
			f.begin(t)
			if err := f.g.CloseBatchCall(context.Background(), f.inv, f.allocateCreate(t), "interrupted", "", "not_published"); err != nil {
				t.Fatal(err)
			}
			f.uncertain(t, journalSubmission)
		}, true},
		{"oversized Create by discovery", func(t *testing.T, f *gatedRun) {
			f.begin(t)
			if err := f.g.CloseBatchCall(context.Background(), f.inv, f.allocateCreate(t), "interrupted", "", "capture_too_large"); err != nil {
				t.Fatal(err)
			}
			f.uncertain(t, journalSubmission)
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newGatedRun(t, 2)
			tc.prepare(t, f)
			f.provable(t, journalSubmission, tc.listed)
			summary, err := f.reconcile(t)
			if err != nil || summary.Attached != 2 || f.client.gets != 1 || f.client.creates != 0 {
				t.Fatalf("summary %+v gets %d creates %d error %v", summary, f.client.gets, f.client.creates, err)
			}
			f.bound(t, 2)
			if _, err = f.g.AllocateCreateCall(context.Background(), f.inv, journalSubmission); err == nil {
				t.Fatal("binding allowed a Create")
			}
		})
	}
}

func TestJournalReconcile_NonterminalCandidateWaitsForAnotherReconcile(t *testing.T) {
	f := newGatedRun(t, 2)
	f.legacy(t, options().CheckerID(), journalSubmission, 2)
	f.uncertain(t, journalSubmission)
	f.provable(t, journalSubmission, true)
	f.client.Batches[0].Ended = true
	f.client.status = "in_progress"
	summary, err := f.reconcile(t)
	if err != nil || summary.Attached != 0 || summary.Pending != 2 {
		t.Fatalf("summary %+v error %v", summary, err)
	}
	if calls := f.calls(t); len(calls) != 1 || calls[0].Reason != "binding_pending" {
		t.Fatalf("calls %+v", calls)
	}
	f.client.status = "ended"
	if summary, err = f.reconcile(t); err != nil || summary.Attached != 2 {
		t.Fatalf("second reconcile %+v error %v", summary, err)
	}
	f.bound(t, 2)
	if calls := f.calls(t); len(calls) != 2 || calls[1].GetSequence != 2 || calls[1].Disposition != "applied" {
		t.Fatalf("calls %+v", calls)
	}
}

func TestJournalReconcile_InterruptionsResumeTheSameCandidate(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name    string
		prepare func(*testing.T, *gatedRun)
		gets    int
	}{
		{"after BeginBinding", func(t *testing.T, f *gatedRun) {
			if _, err := f.g.BeginBinding(ctx, f.inv, journalSubmission, "batch_synthetic", replayAccount); err != nil {
				t.Fatal(err)
			}
		}, 1},
		{"after the Get capture is published", func(t *testing.T, f *gatedRun) {
			if _, err := f.g.BeginBinding(ctx, f.inv, journalSubmission, "batch_synthetic", replayAccount); err != nil {
				t.Fatal(err)
			}
			f.publishGet(t, "ended")
		}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newGatedRun(t, 2)
			f.legacy(t, options().CheckerID(), journalSubmission, 2)
			f.uncertain(t, journalSubmission)
			tc.prepare(t, f)
			f.provable(t, journalSubmission, false)
			summary, err := f.reconcile(t)
			if err != nil || summary.Attached != 2 || f.client.gets != tc.gets {
				t.Fatalf("summary %+v gets %d error %v", summary, f.client.gets, err)
			}
			f.bound(t, 2)
			if calls := f.calls(t); len(calls) != 1 || calls[0].Disposition != "applied" {
				t.Fatalf("calls %+v", calls)
			}
		})
	}
	t.Run("after apply", func(t *testing.T) {
		f := newGatedRun(t, 2)
		attempts := f.legacy(t, options().CheckerID(), journalSubmission, 2)
		f.uncertain(t, journalSubmission)
		f.provable(t, journalSubmission, true)
		if _, err := f.reconcile(t); err != nil {
			t.Fatal(err)
		}
		summary, err := f.reconcile(t)
		if err != nil || summary.Attached != 0 || f.client.gets != 1 {
			t.Fatalf("reconcile after binding %+v gets %d error %v", summary, f.client.gets, err)
		}
		f.client.Results = nil
		for _, a := range attempts {
			f.client.Results = append(f.client.Results, BatchResult{CustomID: customID(a), Type: "succeeded", Response: Response{FinalUsage: true, Stop: "end_turn", Text: `{"same_document":true,"pages":1,"items":[]}`, Usage: Usage{Input: 100, Output: 50}}})
		}
		if summary, err = f.r.Run(ctx, nil, f.options()); err != nil || summary.Complete != 2 || f.client.gets != 1 {
			t.Fatalf("collect %+v gets %d error %v", summary, f.client.gets, err)
		}
	})
}

func TestJournalReconcile_RefusesWithoutBinding(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		prepare    func(*testing.T, *gatedRun)
	}{
		{"candidate claimed by another submission", "belongs to another submission; operator reconciliation required", func(t *testing.T, f *gatedRun) {
			f.legacy(t, options().CheckerID(), journalSubmission, 2)
			f.uncertain(t, journalSubmission)
			if _, err := f.g.Begin(context.Background(), replayIntents(f.texts[2:]), "other-checker", "batch", boundSubmission, time.Now()); err != nil {
				t.Fatal(err)
			}
			f.submittedBeforeTheGate(t, boundSubmission, "batch_synthetic")
			f.provable(t, journalSubmission, true)
		}},
		{"another account", "another provider account", func(t *testing.T, f *gatedRun) {
			f.begin(t)
			f.uncertain(t, journalSubmission)
			f.provable(t, journalSubmission, true)
			f.client.account = strings.Repeat("9", 32)
		}},
		{"competing candidates", "competing", func(t *testing.T, f *gatedRun) {
			f.begin(t)
			published := f.publishCreate(t, f.allocateCreate(t), 200, `{"id":"batch_other"}`)
			if _, err := f.g.ApplyCreateCapture(context.Background(), f.inv, published, time.Now()); err != nil {
				t.Fatal(err)
			}
			if _, err := f.g.BeginBinding(context.Background(), f.inv, journalSubmission, "batch_synthetic", replayAccount); err != nil {
				t.Fatal(err)
			}
			f.uncertain(t, journalSubmission)
			f.provable(t, journalSubmission, false)
		}},
		{"partial discovery", "carries part of submission", func(t *testing.T, f *gatedRun) {
			f.legacy(t, options().CheckerID(), journalSubmission, 2)
			f.uncertain(t, journalSubmission)
			f.provable(t, journalSubmission, true)
			f.client.Results = f.client.Results[:1]
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newGatedRun(t, 4)
			tc.prepare(t, f)
			_, err := f.reconcile(t)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("reconcile error %v", err)
			}
			if f.client.creates != 0 {
				t.Fatal("reconciliation created a batch")
			}
			if got := f.states(t); !strings.HasPrefix(got, "uncertain:-") {
				t.Fatalf("members %s", got)
			}
		})
	}
}

func TestJournalReconcile_OldAttachPathIsClosedUnderTheGate(t *testing.T) {
	f := newGatedRun(t, 1)
	f.legacy(t, options().CheckerID(), journalSubmission, 1)
	err := f.g.Submitted(context.Background(), journalSubmission, "batch_synthetic")
	if err == nil || !strings.Contains(err.Error(), "journal reducers") {
		t.Fatalf("old attach path under a gate: %v", err)
	}
	if got := f.states(t); got != "preparing:-" {
		t.Fatalf("members %s", got)
	}
}

func (f *gatedRun) snapshot(t *testing.T) string {
	t.Helper()
	var snapshot string
	err := f.pool.QueryRow(context.Background(), `SELECT concat_ws('|',
		(SELECT coalesce(string_agg(row_to_json(a)::text, ',' ORDER BY id), '') FROM ocr_check_attempt a),
		(SELECT coalesce(string_agg(row_to_json(r)::text, ',' ORDER BY submission_id), '') FROM ocr_check_batch_replay r),
		(SELECT coalesce(string_agg(row_to_json(c)::text, ',' ORDER BY capture_id), '') FROM ocr_check_batch_call c))`).Scan(&snapshot)
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func TestJournalReconcile_AnotherKeyWritesNothingUntilItsOwnerReconciles(t *testing.T) {
	for _, tc := range []struct {
		name    string
		prepare func(*testing.T, *gatedRun)
	}{
		{"recorded batch", func(t *testing.T, f *gatedRun) {
			f.legacy(t, options().CheckerID(), journalSubmission, 2)
			f.submittedBeforeTheGate(t, journalSubmission, "batch_synthetic")
		}},
		{"discovered batch", func(t *testing.T, f *gatedRun) {
			f.legacy(t, options().CheckerID(), journalSubmission, 2)
			f.uncertain(t, journalSubmission)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newGatedRun(t, 2)
			tc.prepare(t, f)
			f.provable(t, journalSubmission, true)
			f.client.account = strings.Repeat("9", 32)
			before := f.snapshot(t)
			_, err := f.reconcile(t)
			if tc.name == "recorded batch" && (err == nil || !strings.Contains(err.Error(), "in the submission's creation window; reconcile with the key that created it, or the batch was created outside the window")) {
				t.Fatalf("another key: %v", err)
			}
			if after := f.snapshot(t); after != before || f.client.gets != 0 {
				t.Fatalf("another key wrote to the journal or polled: gets %d", f.client.gets)
			}
			f.client.account = replayAccount
			if summary, err := f.reconcile(t); err != nil || summary.Attached != 2 {
				t.Fatalf("owner reconcile %+v error %v", summary, err)
			}
			f.bound(t, 2)
		})
	}
}

func TestJournalReconcile_OneStoppedSubmissionDoesNotStopTheNext(t *testing.T) {
	f := newGatedRun(t, 4)
	competing := "a0a0a0a0a0a0a0a0a0a0a0a0a0a0a0a0"
	if _, err := f.g.Begin(context.Background(), replayIntents(f.texts[2:]), options().CheckerID(), "batch", competing, time.Now()); err != nil {
		t.Fatal(err)
	}
	f.submittedBeforeTheGate(t, competing, "batch_competing")
	if _, err := f.g.Begin(context.Background(), replayIntents(f.texts[:2]), options().CheckerID(), "batch", journalSubmission, time.Now()); err != nil {
		t.Fatal(err)
	}
	f.uncertain(t, journalSubmission)
	f.provable(t, journalSubmission, true)
	f.client.Batches = append(f.client.Batches, Batch{ID: "batch_competing", Ended: true, CreatedAt: f.client.Batches[0].CreatedAt})
	partial, err := f.g.SubmissionCatalog(context.Background(), competing)
	if err != nil {
		t.Fatal(err)
	}
	f.client.perBatch = map[string][]BatchResult{"batch_competing": {{CustomID: partial.CustomIDs[0], Type: "succeeded"}}}
	summary, err := f.reconcile(t)
	if err == nil || !strings.Contains(err.Error(), competing) || summary.Attached != 2 {
		t.Fatalf("summary %+v error %v", summary, err)
	}
	f.bound(t, 2)
	if f.client.lists != 1 {
		t.Fatalf("listed %d times in one run", f.client.lists)
	}
}

func TestJournalReconcile_SecondBatchWithTheSameRequestsStopsAsCompeting(t *testing.T) {
	f := newGatedRun(t, 2)
	f.legacy(t, options().CheckerID(), journalSubmission, 2)
	f.submittedBeforeTheGate(t, journalSubmission, "batch_synthetic")
	f.provable(t, journalSubmission, true)
	f.client.Batches = append(f.client.Batches, Batch{ID: "batch_double", Ended: true, CreatedAt: f.client.Batches[0].CreatedAt})
	before := f.snapshot(t)
	if _, err := f.reconcile(t); err == nil || !strings.Contains(err.Error(), "competing candidates") {
		t.Fatalf("double Create: %v", err)
	}
	if after := f.snapshot(t); after != before {
		t.Fatal("a competing submission was written")
	}
}

func TestJournalReconcile_DiscoveryLoadsOnlyBatchesInsideAWindow(t *testing.T) {
	f := newGatedRun(t, 2)
	f.legacy(t, options().CheckerID(), journalSubmission, 2)
	f.uncertain(t, journalSubmission)
	f.provable(t, journalSubmission, true)
	created := f.client.Batches[0].CreatedAt
	f.client.Batches = append(f.client.Batches, Batch{ID: "batch_later", Ended: true, CreatedAt: created.Add(time.Hour)})
	f.client.perBatch = map[string][]BatchResult{"batch_later": nil}
	if summary, err := f.reconcile(t); err != nil || summary.Attached != 2 {
		t.Fatalf("summary %+v error %v", summary, err)
	}
	for _, id := range f.client.loads {
		if id == "batch_later" {
			t.Fatal("results of a batch outside every window were loaded")
		}
	}
}

func TestJournalReconcile_DiscoveryBoundsStopWithoutAPartialMatch(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		prepare    func(*gatedRun)
	}{
		{"listing", "listing exceeds", func(f *gatedRun) { f.client.listErr = errListingBound }},
		{"listing order", "not newest first", func(f *gatedRun) { f.client.listErr = errListingOrder }},
		{"results", "results exceed the discovery bound", func(f *gatedRun) { f.client.resultSize = discoveryBatchBytes + 1 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newGatedRun(t, 2)
			f.legacy(t, options().CheckerID(), journalSubmission, 2)
			f.uncertain(t, journalSubmission)
			f.provable(t, journalSubmission, true)
			tc.prepare(f)
			before := f.snapshot(t)
			if _, err := f.reconcile(t); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("bound: %v", err)
			}
			if after := f.snapshot(t); after != before {
				t.Fatal("a bound stop wrote to the journal")
			}
		})
	}
}

func TestJournalAbandon_RefusesAPersistedCandidate(t *testing.T) {
	f := newGatedRun(t, 2)
	attempts := f.legacy(t, options().CheckerID(), journalSubmission, 2)
	f.uncertain(t, journalSubmission)
	if _, err := f.g.BeginBinding(context.Background(), f.inv, journalSubmission, "batch_synthetic", replayAccount); err != nil {
		t.Fatal(err)
	}
	f.r.Now = func() time.Time { return attempts[0].CreatedAt.Add(25 * time.Hour) }
	o := options()
	o.Abandon = journalSubmission
	if _, err := f.r.Run(context.Background(), nil, o); err == nil || !strings.Contains(err.Error(), "never --abandon") {
		t.Fatalf("abandonment with a persisted candidate: %v", err)
	}
	if got := f.states(t); got != "uncertain:-,uncertain:-" {
		t.Fatalf("members %s", got)
	}
}
