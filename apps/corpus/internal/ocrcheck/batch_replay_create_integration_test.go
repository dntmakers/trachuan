//go:build integration

package ocrcheck

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
)

const createReceiptBody = `{"id":"batch_synthetic","type":"message_batch","created_at":"2099-01-01T00:00:00Z","processing_status":"in_progress","request_counts":{"processing":2}}`

type createFixture struct {
	replayFixture
	submission string
	attempts   []Attempt
	call       string
	catalog    submissionCatalog
}

func newCreateFixture(t *testing.T, members int) createFixture {
	t.Helper()
	ctx := context.Background()
	f := createFixture{replayFixture: newReplayFixture(t, members), submission: "c0c0c0c0c0c0c0c0c0c0c0c0c0c0c0c0"}
	f.attempts = adoptedSubmission(t, f.d, f.w, f.texts, f.submission)
	var err error
	if f.call, err = f.d.AllocateCreateCall(ctx, f.w, f.submission); err != nil {
		t.Fatal(err)
	}
	if f.catalog, err = f.d.SubmissionCatalog(ctx, f.submission); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f createFixture) publish(t *testing.T, status int, body, requestID string, complete bool) batchapi.ResponseCapture {
	t.Helper()
	class := batchapi.ReadNone
	if !complete {
		class = batchapi.ReadError
	}
	if status == 0 {
		class, body, requestID = batchapi.ReadTransportError, "", ""
	}
	c := batchapi.ResponseCapture{IntentID: f.submission, CaptureID: f.call, Operation: "create", AccountFingerprint: replayAccount, Status: status, Body: []byte(body), ReadComplete: complete && status != 0, ReadErrorClass: class, RequestID: requestID}
	for _, id := range f.catalog.CustomIDs {
		c.Requests = append(c.Requests, batchapi.CapturedRequest{CustomID: id})
	}
	published, err := batchapi.PublishResponseCapture(f.roots.OCR, batchCaptureDir, c, batchapi.OCRCaptures)
	if err != nil {
		t.Fatal(err)
	}
	return published
}

func (f createFixture) states(t *testing.T) string {
	t.Helper()
	var states string
	if err := f.pool.QueryRow(context.Background(), `SELECT string_agg(state || ':' || coalesce(batch_id, '-'), ',' ORDER BY id) FROM ocr_check_attempt WHERE submission_id = $1`, f.submission).Scan(&states); err != nil {
		t.Fatal(err)
	}
	return states
}

func (f createFixture) callState(t *testing.T) BatchCall {
	t.Helper()
	calls, err := f.d.BatchCalls(context.Background(), f.submission)
	if err != nil || len(calls) != 1 {
		t.Fatalf("calls %+v error %v", calls, err)
	}
	return calls[0]
}

func TestApplyCreateCapture_RestoresTheReceiptWithoutACall(t *testing.T) {
	ctx := context.Background()
	f := newCreateFixture(t, 2)
	if _, err := f.pool.Exec(ctx, `UPDATE ocr_check_attempt SET state = 'uncertain', created_at = created_at - interval '1 hour' WHERE id = $1`, f.attempts[1].ID); err != nil {
		t.Fatal(err)
	}
	c := f.publish(t, 200, createReceiptBody, "req_create", true)
	outcome, err := f.d.ApplyCreateCapture(ctx, f.w, c, replayNow())
	if err != nil || outcome.Disposition != "applied" || outcome.Receipt.ID != "batch_synthetic" {
		t.Fatalf("outcome %+v error %v", outcome, err)
	}
	if got := f.states(t); got != "submitted:batch_synthetic,submitted:batch_synthetic" {
		t.Fatalf("members %s", got)
	}
	open, err := f.d.Open(ctx, "checker")
	if err != nil || len(open) != 2 || open[0].Usage.ReservationMicroUSD != 10 || open[1].Usage.ReservationMicroUSD != 10 {
		t.Fatalf("reservations %+v error %v", open, err)
	}
	r, _, err := f.d.BatchReplay(ctx, f.submission)
	if err != nil || r.BindingPending || r.ProviderJobID != "batch_synthetic" || r.ProcessingStatus != "in_progress" || !r.ProviderCreatedAt.Equal(time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("replay %+v error %v", r, err)
	}
	call := f.callState(t)
	if call.Disposition != "applied" || call.CaptureSHA256 != c.SHA256 || !call.AppliedAt.Equal(replayNow()) {
		t.Fatalf("call %+v", call)
	}
	again, err := f.d.ApplyCreateCapture(ctx, f.w, c, replayNow().Add(time.Hour))
	if err != nil || again.Disposition != "applied" || f.callState(t).AppliedAt != call.AppliedAt {
		t.Fatalf("reapplied %+v error %v", again, err)
	}
	changed := c
	changed.SHA256 = strings.Repeat("0", 64)
	if _, err = f.d.ApplyCreateCapture(ctx, f.w, changed, replayNow()); err == nil {
		t.Fatal("a capture with another digest matched the applied call")
	}
}

