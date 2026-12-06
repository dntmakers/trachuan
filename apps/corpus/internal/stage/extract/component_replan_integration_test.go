//go:build integration

package extract

import (
	"context"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/membership"
)

func TestComponentPlanStage_ReplanRejectsChangedBinding(t *testing.T) {
	for _, change := range []string{"scope", "fetch digest"} {
		t.Run(change, func(t *testing.T) {
			ctx := context.Background()
			f := newComponentFixture(t, openFixturePool(t), fixtureKey{ID: "1", Active: true})
			f.plan()
			var scope, fetch string
			read := func() {
				if err := f.db.QueryRow(ctx, `SELECT component_scope_hash,component_fetch_sha256 FROM run_item WHERE run_id=$1 AND stage='extract'`, f.run.ID).Scan(&scope, &fetch); err != nil {
					t.Fatal(err)
				}
			}
			read()
			before := scope + fetch
			if change == "scope" {
				seeds := []membership.Entry{{DocumentKey: "vn:vbpl:1", Source: "vbpl", SourceID: "1", Class: "primary", Disposition: "active"}}
				final := append(append([]membership.Entry{}, seeds...), membership.Entry{DocumentKey: "vn:vbpl:2", Source: "vbpl", SourceID: "2", Class: "primary", Disposition: "withdrawn"})
				setComponentTestAuthority(t, f.db, f.run.ID, &f.run.Snapshot, seeds, final)
			} else if _, err := f.db.Exec(ctx, `UPDATE run_item SET component_fetch_sha256=$2 WHERE run_id=$1 AND stage='extract'`, f.run.ID, strings.Repeat("c", 64)); err != nil {
				t.Fatal(err)
			}
			if _, err := stage.PlanStage(ctx, f.env, f.s, stage.StageInput{RunID: f.run.ID, Stage: "extract"}, f.run.Snapshot.Recipes); err == nil {
				t.Fatal("replan accepted a changed stored binding")
			}
			read()
			if change == "scope" && scope+fetch != before {
				t.Fatal("replan rewrote the stored binding")
			}
		})
	}
}
