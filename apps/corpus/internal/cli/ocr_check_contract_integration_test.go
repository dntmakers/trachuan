//go:build integration

package cli

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
	"danny.vn/trachuan/apps/corpus/internal/ocrcheck"
	"danny.vn/trachuan/internal/testwait"
	"github.com/jackc/pgx/v5/pgxpool"
)

type onePageRenderer struct{}

func (onePageRenderer) Preflight(context.Context) error { return nil }

func (onePageRenderer) Render(context.Context, []byte, int) (ocrcheck.Rendered, error) {
	var page bytes.Buffer
	if err := png.Encode(&page, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		return ocrcheck.Rendered{}, err
	}
	return ocrcheck.Rendered{Pages: [][]byte{page.Bytes()}}, nil
}

type onePageJPEG struct{ path string }

func (onePageJPEG) Preflight(context.Context) error { return nil }

func (j onePageJPEG) RenderJPEGDPI(context.Context, []byte, int, int) ([]string, func(), error) {
	return []string{j.path}, nil, nil
}

func runCheck(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	page := filepath.Join(t.TempDir(), "page-1.jpg")
	if err := os.WriteFile(page, []byte("synthetic JPEG page"), 0600); err != nil {
		t.Fatal(err)
	}
	var out, errout bytes.Buffer
	deps := checkDependencies{renderer: onePageRenderer{}, jpeg: onePageJPEG{path: page}}
	code := deps.run(testwait.Context(t, context.Background()), append([]string{"vn", "20990101"}, args...), &out, &errout)
	return code, out.String(), errout.String()
}

func checkOutput(checker string, counts [5]int, spend string, estimated int, estimate string, lines ...string) string {
	text := fmt.Sprintf("checker: %s\ncomplete: %d\nfailed: %d\nskipped_retry_limit: 0\nsubmitted: %d\npending: 0\nattached: %d\nabandoned: %d\nspend USD: %s\nestimated documents: %d\nworst-case estimate USD: %s\n", checker, counts[0], counts[1], counts[2], counts[3], counts[4], spend, estimated, estimate)
	for _, line := range lines {
		text += line + "\n"
	}
	return text
}

func holdRecordLock(t *testing.T, pool *pgxpool.Pool) func() {
	t.Helper()
	ctx := context.Background()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, invocationLockKey); err != nil {
		conn.Release()
		t.Fatal(err)
	}
	return func() {
		if _, unlockErr := conn.Exec(ctx, `SELECT pg_advisory_unlock($1)`, invocationLockKey); unlockErr != nil {
			t.Error(unlockErr)
		}
		conn.Release()
	}
}

func writerHoldsBothGuards(f checkFixture) func(string) error {
	return func(string) error {
		taken, err := invocationLockTaken(context.Background(), f.pool)
		if err != nil || !taken {
			return fmt.Errorf("invocation lock taken=%v: %v", taken, err)
		}
		if release, lockErr := ocrcheck.LockStore(f.store, false); lockErr == nil {
			release()
			return fmt.Errorf("a writing check left check.lock free")
		}
		return nil
	}
}

func (f checkFixture) guardsReleased(t *testing.T) {
	t.Helper()
	if taken, err := invocationLockTaken(context.Background(), f.pool); err != nil || taken {
		t.Fatalf("invocation lock still taken=%v after exit: %v", taken, err)
	}
	release, err := ocrcheck.LockStore(f.store, false)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		t.Fatalf("check.lock still held after exit: %v", err)
	}
	release()
}

