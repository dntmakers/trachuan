//go:build integration

package ocrcheck

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
	"danny.vn/trachuan/apps/corpus/internal/ocrstore"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const replayAccount = "0123456789abcdef0123456789abcdef"

type replayFixture struct {
	d     *Database
	pool  *pgxpool.Pool
	texts []store.OcrText
	w     *batchapi.Invocation
	url   string
	roots batchapi.StoreRoots
}

func replayDatabase(t *testing.T, entries int) (*Database, *pgxpool.Pool, []store.OcrText, *batchapi.Invocation) {
	t.Helper()
	f := newReplayFixture(t, entries)
	return f.d, f.pool, f.texts, f.w
}

func newReplayFixture(t *testing.T, entries int) replayFixture {
	t.Helper()
	ctx := context.Background()
	f := replayFixture{url: testdb.New(t), roots: batchapi.StoreRoots{OCR: t.TempDir(), Submissions: t.TempDir(), CheckPrivateFile: replayPrivateFile}}
	pool, err := pgxpool.New(ctx, f.url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	f.pool = pool
	source := ocrstore.Open(f.roots.OCR, pool)
	f.texts = make([]store.OcrText, entries)
	for i := range f.texts {
		hash := fmt.Sprintf("%064x", i+1)
		if _, err = source.Put(ctx, hash, "vision-ocr/builtin-latest", "banhmi", pgtype.Int4{}, []byte(fmt.Sprintf("public OCR text %d", i))); err != nil {
			t.Fatal(err)
		}
		if f.texts[i], err = store.New(pool).GetOCRText(ctx, store.GetOCRTextParams{PdfSha256: hash, EngineID: "vision-ocr/builtin-latest"}); err != nil {
			t.Fatal(err)
		}
	}
	f.d = NewDatabase(pool, f.roots.OCR)
	f.w = f.invocation(t)
	return f
}

func replayPrivateFile(f *os.File) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || int(st.Uid) != os.Geteuid() {
		return errors.New("test private file check failed")
	}
	return nil
}

func (f replayFixture) invocation(t *testing.T) *batchapi.Invocation {
	t.Helper()
	w, err := batchapi.OpenInvocation(context.Background(), f.pool, f.roots, batchapi.InvocationWrite)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close(context.Background()) })
	return w
}

func replayIntents(texts []store.OcrText) []Intent {
	intents := make([]Intent, len(texts))
	for i, text := range texts {
		intents[i] = Intent{Entry: text, Usage: Usage{ReservationMicroUSD: 10, CountedInput: 100}}
	}
	return intents
}

func replayNow() time.Time { return time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC) }

func TestSubmissionCatalog_IncludesOtherCheckerTerminalMembers(t *testing.T) {
	d, pool, texts, _ := replayDatabase(t, 3)
	ctx := context.Background()
	submission := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	attempts, err := d.Begin(ctx, replayIntents(texts), "other-checker", "batch", submission, replayNow())
	if err != nil {
		t.Fatal(err)
	}
	if err = d.Submitted(ctx, submission, "batch_synthetic"); err != nil {
		t.Fatal(err)
	}
	for i, state := range []string{"complete", "failed"} {
		if _, err = pool.Exec(ctx, `UPDATE ocr_check_attempt SET state=$2, usage='{"final":true}' WHERE id=$1`, attempts[i].ID, state); err != nil {
			t.Fatal(err)
		}
	}
	got, err := d.SubmissionCatalog(ctx, submission)
	if err != nil {
		t.Fatal(err)
	}
	if got.Checker != "other-checker" || got.BatchID != "batch_synthetic" || len(got.Members) != 3 {
		t.Fatalf("catalog %+v", got)
	}
	for i, member := range got.Members {
		if member.ID != attempts[i].ID || got.CustomIDs[i] != customID(attempts[i]) {
			t.Fatalf("member %d: %+v custom %s", i, member, got.CustomIDs[i])
		}
	}
	if got.Members[0].State != "complete" || got.Members[1].State != "failed" || got.Members[2].State != "submitted" {
		t.Fatalf("states %s %s %s", got.Members[0].State, got.Members[1].State, got.Members[2].State)
	}
}

