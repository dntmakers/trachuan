//go:build integration

package fetch

import (
	"context"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/membership"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"github.com/jackc/pgx/v5/pgxpool"
)

func storePlannedIdentity(t *testing.T, db *pgxpool.Pool, runID int64, snapshot stage.Snapshot, key string) {
	t.Helper()
	ctx := context.Background()
	authority, err := membership.ReadComponentAuthority(ctx, store.New(db), runID, snapshot.SourceList, snapshot.Stages, snapshot.Recipes["fetch"])
	if err != nil {
		t.Fatal(err)
	}
	component, err := authority.Item(key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `UPDATE run_item SET component_action=$3,component_scope_hash=$4,component_fetch_sha256=NULLIF($5,'') WHERE run_id=$1 AND stage='extract' AND item_key=$2`, runID, key, component.Action, component.Scope, component.Input.Sha256); err != nil {
		t.Fatal(err)
	}
}
