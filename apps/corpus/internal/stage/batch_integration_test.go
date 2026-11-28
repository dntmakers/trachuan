//go:build integration

package stage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/sourcegate"
	"danny.vn/trachuan/internal/testwait"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type batchStage struct {
	process func(context.Context, Env, Run, Item) (Output, error)
	calls   int
}

func (*batchStage) Name() string                                   { return "fetch" }
func (*batchStage) Recipe(Snapshot) string                         { return strings.Repeat("b", 64) }
func (*batchStage) Plan(context.Context, Env, Run) ([]Item, error) { return nil, nil }
func (s *batchStage) Process(ctx context.Context, env Env, r Run, it Item) (Output, error) {
	s.calls++
	if s.process != nil {
		return s.process(ctx, env, r, it)
	}
	return Output{State: "gap", Gaps: []Gap{{Kind: "missing_attachment", Detail: it.Key}}}, nil
}
func (*batchStage) Rows(_ context.Context, env Env, art artifact.Result) (func(context.Context, pgx.Tx, int64) error, error) {
	data, err := os.ReadFile(filepath.Join(env.Artifacts.Abs(art.Path), "row"))
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, tx pgx.Tx, id int64) error {
		_, execErr := tx.Exec(ctx, `INSERT INTO document (artifact_id, key, country, source, source_id, vbpl_id, number, title, doc_type, issuer, issue_date, eff_from, eff_to, status_code, status_name, is_consolidated, has_content) VALUES ($1, 'vn:vbpl:1', 'vn', 'vbpl', '1', '1', '', '', '', '', '', '', '', '', '', false, false)`, id)
		if execErr != nil {
			return execErr
		}
		_, execErr = tx.Exec(ctx, `INSERT INTO fetched_file (artifact_id, name, sha256, size, path) VALUES ($1, $2, 'hash', 1, 'path')`, id, string(data))
		return execErr
	}, nil
}
func (*batchStage) Resolve(_ context.Context, _ Env, _ Run, it Item, _ artifact.Result) (Resolution, error) {
	return Resolution{Gaps: []Gap{{Kind: "not_found", Detail: it.Key}}}, nil
}

func batchSetup(t *testing.T) (Env, int64, *batchStage) {
	t.Helper()
	pool, id := setup(t)
	snapshot, err := json.Marshal(Snapshot{Recipes: map[string]string{"fetch": (&batchStage{}).Recipe(Snapshot{})}})
	if err != nil {
		t.Fatal(err)
	}
	batchExec(t, pool, `UPDATE run SET snapshot=$2 WHERE id=$1`, id, snapshot)
	return Env{DB: pool, Artifacts: artifact.Store{Root: t.TempDir()}}, id, &batchStage{}
}
func batchRun(env Env, id int64, s *batchStage, attempt int, heartbeat func(...any)) (BatchResult, error) {
	return RunBatch(context.Background(), env, s, BatchInput{RunID: id, Generation: 2, Stage: "fetch", Batch: 0}, attempt, BatchConfig{HeartbeatEvery: 50 * time.Millisecond, MaxAttempts: 5}, heartbeat)
}
func batchExec(t *testing.T, pool *pgxpool.Pool, query string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), query, args...); err != nil {
		t.Fatal(err)
	}
}
func batchState(t *testing.T, pool *pgxpool.Pool, id int64) (string, int) {
	t.Helper()
	var state string
	var gaps int
	if err := pool.QueryRow(context.Background(), `SELECT state, (SELECT count(*) FROM gap WHERE run_id=$1) FROM run_item WHERE run_id=$1 AND item_key='item'`, id).Scan(&state, &gaps); err != nil {
		t.Fatal(err)
	}
	return state, gaps
}
func publishBatchArtifact(t *testing.T, env Env, s *batchStage) string {
	t.Helper()
	hash := strings.Repeat("a", 64)
	_, err := env.Artifacts.Publish(context.Background(), "fetch", hash, s.Recipe(Snapshot{}), func(dir string) error { return os.WriteFile(filepath.Join(dir, "row"), []byte("from artifact"), 0600) })
	if err != nil {
		t.Fatal(err)
	}
	return hash
}

