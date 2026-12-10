//go:build integration

package ocrcheck

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
)

func (f *gatedRun) states(t *testing.T) string {
	t.Helper()
	var states string
	if err := f.pool.QueryRow(context.Background(), `SELECT string_agg(state || ':' || coalesce(batch_id, '-'), ',' ORDER BY id) FROM ocr_check_attempt WHERE submission_id = $1`, journalSubmission).Scan(&states); err != nil {
		t.Fatal(err)
	}
	return states
}

func (f *gatedRun) begin(t *testing.T) []Attempt {
	t.Helper()
	attempts, err := f.g.BeginBatch(context.Background(), replayIntents(f.texts), options().CheckerID(), journalSubmission, replayAccount, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return attempts
}

func (f *gatedRun) allocateCreate(t *testing.T) string {
	t.Helper()
	call, err := f.g.AllocateCreateCall(context.Background(), f.inv, journalSubmission)
	if err != nil {
		t.Fatal(err)
	}
	return call
}

func TestJournalReplay_CreateInterruptions(t *testing.T) {
	for _, tc := range []struct {
		name, disposition, reason, states string
		prepare                           func(*testing.T, *gatedRun)
		gets                              int
	}{
		{"before publication", "interrupted", "not_published", "preparing:-,preparing:-", func(t *testing.T, f *gatedRun) {
			f.begin(t)
			f.allocateCreate(t)
		}, 0},
		{"after publication before commit", "applied", "", "submitted:batch_synthetic,submitted:batch_synthetic", func(t *testing.T, f *gatedRun) {
			f.begin(t)
			f.publishCreate(t, f.allocateCreate(t), 200, createReceiptBody)
		}, 1},
		{"after commit", "applied", "", "submitted:batch_synthetic,submitted:batch_synthetic", func(t *testing.T, f *gatedRun) {
			f.submitted(t)
		}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newGatedRun(t, 2)
			tc.prepare(t, f)
			summary, err := f.r.Run(context.Background(), nil, f.options())
			if err != nil {
				t.Fatal(err)
			}
			calls := f.calls(t)
			if f.client.creates != 0 || f.client.gets != tc.gets || calls[0].Operation != "create" || calls[0].Disposition != tc.disposition || calls[0].Reason != tc.reason {
				t.Fatalf("creates %d gets %d calls %+v", f.client.creates, f.client.gets, calls)
			}
			if got := f.states(t); got != tc.states || summary.Pending != 2 || summary.Submitted != 0 {
				t.Fatalf("members %s summary %+v", got, summary)
			}
			if _, err = f.g.AllocateCreateCall(context.Background(), f.inv, journalSubmission); err == nil {
				t.Fatal("a second Create was allowed")
			}
		})
	}
}

func TestJournalReplay_GetInterruptions(t *testing.T) {
	for _, tc := range []struct {
		name    string
		prepare func(*testing.T, *gatedRun) string
		first   string
	}{
		{"before publication", func(t *testing.T, f *gatedRun) string {
			id, _, err := f.g.AllocateGetCall(context.Background(), f.inv, journalSubmission)
			if err != nil {
				t.Fatal(err)
			}
			return id
		}, "interrupted"},
		{"after commit", func(t *testing.T, f *gatedRun) string {
			id, _ := f.publishGet(t, "in_progress")
			c, err := batchapi.ReadResponseCapture(f.roots.OCR, filepath.Join(batchCaptureDir, id+".json"), batchapi.OCRCaptures)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = f.g.ApplyGetCapture(context.Background(), f.inv, c, time.Now()); err != nil {
				t.Fatal(err)
			}
			return id
		}, "applied"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newGatedRun(t, 2)
			f.submitted(t)
			first := tc.prepare(t, f)
			before := f.calls(t)[1]
			if _, err := f.r.Run(context.Background(), nil, f.options()); err != nil {
				t.Fatal(err)
			}
			calls := f.calls(t)
			if len(calls) != 3 || calls[1].CaptureID != first || calls[1].Disposition != tc.first || !calls[1].AppliedAt.Equal(before.AppliedAt) && tc.first == "applied" {
				t.Fatalf("calls %+v", calls)
			}
			if calls[2].GetSequence != 2 || calls[2].Disposition != "applied" || f.client.gets != 1 {
				t.Fatalf("next Get %+v after %d provider Gets", calls[2], f.client.gets)
			}
			r, _, err := f.g.BatchReplay(context.Background(), journalSubmission)
			if err != nil || r.LastProcessedGet != 2 || r.LastAppliedGet != 2 {
				t.Fatalf("replay %+v error %v", r, err)
			}
		})
	}
}

