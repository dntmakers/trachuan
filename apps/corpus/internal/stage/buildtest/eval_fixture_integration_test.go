//go:build integration

package buildtest

import (
	"bytes"
	"context"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/stage/eval"
	"danny.vn/trachuan/apps/corpus/internal/store"
)

func TestCommitEval_RecordsRealGapInventory(t *testing.T) {
	f := New(t, nil)
	ctx := context.Background()
	if _, err := f.Env.DB.Exec(ctx, `INSERT INTO gap(run_id,stage,item_key,kind,detail) VALUES($1,'fetch','vn:vbpl:synthetic','not_found','synthetic')`, f.Run.ID); err != nil {
		t.Fatal(err)
	}
	run, item, art := CommitEval(t, &f)
	if run.ID != f.Run.ID || item.Key != run.Country+"/"+run.Rel || item.InputHash != art.InputHash {
		t.Fatalf("invalid eval result: run=%+v item=%+v artifact=%+v", run, item, art)
	}
	inventory, err := eval.ReadVerifiedGapInventory(f.Env.Artifacts.Abs(art.Path), art.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := store.New(f.Env.DB).ListRunGapsByRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := eval.EncodeGapInventory(rows)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(inventory, expected) || !bytes.Contains(inventory, []byte(`"synthetic"`)) {
		t.Fatalf("inventory=%s expected=%s", inventory, expected)
	}
	var state string
	if err = f.Env.DB.QueryRow(ctx, `SELECT state FROM run_item WHERE run_id=$1 AND stage='eval' AND item_key=$2`, run.ID, item.Key).Scan(&state); err != nil || state != "done" {
		t.Fatalf("state=%s err=%v", state, err)
	}
}