func TestRunBatch_SkipsDoneItems(t *testing.T) {
	t.Parallel()
	env, id, s := batchSetup(t)
	batchExec(t, env.DB, `UPDATE run_item SET state='done' WHERE run_id=$1`, id)
	result, err := batchRun(env, id, s, 1, func(...any) {})
	if err != nil || s.calls != 0 || result != (BatchResult{}) {
		t.Fatalf("result=%+v calls=%d err=%v", result, s.calls, err)
	}
}

func TestRunBatch_HungItemDoesNotBlockNext(t *testing.T) {
	env, id, s := batchSetup(t)
	batchExec(t, env.DB, `INSERT INTO run_item (run_id, stage, item_key, state, batch, generation, attempt) VALUES ($1, 'fetch', 'next', 'pending', 0, 0, 0)`, id)
	s.process = func(ctx context.Context, _ Env, _ Run, it Item) (Output, error) {
		if it.Key == "item" {
			request, cancel := context.WithTimeout(ctx, 10*time.Millisecond) //nolint:forbidigo // deadline behavior under test
			defer cancel()
			<-request.Done()
			return Output{}, RetryableGap(request.Err(), "source_unavailable")
		}
		return Output{State: "gap", Gaps: []Gap{{Kind: "missing_attachment", Detail: it.Key}}}, nil
	}
	result, err := batchRun(env, id, s, 1, func(...any) {})
	if err != nil || result.Pending != 0 || result.Gap != 2 || s.calls != 2 {
		t.Fatalf("result=%+v calls=%d error=%v", result, s.calls, err)
	}
}
func TestRunBatch_ReusesExistingArtifactAndResolves(t *testing.T) {
	t.Parallel()
	env, id, s := batchSetup(t)
	hash := publishBatchArtifact(t, env, s)
	batchExec(t, env.DB, `UPDATE run_item SET input_hash=$2 WHERE run_id=$1`, id, hash)
	batchExec(t, env.DB, `INSERT INTO artifact (stage,item_key,input_hash,recipe_hash,path,sha256) VALUES ('fetch','other',$1,$2,'existing','hash')`, hash, s.Recipe(Snapshot{}))
	result, err := batchRun(env, id, s, 1, func(...any) {})
	state, gaps := batchState(t, env.DB, id)
	if err != nil || s.calls != 0 || result.Done != 1 || state != "done" || gaps != 1 {
		t.Fatalf("result=%+v state=%s gaps=%d calls=%d err=%v", result, state, gaps, s.calls, err)
	}
}
func TestRunBatch_AdoptedDirWithoutRowLoadsRows(t *testing.T) {
	t.Parallel()
	env, id, s := batchSetup(t)
	hash := publishBatchArtifact(t, env, s)
	batchExec(t, env.DB, `UPDATE run_item SET input_hash=$2 WHERE run_id=$1`, id, hash)
	result, err := batchRun(env, id, s, 1, func(...any) {})
	var name string
	queryErr := env.DB.QueryRow(context.Background(), `SELECT name FROM fetched_file`).Scan(&name)
	if err != nil || queryErr != nil || result.Done != 1 || s.calls != 0 || name != "from artifact" {
		t.Fatalf("result=%+v name=%q calls=%d err=%v query=%v", result, name, s.calls, err, queryErr)
	}
}
func TestRunBatch_SkipItemCommitsGap(t *testing.T) {
	t.Parallel()
	env, id, s := batchSetup(t)
	batchExec(t, env.DB, `UPDATE run_item SET message='{"skip":{"kind":"scope_removed","detail":"reason"}}' WHERE run_id=$1`, id)
	result, err := batchRun(env, id, s, 1, func(...any) {})
	var kind, detail string
	queryErr := env.DB.QueryRow(context.Background(), `SELECT kind, detail FROM gap WHERE run_id=$1`, id).Scan(&kind, &detail)
	state, _ := batchState(t, env.DB, id)
	if err != nil || queryErr != nil || result.Gap != 1 || s.calls != 0 || state != "gap" || kind != "scope_removed" || detail != "reason" {
		t.Fatalf("result=%+v state=%s gap=%s/%s calls=%d err=%v query=%v", result, state, kind, detail, s.calls, err, queryErr)
	}
}
func TestRunBatch_RetryableFailureErrorsUntilLastAttempt(t *testing.T) {
	t.Parallel()
	env, id, s := batchSetup(t)
	s.process = func(context.Context, Env, Run, Item) (Output, error) {
		return Output{}, Retryable(errors.New("temporary"))
	}
	result, err := batchRun(env, id, s, 1, func(...any) {})
	state, _ := batchState(t, env.DB, id)
	if err == nil || result.Pending != 1 || state != "pending" {
		t.Fatalf("result=%+v state=%s err=%v", result, state, err)
	}
	result, err = batchRun(env, id, s, 5, func(...any) {})
	state, _ = batchState(t, env.DB, id)
	if err != nil || result.Failed != 1 || result.Pending != 0 || state != "failed" {
		t.Fatalf("result=%+v state=%s err=%v", result, state, err)
	}
}
func TestRunBatch_HeartbeatsDuringSlowItem(t *testing.T) {
	t.Parallel()
	env, id, s := batchSetup(t)
	guard := testwait.Context(t, context.Background())
	ready := make(chan struct{})
	s.process = func(context.Context, Env, Run, Item) (Output, error) {
		select {
		case <-ready:
			return Output{State: "gap"}, nil
		case <-guard.Done():
			return Output{}, guard.Err()
		}
	}
	var beats atomic.Int32
	_, err := batchRun(env, id, s, 1, func(...any) {
		if beats.Add(1) == 3 {
			close(ready)
		}
	})
	if err != nil || beats.Load() < 3 {
		t.Fatalf("heartbeats=%d err=%v", beats.Load(), err)
	}
}
func TestRunBatch_StopsWhenCancelling(t *testing.T) {
	t.Parallel()
	env, id, s := batchSetup(t)
	batchExec(t, env.DB, `INSERT INTO run_item (run_id, stage, item_key, state, batch) VALUES ($1, 'fetch', 'later', 'pending', 0)`, id)
	s.process = func(ctx context.Context, env Env, _ Run, _ Item) (Output, error) {
		_, err := env.DB.Exec(ctx, `UPDATE run SET state='cancelling' WHERE id=$1`, id)
		return Output{State: "gap"}, err
	}
	result, err := batchRun(env, id, s, 1, func(...any) {})
	if err != nil || !result.Cancelling || result.Gap != 1 || s.calls != 1 {
		t.Fatalf("result=%+v calls=%d err=%v", result, s.calls, err)
	}
}
func TestRunBatch_SupersededGenerationWritesNothing(t *testing.T) {
	t.Parallel()
	env, id, s := batchSetup(t)
	batchExec(t, env.DB, `UPDATE run SET generation=3 WHERE id=$1`, id)
	_, err := batchRun(env, id, s, 1, func(...any) {})
	state, gaps := batchState(t, env.DB, id)
	if !errors.Is(err, ErrSuperseded) || s.calls != 0 || state != "pending" || gaps != 0 {
		t.Fatalf("state=%s gaps=%d calls=%d err=%v", state, gaps, s.calls, err)
	}
}

