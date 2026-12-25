//go:build integration

package stage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/sourcegate"
	"danny.vn/trachuan/apps/corpus/internal/sso/admission"
	"danny.vn/trachuan/apps/corpus/internal/sso/attempt"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/internal/testwait"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type ssoFallbackStage struct {
	*batchStage
	pool     *pgxpool.Pool
	id       int64
	guard    context.Context
	start    sync.Once
	started  bool
	finished chan struct{}
	writeErr error
}

func (s *ssoFallbackStage) Rows(context.Context, Env, artifact.Result) (func(context.Context, pgx.Tx, int64) error, error) {
	return func(ctx context.Context, _ pgx.Tx, _ int64) error {
		s.start.Do(func() {
			s.started = true
			go func() {
				defer close(s.finished)
				_, s.writeErr = s.pool.Exec(s.guard, `UPDATE run SET state='cancelling' WHERE id=$1`, s.id)
			}()
		})
		ticker := time.NewTicker(time.Millisecond)
		defer ticker.Stop()
		for {
			var blocked bool
			if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock' AND query LIKE 'UPDATE run SET state=%')`).Scan(&blocked); err != nil {
				return err
			}
			if blocked {
				return &pgconn.PgError{Code: "23514", Message: "test data error"}
			}
			select {
			case <-s.finished:
				return fmt.Errorf("cancelling writer finished before it was seen blocked: %v", s.writeErr)
			case <-s.guard.Done():
				return fmt.Errorf("wait for cancelling writer: %w", s.guard.Err())
			case <-ticker.C:
			}
		}
	}, nil
}

func (s *ssoFallbackStage) awaitWriter() error {
	select {
	case <-s.finished:
		return s.writeErr
	case <-s.guard.Done():
		return fmt.Errorf("cancelling writer did not finish: %w", s.guard.Err())
	}
}

type ssoRollbackKey struct{}

type ssoRollbackTracer struct {
	stage *ssoFallbackStage
	held  bool
	err   error
}

func (*ssoRollbackTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	return context.WithValue(ctx, ssoRollbackKey{}, data.SQL == "rollback")
}

func (tracer *ssoRollbackTracer) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryEndData) {
	if rollback, _ := ctx.Value(ssoRollbackKey{}).(bool); rollback && tracer.stage.started && !tracer.held {
		tracer.held, tracer.err = true, tracer.stage.awaitWriter()
	}
}

func ssoFallbackSetup(t *testing.T) (Env, *ssoFallbackStage) {
	t.Helper()
	env, id, base := batchSetup(t)
	batchExec(t, env.DB, `UPDATE run SET country='sg' WHERE id=$1`, id)
	base.process = func(context.Context, Env, Run, Item) (Output, error) {
		return Output{State: "done", Artifact: &artifact.Result{InputHash: strings.Repeat("a", 64), SHA256: strings.Repeat("b", 64), Path: "test"}}, nil
	}
	return env, &ssoFallbackStage{batchStage: base, pool: env.DB, id: id, guard: testwait.Context(t, context.Background()), finished: make(chan struct{})}
}

func (s *ssoFallbackStage) run(env Env) (BatchResult, error) {
	return RunBatch(s.guard, env, s, BatchInput{RunID: s.id, Generation: 2, Stage: "fetch"}, 1, BatchConfig{HeartbeatEvery: time.Second, MaxAttempts: 1}, func(...any) {})
}

