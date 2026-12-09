//go:build integration

package ocrcheck

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
	"danny.vn/trachuan/internal/testwait"
	"github.com/jackc/pgx/v5/pgxpool"
)

func scanRefuses(t *testing.T, d *Database, want string) {
	t.Helper()
	if _, err := d.ScanCaptures(context.Background()); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("scan: want %q, got %v", want, err)
	}
}

func historicalOCRCapture(t *testing.T, root, id, body string) {
	t.Helper()
	dir := filepath.Join(root, batchCaptureDir)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, id+".json"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestScanCaptures_OrphanFromAnotherCheckerBlocks(t *testing.T) {
	f := newCreateFixture(t, 1)
	c := batchapi.ResponseCapture{IntentID: "f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0", CaptureID: "f1f1f1f1f1f1f1f1f1f1f1f1f1f1f1f1", Operation: "create", AccountFingerprint: replayAccount, Status: 200, Body: []byte(createReceiptBody), ReadComplete: true, ReadErrorClass: batchapi.ReadNone, Requests: []batchapi.CapturedRequest{{CustomID: "f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0-1"}}}
	if _, err := batchapi.PublishResponseCapture(f.roots.OCR, batchCaptureDir, c, batchapi.OCRCaptures); err != nil {
		t.Fatal(err)
	}
	scanRefuses(t, f.d, "names no submission")
	g := newCreateFixture(t, 1)
	other := "abcdefabcdefabcdefabcdefabcdef01"
	attempts, err := g.d.Begin(context.Background(), replayIntents(g.texts), "other-checker", "batch", other, replayNow())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = g.d.AdoptBatchReplay(context.Background(), g.w, other, replayAccount); err != nil {
		t.Fatal(err)
	}
	c.IntentID, c.CaptureID = other, "f2f2f2f2f2f2f2f2f2f2f2f2f2f2f2f2"
	c.Requests = []batchapi.CapturedRequest{{CustomID: customID(attempts[0])}}
	if _, err = batchapi.PublishResponseCapture(g.roots.OCR, batchCaptureDir, c, batchapi.OCRCaptures); err != nil {
		t.Fatal(err)
	}
	scanRefuses(t, g.d, "has no allocated call")
}

func TestScanCaptures_PlansJournaledCalls(t *testing.T) {
	ctx := context.Background()
	f := newCreateFixture(t, 2)
	create := f.publish(t, 200, createReceiptBody, "req_create", true)
	scan, err := f.d.ScanCaptures(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s := scan.Submissions[f.submission]
	if s == nil || len(s.Pending) != 1 || s.Pending[0].CaptureID != create.CaptureID || len(s.Unpublished) != 0 {
		t.Fatalf("scan %+v", s)
	}
	if _, err = f.d.ApplyCreateCapture(ctx, f.w, create, replayNow()); err != nil {
		t.Fatal(err)
	}
	id, _, err := f.d.AllocateGetCall(ctx, f.w, f.submission)
	if err != nil {
		t.Fatal(err)
	}
	if scan, err = f.d.ScanCaptures(ctx); err != nil {
		t.Fatal(err)
	}
	s = scan.Submissions[f.submission]
	if s == nil || len(s.Unpublished) != 1 || s.Unpublished[0].CaptureID != id || len(s.Pending) != 0 {
		t.Fatalf("scan %+v", s)
	}
	if err = os.Remove(filepath.Join(f.roots.OCR, batchCaptureDir, create.CaptureID+".json")); err != nil {
		t.Fatal(err)
	}
	scanRefuses(t, f.d, "applied without its capture")
}

func TestScanCaptures_OlderBinaryGetStaysHistorical(t *testing.T) {
	ctx := context.Background()
	f := newCreateFixture(t, 1)
	create := f.publish(t, 200, createReceiptBody, "req_create", true)
	if _, err := f.d.ApplyCreateCapture(ctx, f.w, create, replayNow()); err != nil {
		t.Fatal(err)
	}
	historicalOCRCapture(t, f.roots.OCR, "b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0", `{"operation":"get","submission_id":"`+f.submission+`","batch_id":"batch_synthetic","http_status":200,"body":""}`)
	scan, err := f.d.ScanCaptures(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if s := scan.Submissions[f.submission]; s == nil || len(s.Historical) != 1 || len(s.Pending) != 0 {
		t.Fatalf("scan %+v", s)
	}
	if r := f.replay(t); r.LastProcessedGet != 0 {
		t.Fatalf("historical Get advanced a cursor %+v", r)
	}
	historicalOCRCapture(t, f.roots.OCR, "b1b1b1b1b1b1b1b1b1b1b1b1b1b1b1b1", `{"operation":"get","submission_id":"`+f.submission+`","batch_id":"batch_other","http_status":200,"body":""}`)
	scanRefuses(t, f.d, "mixed-version")
}

func TestScanCaptures_RefusesConflictsAndUnknownFiles(t *testing.T) {
	ctx := context.Background()
	for name, setup := range map[string]func(t *testing.T, f createFixture) string{
		"interrupted call with a file": func(t *testing.T, f createFixture) string {
			c := f.publish(t, 200, createReceiptBody, "req_create", true)
			if err := f.d.CloseBatchCall(ctx, f.w, c.CaptureID, "interrupted", "", "not_published"); err != nil {
				t.Fatal(err)
			}
			return "interrupted call"
		},
		"shared batch": func(t *testing.T, f createFixture) string {
			if _, err := f.d.Begin(ctx, replayIntents(f.texts), "other-checker", "batch", "1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a", replayNow()); err != nil {
				t.Fatal(err)
			}
			if err := f.d.Submitted(ctx, "1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a", "batch_synthetic"); err != nil {
				t.Fatal(err)
			}
			c := f.publish(t, 200, createReceiptBody, "req_create", true)
			if _, err := f.d.ApplyCreateCapture(ctx, f.w, c, replayNow()); err != nil {
				t.Fatal(err)
			}
			return "belongs to more than one submission"
		},
		"cursor behind the journal": func(t *testing.T, f createFixture) string {
			c := f.publish(t, 200, createReceiptBody, "req_create", true)
			if _, err := f.d.ApplyCreateCapture(ctx, f.w, c, replayNow()); err != nil {
				t.Fatal(err)
			}
			id, _, err := f.d.AllocateGetCall(ctx, f.w, f.submission)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = f.pool.Exec(ctx, `UPDATE ocr_check_batch_call SET disposition = 'unusable', capture_sha256 = repeat('a', 64), reason = 'synthetic' WHERE capture_id = $1`, id); err != nil {
				t.Fatal(err)
			}
			return "differ from the call journal"
		},
		"unknown version": func(t *testing.T, f createFixture) string {
			historicalOCRCapture(t, f.roots.OCR, "c3c3c3c3c3c3c3c3c3c3c3c3c3c3c3c3", `{"format_version":3}`)
			return "corrupt response capture"
		},
		"unknown file": func(t *testing.T, f createFixture) string {
			historicalOCRCapture(t, f.roots.OCR, "notes", `{}`)
			return "unrecognized OCR capture file"
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newCreateFixture(t, 1)
			scanRefuses(t, f.d, setup(t, f))
		})
	}
}

func TestScanCaptures_ReadOnlyUnderBothGuards(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	f := newCreateFixture(t, 1)
	f.publish(t, 200, createReceiptBody, "req_create", true)
	dir := filepath.Join(f.roots.OCR, batchCaptureDir)
	if err := os.WriteFile(filepath.Join(dir, ".capture-leftover"), []byte("partial"), 0600); err != nil {
		t.Fatal(err)
	}
	initialize, err := LockStore(f.roots.OCR, true)
	if err != nil {
		t.Fatal(err)
	}
	initialize()
	unlockStore, err := LockStore(f.roots.OCR, false)
	if err != nil {
		t.Fatal(err)
	}
	defer unlockStore()
	lock, err := f.d.LockWorkshop(ctx)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadDir(dir)
	scan, err := f.d.ScanCaptures(ctx)
	if err != nil || len(scan.Temporary) != 1 {
		t.Fatalf("scan %+v error %v", scan, err)
	}
	after, _ := os.ReadDir(dir)
	if len(before) != len(after) || f.callState(t).Disposition != "pending" {
		t.Fatal("the scan wrote")
	}
	if _, err = f.d.LockWorkshop(ctx); err == nil {
		t.Fatal("a second command took the workshop OCR lock")
	}
	var pid int32
	if err = f.pool.QueryRow(ctx, `SELECT pid FROM pg_locks WHERE locktype = 'advisory' AND objid = ($1::bigint & 4294967295)::oid AND granted LIMIT 1`, workshopLockKey).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if _, err = f.pool.Exec(ctx, `SELECT pg_terminate_backend($1)`, pid); err != nil {
		t.Fatal(err)
	}
	for lock.Alive(ctx) == nil {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		default:
		}
	}
	if err = lock.Close(ctx); err != nil {
		t.Fatalf("close after the lock was lost: %v", err)
	}
	again, err := f.d.LockWorkshop(ctx)
	if err != nil {
		t.Fatalf("lock after the lost session: %v", err)
	}
	if err = again.Close(ctx); err != nil {
		t.Fatal(err)
	}
}

func legacySubmission(t *testing.T, f replayFixture, submission, batch string) []Attempt {
	t.Helper()
	ctx := context.Background()
	attempts, err := f.d.Begin(ctx, replayIntents(f.texts), "checker", "batch", submission, replayNow())
	if err != nil {
		t.Fatal(err)
	}
	if err = f.d.Submitted(ctx, submission, batch); err != nil {
		t.Fatal(err)
	}
	return attempts
}

func oldCreate(submission string, attempts []Attempt, body string) string {
	ids := make([]string, len(attempts))
	for i, a := range attempts {
		ids[i] = `"` + customID(a) + `"`
	}
	return `{"operation":"create","submission_id":"` + submission + `","custom_ids":[` + strings.Join(ids, ",") + `],"http_status":200,"body":"` + base64.StdEncoding.EncodeToString([]byte(body)) + `"}`
}

func TestScanCaptures_AdoptedLegacyCreateStaysHistorical(t *testing.T) {
	ctx := context.Background()
	f := newReplayFixture(t, 2)
	legacy := "d2d2d2d2d2d2d2d2d2d2d2d2d2d2d2d2"
	attempts := legacySubmission(t, f, legacy, "batch_legacy")
	historicalOCRCapture(t, f.roots.OCR, "a0a0a0a0a0a0a0a0a0a0a0a0a0a0a0a0", oldCreate(legacy, attempts, snapshotBody("batch_legacy", "in_progress")))
	historicalOCRCapture(t, f.roots.OCR, "a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1", `{"operation":"get","submission_id":"`+legacy+`","batch_id":"batch_legacy","http_status":200,"body":""}`)
	scan, err := f.d.ScanCaptures(ctx)
	if err != nil || len(scan.Submissions[legacy].Historical) != 2 {
		t.Fatalf("old-format store %+v error %v", scan, err)
	}
	if _, err = f.d.BeginBinding(ctx, f.w, legacy, "batch_legacy", replayAccount); err != nil {
		t.Fatal(err)
	}
	if scan, err = f.d.ScanCaptures(ctx); err != nil {
		t.Fatalf("adopted legacy submission refused: %v", err)
	}
	s := scan.Submissions[legacy]
	if s.Replay == nil || len(s.Historical) != 2 || s.Historical[0].Operation != "create" || s.Historical[0].ObservedBatch != "batch_legacy" {
		t.Fatalf("scan %+v", s)
	}
}

func TestScanCaptures_UnversionedCreateRefusedWhenNotAnAdoption(t *testing.T) {
	ctx := context.Background()
	f := newCreateFixture(t, 1)
	historicalOCRCapture(t, f.roots.OCR, "a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2", oldCreate(f.submission, f.attempts, snapshotBody("batch_synthetic", "in_progress")))
	scanRefuses(t, f.d, "mixed-version")
	g := newReplayFixture(t, 2)
	legacy := "d3d3d3d3d3d3d3d3d3d3d3d3d3d3d3d3"
	attempts := legacySubmission(t, g, legacy, "batch_legacy")
	if _, err := g.d.BeginBinding(ctx, g.w, legacy, "batch_legacy", replayAccount); err != nil {
		t.Fatal(err)
	}
	historicalOCRCapture(t, g.roots.OCR, "a3a3a3a3a3a3a3a3a3a3a3a3a3a3a3a3", oldCreate(legacy, attempts[:1], snapshotBody("batch_legacy", "in_progress")))
	scanRefuses(t, g.d, "mixed-version")
}

func TestScanCaptures_AmbiguousVersion2CreateIsUnusable(t *testing.T) {
	ctx := context.Background()
	f := newCreateFixture(t, 1)
	c := f.publish(t, 200, `{"id":"batch_one","ID":"batch_two","processing_status":"in_progress"}`, "req_create", true)
	scan, err := f.d.ScanCaptures(ctx)
	if err != nil || len(scan.Submissions[f.submission].Pending) != 1 {
		t.Fatalf("scan %+v error %v", scan, err)
	}
	outcome, err := f.d.ApplyCreateCapture(ctx, f.w, c, replayNow())
	if err != nil || outcome.Disposition != "unusable" || outcome.Reason != "ambiguous_identity" {
		t.Fatalf("outcome %+v error %v", outcome, err)
	}
	if _, err = f.d.ScanCaptures(ctx); err != nil {
		t.Fatalf("scan after the unusable Create: %v", err)
	}
}

func TestScanCaptures_UnsafeDirectoriesAndFilesRefused(t *testing.T) {
	for name, setup := range map[string]func(t *testing.T, root string){
		"symlinked directory": func(t *testing.T, root string) {
			other := t.TempDir()
			if err := os.Symlink(other, filepath.Join(root, batchCaptureDir)); err != nil {
				t.Fatal(err)
			}
		},
		"shared directory": func(t *testing.T, root string) {
			if err := os.Mkdir(filepath.Join(root, batchCaptureDir), 0750); err != nil {
				t.Fatal(err)
			}
		},
		"symlinked file": func(t *testing.T, root string) {
			dir := filepath.Join(root, batchCaptureDir)
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(root, "elsewhere"), filepath.Join(dir, "a4a4a4a4a4a4a4a4a4a4a4a4a4a4a4a4.json")); err != nil {
				t.Fatal(err)
			}
		},
		"named pipe": func(t *testing.T, root string) {
			dir := filepath.Join(root, batchCaptureDir)
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			if err := syscall.Mkfifo(filepath.Join(dir, "a5a5a5a5a5a5a5a5a5a5a5a5a5a5a5a5.json"), 0600); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newReplayFixture(t, 1)
			setup(t, f.roots.OCR)
			if _, err := f.d.ScanCaptures(context.Background()); err == nil {
				t.Fatal("unsafe capture path scanned")
			}
		})
	}
}

