//go:build integration

package eval

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/testwait"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/detector"
	"danny.vn/trachuan/apps/corpus/internal/evaluation"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"danny.vn/trachuan/internal/retrieval"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestGapInventoryPlanProcessAndCommit(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var id int64
	if err = pool.QueryRow(ctx, `INSERT INTO run(country,rel,state,generation,snapshot) VALUES ('vn','20990101_1','running',1,'{}') RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch,generation,attempt) VALUES ($1,'eval','vn/20990101_1','pending',0,1,1)`, id); err != nil {
		t.Fatal(err)
	}
	policy := &stage.GapPolicy{RegistrySHA256: detector.MigrationRegistryHash(), Migrations: []stage.GapMigration{{Name: "knowledge-stale/1", Kind: "knowledge_stale", Mode: "observe"}}}
	run := stage.Run{ID: id, Country: "vn", Rel: "20990101_1", Generation: 1, Snapshot: stage.Snapshot{GapPolicy: policy, PreviousReport: &stage.PreviousReport{SHA256: stage.NoPreviousReport}}}
	env := stage.Env{DB: pool, Artifacts: artifact.Store{Root: realTempDir(t)}}
	s := New(Config{})
	buildArt := artifact.Result{SHA256: strings.Repeat("d", 64)}
	s.lookup = func(context.Context, stage.Env, stage.Run) (artifact.Result, error) { return buildArt, nil }
	s.ensure = func(context.Context, stage.Env, stage.Run) (build.Database, artifact.Result, error) {
		return build.Database{}, buildArt, nil
	}
	mutate := true
	s.evaluate = func(ctx context.Context, _ stage.Env, _ stage.Run, _ build.Database, _ artifact.Result, _ evaluation.Options) (evaluation.Report, evaluation.Cache, error) {
		if mutate {
			if _, insertErr := pool.Exec(ctx, `INSERT INTO gap(run_id,stage,item_key,kind,detail) VALUES ($1,'fetch','vn:1','not_found','')`, id); insertErr != nil {
				return evaluation.Report{}, evaluation.Cache{}, insertErr
			}
		}
		return evaluation.Report{Version: 1, Recipes: testRecipeDigests(), Status: "complete", Country: "vn", Rel: run.Rel, EvaluationDate: retrieval.Date{Year: 2099, Month: 1, Day: 1}, Floors: []evaluation.Floor{{Metric: evaluation.Metric{Mode: "exact", Name: "mrr"}, Status: "fail"}}}, evaluation.Cache{}, nil
	}
	items, err := s.Plan(ctx, env, run)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Process(ctx, env, run, items[0]); err == nil {
		t.Fatal("changed upstream inventory accepted")
	}
	if _, err = pool.Exec(ctx, `DELETE FROM gap WHERE run_id=$1`, id); err != nil {
		t.Fatal(err)
	}
	mutate = false
	out, err := s.Process(ctx, env, run, items[0])
	if err != nil {
		t.Fatal(err)
	}
	data, err := ReadVerifiedGapInventory(env.Artifacts.Abs(out.Artifact.Path), out.Artifact.SHA256)
	if err != nil || string(data) != `[["eval","vn/20990101_1","eval_floor_failed","exact:mrr"]]` {
		t.Fatalf("inventory %s, error %v", data, err)
	}
	run.Snapshot.Recipes = map[string]string{"eval": s.Recipe(run.Snapshot)}
	snapshot, err := json.Marshal(run.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE run SET snapshot=$2 WHERE id=$1`, id, snapshot); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE run_item SET input_hash=$2 WHERE run_id=$1`, id, items[0].InputHash); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(testwait.Context(t, ctx))
	defer cancel()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err = tx.Exec(ctx, `SELECT id FROM run WHERE id=$1 FOR SHARE`, id); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, batchErr := stage.RunBatch(ctx, env, s, stage.BatchInput{RunID: id, Generation: 1, Stage: "eval"}, 1, stage.BatchConfig{HeartbeatEvery: time.Second, MaxAttempts: 1}, func(...any) {})
		done <- batchErr
	}()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var blocked bool
		if err = pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock' AND query LIKE '%GetControlRunForUpdate%')`).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
		if blocked {
			break
		}
		select {
		case batchErr := <-done:
			t.Fatalf("batch did not wait for run lock: %v", batchErr)
		case <-ctx.Done():
			t.Fatal("batch did not reach run lock")
		case <-ticker.C:
		}
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
}