func TestApplyCreateCapture_MemberStates(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, state, batch, want string
		ok                       bool
	}{
		{"same batch submitted", "submitted", "batch_synthetic", "submitted:batch_synthetic,submitted:batch_synthetic", true},
		{"same batch complete", "complete", "batch_synthetic", "complete:batch_synthetic,submitted:batch_synthetic", true},
		{"same batch failed", "failed", "batch_synthetic", "failed:batch_synthetic,submitted:batch_synthetic", true},
		{"other batch", "submitted", "batch_other", "submitted:batch_other,preparing:-", false},
		{"failed without batch", "failed", "", "failed:-,preparing:-", false},
		{"abandoned", "abandoned", "", "abandoned:-,preparing:-", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCreateFixture(t, 2)
			batch := any(nil)
			if tc.batch != "" {
				batch = tc.batch
			}
			if _, err := f.pool.Exec(ctx, `UPDATE ocr_check_attempt SET state = $2, batch_id = $3, usage = '{"final_usage":true}' WHERE id = $1`, f.attempts[0].ID, tc.state, batch); err != nil {
				t.Fatal(err)
			}
			c := f.publish(t, 200, createReceiptBody, "req_create", true)
			_, err := f.d.ApplyCreateCapture(ctx, f.w, c, replayNow())
			if (err == nil) != tc.ok {
				t.Fatalf("apply error %v", err)
			}
			if got := f.states(t); got != tc.want {
				t.Fatalf("members %s", got)
			}
			r, _, readErr := f.d.BatchReplay(ctx, f.submission)
			call := f.callState(t)
			if readErr != nil || r.BindingPending == tc.ok || (call.Disposition == "applied") != tc.ok {
				t.Fatalf("replay %+v call %+v error %v", r, call, readErr)
			}
		})
	}
}

func TestApplyCreateCapture_EveryMemberTerminalIsIdempotent(t *testing.T) {
	ctx := context.Background()
	f := newCreateFixture(t, 2)
	if _, err := f.pool.Exec(ctx, `UPDATE ocr_check_attempt SET state = 'complete', batch_id = 'batch_synthetic', usage = '{"final_usage":true}' WHERE submission_id = $1`, f.submission); err != nil {
		t.Fatal(err)
	}
	c := f.publish(t, 200, createReceiptBody, "req_create", true)
	if outcome, err := f.d.ApplyCreateCapture(ctx, f.w, c, replayNow()); err != nil || outcome.Disposition != "applied" {
		t.Fatalf("outcome %+v error %v", outcome, err)
	}
	if got := f.states(t); got != "complete:batch_synthetic,complete:batch_synthetic" {
		t.Fatalf("members %s", got)
	}
}

func TestApplyCreateCapture_ProvenRejectionFailsMembersOnce(t *testing.T) {
	ctx := context.Background()
	f := newCreateFixture(t, 2)
	body := `{"type":"error","error":{"type":"invalid_request_error","message":"synthetic"},"request_id":"req_rejected"}`
	c := f.publish(t, 400, body, "req_rejected", true)
	outcome, err := f.d.ApplyCreateCapture(ctx, f.w, c, replayNow())
	if err != nil || outcome.Disposition != "rejected" {
		t.Fatalf("outcome %+v error %v", outcome, err)
	}
	if got := f.states(t); got != "failed:-,failed:-" {
		t.Fatalf("members %s", got)
	}
	var usage Usage
	var data []byte
	if err = f.pool.QueryRow(ctx, `SELECT usage FROM ocr_check_attempt WHERE id = $1`, f.attempts[0].ID).Scan(&data); err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, &usage); err != nil || !usage.Final || usage.APIStatus != 400 || usage.RequestID != "req_rejected" || usage.APIErrorType != "invalid_request_error" || usage.ReservationMicroUSD != 10 || usage.CostMicroUSD != 0 {
		t.Fatalf("usage %+v error %v", usage, err)
	}
	if call := f.callState(t); call.Disposition != "applied" || call.CaptureSHA256 != c.SHA256 {
		t.Fatalf("call %+v", call)
	}
}

