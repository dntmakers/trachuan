//go:build integration

package ocrcheck

import (
	"context"
	"errors"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
)

func snapshotBody(id, status string) string {
	return `{"id":"` + id + `","type":"message_batch","created_at":"2099-01-01T00:00:00Z","processing_status":"` + status + `"}`
}

func (f createFixture) publishGet(t *testing.T, batch string, status int, body string, complete bool) batchapi.ResponseCapture {
	t.Helper()
	ctx := context.Background()
	id, sequence, err := f.d.AllocateGetCall(ctx, f.w, f.submission)
	if err != nil {
		t.Fatal(err)
	}
	class := batchapi.ReadNone
	if !complete {
		class = batchapi.ReadError
	}
	c := batchapi.ResponseCapture{IntentID: f.submission, CaptureID: id, Operation: "get", AccountFingerprint: replayAccount, Status: status, Body: []byte(body), ReadComplete: complete, ReadErrorClass: class, RequestID: "req_get", ProviderJobID: batch, GetSequence: sequence}
	published, err := batchapi.PublishResponseCapture(f.roots.OCR, batchCaptureDir, c, batchapi.OCRCaptures)
	if err != nil {
		t.Fatal(err)
	}
	return published
}

func (f createFixture) replay(t *testing.T) BatchReplay {
	t.Helper()
	r, _, err := f.d.BatchReplay(context.Background(), f.submission)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestCandidateBinding_IncompleteCreateReconcilesThroughSequencedGet(t *testing.T) {
	ctx := context.Background()
	f := newCreateFixture(t, 2)
	create := f.publish(t, 200, `{"id":"batch_synthetic","processing_status":"in_progress"`, "req_create", false)
	if outcome, err := f.d.ApplyCreateCapture(ctx, f.w, create, replayNow()); err != nil || outcome.Disposition != "unusable" {
		t.Fatalf("create %+v error %v", outcome, err)
	}
	if _, err := f.d.BeginBinding(ctx, f.w, f.submission, "batch_synthetic", replayAccount); err != nil {
		t.Fatal(err)
	}
	running := f.publishGet(t, "batch_synthetic", 200, snapshotBody("batch_synthetic", "in_progress"), true)
	outcome, err := f.d.ApplyCandidateGet(ctx, f.w, running, nil, replayNow())
	if err != nil || outcome.Disposition != "unusable" || outcome.Reason != "binding_pending" {
		t.Fatalf("running candidate %+v error %v", outcome, err)
	}
	ended := f.publishGet(t, "batch_synthetic", 200, snapshotBody("batch_synthetic", "ended"), true)
	if outcome, err = f.d.ApplyCandidateGet(ctx, f.w, ended, nil, replayNow()); err != nil || outcome.Disposition != "awaiting_proof" {
		t.Fatalf("ended without proof %+v error %v", outcome, err)
	}
	if r := f.replay(t); !r.BindingPending || r.LastProcessedGet != 1 {
		t.Fatalf("replay before proof %+v", r)
	}
	if outcome, err = f.d.ApplyCandidateGet(ctx, f.w, ended, f.catalog.CustomIDs, replayNow()); err != nil || outcome.Disposition != "bound" {
		t.Fatalf("bound %+v error %v", outcome, err)
	}
	r := f.replay(t)
	if r.BindingPending || r.CandidateJobID != "" || r.ProviderJobID != "batch_synthetic" || r.ProcessingStatus != "ended" || r.LastProcessedGet != 2 || r.LastAppliedGet != 2 {
		t.Fatalf("replay %+v", r)
	}
	if got := f.states(t); got != "submitted:batch_synthetic,submitted:batch_synthetic" {
		t.Fatalf("members %s", got)
	}
	calls, err := f.d.BatchCalls(ctx, f.submission)
	if err != nil || len(calls) != 3 || calls[0].Disposition != "unusable" || calls[1].Reason != "binding_pending" || calls[2].Disposition != "applied" {
		t.Fatalf("calls %+v error %v", calls, err)
	}
	if _, err = f.d.AllocateCreateCall(ctx, f.w, f.submission); err == nil {
		t.Fatal("binding allowed another Create")
	}
	if again, againErr := f.d.ApplyCandidateGet(ctx, f.w, ended, f.catalog.CustomIDs, replayNow()); againErr != nil || again.Disposition != "applied" || f.replay(t).LastProcessedGet != 2 {
		t.Fatalf("duplicate application %+v error %v", again, againErr)
	}
}

func TestCandidateBinding_LegacySubmissionUsesTheSameRoute(t *testing.T) {
	ctx := context.Background()
	f := newReplayFixture(t, 2)
	legacy := "d1d1d1d1d1d1d1d1d1d1d1d1d1d1d1d1"
	if _, err := f.d.Begin(ctx, replayIntents(f.texts), "checker", "batch", legacy, replayNow()); err != nil {
		t.Fatal(err)
	}
	if err := f.d.Submitted(ctx, legacy, "batch_legacy"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.d.BeginBinding(ctx, f.w, legacy, "batch_legacy", replayAccount); err != nil {
		t.Fatal(err)
	}
	catalog, err := f.d.SubmissionCatalog(ctx, legacy)
	if err != nil {
		t.Fatal(err)
	}
	cf := createFixture{replayFixture: f, submission: legacy, catalog: catalog}
	ended := cf.publishGet(t, "batch_legacy", 200, snapshotBody("batch_legacy", "ended"), true)
	if outcome, applyErr := f.d.ApplyCandidateGet(ctx, f.w, ended, catalog.CustomIDs, replayNow()); applyErr != nil || outcome.Disposition != "bound" {
		t.Fatalf("legacy binding %+v error %v", outcome, applyErr)
	}
	if r := cf.replay(t); r.BindingPending || r.ProviderJobID != "batch_legacy" || r.AccountFingerprint != replayAccount || r.CreateCaptureID != "" {
		t.Fatalf("replay %+v", r)
	}
	if _, err = f.d.BeginBinding(ctx, f.w, legacy, "batch_legacy", strings.Repeat("e", 32)); err == nil {
		t.Fatal("a bound submission accepted another binding")
	}
}

func TestCandidateBinding_RefusesUnprovenOrForeignCandidates(t *testing.T) {
	ctx := context.Background()
	f := newCreateFixture(t, 2)
	create := f.publish(t, 200, `{"id":"batch_synthetic"}`, "req_create", true)
	if _, err := f.d.ApplyCreateCapture(ctx, f.w, create, replayNow()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.d.BeginBinding(ctx, f.w, f.submission, "batch_synthetic", strings.Repeat("e", 32)); err == nil {
		t.Fatal("another account pinned a candidate")
	}
	if _, err := f.d.BeginBinding(ctx, f.w, f.submission, "batch_synthetic", replayAccount); err != nil {
		t.Fatal(err)
	}
	if _, err := f.d.BeginBinding(ctx, f.w, f.submission, "batch_competing", replayAccount); err == nil {
		t.Fatal("a competing candidate replaced the first")
	}
	ended := f.publishGet(t, "batch_synthetic", 200, snapshotBody("batch_synthetic", "ended"), true)
	for name, ids := range map[string][]string{
		"missing":   f.catalog.CustomIDs[:1],
		"duplicate": {f.catalog.CustomIDs[0], f.catalog.CustomIDs[0], f.catalog.CustomIDs[1]},
		"unknown":   append(append([]string{}, f.catalog.CustomIDs...), f.submission+"-0"),
	} {
		if outcome, err := f.d.ApplyCandidateGet(ctx, f.w, ended, ids, replayNow()); err == nil || outcome.Disposition == "bound" {
			t.Fatalf("%s results bound %+v", name, outcome)
		}
	}
	if r := f.replay(t); !r.BindingPending || r.LastProcessedGet != 0 || r.CandidateJobID != "batch_synthetic" {
		t.Fatalf("replay after refused proof %+v", r)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE ocr_check_attempt SET state = 'abandoned' WHERE id = $1`, f.attempts[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.d.ApplyCandidateGet(ctx, f.w, ended, f.catalog.CustomIDs, replayNow()); err == nil {
		t.Fatal("binding attached to an abandoned member")
	}
	r := f.replay(t)
	if !r.BindingPending || r.ProviderJobID != "" || r.LastProcessedGet != 0 || r.LastAppliedGet != 0 {
		t.Fatalf("partial binding committed %+v", r)
	}
	if got := f.states(t); got != "abandoned:-,preparing:-" {
		t.Fatalf("members %s", got)
	}
}

func TestApplyGetCapture_OrderedSnapshots(t *testing.T) {
	ctx := context.Background()
	f := newCreateFixture(t, 1)
	create := f.publish(t, 200, createReceiptBody, "req_create", true)
	if _, err := f.d.ApplyCreateCapture(ctx, f.w, create, replayNow()); err != nil {
		t.Fatal(err)
	}
	partial := f.publishGet(t, "batch_synthetic", 200, snapshotBody("batch_synthetic", "ended"), false)
	outcome, err := f.d.ApplyGetCapture(ctx, f.w, partial, replayNow())
	if err == nil || outcome.Disposition != "unusable" || outcome.Reason != "incomplete" {
		t.Fatalf("partial %+v error %v", outcome, err)
	}
	if r := f.replay(t); r.LastProcessedGet != 1 || r.LastAppliedGet != 0 || r.ProcessingStatus != "in_progress" {
		t.Fatalf("replay %+v", r)
	}
	if again, againErr := f.d.ApplyGetCapture(ctx, f.w, partial, replayNow()); againErr != nil || again.Disposition != "unusable" {
		t.Fatalf("reread %+v error %v", again, againErr)
	}
	canceling := f.publishGet(t, "batch_synthetic", 200, snapshotBody("batch_synthetic", "canceling"), true)
	if outcome, err = f.d.ApplyGetCapture(ctx, f.w, canceling, replayNow()); err != nil || outcome.Disposition != "applied" || outcome.ProcessingStatus != "canceling" {
		t.Fatalf("canceling %+v error %v", outcome, err)
	}
	other := f.publishGet(t, "batch_other", 200, snapshotBody("batch_other", "ended"), true)
	if _, err = f.d.ApplyGetCapture(ctx, f.w, other, replayNow()); err == nil {
		t.Fatal("a Get for another batch applied")
	}
	if _, _, err = f.d.AllocateGetCall(ctx, f.w, f.submission); err == nil {
		t.Fatal("a later Get was allocated past a pending slot")
	}
	r := f.replay(t)
	if r.LastProcessedGet != 2 || r.LastAppliedGet != 2 || r.ProcessingStatus != "canceling" {
		t.Fatalf("replay %+v", r)
	}
}

func TestPublishGetCapture_TooLargeInterruptsTheSlot(t *testing.T) {
	ctx := context.Background()
	f := newCreateFixture(t, 1)
	create := f.publish(t, 200, createReceiptBody, "req_create", true)
	if _, err := f.d.ApplyCreateCapture(ctx, f.w, create, replayNow()); err != nil {
		t.Fatal(err)
	}
	id, sequence, err := f.d.AllocateGetCall(ctx, f.w, f.submission)
	if err != nil {
		t.Fatal(err)
	}
	raw := batchapi.RawResponse{Status: 200, Body: []byte{}, RequestID: "req_get", ReadErrorClass: batchapi.ReadError, BodyTooLarge: true}
	outcome, err := f.d.PublishGetCapture(ctx, f.w, f.submission, id, sequence, replayAccount, "batch_synthetic", raw, replayNow())
	if !errors.Is(err, batchapi.ErrCaptureTooLarge) || outcome.Disposition != "interrupted" || outcome.Reason != "capture_too_large" {
		t.Fatalf("outcome %+v error %v", outcome, err)
	}
	if r := f.replay(t); r.LastProcessedGet != 1 || r.LastAppliedGet != 0 {
		t.Fatalf("replay %+v", r)
	}
	id, sequence, err = f.d.AllocateGetCall(ctx, f.w, f.submission)
	if err != nil || sequence != 2 {
		t.Fatalf("next slot %d error %v", sequence, err)
	}
	ended := batchapi.RawResponse{Status: 200, Body: []byte(snapshotBody("batch_synthetic", "ended")), RequestID: "req_get", ReadComplete: true, ReadErrorClass: batchapi.ReadNone}
	if outcome, err = f.d.PublishGetCapture(ctx, f.w, f.submission, id, sequence, replayAccount, "batch_synthetic", ended, replayNow()); err != nil || outcome.ProcessingStatus != "ended" {
		t.Fatalf("live get %+v error %v", outcome, err)
	}
}

func TestCandidateBinding_RechecksClaimsWhenBinding(t *testing.T) {
	ctx := context.Background()
	f := newCreateFixture(t, 2)
	create := f.publish(t, 200, `{"id":"batch_synthetic"}`, "req_create", true)
	if _, err := f.d.ApplyCreateCapture(ctx, f.w, create, replayNow()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.d.BeginBinding(ctx, f.w, f.submission, "batch_synthetic", replayAccount); err != nil {
		t.Fatal(err)
	}
	ended := f.publishGet(t, "batch_synthetic", 200, snapshotBody("batch_synthetic", "ended"), true)
	if _, err := f.pool.Exec(ctx, `INSERT INTO ocr_check_attempt (ocr_text_id, checker_id, mode, submission_id, batch_id, state, usage) SELECT ocr_text_id, 'other', 'batch', 'e1e1e1e1e1e1e1e1e1e1e1e1e1e1e1e1', 'batch_synthetic', 'submitted', '{"reservation_micro_usd":10}' FROM ocr_check_attempt WHERE id = $1`, f.attempts[0].ID); err != nil {
		t.Fatal(err)
	}
	if outcome, err := f.d.ApplyCandidateGet(ctx, f.w, ended, f.catalog.CustomIDs, replayNow()); err == nil || outcome.Disposition == "bound" {
		t.Fatalf("a candidate claimed by another submission bound %+v", outcome)
	}
	if r := f.replay(t); !r.BindingPending || r.LastProcessedGet != 0 {
		t.Fatalf("replay %+v", r)
	}
}
