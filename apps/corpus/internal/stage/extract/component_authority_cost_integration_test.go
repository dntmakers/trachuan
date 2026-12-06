//go:build integration

package extract

import (
	"context"
	"fmt"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
)

func TestComponentRunBatch_AuthorityCostPerItemIsConstant(t *testing.T) {
	totals := map[int]int{}
	for _, n := range []int{2, 4, 6} {
		t.Run(fmt.Sprintf("items_%d", n), func(t *testing.T) {
			keys := make([]fixtureKey, n)
			for i := range keys {
				keys[i] = fixtureKey{ID: fmt.Sprint(i + 1), Active: true}
			}
			db, counter := testdb.OpenCounted(t)
			f := newComponentFixture(t, db, keys...)
			planned := f.plan()
			counter.Reset()
			result, err := stage.RunBatch(context.Background(), f.env, f.s, stage.BatchInput{RunID: f.run.ID, Stage: "extract", Batch: planned.Batches[0]}, 1, stage.BatchConfig{HeartbeatEvery: time.Hour, MaxAttempts: 1}, func(...any) {})
			if err != nil || result.Done != n {
				t.Fatalf("batch=%+v err=%v", result, err)
			}
			if reads := counter.Count("ListComponentFetchInventory"); reads != 0 {
				t.Fatalf("inventory reads during batch=%d", reads)
			}
			if reads := counter.Count("final_snapshot"); reads != 0 {
				t.Fatalf("membership snapshot reads during batch=%d", reads)
			}
			totals[n] = counter.Total()
		})
	}
	if totals[4]-totals[2] != totals[6]-totals[4] || totals[4] <= totals[2] {
		t.Fatalf("queries are not linear in run size: %v", totals)
	}
}