func adoptedSubmission(t *testing.T, d *Database, w ContractWriter, texts []store.OcrText, submission string) []Attempt {
	t.Helper()
	ctx := context.Background()
	attempts, err := d.Begin(ctx, replayIntents(texts), "checker", "batch", submission, replayNow())
	if err != nil {
		t.Fatal(err)
	}
	r, err := d.AdoptBatchReplay(ctx, w, submission, replayAccount)
	if err != nil {
		t.Fatal(err)
	}
	c, err := d.SubmissionCatalog(ctx, submission)
	if err != nil || c.matches(r) != nil || !r.BindingPending || r.LastProcessedGet != 0 || r.LastAppliedGet != 0 {
		t.Fatalf("replay %+v catalog error %v", r, err)
	}
	return attempts
}

func recordReceipt(t *testing.T, d *Database, w ContractWriter, submission, batch, status string) error {
	t.Helper()
	return d.batchReplayTx(context.Background(), w, submission, func(q *store.Queries, _ BatchReplay) error {
		n, err := q.RecordOCRCheckBatchReceipt(context.Background(), store.RecordOCRCheckBatchReceiptParams{ProviderJobID: batch, ProviderCreatedAt: replayNow(), ProcessingStatus: status, SubmissionID: submission})
		return changed(n, err)
	})
}

func refused(t *testing.T, name string, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("%s: want refusal %q, got %v", name, want, err)
	}
}

func TestBatchReplay_MembershipIsFrozen(t *testing.T) {
	d, pool, texts, w := replayDatabase(t, 3)
	ctx := context.Background()
	submission := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	attempts := adoptedSubmission(t, d, w, texts[:2], submission)
	_, err := pool.Exec(ctx, `INSERT INTO ocr_check_attempt (ocr_text_id, checker_id, mode, submission_id, state) VALUES ($1, 'checker', 'batch', $2, 'preparing')`, texts[2].ID, submission)
	refused(t, "added member", err, "membership is frozen")
	_, err = pool.Exec(ctx, `DELETE FROM ocr_check_attempt WHERE id = $1`, attempts[0].ID)
	refused(t, "removed member", err, "membership is frozen")
	for name, statement := range map[string]string{
		"moved member":    `UPDATE ocr_check_attempt SET submission_id = 'cccccccccccccccccccccccccccccccc' WHERE id = $1`,
		"changed checker": `UPDATE ocr_check_attempt SET checker_id = 'other' WHERE id = $1`,
		"changed entry":   `UPDATE ocr_check_attempt SET ocr_text_id = ocr_text_id + 1 WHERE id = $1`,
		"changed mode":    `UPDATE ocr_check_attempt SET mode = 'direct', batch_id = NULL WHERE id = $1`,
	} {
		_, err = pool.Exec(ctx, statement, attempts[0].ID)
		refused(t, name, err, "identity is immutable")
	}
	_, err = d.AdoptBatchReplay(ctx, w, submission, replayAccount)
	refused(t, "second replay record", err, "duplicate key")
	if err = d.Submitted(ctx, submission, "batch_synthetic"); err != nil {
		t.Fatalf("member state change refused: %v", err)
	}
	_, err = pool.Exec(ctx, `UPDATE ocr_check_batch_replay SET attempt_ids = $2 WHERE submission_id = $1`, submission, []int64{attempts[0].ID})
	refused(t, "frozen attempt ids", err, "transition is not allowed")
	_, err = pool.Exec(ctx, `UPDATE ocr_check_batch_replay SET account_fingerprint = 'ffffffffffffffffffffffffffffffff' WHERE submission_id = $1`, submission)
	refused(t, "frozen account", err, "transition is not allowed")
}

