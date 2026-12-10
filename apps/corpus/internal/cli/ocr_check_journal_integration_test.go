//go:build integration

package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
	"danny.vn/trachuan/apps/corpus/internal/ocrcheck"
	"danny.vn/trachuan/internal/testwait"
)

const workshopLockKey = int64(-9055374549603787947)

func gatedCheckFixture(t *testing.T) checkFixture {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("store markers pass the private-file check only on macOS")
	}
	f := newCheckFixture(t)
	ctx := context.Background()
	tx, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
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
	unlock, err := lockOCRStore(f.store)
	if err != nil {
		t.Fatal(err)
	}
	unlock()
	return f
}

func workshopLockTaken(ctx context.Context, f checkFixture) (bool, error) {
	conn, err := f.pool.Acquire(ctx)
	if err != nil {
		return false, err
	}
	defer conn.Release()
	var free bool
	if err = conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, workshopLockKey).Scan(&free); err != nil || !free {
		return !free, err
	}
	_, err = conn.Exec(ctx, `SELECT pg_advisory_unlock($1)`, workshopLockKey)
	return false, err
}

func journalGuards(f checkFixture, writer bool) func(string) error {
	return func(string) error {
		ctx := context.Background()
		invocation, err := invocationLockTaken(ctx, f.pool)
		if err != nil {
			return err
		}
		workshop, err := workshopLockTaken(ctx, f)
		if err != nil {
			return err
		}
		release, storeErr := ocrcheck.LockStore(f.store, false)
		if storeErr == nil {
			release()
		}
		if invocation != writer || workshop != writer || storeErr == nil {
			return fmt.Errorf("invocation lock %v, workshop lock %v, check.lock free %v; writer %v", invocation, workshop, storeErr == nil, writer)
		}
		return nil
	}
}

func journalCaptures(t *testing.T, f checkFixture) []batchapi.ResponseCapture {
	t.Helper()
	var captures []batchapi.ResponseCapture
	for name := range f.captures(t) {
		c, err := batchapi.ReadResponseCapture(f.store, filepath.Join("ocr-check-batch-responses", name), batchapi.OCRCaptures)
		if err != nil {
			t.Fatal(err)
		}
		captures = append(captures, c)
	}
	return captures
}

