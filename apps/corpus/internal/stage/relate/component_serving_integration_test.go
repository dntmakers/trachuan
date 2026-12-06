//go:build integration

package relate

import (
	"context"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/stage/fetch"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
)

func TestComponentServingItem_UnsetActionIsInvalidForV2(t *testing.T) {
	ctx := context.Background()
	db, _ := testdb.OpenCounted(t)
	f := newConsumerFixture(t, db, 1, false)
	key := f.items[0].key
	if item, err := fetch.ComponentServingItem(ctx, f.env, f.run, key); err == nil {
		t.Fatalf("accepted an extract row with an unset action: %+v", item)
	}
	if _, err := db.Exec(ctx, `DELETE FROM run_item WHERE run_id=$1 AND stage='extract'`, f.run.ID); err != nil {
		t.Fatal(err)
	}
	item, err := fetch.ComponentServingItem(ctx, f.env, f.run, key)
	if err != nil || item.Action != "present" {
		t.Fatalf("no extract row must use the full read: %+v %v", item, err)
	}
}