func TestScanCaptures_RefusesJournalMismatches(t *testing.T) {
	ctx := context.Background()
	for name, setup := range map[string]func(t *testing.T, f createFixture) string{
		"digest mismatch": func(t *testing.T, f createFixture) string {
			c := f.publish(t, 200, createReceiptBody, "req_create", true)
			if _, err := f.pool.Exec(ctx, `UPDATE ocr_check_batch_call SET disposition = 'applied', capture_sha256 = repeat('a', 64), applied_at = now() WHERE capture_id = $1`, c.CaptureID); err != nil {
				t.Fatal(err)
			}
			return "differs from its recorded digest"
		},
		"unusable without file": func(t *testing.T, f createFixture) string {
			if _, err := f.pool.Exec(ctx, `UPDATE ocr_check_batch_call SET disposition = 'unusable', capture_sha256 = repeat('a', 64), reason = 'synthetic' WHERE capture_id = $1`, f.call); err != nil {
				t.Fatal(err)
			}
			return "unusable without its capture"
		},
		"applied cursor": func(t *testing.T, f createFixture) string {
			c := f.publish(t, 200, createReceiptBody, "req_create", true)
			if _, err := f.d.ApplyCreateCapture(ctx, f.w, c, replayNow()); err != nil {
				t.Fatal(err)
			}
			get := f.publishGet(t, "batch_synthetic", 200, snapshotBody("batch_synthetic", "in_progress"), true)
			if _, err := f.pool.Exec(ctx, `UPDATE ocr_check_batch_call SET disposition = 'applied', capture_sha256 = $2, applied_at = now() WHERE capture_id = $1`, get.CaptureID, get.SHA256); err != nil {
				t.Fatal(err)
			}
			return "differ from the call journal"
		},
		"account mismatch": func(t *testing.T, f createFixture) string {
			c := batchapi.ResponseCapture{IntentID: f.submission, CaptureID: f.call, Operation: "create", AccountFingerprint: strings.Repeat("e", 32), Status: 200, Body: []byte(createReceiptBody), ReadComplete: true, ReadErrorClass: batchapi.ReadNone, Requests: []batchapi.CapturedRequest{{CustomID: f.catalog.CustomIDs[0]}}}
			if _, err := batchapi.PublishResponseCapture(f.roots.OCR, batchCaptureDir, c, batchapi.OCRCaptures); err != nil {
				t.Fatal(err)
			}
			return "differs from its allocated call"
		},
		"frozen membership": func(t *testing.T, f createFixture) string {
			c := batchapi.ResponseCapture{IntentID: f.submission, CaptureID: f.call, Operation: "create", AccountFingerprint: replayAccount, Status: 200, Body: []byte(createReceiptBody), ReadComplete: true, ReadErrorClass: batchapi.ReadNone, Requests: []batchapi.CapturedRequest{{CustomID: f.submission + "-999"}}}
			if _, err := batchapi.PublishResponseCapture(f.roots.OCR, batchCaptureDir, c, batchapi.OCRCaptures); err != nil {
				t.Fatal(err)
			}
			return "differs from the frozen membership"
		},
		"no replay record": func(t *testing.T, f createFixture) string {
			legacy := "d4d4d4d4d4d4d4d4d4d4d4d4d4d4d4d4"
			attempts, err := f.d.Begin(ctx, replayIntents(f.texts), "legacy-checker", "batch", legacy, replayNow())
			if err != nil {
				t.Fatal(err)
			}
			c := batchapi.ResponseCapture{IntentID: legacy, CaptureID: "a6a6a6a6a6a6a6a6a6a6a6a6a6a6a6a6", Operation: "create", AccountFingerprint: replayAccount, Status: 200, Body: []byte(createReceiptBody), ReadComplete: true, ReadErrorClass: batchapi.ReadNone, Requests: []batchapi.CapturedRequest{{CustomID: customID(attempts[0])}}}
			if _, err = batchapi.PublishResponseCapture(f.roots.OCR, batchCaptureDir, c, batchapi.OCRCaptures); err != nil {
				t.Fatal(err)
			}
			return "without a replay record"
		},
		"mixed membership": func(t *testing.T, f createFixture) string {
			mixed := "d5d5d5d5d5d5d5d5d5d5d5d5d5d5d5d5"
			if _, err := f.d.Begin(ctx, replayIntents(f.texts), "first-checker", "batch", mixed, replayNow()); err != nil {
				t.Fatal(err)
			}
			if _, err := f.d.Begin(ctx, replayIntents(f.texts), "second-checker", "batch", mixed, replayNow()); err != nil {
				t.Fatal(err)
			}
			historicalOCRCapture(t, f.roots.OCR, "a7a7a7a7a7a7a7a7a7a7a7a7a7a7a7a7", `{"operation":"get","submission_id":"`+mixed+`","batch_id":"batch_mixed","http_status":200,"body":""}`)
			return "inconsistent membership"
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newCreateFixture(t, 1)
			scanRefuses(t, f.d, setup(t, f))
		})
	}
}