func TestJournalReplay_EndedDownloadRestarts(t *testing.T) {
	for _, applied := range []bool{false, true} {
		t.Run(fmt.Sprint("applied ", applied), func(t *testing.T) {
			f := newGatedRun(t, 2)
			attempts := f.submitted(t)
			id, _ := f.publishGet(t, "ended")
			if applied {
				c, err := batchapi.ReadResponseCapture(f.roots.OCR, filepath.Join(batchCaptureDir, id+".json"), batchapi.OCRCaptures)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = f.g.ApplyGetCapture(context.Background(), f.inv, c, time.Now()); err != nil {
					t.Fatal(err)
				}
			}
			for _, a := range attempts {
				f.client.Results = append(f.client.Results, BatchResult{CustomID: customID(a), Type: "succeeded", Response: Response{FinalUsage: true, Stop: "end_turn", Text: `{"same_document":true,"pages":1,"items":[]}`, Usage: Usage{Input: 100, Output: 50}}})
			}
			summary, err := f.r.Run(context.Background(), nil, f.options())
			if err != nil {
				t.Fatal(err)
			}
			if f.client.gets != 0 || f.client.creates != 0 || summary.Complete != 2 {
				t.Fatalf("gets %d creates %d summary %+v", f.client.gets, f.client.creates, summary)
			}
			if got := f.states(t); got != "complete:batch_synthetic,complete:batch_synthetic" {
				t.Fatalf("members %s", got)
			}
		})
	}
}

