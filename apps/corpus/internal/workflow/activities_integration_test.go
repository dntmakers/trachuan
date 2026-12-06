//go:build integration

package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.temporal.io/sdk/temporal"
)

type recordingCheckpoint struct{ calls int }

func (c *recordingCheckpoint) Take(context.Context, string, int, string) (string, error) {
	c.calls++
	return "", nil
}

func TestActivities_SupersededGenerationChangesNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	url := testdb.New(t)
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var id int64
	if err := pool.QueryRow(ctx, `INSERT INTO run (country,rel,state,generation,snapshot,next_stage) VALUES ('vn','20261109','running',2,'{}','fetch') RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	checkpoint := &recordingCheckpoint{}
	a := Activities{Env: stage.Env{DB: pool}, Checkpointer: checkpoint}
	in := stage.StageInput{RunID: id, Generation: 1, Stage: "fetch"}
	_, planErr := a.PlanStage(ctx, in)
	_, batchErr := a.RunBatch(ctx, stage.BatchInput{RunID: id, Generation: 1, Stage: "fetch"})
	_, closeErr := a.CloseStage(ctx, in)
	_, checkpointErr := a.Checkpoint(ctx, in)
	_, markErr := a.MarkRun(ctx, stage.MarkInput{RunID: id, Generation: 1, From: []string{"running"}, To: "failed"})
	for name, activityErr := range map[string]error{"plan": planErr, "batch": batchErr, "close": closeErr, "checkpoint": checkpointErr, "mark": markErr} {
		var appErr *temporal.ApplicationError
		if !errors.As(activityErr, &appErr) || appErr.Type() != "superseded" || !appErr.NonRetryable() {
			t.Errorf("%s: %v", name, activityErr)
		}
	}
	var state, next string
	var count int
	if err := pool.QueryRow(ctx, `SELECT state,next_stage,(SELECT count(*) FROM run_item WHERE run_id=$1) FROM run WHERE id=$1`, id).Scan(&state, &next, &count); err != nil {
		t.Fatal(err)
	}
	if state != "running" || next != "fetch" || count != 0 || checkpoint.calls != 0 {
		t.Fatalf("state=%s next=%s items=%d checkpoints=%d", state, next, count, checkpoint.calls)
	}
}

func TestActivities_OldEvalRecipeRemainsFrozen(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	const old = "bb4abebde528f52cedfe4e579174fbd5613f73e97f44313e3a3196d850d4b441"
	snapshot := stage.Snapshot{PreviousReport: &stage.PreviousReport{SHA256: stage.NoPreviousReport}, Recipes: map[string]string{"eval": old}}
	data, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	err = pool.QueryRow(ctx, `INSERT INTO run (country,rel,state,generation,snapshot,next_stage) VALUES ('vn','20990101','running',1,$1,'eval') RETURNING id`, data).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	a := Activities{Env: stage.Env{DB: pool}, Registry: Default(Deps{})}
	_, err = a.PlanStage(ctx, stage.StageInput{RunID: id, Generation: 1, Stage: "eval"})
	var appErr *temporal.ApplicationError
	if !errors.As(err, &appErr) || appErr.Type() != "recipe_mismatch" || !appErr.NonRetryable() {
		t.Fatalf("planning old recipe: %v", err)
	}
	var frozen string
	var count int
	err = pool.QueryRow(ctx, `SELECT snapshot->'Recipes'->>'eval', (SELECT count(*) FROM run_item WHERE run_id=$1) FROM run WHERE id=$1`, id).Scan(&frozen, &count)
	if err != nil {
		t.Fatal(err)
	}
	if frozen != old || count != 0 {
		t.Fatalf("frozen recipe=%q, planned items=%d", frozen, count)
	}
}

func TestActivities_PlanRefusesRunWithoutDecision(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var id int64
	if err = pool.QueryRow(ctx, `INSERT INTO run (country,rel,state,generation,snapshot,next_stage) VALUES ('vn','20990101','running',1,'{}','fetch') RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	a := Activities{Env: stage.Env{DB: pool}}
	_, err = a.PlanStage(ctx, stage.StageInput{RunID: id, Generation: 1, Stage: "fetch"})
	var appErr *temporal.ApplicationError
	if !errors.As(err, &appErr) || appErr.Type() != "no_previous_report_decision" || !appErr.NonRetryable() {
		t.Fatalf("err = %v", err)
	}
}