func (f checkFixture) uncertainSubmission(t *testing.T, mode, submission string) time.Time {
	t.Helper()
	ctx := context.Background()
	inv, err := batchapi.OpenInvocation(ctx, f.pool, batchapi.StoreRoots{OCR: f.store, Submissions: os.Getenv("CORPUS_SUBMISSIONS_DIR")}, batchapi.InvocationWrite)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := inv.Close(ctx); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	d := ocrcheck.NewGuardedDatabase(f.pool, f.store, inv)
	attempts, err := d.Begin(ctx, []ocrcheck.Intent{{Entry: f.entry, Usage: ocrcheck.Usage{ReservationMicroUSD: 10, CountedInput: 100}}}, defaultChecker, mode, submission, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err = d.Uncertain(ctx, submission); err != nil {
		t.Fatal(err)
	}
	var created time.Time
	if err = f.pool.QueryRow(ctx, `SELECT created_at FROM ocr_check_attempt WHERE id = $1`, attempts[0].ID).Scan(&created); err != nil {
		t.Fatal(err)
	}
	return created
}

func TestCheckCommand_DryRunsAreReadOnly(t *testing.T) {
	for _, tc := range []struct {
		name, checker, estimate string
		args                    []string
	}{
		{"dry run", defaultChecker, "0.320200", []string{"--dry-run"}},
		{"batch dry run", defaultChecker, "0.160100", []string{"--dry-run", "--batch"}},
		{"retry dry run", defaultChecker, "0.320200", []string{"--dry-run", "--retry-failed"}},
		{"limited dry run", defaultChecker, "0.320200", []string{"--dry-run", "--limit-docs", "1"}},
		{"model dry run", "claude-opus-5-5/high/ocr-check-2", "0.640400", []string{"--dry-run", "--model", "claude-opus-5-5", "--effort", "high"}},
		{"version 3 dry run", "claude-sonnet-5-5/medium/ocr-check-3", "0.320200", []string{"--dry-run", "--check-version", "3", "--in-flight", "2"}},
		{"entries dry run", defaultChecker, "0.320200", []string{"--dry-run", "--entries", ""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCheckFixture(t)
			if tc.args[len(tc.args)-1] == "" {
				tc.args[len(tc.args)-1] = strconv.FormatInt(f.entry.ID, 10)
			}
			unlock, err := lockOCRStore(f.store)
			if err != nil {
				t.Fatal(err)
			}
			unlock()
			release := holdRecordLock(t, f.pool)
			defer release()
			f.provider.setHook(func(string) error {
				free, lockErr := ocrcheck.LockStore(f.store, false)
				if lockErr != nil {
					return fmt.Errorf("a dry run held check.lock: %w", lockErr)
				}
				free()
				return nil
			})
			code, out, errout := runCheck(t, append([]string{"--max-usd", "10"}, tc.args...)...)
			want := checkOutput(tc.checker, [5]int{}, "0.000000", 1, tc.estimate, fmt.Sprintf("ocr_text_id=%d pages=1 input_tokens=100 output_tokens=0 cost_usd=%s outcome=estimated", f.entry.ID, tc.estimate))
			if code != 0 || out != want || errout != "" {
				t.Fatalf("exit %d\nstdout %q\nwant   %q\nstderr %s", code, out, want, errout)
			}
			if err = f.provider.hookErrors(); err != nil {
				t.Fatal(err)
			}
			if calls := f.provider.requests(); !slices.Equal(calls, []string{"POST /v1/messages/count_tokens"}) {
				t.Fatalf("provider calls %v", calls)
			}
			if n := f.count(t, `SELECT count(*) FROM ocr_check_attempt`); n != 0 || f.captures(t) != nil {
				t.Fatalf("a dry run wrote %d attempts or captures", n)
			}
		})
	}
}

func TestCheckCommand_DirectRunsWriteThroughTheInvocation(t *testing.T) {
	for _, tc := range []struct {
		name, checker, cost string
		args                []string
	}{
		{"direct", defaultChecker, "0.000700", nil},
		{"retry failed", defaultChecker, "0.000700", []string{"--retry-failed"}},
		{"limit docs", defaultChecker, "0.000700", []string{"--limit-docs", "1"}},
		{"model and effort", "claude-opus-5-5/high/ocr-check-2", "0.001400", []string{"--model", "claude-opus-5-5", "--effort", "high"}},
		{"version 3 in flight", "claude-sonnet-5-5/medium/ocr-check-3", "0.000700", []string{"--check-version", "3", "--in-flight", "2"}},
		{"entries", defaultChecker, "0.000700", []string{"--entries", ""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCheckFixture(t)
			if len(tc.args) > 0 && tc.args[len(tc.args)-1] == "" {
				tc.args[len(tc.args)-1] = strconv.FormatInt(f.entry.ID, 10)
			}
			f.provider.setHook(func(call string) error {
				if call != "POST /v1/messages" {
					return nil
				}
				return writerHoldsBothGuards(f)(call)
			})
			code, out, errout := runCheck(t, append([]string{"--max-usd", "10"}, tc.args...)...)
			want := checkOutput(tc.checker, [5]int{1, 0, 0, 0, 0}, tc.cost, 0, "0.000000", fmt.Sprintf("ocr_text_id=%d pages=1 input_tokens=100 output_tokens=50 cost_usd=%s outcome=clean", f.entry.ID, tc.cost))
			if code != 0 || out != want || errout != "" {
				t.Fatalf("exit %d\nstdout %q\nwant   %q\nstderr %s", code, out, want, errout)
			}
			if err := f.provider.hookErrors(); err != nil {
				t.Fatal(err)
			}
			if n := f.count(t, `SELECT count(*) FROM ocr_check_attempt WHERE state = 'complete'`); n != 1 {
				t.Fatalf("%d complete attempts", n)
			}
			f.guardsReleased(t)
		})
	}
}

func TestCheckCommand_BatchKeepsTheOldCaptureBytes(t *testing.T) {
	f := newCheckFixture(t)
	f.provider.setHook(func(call string) error {
		if strings.HasPrefix(call, "GET /v1/messages/batches") || call == "POST /v1/messages/batches" {
			return writerHoldsBothGuards(f)(call)
		}
		return nil
	})
	code, out, errout := runCheck(t, "--max-usd", "10", "--batch")
	want := checkOutput(defaultChecker, [5]int{0, 0, 1, 0, 0}, "0.160100", 0, "0.000000", fmt.Sprintf("ocr_text_id=%d pages=1 input_tokens=100 output_tokens=0 cost_usd=0.160100 outcome=submitted", f.entry.ID))
	if code != 0 || out != want || errout != "" {
		t.Fatalf("exit %d\nstdout %q\nwant   %q\nstderr %s", code, out, want, errout)
	}
	var submission string
	if err := f.pool.QueryRow(context.Background(), `SELECT submission_id FROM ocr_check_attempt WHERE batch_id = $1`, fakeBatchID).Scan(&submission); err != nil {
		t.Fatal(err)
	}
	created := fmt.Sprintf(`{"operation":"create","submission_id":%q,"custom_ids":["%s-%d"],"http_status":200,"body":%q}`, submission, submission, f.entry.ID, base64.StdEncoding.EncodeToString([]byte(providerBatch("in_progress", "2099-01-01T00:00:00Z"))))
	got := f.captures(t)
	if len(got) != 1 || !slices.Contains(capturedTexts(got), created) {
		t.Fatalf("captures %q, want %s", capturedTexts(got), created)
	}
	f.guardsReleased(t)
	f.provider.set(true, []string{fmt.Sprintf("%s-%d", submission, f.entry.ID)}, time.Time{})
	code, out, errout = runCheck(t, "--max-usd", "10", "--batch")
	want = checkOutput(defaultChecker, [5]int{1, 0, 0, 0, 0}, "0.000350", 0, "0.000000", fmt.Sprintf("ocr_text_id=%d pages=1 input_tokens=100 output_tokens=50 cost_usd=0.000350 outcome=clean", f.entry.ID))
	if code != 0 || out != want || errout != "" {
		t.Fatalf("exit %d\nstdout %q\nwant   %q\nstderr %s", code, out, want, errout)
	}
	polled := fmt.Sprintf(`{"operation":"get","submission_id":%q,"batch_id":%q,"http_status":200,"body":%q}`, submission, fakeBatchID, base64.StdEncoding.EncodeToString([]byte(providerBatch("ended", "2099-01-01T00:00:00Z"))))
	if got = f.captures(t); len(got) != 2 || !slices.Contains(capturedTexts(got), created) || !slices.Contains(capturedTexts(got), polled) {
		t.Fatalf("captures %q, want %s", capturedTexts(got), polled)
	}
	if err := f.provider.hookErrors(); err != nil {
		t.Fatal(err)
	}
	f.guardsReleased(t)
}

func capturedTexts(files map[string][]byte) []string {
	var texts []string
	for _, data := range files {
		texts = append(texts, string(data))
	}
	return texts
}

func TestCheckCommand_ReconcileAndAbandonWriteThroughTheInvocation(t *testing.T) {
	t.Run("reconcile", func(t *testing.T) {
		f := newCheckFixture(t)
		submission := "0123456789abcdef0123456789abcdef"
		created := f.uncertainSubmission(t, "batch", submission)
		f.provider.set(true, []string{fmt.Sprintf("%s-%d", submission, f.entry.ID)}, created)
		f.provider.setHook(func(call string) error {
			if call == "GET /v1/messages/batches" {
				return writerHoldsBothGuards(f)(call)
			}
			return nil
		})
		code, out, errout := runCheck(t, "--max-usd", "10", "--reconcile")
		if want := checkOutput(defaultChecker, [5]int{0, 0, 0, 1, 0}, "0.000010", 0, "0.000000"); code != 0 || out != want || errout != "" {
			t.Fatalf("exit %d\nstdout %q\nwant   %q\nstderr %s", code, out, want, errout)
		}
		if err := f.provider.hookErrors(); err != nil {
			t.Fatal(err)
		}
		if n := f.count(t, `SELECT count(*) FROM ocr_check_attempt WHERE state = 'submitted' AND batch_id = $1`, fakeBatchID); n != 1 {
			t.Fatalf("%d attached attempts", n)
		}
		f.guardsReleased(t)
	})
	t.Run("abandon", func(t *testing.T) {
		f := newCheckFixture(t)
		submission := "fedcba9876543210fedcba9876543210"
		f.uncertainSubmission(t, "direct", submission)
		release := holdRecordLock(t, f.pool)
		code, _, errout := runCheck(t, "--max-usd", "10", "--abandon", submission)
		release()
		if code != 1 || !strings.Contains(errout, "batch response workshop_busy") {
			t.Fatalf("abandonment beside the record command: exit %d: %s", code, errout)
		}
		code, out, errout := runCheck(t, "--max-usd", "10", "--abandon", submission)
		if want := checkOutput(defaultChecker, [5]int{0, 0, 0, 0, 1}, "0.000010", 0, "0.000000"); code != 0 || out != want || errout != "" {
			t.Fatalf("exit %d\nstdout %q\nwant   %q\nstderr %s", code, out, want, errout)
		}
		if n := f.count(t, `SELECT count(*) FROM ocr_check_attempt WHERE state = 'abandoned'`); n != 1 {
			t.Fatalf("%d abandoned attempts", n)
		}
		if calls := f.provider.requests(); len(calls) != 0 {
			t.Fatalf("abandonment called the provider: %v", calls)
		}
		f.guardsReleased(t)
	})
}

func terminateInvocationLock(ctx context.Context, f checkFixture) func(string) error {
	return func(string) error {
		pid, err := invocationLockPID(ctx, f.pool)
		if err != nil {
			return err
		}
		if _, err = f.pool.Exec(ctx, `SELECT pg_terminate_backend($1)`, pid); err != nil {
			return err
		}
		for {
			var alive bool
			if err = f.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_catalog.pg_stat_activity WHERE pid = $1)`, pid).Scan(&alive); err != nil || !alive {
				return err
			}
			if err = ctx.Err(); err != nil {
				return err
			}
		}
	}
}

func TestCheckCommand_LostLockStopsTheNextWrite(t *testing.T) {
	for _, tc := range []struct {
		name, call string
		args       []string
		captures   int
	}{
		{"direct", "POST /v1/messages", nil, 0},
		{"batch", "POST /v1/messages/batches", []string{"--batch"}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCheckFixture(t)
			terminate := terminateInvocationLock(testwait.Context(t, context.Background()), f)
			f.provider.setHook(func(call string) error {
				if call == tc.call {
					return terminate(call)
				}
				return nil
			})
			code, _, errout := runCheck(t, append([]string{"--max-usd", "10"}, tc.args...)...)
			if code != 1 || !strings.Contains(errout, "batch response lock_lost") {
				t.Fatalf("exit %d: %s", code, errout)
			}
			if err := f.provider.hookErrors(); err != nil {
				t.Fatal(err)
			}
			if n := f.count(t, `SELECT count(*) FROM ocr_check_attempt WHERE state = 'preparing'`); n != 1 {
				t.Fatalf("the reservation moved after the lock was lost: %d preparing", n)
			}
			if n := f.count(t, `SELECT count(*) FROM ocr_check`); n != 0 || len(f.captures(t)) != tc.captures {
				t.Fatalf("%d checks, %d captures", n, len(f.captures(t)))
			}
			f.guardsReleased(t)
		})
	}
}

func TestCheckCommand_GateRecordedMidRunStopsTheNextWrite(t *testing.T) {
	f := newCheckFixture(t)
	f.provider.setHook(func(call string) error {
		if call != "POST /v1/messages" {
			return nil
		}
		ctx := context.Background()
		tx, err := f.pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err = tx.Exec(ctx, `SELECT set_config('trachuan.batch_response_contract', '2', true)`); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO batch_response_contract (format_version, reader_baseline_sequence, enabling_release_sequence, enabling_commit, enabling_authorization_sha256, recorded_at) VALUES (2, 101, 105, repeat('a', 40), repeat('b', 64), now())`); err != nil {
			return err
		}
		return tx.Commit(ctx)
	})
	code, _, errout := runCheck(t, "--max-usd", "10")
	if code != 1 || !strings.Contains(errout, "batch response gate_changed") {
		t.Fatalf("exit %d: %s", code, errout)
	}
	if err := f.provider.hookErrors(); err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, `SELECT count(*) FROM ocr_check_attempt WHERE state = 'preparing'`); n != 1 {
		t.Fatalf("%d preparing attempts", n)
	}
	f.guardsReleased(t)
}

