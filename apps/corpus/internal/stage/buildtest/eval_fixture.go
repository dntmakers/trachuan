//go:build integration

package buildtest

import (
	"context"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/eval"
)

func CommitEval(t *testing.T, f *Fixture) (stage.Run, stage.Item, artifact.Result) {
	t.Helper()
	ctx := context.Background()
	run := f.Run
	s := eval.New(f.EvalConfig)
	items, err := s.Plan(ctx, f.Env, run)
	if err != nil || len(items) != 1 {
		t.Fatalf("plan eval: items=%v err=%v", items, err)
	}
	item := items[0]
	if _, err = f.Env.DB.Exec(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch,generation,attempt,input_hash) VALUES($1,'eval',$2,'pending',0,$3,1,$4)`, run.ID, item.Key, run.Generation, item.InputHash); err != nil {
		t.Fatalf("insert eval item: %v", err)
	}
	output, err := s.Process(ctx, f.Env, run, item)
	if err != nil || output.Artifact == nil {
		t.Fatalf("process eval: err=%v", err)
	}
	rows, err := s.Rows(ctx, f.Env, *output.Artifact)
	if err != nil {
		t.Fatalf("eval rows: %v", err)
	}
	resolved, err := s.Resolve(ctx, f.Env, run, item, *output.Artifact)
	if err != nil {
		t.Fatalf("resolve eval: %v", err)
	}
	gaps := append(output.Gaps, resolved.Gaps...)
	applied, err := stage.CommitItem(ctx, f.Env.DB, stage.Commit{RunID: run.ID, Stage: "eval", ItemKey: item.Key, Generation: run.Generation, Attempt: 1, RecipeHash: s.Recipe(run.Snapshot), Artifact: output.Artifact, ArtifactRows: rows, RunRows: resolved.RunRows, LockRunExclusive: resolved.LockRunExclusive, Gaps: gaps, State: output.State, Message: output.Message})
	if err != nil || !applied {
		t.Fatalf("commit eval: applied=%v err=%v", applied, err)
	}
	return run, item, *output.Artifact
}