func TestRunBatch_RowsErrorFailsOnlyThatItem(t *testing.T) {
	t.Parallel()
	env, id, s := batchSetup(t)
	s.process = func(_ context.Context, _ Env, _ Run, item Item) (Output, error) {
		if item.Key == "item" {
			return Output{Artifact: &artifact.Result{Path: filepath.Join(t.TempDir(), "missing"), InputHash: "input"}}, nil
		}
		return Output{State: "gap"}, nil
	}
	batchExec(t, env.DB, `INSERT INTO run_item (run_id,stage,item_key,state,batch) VALUES ($1,'fetch','later','pending',0)`, id)
	result, err := batchRun(env, id, s, 1, func(...any) {})
	state, _ := batchState(t, env.DB, id)
	if err != nil || state != "failed" || result.Failed != 1 || result.Gap != 1 {
		t.Fatalf("result=%+v state=%s err=%v", result, state, err)
	}
}

func TestRunBatch_CancelledStopsBatch(t *testing.T) {
	t.Parallel()
	env, id, s := batchSetup(t)
	batchExec(t, env.DB, `UPDATE run SET state='cancelled' WHERE id=$1`, id)
	result, err := batchRun(env, id, s, 1, func(...any) {})
	if err != nil || !result.Cancelling || s.calls != 0 {
		t.Fatalf("result=%+v calls=%d err=%v", result, s.calls, err)
	}
}