func TestRunBatch_SSOFallbackCommitSeesCancellation(t *testing.T) {
	env, st := ssoFallbackSetup(t)
	cfg := env.DB.Config()
	tracer := &ssoRollbackTracer{stage: st}
	cfg.ConnConfig.Tracer = tracer
	traced, err := pgxpool.NewWithConfig(st.guard, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer traced.Close()
	result, err := st.run(Env{DB: traced, Artifacts: env.Artifacts})
	if err != nil {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if !tracer.held || tracer.err != nil {
		t.Fatalf("rollback held=%v for started=%v writer: err=%v result=%+v", tracer.held, st.started, tracer.err, result)
	}
	state, gaps := batchState(t, env.DB, st.id)
	if !result.Cancelling || result.Gap != 0 || state != "pending" || gaps != 0 {
		t.Fatalf("result=%+v state=%s gaps=%d", result, state, gaps)
	}
}

func TestRunBatch_SSOFallbackCommitPrecedesCancellation(t *testing.T) {
	env, st := ssoFallbackSetup(t)
	sibling, err := env.DB.Begin(st.guard)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sibling.Rollback(context.Background()) }()
	if _, err = sibling.Exec(st.guard, `SELECT id FROM run WHERE id=$1 FOR SHARE`, st.id); err != nil {
		t.Fatal(err)
	}
	result, err := st.run(env)
	state, gaps := batchState(t, env.DB, st.id)
	if err != nil || result != (BatchResult{Gap: 1}) || state != "gap" || gaps != 1 {
		t.Fatalf("result=%+v state=%s gaps=%d err=%v", result, state, gaps, err)
	}
	if err = sibling.Rollback(st.guard); err != nil {
		t.Fatal(err)
	}
	if err = st.awaitWriter(); err != nil {
		t.Fatal(err)
	}
	closed, err := CloseStage(st.guard, env, st, StageInput{RunID: st.id, Generation: 2, Stage: "fetch"}, "extract")
	if err != nil || !closed.Cancelling {
		t.Fatalf("close=%+v err=%v", closed, err)
	}
	result, err = st.run(env)
	state, gaps = batchState(t, env.DB, st.id)
	if err != nil || result != (BatchResult{Cancelling: true}) || state != "gap" || gaps != 1 || st.calls != 1 {
		t.Fatalf("replay result=%+v state=%s gaps=%d calls=%d err=%v", result, state, gaps, st.calls, err)
	}
}

func TestRunBatch_SSOWindowCloseSourceStages(t *testing.T) {
	for _, name := range []string{"discover", "expand", "fetch"} {
		t.Run(name, func(t *testing.T) {
			env, id, st := batchSetup(t)
			snapshot, err := json.Marshal(Snapshot{Recipes: map[string]string{name: st.Recipe(Snapshot{})}})
			if err != nil {
				t.Fatal(err)
			}
			batchExec(t, env.DB, `UPDATE run SET country='sg',snapshot=$2 WHERE id=$1`, id, snapshot)
			batchExec(t, env.DB, `UPDATE run_item SET stage=$2 WHERE run_id=$1`, id, name)
			st.process = func(context.Context, Env, Run, Item) (Output, error) { return Output{}, admission.ErrWindowClosed }
			in := BatchInput{RunID: id, Generation: 2, Stage: name}
			cfg := BatchConfig{HeartbeatEvery: time.Second, MaxAttempts: 1}
			result, err := RunBatch(context.Background(), env, st, in, 1, cfg, func(...any) {})
			state, gaps := batchState(t, env.DB, id)
			var runState string
			var generation int
			if queryErr := env.DB.QueryRow(context.Background(), `SELECT state, generation FROM run WHERE id=$1`, id).Scan(&runState, &generation); queryErr != nil {
				t.Fatal(queryErr)
			}
			if err != nil || !result.Cancelling || state != "pending" || gaps != 0 || runState != "cancelling" || generation != 2 || st.calls != 1 {
				t.Fatalf("stage=%s result=%+v item=%s gaps=%d run=%s generation=%d calls=%d err=%v", name, result, state, gaps, runState, generation, st.calls, err)
			}
			result, err = RunBatch(context.Background(), env, st, in, 1, cfg, func(...any) {})
			if err != nil || !result.Cancelling || st.calls != 1 {
				t.Fatalf("replay result=%+v calls=%d err=%v", result, st.calls, err)
			}
			batchExec(t, env.DB, `UPDATE run SET state='running', generation=3 WHERE id=$1`, id)
			in.Generation = 3
			st.process = func(context.Context, Env, Run, Item) (Output, error) { return Output{State: "done"}, nil }
			result, err = RunBatch(context.Background(), env, st, in, 1, cfg, func(...any) {})
			state, gaps = batchState(t, env.DB, id)
			if err != nil || result.Cancelling || result.Done != 1 || state != "done" || gaps != 0 || st.calls != 2 {
				t.Fatalf("resume result=%+v item=%s gaps=%d calls=%d err=%v", result, state, gaps, st.calls, err)
			}
		})
	}
}

func TestRunBatch_SSOParentCancellationAndReplay(t *testing.T) {
	env, id, st := batchSetup(t)
	batchExec(t, env.DB, `UPDATE run SET country='sg' WHERE id=$1`, id)
	ctx, cancel := context.WithCancel(context.Background())
	st.process = func(context.Context, Env, Run, Item) (Output, error) {
		cancel()
		return Output{}, admission.ErrWindowClosed
	}
	_, err := RunBatch(ctx, env, st, BatchInput{RunID: id, Generation: 2, Stage: "fetch"}, 1, BatchConfig{HeartbeatEvery: time.Second, MaxAttempts: 1}, func(...any) {})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("parent cancellation: %v", err)
	}
	batchExec(t, env.DB, `UPDATE run SET state='cancelling' WHERE id=$1`, id)
	result, err := batchRun(env, id, st, 1, func(...any) {})
	if err != nil || !result.Cancelling || st.calls != 1 {
		t.Fatalf("replay result=%+v calls=%d err=%v", result, st.calls, err)
	}
}

