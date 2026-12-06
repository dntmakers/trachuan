//go:build integration

package extract

import (
	"context"
	"encoding/json"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/membership"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"github.com/jackc/pgx/v5/pgxpool"
)

func planComponentTestRun(t *testing.T, env stage.Env, s *Stage, run stage.Run) {
	t.Helper()
	result, err := stage.PlanStage(context.Background(), env, s, stage.StageInput{RunID: run.ID, Generation: run.Generation, Stage: "extract"}, run.Snapshot.Recipes)
	if err != nil || len(result.Batches) == 0 {
		t.Fatalf("plan stage=%+v err=%v", result, err)
	}
}

func setComponentTestAuthority(t *testing.T, db *pgxpool.Pool, runID int64, snapshot *stage.Snapshot, seeds, final []membership.Entry) {
	t.Helper()
	ctx := context.Background()
	q := store.New(db)
	snapshot.SourceList = []byte(`{"vbpl":{"selection_version":1}}`)
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `UPDATE run SET snapshot=$2 WHERE id=$1`, runID, encoded); err != nil {
		t.Fatal(err)
	}
	if err = membership.PublishPhase(ctx, q, runID, membership.Seeds, seeds); err != nil {
		t.Fatal(err)
	}
	scope, err := q.GetRunScope(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	if scope.FinalSnapshot != nil {
		if err = membership.ClearPhase(ctx, q, runID, membership.Final); err != nil {
			t.Fatal(err)
		}
	}
	if err = membership.PublishPhase(ctx, q, runID, membership.Final, final); err != nil {
		t.Fatal(err)
	}
	origin, err := membership.ReadPhase(ctx, q, runID, membership.Seeds)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := q.ListComponentFetchInventory(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	items := make([]membership.FetchCloseItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, membership.FetchCloseItem{Key: row.ItemKey, State: row.State, SHA256: row.Sha256})
	}
	hash, err := membership.FetchCloseInputHash(origin.Hash, items)
	if err != nil {
		t.Fatal(err)
	}
	count, err := q.SetFetchCloseInputHash(ctx, store.SetFetchCloseInputHashParams{RunID: runID, FetchCloseInputHash: &hash})
	if err != nil || count != 1 {
		t.Fatalf("fetch close=%d err=%v", count, err)
	}
}