func TestRunBatch_SQLDataErrorIsSourceDataGap(t *testing.T) {
	t.Parallel()
	env, id, s := batchSetup(t)
	hash := strings.Repeat("a", 64)
	_, err := env.Artifacts.Publish(context.Background(), "fetch", hash, s.Recipe(Snapshot{}), func(dir string) error { return os.WriteFile(filepath.Join(dir, "row"), []byte("bad\x00text"), 0600) })
	if err != nil {
		t.Fatal(err)
	}
	batchExec(t, env.DB, `UPDATE run_item SET input_hash=$2 WHERE run_id=$1`, id, hash)
	batchExec(t, env.DB, `INSERT INTO run_item (run_id,stage,item_key,state,batch) VALUES ($1,'fetch','later','pending',0)`, id)
	result, err := batchRun(env, id, s, 1, func(...any) {})
	var state, message string
	var artifacts int
	var gaps int
	queryErr := env.DB.QueryRow(context.Background(), `SELECT state, coalesce(message, ''), (SELECT count(*) FROM artifact), (SELECT count(*) FROM gap WHERE item_key='item' AND kind='invalid_source_data') FROM run_item WHERE run_id=$1 AND item_key='item'`, id).Scan(&state, &message, &artifacts, &gaps)
	if err != nil || queryErr != nil || state != "gap" || gaps != 1 || artifacts != 0 || result.Failed != 0 || result.Gap != 2 {
		t.Fatalf("result=%+v state=%s message=%q artifacts=%d gaps=%d err=%v query=%v", result, state, message, artifacts, gaps, err, queryErr)
	}
}

func TestRunBatch_ItemTimeoutDoesNotAbortBatch(t *testing.T) {
	env, id, s := batchSetup(t)
	s.process = func(_ context.Context, _ Env, _ Run, item Item) (Output, error) {
		if item.Key == "item" {
			return Output{}, Retryable(fmt.Errorf("download: %w", context.DeadlineExceeded))
		}
		return Output{State: "gap"}, nil
	}
	batchExec(t, env.DB, `INSERT INTO run_item (run_id,stage,item_key,state,batch) VALUES ($1,'fetch','later','pending',0)`, id)
	result, err := batchRun(env, id, s, 1, func(...any) {})
	if err == nil || errors.Is(err, context.DeadlineExceeded) || result.Pending != 1 || result.Gap != 1 {
		t.Fatalf("one item's timeout must leave it pending and let the batch continue: result=%+v err=%v", result, err)
	}
}