func TestCheckCommand_GateSelectsTheJournaledWriter(t *testing.T) {
	t.Run("dry run", func(t *testing.T) {
		f := gatedCheckFixture(t)
		f.provider.setHook(journalGuards(f, false))
		code, out, errout := runCheck(t, "--max-usd", "10", "--dry-run")
		if code != 0 || !strings.Contains(out, "estimated documents: 1\n") || errout != "" {
			t.Fatalf("exit %d\n%s%s", code, out, errout)
		}
		if err := f.provider.hookErrors(); err != nil {
			t.Fatal(err)
		}
	})
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"direct", nil},
		{"version 3 in flight", []string{"--check-version", "3", "--in-flight", "2"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := gatedCheckFixture(t)
			f.provider.setHook(func(call string) error {
				if call == "POST /v1/messages" {
					return journalGuards(f, true)(call)
				}
				return nil
			})
			code, out, errout := runCheck(t, append([]string{"--max-usd", "10"}, tc.args...)...)
			if code != 0 || !strings.Contains(out, "complete: 1\n") || errout != "" {
				t.Fatalf("exit %d\n%s%s", code, out, errout)
			}
			if err := f.provider.hookErrors(); err != nil {
				t.Fatal(err)
			}
			f.guardsReleased(t)
		})
	}
	t.Run("batch", func(t *testing.T) {
		f := gatedCheckFixture(t)
		f.provider.setHook(func(call string) error {
			if strings.HasPrefix(call, "GET /v1/messages/batches") || call == "POST /v1/messages/batches" {
				return journalGuards(f, true)(call)
			}
			return nil
		})
		code, out, errout := runCheck(t, "--max-usd", "10", "--batch")
		if code != 0 || !strings.Contains(out, "submitted: 1\n") || errout != "" {
			t.Fatalf("exit %d\n%s%s", code, out, errout)
		}
		var submission string
		if err := f.pool.QueryRow(context.Background(), `SELECT submission_id FROM ocr_check_attempt WHERE batch_id = $1`, fakeBatchID).Scan(&submission); err != nil {
			t.Fatal(err)
		}
		f.provider.set(true, []string{fmt.Sprintf("%s-%d", submission, f.entry.ID)}, time.Time{})
		code, out, errout = runCheck(t, "--max-usd", "10", "--batch")
		if code != 0 || !strings.Contains(out, "complete: 1\n") || errout != "" {
			t.Fatalf("exit %d\n%s%s", code, out, errout)
		}
		captures := journalCaptures(t, f)
		if len(captures) != 2 {
			t.Fatalf("%d captures", len(captures))
		}
		for _, c := range captures {
			if c.Historical || c.IntentID != submission {
				t.Fatalf("capture %s historical %v intent %s", c.CaptureID, c.Historical, c.IntentID)
			}
		}
		if n := f.count(t, `SELECT count(*) FROM ocr_check_batch_call WHERE submission_id = $1 AND disposition = 'applied'`, submission); n != 2 {
			t.Fatalf("%d applied calls", n)
		}
		if err := f.provider.hookErrors(); err != nil {
			t.Fatal(err)
		}
		f.guardsReleased(t)
	})
	t.Run("abandon", func(t *testing.T) {
		f := gatedCheckFixture(t)
		submission := "fedcba9876543210fedcba9876543210"
		f.uncertainSubmission(t, "direct", submission)
		code, out, errout := runCheck(t, "--max-usd", "10", "--abandon", submission)
		if code != 0 || !strings.Contains(out, "abandoned: 1\n") || errout != "" {
			t.Fatalf("exit %d\n%s%s", code, out, errout)
		}
		f.guardsReleased(t)
	})
	t.Run("reconcile with nothing unresolved", func(t *testing.T) {
		f := gatedCheckFixture(t)
		code, out, errout := runCheck(t, "--max-usd", "10", "--reconcile")
		if code != 0 || !strings.Contains(out, "attached: 0\n") || errout != "" || len(f.provider.requests()) != 0 {
			t.Fatalf("exit %d\n%s%s", code, out, errout)
		}
		f.guardsReleased(t)
	})
	t.Run("reconcile binds and excludes a second invocation", func(t *testing.T) {
		f := gatedCheckFixture(t)
		submission := "0123456789abcdef0123456789abcdef"
		created := f.uncertainSubmission(t, "batch", submission)
		f.provider.set(true, []string{fmt.Sprintf("%s-%d", submission, f.entry.ID)}, created)
		var second struct {
			code   int
			errout string
		}
		f.provider.setHook(func(call string) error {
			if call != "GET /v1/messages/batches/"+fakeBatchID {
				return nil
			}
			second.code, _, second.errout = runCheck(t, "--max-usd", "10", "--reconcile")
			return journalGuards(f, true)(call)
		})
		code, out, errout := runCheck(t, "--max-usd", "10", "--reconcile")
		if code != 0 || !strings.Contains(out, "attached: 1\n") || errout != "" {
			t.Fatalf("exit %d\n%s%s", code, out, errout)
		}
		if err := f.provider.hookErrors(); err != nil {
			t.Fatal(err)
		}
		if second.code != 1 || !strings.Contains(second.errout, "another OCR check command holds this store") {
			t.Fatalf("second invocation exit %d: %s", second.code, second.errout)
		}
		if n := f.count(t, `SELECT count(*) FROM ocr_check_attempt WHERE submission_id = $1 AND state = 'submitted' AND batch_id = $2`, submission, fakeBatchID); n != 1 {
			t.Fatalf("%d bound attempts", n)
		}
		if n := f.count(t, `SELECT count(*) FROM ocr_check_batch_call WHERE submission_id = $1 AND disposition = 'applied'`, submission); n != 1 {
			t.Fatalf("%d applied candidate Gets", n)
		}
		f.guardsReleased(t)
	})
}

func TestCheckCommand_LostWorkshopLockStopsTheNextWrite(t *testing.T) {
	f := gatedCheckFixture(t)
	ctx := testwait.Context(t, context.Background())
	f.provider.setHook(func(call string) error {
		if call != "POST /v1/messages" {
			return nil
		}
		pid, err := advisoryLockPID(ctx, f.pool, workshopLockKey)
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
	})
	code, _, errout := runCheck(t, "--max-usd", "10")
	if code != 1 || !strings.Contains(errout, "batch response lock_lost") {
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