func TestGapInventoryResolveAndCommit(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var id int64
	if err = pool.QueryRow(ctx, `INSERT INTO run(country,rel,state,generation,snapshot) VALUES ('vn','20990101_1','running',1,'{}') RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch,generation,attempt) VALUES ($1,'eval','vn/20990101_1','pending',0,1,1)`, id); err != nil {
		t.Fatal(err)
	}
	policy := &stage.GapPolicy{RegistrySHA256: detector.MigrationRegistryHash(), Migrations: []stage.GapMigration{{Name: "knowledge-stale/1", Kind: "knowledge_stale", Mode: "observe"}}}
	run := stage.Run{ID: id, Country: "vn", Rel: "20990101_1", Generation: 1, Snapshot: stage.Snapshot{GapPolicy: policy, PreviousReport: &stage.PreviousReport{SHA256: stage.NoPreviousReport}}}
	artifacts := artifact.Store{Root: realTempDir(t)}
	s := New(Config{})
	build := artifact.Result{SHA256: strings.Repeat("d", 64)}
	s.lookup = func(context.Context, stage.Env, stage.Run) (artifact.Result, error) { return build, nil }
	base, err := s.inputHash(build, run)
	if err != nil {
		t.Fatal(err)
	}
	hash := stage.RecipeHash("eval-gap-input", "1", base, inventoryHash([]byte("[]")))
	report, err := json.Marshal(evaluation.Report{Version: 1, Recipes: testRecipeDigests(), Status: "complete", Country: "vn", Rel: run.Rel, EvaluationDate: retrieval.Date{Year: 2099, Month: 1, Day: 1}})
	if err != nil {
		t.Fatal(err)
	}
	publish := func(recipe string, inventory bool) artifact.Result {
		t.Helper()
		result, publishErr := artifacts.Publish(ctx, "eval", hash, recipe, func(dir string) error {
			if writeErr := os.WriteFile(filepath.Join(dir, "report.json"), report, 0600); writeErr != nil {
				return writeErr
			}
			if inventory {
				return os.WriteFile(filepath.Join(dir, gapInventoryFile), []byte("[]"), 0600)
			}
			return nil
		})
		if publishErr != nil {
			t.Fatal(publishErr)
		}
		return result
	}
	item := stage.Item{Key: "vn/20990101_1", InputHash: hash}
	env := stage.Env{DB: pool, Artifacts: artifacts}
	if _, err = s.Resolve(ctx, env, run, item, publish(strings.Repeat("b", 64), false)); err == nil || !strings.Contains(err.Error(), "read gap inventory") {
		t.Fatalf("missing inventory error: %v", err)
	}
	art := publish(strings.Repeat("c", 64), true)
	resolved, err := s.Resolve(ctx, env, run, item, art)
	if err != nil {
		t.Fatal(err)
	}
	inventoryPath := filepath.Join(artifacts.Abs(art.Path), gapInventoryFile)
	if err = os.Remove(inventoryPath); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink("report.json", inventoryPath); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Resolve(ctx, env, run, item, art); err == nil {
		t.Fatal("symlink inventory accepted")
	}
	if err = os.Remove(inventoryPath); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(inventoryPath, []byte("[]"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO gap(run_id,stage,item_key,kind,detail) VALUES ($1,'fetch','vn:1','not_found','')`, id); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Resolve(ctx, env, run, item, art); err == nil {
		t.Fatal("changed inventory accepted by Resolve")
	}
	commit := stage.Commit{RunID: id, Stage: "eval", ItemKey: item.Key, Generation: 1, Attempt: 1, RecipeHash: strings.Repeat("c", 64), Artifact: &art, RunRows: resolved.RunRows, LockRunExclusive: resolved.LockRunExclusive, Gaps: resolved.Gaps, State: "done"}
	if applied, commitErr := stage.CommitItem(ctx, pool, commit); commitErr == nil || applied {
		t.Fatalf("changed inventory committed: %v %v", applied, commitErr)
	}
}