func TestRunBatch_SSOReservationFenceState(t *testing.T) {
	for _, tc := range []struct {
		name, state string
		generation  int
		cancelling  bool
		want        error
	}{
		{"running", "running", 2, false, ErrSuperseded},
		{"cancelling", "cancelling", 2, true, nil},
		{"cancelled", "cancelled", 2, true, nil},
		{"stale cancelling", "cancelling", 3, false, ErrSuperseded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, id, st := batchSetup(t)
			batchExec(t, env.DB, `UPDATE run SET country='sg' WHERE id=$1`, id)
			st.process = func(context.Context, Env, Run, Item) (Output, error) {
				batchExec(t, env.DB, `UPDATE run SET state=$2,generation=$3 WHERE id=$1`, id, tc.state, tc.generation)
				return Output{State: "done"}, ledger.ErrFence
			}
			result, err := batchRun(env, id, st, 1, func(...any) {})
			state, gaps := batchState(t, env.DB, id)
			if !errors.Is(err, tc.want) || result.Cancelling != tc.cancelling || state != "pending" || gaps != 0 || st.calls != 1 {
				t.Fatalf("result=%+v err=%v item=%s gaps=%d calls=%d", result, err, state, gaps, st.calls)
			}
		})
	}
}

func TestSSOBatchFence_DatabaseFailure(t *testing.T) {
	env, id, _ := batchSetup(t)
	env.DB.Close()
	err := ssoBatchFence(context.Background(), env.DB, BatchInput{RunID: id, Generation: 2, Stage: "fetch"})
	if err == nil || errors.Is(err, ErrSuperseded) {
		t.Fatalf("database failure: %v", err)
	}
	handled, cancelling, classifyErr := classifySSOError(context.Background(), env.DB, BatchInput{RunID: id, Generation: 2, Stage: "fetch"}, ledger.ErrFence)
	if !handled || cancelling || classifyErr == nil || errors.Is(classifyErr, ErrSuperseded) {
		t.Fatalf("classify handled=%v cancelling=%v err=%v", handled, cancelling, classifyErr)
	}
}

func TestSSOBatchFence_MissingRun(t *testing.T) {
	env, id, _ := batchSetup(t)
	if err := ssoBatchFence(context.Background(), env.DB, BatchInput{RunID: id + 1, Generation: 2, Stage: "fetch"}); !errors.Is(err, ErrSuperseded) {
		t.Fatalf("missing run: %v", err)
	}
}