func TestRunBatch_PersistentSourceErrorBecomesGapImmediately(t *testing.T) {
	env, id, s := batchSetup(t)
	s.process = func(context.Context, Env, Run, Item) (Output, error) {
		return Output{}, RetryableGap(errors.New("gateway status 500"), "source_unavailable")
	}
	result, err := batchRun(env, id, s, 1, func(...any) {})
	state, _ := batchState(t, env.DB, id)
	var gaps int
	if queryErr := env.DB.QueryRow(context.Background(), `SELECT count(*) FROM gap WHERE run_id=$1 AND kind='source_unavailable'`, id).Scan(&gaps); queryErr != nil {
		t.Fatal(queryErr)
	}
	if err != nil || state != "gap" || gaps != 1 || result.Gap != 1 || result.Failed != 0 {
		t.Fatalf("result=%+v state=%s gaps=%d err=%v", result, state, gaps, err)
	}
}

func TestRunBatch_ProcessSourceDataErrorIsGap(t *testing.T) {
	env, id, s := batchSetup(t)
	s.process = func(context.Context, Env, Run, Item) (Output, error) {
		return Output{}, SourceData(errors.New("decode tree: unexpected token"))
	}
	result, err := batchRun(env, id, s, 1, func(...any) {})
	state, _ := batchState(t, env.DB, id)
	var gaps int
	if queryErr := env.DB.QueryRow(context.Background(), `SELECT count(*) FROM gap WHERE run_id=$1 AND kind='invalid_source_data'`, id).Scan(&gaps); queryErr != nil {
		t.Fatal(queryErr)
	}
	if err != nil || state != "gap" || gaps != 1 || result.Failed != 0 {
		t.Fatalf("result=%+v state=%s gaps=%d err=%v", result, state, gaps, err)
	}
}

func TestBatch_SourcePausedFailsFastWithoutRetry(t *testing.T) {
	env, id, s := batchSetup(t)
	s.process = func(context.Context, Env, Run, Item) (Output, error) {
		return Output{}, RetryableGap(fmt.Errorf("wrapped: %w", sourcegate.ErrSourcePaused), "source_unavailable")
	}
	result, err := batchRun(env, id, s, 1, func(...any) {})
	state, gaps := batchState(t, env.DB, id)
	var message string
	queryErr := env.DB.QueryRow(context.Background(), `SELECT message FROM run_item WHERE run_id=$1`, id).Scan(&message)
	if err != nil || queryErr != nil || result.Failed != 1 || result.Pending != 0 || state != "failed" || message != "source_paused" || gaps != 0 || s.calls != 1 {
		t.Fatalf("result=%+v state=%s message=%s gaps=%d calls=%d err=%v query=%v", result, state, message, gaps, s.calls, err, queryErr)
	}
}

func TestBatch_RechecksSourcesFromFailedProcess(t *testing.T) {
	env, id, s := batchSetup(t)
	batchExec(t, env.DB, `INSERT INTO run_source(run_id,source,state,pause_reason) VALUES ($1,'vbpl','source_paused','challenge')`, id)
	s.process = func(context.Context, Env, Run, Item) (Output, error) {
		return Output{Sources: []string{"vbpl"}}, SourceData(errors.New("invalid"))
	}
	result, err := batchRun(env, id, s, 1, func(...any) {})
	state, gaps := batchState(t, env.DB, id)
	var message string
	queryErr := env.DB.QueryRow(context.Background(), `SELECT message FROM run_item WHERE run_id=$1`, id).Scan(&message)
	if err != nil || queryErr != nil || result.Failed != 1 || state != "failed" || message != "source_paused" || gaps != 0 {
		t.Fatalf("result=%+v state=%s message=%s gaps=%d err=%v query=%v", result, state, message, gaps, err, queryErr)
	}
}

func TestRunBatch_ContextCarriesRun(t *testing.T) {
	env, id, s := batchSetup(t)
	var got int64
	var ok bool
	s.process = func(ctx context.Context, _ Env, _ Run, _ Item) (Output, error) {
		got, ok = sourcegate.RunID(ctx)
		return Output{State: "gap"}, nil
	}
	_, err := batchRun(env, id, s, 1, func(...any) {})
	if err != nil || !ok || got != id {
		t.Fatalf("run = %d, present = %v, want %d, error = %v", got, ok, id, err)
	}
}