func TestJournalReplay_DigestIsReadAgainBeforeApplying(t *testing.T) {
	f := newGatedRun(t, 1)
	f.begin(t)
	published := f.publishCreate(t, f.allocateCreate(t), 200, createReceiptBody)
	scan, err := f.g.ScanCaptures(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	entry := scan.Submissions[journalSubmission]
	ref := entry.Pending[0]
	if ref.SHA256 != published.SHA256 {
		t.Fatalf("scan digest %s, published %s", ref.SHA256, published.SHA256)
	}
	ref.SHA256 = strings.Repeat("0", 64)
	f.r.Now = time.Now
	if err = f.r.applyPending(context.Background(), f.g, entry, ref); err == nil || !strings.Contains(err.Error(), "changed after discovery") {
		t.Fatalf("a capture with another digest was applied: %v", err)
	}
	if call := f.calls(t)[0]; call.Disposition != "pending" {
		t.Fatalf("call %+v", call)
	}
}

func TestJournalAbandon_RefusesACapturedOrOversizedCreate(t *testing.T) {
	historical := func(t *testing.T, f *gatedRun, status int) {
		catalog, err := f.g.SubmissionCatalog(context.Background(), journalSubmission)
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(map[string]any{"operation": "create", "submission_id": journalSubmission, "custom_ids": catalog.CustomIDs, "http_status": status, "body": []byte(createReceiptBody)})
		if err != nil {
			t.Fatal(err)
		}
		if err = writeBatchCapture(f.roots.OCR, data); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name    string
		prepare func(*testing.T, *gatedRun)
		refused bool
	}{
		{"oversized create", func(t *testing.T, f *gatedRun) {
			if err := f.g.CloseBatchCall(context.Background(), f.inv, f.allocateCreate(t), "interrupted", "", "capture_too_large"); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"unusable 2xx create", func(t *testing.T, f *gatedRun) {
			published := f.publishCreate(t, f.allocateCreate(t), 200, `{}`)
			if outcome, err := f.g.ApplyCreateCapture(context.Background(), f.inv, published, time.Now()); err != nil || outcome.Disposition != "unusable" {
				t.Fatalf("create %+v error %v", outcome, err)
			}
		}, true},
		{"historical 2xx create", func(t *testing.T, f *gatedRun) { historical(t, f, 200) }, true},
		{"unusable 5xx create", func(t *testing.T, f *gatedRun) {
			published := f.publishCreate(t, f.allocateCreate(t), 500, `{"type":"error","error":{"type":"api_error","message":"synthetic"}}`)
			if outcome, err := f.g.ApplyCreateCapture(context.Background(), f.inv, published, time.Now()); err != nil || outcome.Disposition != "unusable" {
				t.Fatalf("create %+v error %v", outcome, err)
			}
		}, false},
		{"historical 5xx create", func(t *testing.T, f *gatedRun) { historical(t, f, 500) }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newGatedRun(t, 2)
			attempts := f.begin(t)
			tc.prepare(t, f)
			if err := f.g.Uncertain(context.Background(), journalSubmission); err != nil {
				t.Fatal(err)
			}
			f.r.Now = func() time.Time { return attempts[0].CreatedAt.Add(25 * time.Hour) }
			o := options()
			o.Abandon = journalSubmission
			_, err := f.r.Run(context.Background(), nil, o)
			if tc.refused != (err != nil && strings.Contains(err.Error(), "never --abandon")) {
				t.Fatalf("abandonment error %v", err)
			}
			want := "abandoned:-,abandoned:-"
			if tc.refused {
				want = "uncertain:-,uncertain:-"
			}
			if got := f.states(t); got != want {
				t.Fatalf("members %s", got)
			}
		})
	}
}

func TestJournalRun_OlderSubmittedBatchBlocksNewWork(t *testing.T) {
	f := newGatedRun(t, 2)
	ctx := context.Background()
	if _, err := f.g.Begin(ctx, replayIntents(f.texts[:1]), options().CheckerID(), "batch", journalSubmission, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := f.g.Submitted(ctx, journalSubmission, "batch_before_enabling"); err != nil {
		t.Fatal(err)
	}
	_, err := f.r.Run(ctx, nil, f.options())
	if err == nil || !strings.Contains(err.Error(), "use --reconcile") {
		t.Fatalf("older submitted batch: %v", err)
	}
	var attempts int
	if err = f.pool.QueryRow(ctx, `SELECT count(*) FROM ocr_check_attempt`).Scan(&attempts); err != nil || attempts != 1 || f.client.creates != 0 || f.client.gets != 0 {
		t.Fatalf("attempts %d creates %d gets %d: %v", attempts, f.client.creates, f.client.gets, err)
	}
}

func TestJournalRun_LiveCreateGetAndResults(t *testing.T) {
	f := newGatedRun(t, 2)
	f.client.create = batchapi.RawResponse{Status: 200, Body: []byte(createReceiptBody), RequestID: "req_create", ReadComplete: true, ReadErrorClass: batchapi.ReadNone}
	summary, err := f.r.Run(context.Background(), nil, f.options())
	if err != nil || summary.Submitted != 2 || f.client.creates != 1 {
		t.Fatalf("submit %+v creates %d error %v", summary, f.client.creates, err)
	}
	var submission string
	if err = f.pool.QueryRow(context.Background(), `SELECT DISTINCT submission_id FROM ocr_check_attempt`).Scan(&submission); err != nil {
		t.Fatal(err)
	}
	calls, err := f.g.BatchCalls(context.Background(), submission)
	if err != nil || len(calls) != 1 || calls[0].Disposition != "applied" {
		t.Fatalf("calls %+v error %v", calls, err)
	}
	c, err := batchapi.ReadResponseCapture(f.roots.OCR, filepath.Join(batchCaptureDir, calls[0].CaptureID+".json"), batchapi.OCRCaptures)
	if err != nil || c.Historical || c.SHA256 != calls[0].CaptureSHA256 {
		t.Fatalf("create capture %+v error %v", c, err)
	}
	attempts, err := f.g.SubmissionCatalog(context.Background(), submission)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range attempts.CustomIDs {
		f.client.Results = append(f.client.Results, BatchResult{CustomID: id, Type: "succeeded", Response: Response{FinalUsage: true, Stop: "end_turn", Text: `{"same_document":true,"pages":1,"items":[]}`, Usage: Usage{Input: 100, Output: 50}}})
	}
	f.client.status = "ended"
	if summary, err = f.r.Run(context.Background(), nil, f.options()); err != nil || summary.Complete != 2 || f.client.gets != 1 || f.client.creates != 1 {
		t.Fatalf("collect %+v gets %d error %v", summary, f.client.gets, err)
	}
	r, _, err := f.g.BatchReplay(context.Background(), submission)
	if err != nil || r.ProcessingStatus != "ended" || r.LastAppliedGet != 1 {
		t.Fatalf("replay %+v error %v", r, err)
	}
}

func TestJournalRun_CreateWithoutReceiptKeepsReservations(t *testing.T) {
	for _, tc := range []struct {
		name, states, disposition string
		raw                       batchapi.RawResponse
	}{
		{"rejected", "failed", "applied", batchapi.RawResponse{Status: 400, Body: []byte(`{"type":"error","error":{"type":"invalid_request_error","message":"synthetic"},"request_id":"req_reject"}`), RequestID: "req_reject", ReadComplete: true, ReadErrorClass: batchapi.ReadNone}},
		{"incomplete", "preparing", "unusable", batchapi.RawResponse{Status: 200, Body: []byte(`{"id":"batch_synthetic"`), RequestID: "req_create", ReadErrorClass: batchapi.ReadError}},
		{"no response", "preparing", "unusable", batchapi.RawResponse{Body: []byte{}, ReadErrorClass: batchapi.ReadTransportError}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newGatedRun(t, 1)
			f.client.create = tc.raw
			if _, err := f.r.Run(context.Background(), nil, f.options()); err == nil {
				t.Fatal("a Create without a receipt reported success")
			}
			var states, disposition string
			if err := f.pool.QueryRow(context.Background(), `SELECT string_agg(a.state, ','), max(c.disposition) FROM ocr_check_attempt a JOIN ocr_check_batch_call c USING (submission_id)`).Scan(&states, &disposition); err != nil {
				t.Fatal(err)
			}
			if states != tc.states || disposition != tc.disposition {
				t.Fatalf("members %s call %s", states, disposition)
			}
		})
	}
}

func TestJournalReplay_EmptyGateRefusesVersion2Evidence(t *testing.T) {
	unknown := func(t *testing.T, f replayFixture) {
		dir := filepath.Join(f.roots.OCR, batchCaptureDir)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, strings.Repeat("ab", 16)+".json"), []byte(`{"format_version":3}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name    string
		prepare func(*testing.T, replayFixture)
		refused bool
	}{
		{"journal rows", func(t *testing.T, f replayFixture) { adoptedSubmission(t, f.d, f.w, f.texts, journalSubmission) }, true},
		{"version-2 capture", func(t *testing.T, f replayFixture) {
			c := batchapi.CaptureFromResponse(journalSubmission, strings.Repeat("cd", 16), "get", replayAccount, batchapi.RawResponse{Status: 200, Body: []byte(snapshotBody("batch_synthetic", "ended")), ReadComplete: true, ReadErrorClass: batchapi.ReadNone})
			c.ProviderJobID, c.GetSequence = "batch_synthetic", 1
			if _, err := batchapi.PublishResponseCapture(f.roots.OCR, batchCaptureDir, c, batchapi.OCRCaptures); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"unknown version", unknown, true},
		{"historical capture", func(t *testing.T, f replayFixture) {
			data := fmt.Sprintf(`{"operation":"get","submission_id":%q,"batch_id":"batch_synthetic","http_status":200,"body":""}`, journalSubmission)
			if err := writeBatchCapture(f.roots.OCR, []byte(data)); err != nil {
				t.Fatal(err)
			}
		}, false},
	} {
		for _, dry := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s dry %v", tc.name, dry), func(t *testing.T) {
				f := newReplayFixture(t, 1)
				tc.prepare(t, f)
				mode := batchapi.InvocationWrite
				if dry {
					mode = batchapi.InvocationReadOnly
				}
				inv, err := batchapi.OpenInvocation(context.Background(), f.pool, f.roots, mode)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = inv.Close(context.Background()) }()
				before := countRows(t, f.pool, `SELECT count(*) FROM ocr_check_attempt`)
				client := &FakeClient{Tokens: 100}
				r := &Runner{Repository: NewGuardedDatabase(f.pool, f.roots.OCR, inv), Contract: inv, Client: client, Renderer: &fakeRenderer{pages: fakePages(t, 1)}, CountPages: func(context.Context, []byte) (int, error) { return 1, nil }}
				o := options()
				o.DryRun = dry
				_, err = r.Run(context.Background(), nil, o)
				if refused := err != nil && strings.Contains(err.Error(), "batch response gate_missing"); refused != tc.refused {
					t.Fatalf("run error %v", err)
				}
				if after := countRows(t, f.pool, `SELECT count(*) FROM ocr_check_attempt`); after != before || client.CountCalls != 0 {
					t.Fatalf("attempts %d to %d, counts %d", before, after, client.CountCalls)
				}
			})
		}
	}
}