func TestCheckCommand_GuardPrerequisitesRefuseBeforeAnyCall(t *testing.T) {
	for _, mode := range [][]string{{"--dry-run"}, nil} {
		t.Run(fmt.Sprint(mode), func(t *testing.T) {
			f := newCheckFixture(t)
			t.Setenv("CORPUS_SUBMISSIONS_DIR", "")
			code, _, errout := runCheck(t, append([]string{"--max-usd", "10"}, mode...)...)
			if code != 1 || !strings.Contains(errout, "batch response guard_missing: CORPUS_SUBMISSIONS_DIR must be an absolute path") {
				t.Fatalf("missing submissions root: exit %d: %s", code, errout)
			}
			f = newCheckFixture(t)
			if err := os.WriteFile(filepath.Join(f.store, batchapi.StoreMarkerName), []byte("marker"), 0600); err != nil {
				t.Fatal(err)
			}
			code, _, errout = runCheck(t, append([]string{"--max-usd", "10"}, mode...)...)
			if code != 1 || !strings.Contains(errout, "batch response gate_missing") {
				t.Fatalf("marker without a gate: exit %d: %s", code, errout)
			}
			if calls := f.provider.requests(); len(calls) != 0 {
				t.Fatalf("a refused check called the provider: %v", calls)
			}
			if n := f.count(t, `SELECT count(*) FROM ocr_check_attempt`); n != 0 {
				t.Fatalf("a refused check wrote %d attempts", n)
			}
		})
	}
}