func TestRunBatch_SSOInfrastructureErrors(t *testing.T) {
	for _, tc := range []struct {
		name, country string
		cause, want   error
		cancel, stale bool
		item          string
	}{
		{name: "cancelled denial", country: "sg", cause: sourcegate.ErrSourcePaused, want: sourcegate.ErrSourcePaused, cancel: true, item: "pending"},
		{name: "cancelled stale denial", country: "sg", cause: sourcegate.ErrSourcePaused, want: ErrSuperseded, cancel: true, stale: true, item: "pending"},
		{name: "fence", country: "sg", cause: ledger.ErrFence, want: ErrSuperseded, item: "pending"},
		{name: "budget", country: "sg", cause: ledger.ErrBudget, want: ledger.ErrBudget, item: "pending"},
		{name: "duplicate", country: "sg", cause: attempt.ErrDuplicate, want: attempt.ErrDuplicate, item: "pending"},
		{name: "vn unchanged", country: "vn", cause: ledger.ErrBudget, item: "failed"},
		{name: "vn cancelled unchanged", country: "vn", cause: ledger.ErrBudget, want: ledger.ErrBudget, cancel: true, item: "pending"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, id, st := batchSetup(t)
			batchExec(t, env.DB, `UPDATE run SET country=$2 WHERE id=$1`, id, tc.country)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			st.process = func(context.Context, Env, Run, Item) (Output, error) {
				if tc.stale {
					batchExec(t, env.DB, `UPDATE run SET generation=3 WHERE id=$1`, id)
				}
				if tc.cancel {
					cancel()
				}
				return Output{}, tc.cause
			}
			result, err := RunBatch(ctx, env, st, BatchInput{RunID: id, Generation: 2, Stage: "fetch"}, 1, BatchConfig{HeartbeatEvery: time.Second, MaxAttempts: 1}, func(...any) {})
			state, gaps := batchState(t, env.DB, id)
			if !errors.Is(err, tc.want) || result.Cancelling || state != tc.item || gaps != 0 {
				t.Fatalf("result=%+v err=%v item=%s gaps=%d", result, err, state, gaps)
			}
		})
	}
}

func TestRunBatch_SSOWindowClose(t *testing.T) {
	for _, tc := range []struct {
		name, country  string
		change         string
		cause          error
		wantCancelling bool
		wantErr        error
		wantItem       string
	}{
		{name: "close", country: "sg", cause: admission.ErrWindowClosed, wantCancelling: true, wantItem: "pending"},
		{name: "already cancelling", country: "sg", change: "cancelling", cause: admission.ErrWindowClosed, wantCancelling: true, wantItem: "pending"},
		{name: "close after body", country: "sg", change: "cancelling", wantCancelling: true, wantItem: "pending"},
		{name: "stale", country: "sg", change: "stale", cause: admission.ErrWindowClosed, wantErr: ErrSuperseded, wantItem: "pending"},
		{name: "other country", country: "vn", cause: admission.ErrWindowClosed, wantItem: "failed"},
		{name: "denial", country: "sg", cause: errors.Join(admission.ErrWindowClosed, sourcegate.ErrSourcePaused), wantErr: sourcegate.ErrSourcePaused, wantItem: "pending"},
		{name: "denial during cancellation", country: "sg", change: "cancelling", cause: sourcegate.ErrSourcePaused, wantErr: sourcegate.ErrSourcePaused, wantItem: "pending"},
		{name: "denial on stale generation", country: "sg", change: "stale", cause: sourcegate.ErrSourcePaused, wantErr: ErrSuperseded, wantItem: "pending"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, id, st := batchSetup(t)
			batchExec(t, env.DB, `UPDATE run SET country=$2 WHERE id=$1`, id, tc.country)
			st.process = func(ctx context.Context, env Env, _ Run, _ Item) (Output, error) {
				switch tc.change {
				case "cancelling":
					batchExec(t, env.DB, `UPDATE run SET state='cancelling' WHERE id=$1`, id)
				case "stale":
					batchExec(t, env.DB, `UPDATE run SET generation=3 WHERE id=$1`, id)
				}
				return Output{}, tc.cause
			}
			result, err := batchRun(env, id, st, 1, func(...any) {})
			state, gaps := batchState(t, env.DB, id)
			if !errors.Is(err, tc.wantErr) || result.Cancelling != tc.wantCancelling || state != tc.wantItem || gaps != 0 {
				t.Fatalf("result=%+v err=%v state=%s gaps=%d", result, err, state, gaps)
			}
		})
	}
}