func TestApplyCreateCapture_UnprovenResponsesKeepReservations(t *testing.T) {
	ctx := context.Background()
	rejection := `{"type":"error","error":{"type":"invalid_request_error","message":"synthetic"}}`
	for _, tc := range []struct {
		name, body, requestID, reason string
		status                        int
		complete                      bool
	}{
		{"server error", rejection, "req_x", "not_rejected", 500, true},
		{"timeout status", rejection, "req_x", "not_rejected", 408, true},
		{"no request id", rejection, "", "not_rejected", 400, true},
		{"ambiguous envelope", `{"type":"error","error":{"type":"invalid_request_error","TYPE":"api_error"}}`, "req_x", "not_rejected", 400, true},
		{"partial rejection", rejection, "req_x", "incomplete", 400, false},
		{"partial success", createReceiptBody, "req_x", "incomplete", 200, false},
		{"success without receipt", `{"id":"batch_synthetic"}`, "req_x", "no_receipt", 200, true},
		{"no response", "", "", "no_response", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCreateFixture(t, 1)
			c := f.publish(t, tc.status, tc.body, tc.requestID, tc.complete)
			outcome, err := f.d.ApplyCreateCapture(ctx, f.w, c, replayNow())
			if err != nil || outcome.Disposition != "unusable" || outcome.Reason != tc.reason {
				t.Fatalf("outcome %+v error %v", outcome, err)
			}
			if got := f.states(t); got != "preparing:-" {
				t.Fatalf("members %s", got)
			}
			call := f.callState(t)
			if call.Disposition != "unusable" || call.Reason != tc.reason || call.CaptureSHA256 != c.SHA256 {
				t.Fatalf("call %+v", call)
			}
			if _, err = f.d.AllocateCreateCall(ctx, f.w, f.submission); err == nil {
				t.Fatal("an unusable Create granted another Create")
			}
		})
	}
}