func TestCheckCommand_GateSelectsNoOldWriter(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("store markers pass the private-file check only on macOS")
	}
	for _, mode := range [][]string{{"--dry-run"}, nil, {"--batch"}, {"--reconcile"}, {"--abandon", "fedcba9876543210fedcba9876543210"}, {"--check-version", "3", "--in-flight", "2"}} {
		t.Run(fmt.Sprint(mode), func(t *testing.T) {
			f := newCheckFixture(t)
			ctx := context.Background()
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
			for _, root := range []string{f.store, os.Getenv("CORPUS_SUBMISSIONS_DIR")} {
				if err = batchapi.PublishStoreMarker(root, 101, nil); err != nil {
					t.Fatal(err)
				}
			}
			code, _, errout := runCheck(t, append([]string{"--max-usd", "10"}, mode...)...)
			if code != 1 || !strings.Contains(errout, "batch response format 2") {
				t.Fatalf("exit %d: %s", code, errout)
			}
			if calls := f.provider.requests(); len(calls) != 0 {
				t.Fatalf("the old writer ran under a gate: %v", calls)
			}
			if n := f.count(t, `SELECT count(*) FROM ocr_check_attempt`); n != 0 || f.captures(t) != nil {
				t.Fatalf("the old writer wrote %d attempts or captures", n)
			}
			f.guardsReleased(t)
		})
	}
}