func TestScanCaptures_RunsOnAReadOnlyPool(t *testing.T) {
	ctx := context.Background()
	f := newCreateFixture(t, 1)
	f.publish(t, 200, createReceiptBody, "req_create", true)
	cfg, err := pgxpool.ParseConfig(f.url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	scan, err := NewDatabase(pool, f.roots.OCR).ScanCaptures(ctx)
	if err != nil || len(scan.Submissions[f.submission].Pending) != 1 {
		t.Fatalf("read-only scan %+v error %v", scan, err)
	}
}

func TestApplyCreateCapture_AmbiguousCaptureMustStillMatch(t *testing.T) {
	ctx := context.Background()
	body := []byte(`{"id":"batch_one","ID":"batch_two","processing_status":"in_progress"}`)
	for name, change := range map[string]func(*batchapi.ResponseCapture, createFixture){
		"other account": func(c *batchapi.ResponseCapture, _ createFixture) { c.AccountFingerprint = strings.Repeat("e", 32) },
		"other scope": func(c *batchapi.ResponseCapture, f createFixture) {
			c.Requests = []batchapi.CapturedRequest{{CustomID: f.submission + "-999"}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newCreateFixture(t, 1)
			c := batchapi.ResponseCapture{IntentID: f.submission, CaptureID: f.call, Operation: "create", AccountFingerprint: replayAccount, Status: 200, Body: body, ReadComplete: true, ReadErrorClass: batchapi.ReadNone, Requests: []batchapi.CapturedRequest{{CustomID: f.catalog.CustomIDs[0]}}}
			change(&c, f)
			published, err := batchapi.PublishResponseCapture(f.roots.OCR, batchCaptureDir, c, batchapi.OCRCaptures)
			if err != nil {
				t.Fatal(err)
			}
			if outcome, applyErr := f.d.ApplyCreateCapture(ctx, f.w, published, replayNow()); applyErr == nil || outcome.Disposition == "unusable" {
				t.Fatalf("mismatched ambiguous capture %+v error %v", outcome, applyErr)
			}
			if call := f.callState(t); call.Disposition != "pending" {
				t.Fatalf("call %+v", call)
			}
		})
	}
}

func TestScanCaptures_PendingReferenceCarriesTheDigest(t *testing.T) {
	f := newCreateFixture(t, 1)
	c := f.publish(t, 200, createReceiptBody, "req_create", true)
	scan, err := f.d.ScanCaptures(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if refs := scan.Submissions[f.submission].Pending; len(refs) != 1 || refs[0].SHA256 != c.SHA256 || refs[0].SHA256 == "" {
		t.Fatalf("pending %+v", refs)
	}
}