func TestApplyCreateCapture_RefusesForeignOrLateEvidence(t *testing.T) {
	ctx := context.Background()
	f := newCreateFixture(t, 1)
	c := f.publish(t, 200, createReceiptBody, "req_create", true)
	other := c
	other.Requests = []batchapi.CapturedRequest{{CustomID: f.submission + "-999"}}
	if _, err := f.d.ApplyCreateCapture(ctx, f.w, other, replayNow()); err == nil {
		t.Fatal("a capture with other membership applied")
	}
	account := c
	account.AccountFingerprint = strings.Repeat("e", 32)
	if _, err := f.d.ApplyCreateCapture(ctx, f.w, account, replayNow()); err == nil {
		t.Fatal("a capture from another account applied")
	}
	if err := f.d.CloseBatchCall(ctx, f.w, f.call, "interrupted", "", "not_published"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.d.ApplyCreateCapture(ctx, f.w, c, replayNow()); err == nil {
		t.Fatal("a capture for an interrupted call applied")
	}
	if got := f.states(t); got != "preparing:-" {
		t.Fatalf("members %s", got)
	}
}

func TestPublishCreateCapture_TooLargeInterruptsTheCall(t *testing.T) {
	ctx := context.Background()
	f := newCreateFixture(t, 1)
	raw := batchapi.RawResponse{Status: 200, Body: []byte{}, RequestID: "req_create", ReadErrorClass: batchapi.ReadError, BodyTooLarge: true}
	outcome, err := f.d.PublishCreateCapture(ctx, f.w, f.submission, f.call, replayAccount, raw, replayNow())
	if !errors.Is(err, batchapi.ErrCaptureTooLarge) || outcome.Disposition != "interrupted" || outcome.Reason != "capture_too_large" {
		t.Fatalf("outcome %+v error %v", outcome, err)
	}
	if call := f.callState(t); call.Disposition != "interrupted" || call.Reason != "capture_too_large" {
		t.Fatalf("call %+v", call)
	}
	if entries, readErr := os.ReadDir(filepath.Join(f.roots.OCR, batchCaptureDir)); len(entries) != 0 && !errors.Is(readErr, os.ErrNotExist) {
		t.Fatalf("oversized capture published %d files", len(entries))
	}
	if got := f.states(t); got != "preparing:-" {
		t.Fatalf("members %s", got)
	}
	if _, err = f.d.AllocateCreateCall(ctx, f.w, f.submission); err == nil {
		t.Fatal("an oversized Create granted a second Create")
	}
	if _, err = f.d.BeginBinding(ctx, f.w, f.submission, "batch_synthetic", replayAccount); err != nil {
		t.Fatalf("an oversized Create could not reach candidate binding: %v", err)
	}
	f2 := newCreateFixture(t, 1)
	ok := batchapi.RawResponse{Status: 200, Body: []byte(createReceiptBody), RequestID: "req_create", ReadComplete: true, ReadErrorClass: batchapi.ReadNone}
	if outcome, err = f2.d.PublishCreateCapture(ctx, f2.w, f2.submission, f2.call, replayAccount, ok, replayNow()); err != nil || outcome.Disposition != "applied" {
		t.Fatalf("live create %+v error %v", outcome, err)
	}
}

type appliedResult struct {
	disposition string
	err         error
}

func applyTwice(apply func(time.Time) (string, error)) []appliedResult {
	start := make(chan struct{})
	results := make(chan appliedResult, 2)
	for i := range 2 {
		go func(at time.Time) {
			<-start
			disposition, err := apply(at)
			results <- appliedResult{disposition, err}
		}(replayNow().Add(time.Duration(i) * time.Hour))
	}
	close(start)
	return []appliedResult{<-results, <-results}
}

func TestApplyCreateCapture_ConcurrentAppliersApplyOnce(t *testing.T) {
	ctx := context.Background()
	f := newCreateFixture(t, 2)
	c := f.publish(t, 200, createReceiptBody, "req_create", true)
	for _, result := range applyTwice(func(at time.Time) (string, error) {
		outcome, err := f.d.ApplyCreateCapture(ctx, f.w, c, at)
		return outcome.Disposition, err
	}) {
		if result.err != nil || result.disposition != "applied" {
			t.Fatalf("concurrent applier %+v", result)
		}
	}
	call := f.callState(t)
	if call.Disposition != "applied" || (!call.AppliedAt.Equal(replayNow()) && !call.AppliedAt.Equal(replayNow().Add(time.Hour))) {
		t.Fatalf("call %+v", call)
	}
	if got := f.states(t); got != "submitted:batch_synthetic,submitted:batch_synthetic" {
		t.Fatalf("members %s", got)
	}
}

func TestApplyGetCapture_ConcurrentAppliersApplyOnce(t *testing.T) {
	ctx := context.Background()
	f := newCreateFixture(t, 1)
	create := f.publish(t, 200, createReceiptBody, "req_create", true)
	if _, err := f.d.ApplyCreateCapture(ctx, f.w, create, replayNow()); err != nil {
		t.Fatal(err)
	}
	get := f.publishGet(t, "batch_synthetic", 200, snapshotBody("batch_synthetic", "ended"), true)
	for _, result := range applyTwice(func(at time.Time) (string, error) {
		outcome, err := f.d.ApplyGetCapture(ctx, f.w, get, at)
		return outcome.Disposition, err
	}) {
		if result.err != nil || result.disposition != "applied" {
			t.Fatalf("concurrent applier %+v", result)
		}
	}
	if r := f.replay(t); r.LastProcessedGet != 1 || r.LastAppliedGet != 1 || r.ProcessingStatus != "ended" {
		t.Fatalf("replay %+v", r)
	}
}

func TestApplyCreateCapture_AppliedMarkFailureRollsBackTheReceipt(t *testing.T) {
	ctx := context.Background()
	f := newCreateFixture(t, 2)
	for _, statement := range []string{
		`CREATE FUNCTION test_fail_applied_mark() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic applied-mark failure'; END $$`,
		`CREATE TRIGGER ocr_check_batch_call_zz_test_fail BEFORE UPDATE ON ocr_check_batch_call FOR EACH ROW WHEN (NEW.disposition = 'applied') EXECUTE FUNCTION test_fail_applied_mark()`,
	} {
		if _, err := f.pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	c := f.publish(t, 200, createReceiptBody, "req_create", true)
	if _, err := f.d.ApplyCreateCapture(ctx, f.w, c, replayNow()); err == nil || !strings.Contains(err.Error(), "synthetic applied-mark failure") {
		t.Fatalf("apply with a failing applied mark: %v", err)
	}
	if got := f.states(t); got != "preparing:-,preparing:-" {
		t.Fatalf("members %s", got)
	}
	r, _, err := f.d.BatchReplay(ctx, f.submission)
	if err != nil || !r.BindingPending || r.ProviderJobID != "" || f.callState(t).Disposition != "pending" {
		t.Fatalf("replay %+v call %+v error %v", r, f.callState(t), err)
	}
	if _, err = f.pool.Exec(ctx, `DROP TRIGGER ocr_check_batch_call_zz_test_fail ON ocr_check_batch_call`); err != nil {
		t.Fatal(err)
	}
	if outcome, applyErr := f.d.ApplyCreateCapture(ctx, f.w, c, replayNow()); applyErr != nil || outcome.Disposition != "applied" {
		t.Fatalf("apply after the failure %+v error %v", outcome, applyErr)
	}
}
