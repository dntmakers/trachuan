//go:build integration

package extract

import (
	"context"
	"errors"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/stage/membership"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
)

func TestReadComponentItem_QuickPathBranches(t *testing.T) {
	for _, tc := range []struct {
		name     string
		key      string
		mutate   func(t *testing.T, f *componentFixture)
		changed  bool
		fallback bool
		fails    bool
	}{
		{"unchanged present", "vn:vbpl:1", func(*testing.T, *componentFixture) {}, false, false, false},
		{"digest changed with unchanged hashes", "vn:vbpl:1", func(t *testing.T, f *componentFixture) {
			if _, err := f.db.Exec(context.Background(), `UPDATE artifact SET sha256=$1 WHERE stage='fetch' AND item_key='vn:vbpl:1'`, strings.Repeat("d", 64)); err != nil {
				t.Fatal(err)
			}
		}, true, false, true},
		{"done fetch appears for absent item", "vn:vbpl:2", func(t *testing.T, f *componentFixture) {
			if _, err := f.db.Exec(context.Background(), `INSERT INTO run_item(run_id,stage,item_key,state,batch) VALUES ($1,'fetch','vn:vbpl:2','done',0)`, f.run.ID); err != nil {
				t.Fatal(err)
			}
		}, false, true, true},
		{"committed fetch read fails", "vn:vbpl:1", func(t *testing.T, f *componentFixture) {
			if _, err := f.db.Exec(context.Background(), `UPDATE artifact SET recipe_hash=$1 WHERE stage='fetch' AND item_key='vn:vbpl:1'`, strings.Repeat("c", 64)); err != nil {
				t.Fatal(err)
			}
		}, false, true, true},
		{"fetch row not done", "vn:vbpl:1", func(t *testing.T, f *componentFixture) {
			if _, err := f.db.Exec(context.Background(), `UPDATE run_item SET state='pending' WHERE run_id=$1 AND stage='fetch' AND item_key='vn:vbpl:1'`, f.run.ID); err != nil {
				t.Fatal(err)
			}
		}, false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			db, counter := testdb.OpenCounted(t)
			f := newComponentFixture(t, db, fixtureKey{ID: "1", Active: true}, fixtureKey{ID: "2", Absent: true, Register: true})
			f.plan()
			q := store.New(db)
			row, err := q.GetComponentPlannedIdentity(ctx, store.GetComponentPlannedIdentityParams{RunID: f.run.ID, ItemKey: tc.key})
			if err != nil {
				t.Fatal(err)
			}
			planned, err := membership.NewPlannedComponent(row.ComponentAction, row.ComponentScopeHash, row.ComponentFetchSha256)
			if err != nil {
				t.Fatal(err)
			}
			tc.mutate(t, f)
			counter.Reset()
			item, err := membership.ReadComponentItem(ctx, q, f.run.ID, f.run.Snapshot.SourceList, f.run.Snapshot.Stages, f.run.Snapshot.Recipes["fetch"], tc.key, planned)
			if tc.fails != (err != nil) {
				t.Fatalf("item=%+v err=%v", item, err)
			}
			if tc.changed && !errors.Is(err, membership.ErrComponentChanged) {
				t.Fatalf("not classified as changed: %v", err)
			}
			if inventory := counter.Count("ListComponentFetchInventory"); (inventory == 1) != tc.fallback || inventory > 1 {
				t.Fatalf("inventory reads=%d, fallback want %v", inventory, tc.fallback)
			}
		})
	}
}