func TestBatchReplay_AdoptionRequiresExactMembership(t *testing.T) {
	d, pool, texts, w := replayDatabase(t, 3)
	ctx := context.Background()
	submission := "dddddddddddddddddddddddddddddddd"
	attempts, err := d.Begin(ctx, replayIntents(texts[:2]), "checker", "batch", submission, replayNow())
	if err != nil {
		t.Fatal(err)
	}
	for name, ids := range map[string][]int64{"partial": {attempts[0].ID}, "reordered": {attempts[1].ID, attempts[0].ID}, "extra": {attempts[0].ID, attempts[1].ID, attempts[1].ID + 1}} {
		tx, beginErr := pool.Begin(ctx)
		if beginErr != nil {
			t.Fatal(beginErr)
		}
		_, err = tx.Exec(ctx, `INSERT INTO ocr_check_batch_replay (submission_id, attempt_ids, account_fingerprint) VALUES ($1, $2, $3)`, submission, ids, replayAccount)
		_ = tx.Rollback(ctx)
		refused(t, name, err, "membership differs")
	}
	mixed := "edededededededededededededededed"
	if _, err = d.Begin(ctx, replayIntents(texts[2:]), "checker", "batch", mixed, replayNow()); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO ocr_check_attempt (ocr_text_id, checker_id, mode, submission_id, state) VALUES ($1, 'other', 'batch', $2, 'preparing')`, texts[0].ID, mixed); err != nil {
		t.Fatal(err)
	}
	_, err = d.AdoptBatchReplay(ctx, w, mixed, replayAccount)
	refused(t, "mixed checker", err, "inconsistent membership")
	_, err = d.AdoptBatchReplay(ctx, w, submission, "not-a-fingerprint")
	refused(t, "invalid account", err, "account identity is invalid")
	_, err = d.AdoptBatchReplay(ctx, w, "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", replayAccount)
	refused(t, "empty submission", err, "has no attempts")
}

func TestBatchReplay_OneCreateCallPerSubmission(t *testing.T) {
	d, _, texts, w := replayDatabase(t, 1)
	ctx := context.Background()
	submission := "ffffffffffffffffffffffffffffffff"
	adoptedSubmission(t, d, w, texts, submission)
	id, err := d.AllocateCreateCall(ctx, w, submission)
	if err != nil {
		t.Fatal(err)
	}
	r, _, err := d.BatchReplay(ctx, submission)
	if err != nil || r.CreateCaptureID != id {
		t.Fatalf("replay %+v error %v", r, err)
	}
	if err = d.CloseBatchCall(ctx, w, id, "interrupted", "", "not_published"); err != nil {
		t.Fatal(err)
	}
	if _, err = d.AllocateCreateCall(ctx, w, submission); err == nil {
		t.Fatal("second Create call allocated after interruption")
	}
	calls, err := d.BatchCalls(ctx, submission)
	if err != nil || len(calls) != 1 || calls[0].Operation != "create" || calls[0].Disposition != "interrupted" || calls[0].GetSequence != 0 {
		t.Fatalf("calls %+v error %v", calls, err)
	}
	if err = d.CloseBatchCall(ctx, w, id, "unusable", fmt.Sprintf("%064x", 1), "partial_body"); err == nil {
		t.Fatal("closed call changed disposition")
	}
}

func TestBatchReplay_GetSlotsAreOrderedAndDrained(t *testing.T) {
	d, _, texts, w := replayDatabase(t, 1)
	ctx := context.Background()
	submission := "abababababababababababababababab"
	adoptedSubmission(t, d, w, texts, submission)
	if _, _, err := d.AllocateGetCall(ctx, w, submission); err == nil {
		t.Fatal("Get allocated without receipt or candidate")
	}
	if err := recordReceipt(t, d, w, submission, "batch_synthetic", "in_progress"); err != nil {
		t.Fatal(err)
	}
	first, sequence, err := d.AllocateGetCall(ctx, w, submission)
	if err != nil || sequence != 1 {
		t.Fatalf("sequence %d error %v", sequence, err)
	}
	if _, _, err = d.AllocateGetCall(ctx, w, submission); err == nil {
		t.Fatal("second Get allocated while the first is pending")
	}
	if err = d.CloseBatchCall(ctx, w, first, "unusable", "", "partial_body"); err == nil {
		t.Fatal("unusable call accepted without digest")
	}
	if err = d.CloseBatchCall(ctx, w, first, "unusable", fmt.Sprintf("%064x", 1), "partial_body"); err != nil {
		t.Fatal(err)
	}
	second, sequence, err := d.AllocateGetCall(ctx, w, submission)
	if err != nil || sequence != 2 {
		t.Fatalf("sequence %d error %v", sequence, err)
	}
	if err = d.CloseBatchCall(ctx, w, second, "interrupted", "", "not_published"); err != nil {
		t.Fatal(err)
	}
	r, _, err := d.BatchReplay(ctx, submission)
	if err != nil || r.LastProcessedGet != 2 || r.LastAppliedGet != 0 || r.ProcessingStatus != "in_progress" {
		t.Fatalf("replay %+v error %v", r, err)
	}
	third, sequence, err := d.AllocateGetCall(ctx, w, submission)
	if err != nil || sequence != 3 {
		t.Fatalf("sequence %d error %v", sequence, err)
	}
	err = d.batchReplayTx(ctx, w, submission, func(q *store.Queries, _ BatchReplay) error {
		n, applyErr := q.MarkOCRCheckBatchCallApplied(ctx, store.MarkOCRCheckBatchCallAppliedParams{CaptureSha256: fmt.Sprintf("%064x", 3), AppliedAt: replayNow(), CaptureID: third})
		if applyErr = changed(n, applyErr); applyErr != nil {
			return applyErr
		}
		n, applyErr = q.AdvanceOCRCheckBatchSnapshot(ctx, store.AdvanceOCRCheckBatchSnapshotParams{ProcessingStatus: "ended", GetSequence: 3, SubmissionID: submission})
		return changed(n, applyErr)
	})
	if err != nil {
		t.Fatal(err)
	}
	r, _, err = d.BatchReplay(ctx, submission)
	if err != nil || r.LastProcessedGet != 3 || r.LastAppliedGet != 3 || r.ProcessingStatus != "ended" {
		t.Fatalf("replay %+v error %v", r, err)
	}
	calls, err := d.AllBatchCalls(ctx)
	if err != nil || len(calls) != 3 || calls[2].Disposition != "applied" || calls[2].AppliedAt.IsZero() || calls[0].CaptureSHA256 == "" || calls[1].Reason != "not_published" {
		t.Fatalf("calls %+v error %v", calls, err)
	}
}

func TestBatchReplay_StoredTransitionsAreGuarded(t *testing.T) {
	d, pool, texts, w := replayDatabase(t, 2)
	ctx := context.Background()
	submission := "cdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcd"
	other := "efefefefefefefefefefefefefefefef"
	adoptedSubmission(t, d, w, texts[:1], submission)
	adoptedSubmission(t, d, w, texts[1:], other)
	setCandidate := func(id, candidate string) error {
		return d.batchReplayTx(ctx, w, id, func(q *store.Queries, _ BatchReplay) error {
			n, err := q.SetOCRCheckBatchCandidate(ctx, store.SetOCRCheckBatchCandidateParams{CandidateJobID: candidate, SubmissionID: id})
			return changed(n, err)
		})
	}
	if err := setCandidate(submission, "batch_candidate"); err != nil {
		t.Fatal(err)
	}
	refused(t, "shared candidate", setCandidate(other, "batch_candidate"), "duplicate key")
	_, err := pool.Exec(ctx, `UPDATE ocr_check_batch_replay SET candidate_job_id = 'batch_competing' WHERE submission_id = $1`, submission)
	refused(t, "replaced candidate", err, "transition is not allowed")
	_, err = pool.Exec(ctx, `UPDATE ocr_check_batch_replay SET candidate_job_id = NULL WHERE submission_id = $1`, submission)
	refused(t, "dropped candidate", err, "transition is not allowed")
	refused(t, "receipt differs from candidate", recordReceipt(t, d, w, submission, "batch_other", "ended"), "transition is not allowed")
	if err = recordReceipt(t, d, w, submission, "batch_candidate", "ended"); err != nil {
		t.Fatal(err)
	}
	refused(t, "shared receipt", recordReceipt(t, d, w, other, "batch_candidate", "ended"), "duplicate key")
	for name, statement := range map[string]string{
		"status regression":  `UPDATE ocr_check_batch_replay SET processing_status = 'in_progress' WHERE submission_id = $1`,
		"receipt changed":    `UPDATE ocr_check_batch_replay SET provider_job_id = 'batch_other' WHERE submission_id = $1`,
		"binding reopened":   `UPDATE ocr_check_batch_replay SET binding_pending = true, provider_job_id = NULL, provider_created_at = NULL, processing_status = NULL WHERE submission_id = $1`,
		"cursor skipped":     `UPDATE ocr_check_batch_replay SET last_processed_get_sequence = 2 WHERE submission_id = $1`,
		"applied ahead":      `UPDATE ocr_check_batch_replay SET last_applied_get_sequence = 1 WHERE submission_id = $1`,
		"replay deleted":     `DELETE FROM ocr_check_batch_replay WHERE submission_id = $1`,
		"unallocated create": `UPDATE ocr_check_batch_replay SET create_capture_id = '00000000000000000000000000000000' WHERE submission_id = $1`,
	} {
		_, err = pool.Exec(ctx, statement, submission)
		want := "transition is not allowed"
		if name == "unallocated create" {
			want = "Create capture is not allocated"
		}
		refused(t, name, err, want)
	}
	id, _, err := d.AllocateGetCall(ctx, w, submission)
	if err != nil {
		t.Fatal(err)
	}
	for name, statement := range map[string]string{
		"call deleted":     `DELETE FROM ocr_check_batch_call WHERE capture_id = $1`,
		"sequence changed": `UPDATE ocr_check_batch_call SET get_sequence = 5 WHERE capture_id = $1`,
		"applied no time":  `UPDATE ocr_check_batch_call SET disposition = 'applied', capture_sha256 = repeat('a', 64) WHERE capture_id = $1`,
		"unsafe reason":    `UPDATE ocr_check_batch_call SET disposition = 'interrupted', reason = 'Not Published' WHERE capture_id = $1`,
	} {
		_, err = pool.Exec(ctx, statement, id)
		want := "transition is not allowed"
		if name == "applied no time" || name == "unsafe reason" {
			want = "violates check constraint"
		}
		refused(t, name, err, want)
	}
	if err = recordReceipt(t, d, w, other, "batch_receipt", "in_progress"); err != nil {
		t.Fatal(err)
	}
	for name, statement := range map[string]string{
		"sequence gap":    `INSERT INTO ocr_check_batch_call (capture_id, submission_id, operation, get_sequence) VALUES ('11111111111111111111111111111111', $1, 'get', 2)`,
		"closed on entry": `INSERT INTO ocr_check_batch_call (capture_id, submission_id, operation, get_sequence, disposition, reason) VALUES ('22222222222222222222222222222222', $1, 'get', 1, 'interrupted', 'x')`,
	} {
		_, err = pool.Exec(ctx, statement, other)
		refused(t, name, err, "allocation is not allowed")
	}
}

func TestBatchReplay_GatedJournalNeedsTheContractWriter(t *testing.T) {
	f := newReplayFixture(t, 2)
	ctx := context.Background()
	old := "12121212121212121212121212121212"
	if _, err := f.d.Begin(ctx, replayIntents(f.texts[:1]), "checker", "batch", old, replayNow()); err != nil {
		t.Fatalf("empty gate refused an old writer: %v", err)
	}
	tx, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `SELECT set_config('trachuan.batch_response_contract', '2', true)`); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO batch_response_contract (format_version, reader_baseline_sequence, enabling_release_sequence, enabling_commit, enabling_authorization_sha256, recorded_at) VALUES (2, 101, 105, repeat('a', 40), repeat('b', 64), now())`); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	for _, root := range []string{f.roots.OCR, f.roots.Submissions} {
		if err = batchapi.PublishStoreMarker(root, 101, replayPrivateFile); err != nil {
			t.Fatal(err)
		}
	}
	_, err = f.d.Begin(ctx, replayIntents(f.texts[1:]), "checker", "batch", "34343434343434343434343434343434", replayNow())
	refused(t, "old batch writer", err, "batch response writer_stale")
	_, err = f.d.Begin(ctx, replayIntents(f.texts[1:]), "checker", "direct", "56565656565656565656565656565656", replayNow())
	refused(t, "old direct writer", err, "batch response writer_stale")
	refused(t, "old state writer", f.d.Uncertain(ctx, old), "batch response writer_stale")
	_, err = f.d.AdoptBatchReplay(ctx, f.w, old, replayAccount)
	refused(t, "stale selection", err, "batch response gate_changed")
	gated := f.invocation(t)
	if !gated.Version2() {
		t.Fatal("gated invocation selected the old format")
	}
	if _, err = f.d.AdoptBatchReplay(ctx, gated, old, replayAccount); err != nil {
		t.Fatalf("contract writer refused: %v", err)
	}
	if _, err = f.d.AllocateCreateCall(ctx, gated, old); err != nil {
		t.Fatalf("contract writer refused a Create call: %v", err)
	}
}
