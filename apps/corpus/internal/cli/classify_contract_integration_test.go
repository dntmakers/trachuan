//go:build integration

package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
	"danny.vn/trachuan/apps/corpus/internal/classify"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"github.com/jackc/pgx/v5/pgxpool"
)

func submissionEnv(t *testing.T) (*pgxpool.Pool, string) {
	t.Helper()
	url := testdb.New(t)
	base := t.TempDir()
	for key, dir := range map[string]string{"CORPUS_OCR_STORE": "ocr", "CORPUS_SUBMISSIONS_DIR": "submissions", "CORPUS_CHECKPOINT_DIR": "checkpoints", "CORPUS_ARTIFACTS": "artifacts"} {
		path := filepath.Join(base, dir)
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv(key, path)
	}
	t.Setenv("CORPUS_DATABASE_URL", url)
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool, filepath.Join(base, "submissions")
}

func invocationLockFree(t *testing.T, pool *pgxpool.Pool) bool {
	t.Helper()
	ctx := context.Background()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	var taken bool
	if err = conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(-8039503068947233327)`).Scan(&taken); err != nil {
		t.Fatal(err)
	}
	if taken {
		if _, err = conn.Exec(ctx, `SELECT pg_advisory_unlock(-8039503068947233327)`); err != nil {
			t.Fatal(err)
		}
	}
	return taken
}

func TestOpenSubmissionRunner_ModesHoldTheLockUntilClose(t *testing.T) {
	ctx := context.Background()
	pool, submissions := submissionEnv(t)
	runner, _, _, closeRunner, err := openSubmissionRunner(ctx, batchapi.InvocationWrite, false)
	if err != nil {
		t.Fatal(err)
	}
	resolved, _ := filepath.EvalSymlinks(submissions)
	if runner.IntentDir != resolved || runner.Contract == nil || runner.Contract.Version2() {
		t.Fatalf("runner %+v", runner)
	}
	if invocationLockFree(t, pool) {
		t.Fatal("a writing runner did not hold the invocation lock")
	}
	if err = closeRunner(); err != nil {
		t.Fatal(err)
	}
	if !invocationLockFree(t, pool) {
		t.Fatal("closing the runner kept the invocation lock")
	}
	runner, _, _, closeRunner, err = openSubmissionRunner(ctx, batchapi.InvocationReadOnly, false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := closeRunner(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	if !invocationLockFree(t, pool) {
		t.Fatal("a read-only runner took the invocation lock")
	}
	unlock, err := runner.Repository.Lock(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	err = runner.Repository.Restore(ctx, nil)
	var contract *batchapi.ContractError
	if !errors.As(err, &contract) || contract.Code != batchapi.CodeReadOnly {
		t.Fatalf("read-only write: %v", err)
	}
}

func TestRunSubmissions_ListingIsReadOnlyAndRefusesAMarkerWithoutAGate(t *testing.T) {
	ctx := context.Background()
	_, submissions := submissionEnv(t)
	var out, errout bytes.Buffer
	if code := runSubmissions(ctx, nil, &out, &errout); code != 0 {
		t.Fatalf("listing exit %d: %s", code, &errout)
	}
	if err := os.WriteFile(filepath.Join(submissions, batchapi.StoreMarkerName), []byte("marker"), 0600); err != nil {
		t.Fatal(err)
	}
	errout.Reset()
	if code := runSubmissions(ctx, nil, &out, &errout); code != 1 || !strings.Contains(errout.String(), "batch response gate_missing") {
		t.Fatalf("listing with a marker and no gate: exit %d: %s", code, &errout)
	}
	if code := runSubmissions(ctx, []string{"--rebuild"}, &out, &errout); code != 1 {
		t.Fatalf("rebuild with a marker and no gate: exit %d", code)
	}
}

func TestRunSubmissions_RebuildWritesThroughTheInvocation(t *testing.T) {
	ctx := context.Background()
	pool, _ := submissionEnv(t)
	var out, errout bytes.Buffer
	if code := runSubmissions(ctx, []string{"--rebuild"}, &out, &errout); code != 0 {
		t.Fatalf("rebuild exit %d: %s", code, &errout)
	}
	if !invocationLockFree(t, pool) {
		t.Fatal("rebuild kept the invocation lock")
	}
	var guarded classify.Repository = &classify.PGRepository{Pool: pool}
	unlock, err := guarded.Lock(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if err = guarded.Restore(ctx, nil); err == nil || !strings.Contains(err.Error(), "batch response invocation") {
		t.Fatalf("restore without the invocation: %v", err)
	}
}
