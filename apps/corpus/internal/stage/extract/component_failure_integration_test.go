//go:build integration

package extract

import (
	"context"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/stage"
)

func TestComponentRunBatch_DecodeErrorIsTerminal(t *testing.T) {
	for _, tc := range []struct {
		name  string
		key   fixtureKey
		state string
		gaps  int
	}{
		{"inactive", fixtureKey{ID: "1", Detail: `{`, Register: true}, "failed", 0},
		{"present", fixtureKey{ID: "1", Detail: `{`, Active: true}, "gap", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			f := newComponentFixture(t, openFixturePool(t), tc.key)
			planned := f.plan()
			result, err := stage.RunBatch(ctx, f.env, f.s, stage.BatchInput{RunID: f.run.ID, Stage: "extract", Batch: planned.Batches[0]}, 1, stage.BatchConfig{HeartbeatEvery: time.Hour, MaxAttempts: 1}, func(...any) {})
			if err != nil || result.Pending != 0 || result.Done != 0 || result.Gap+result.Failed != 1 || (tc.state == "failed") != (result.Failed == 1) {
				t.Fatalf("batch=%+v err=%v", result, err)
			}
			var state string
			var gaps, wrong int
			if err = f.db.QueryRow(ctx, `SELECT state,(SELECT count(*) FROM gap WHERE run_id=$1 AND stage='extract'),(SELECT count(*) FROM gap WHERE run_id=$1 AND stage='extract' AND kind NOT IN ('invalid_source_data')) FROM run_item WHERE run_id=$1 AND stage='extract'`, f.run.ID).Scan(&state, &gaps, &wrong); err != nil {
				t.Fatal(err)
			}
			if state != tc.state || gaps != tc.gaps || wrong != 0 {
				t.Fatalf("state=%s gaps=%d wrong=%d", state, gaps, wrong)
			}
		})
	}
}

func TestComponentRunBatch_InactiveFailurePathsCommitPlainFailed(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, f *componentFixture)
	}{
		{"data error recommit", func(t *testing.T, f *componentFixture) {
			for _, statement := range []string{
				`CREATE FUNCTION reject_stale_gap() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.kind = 'appendix_registration_stale' THEN RAISE EXCEPTION 'synthetic data error' USING ERRCODE = '22001'; END IF; RETURN NEW; END $$`,
				`CREATE TRIGGER reject_stale_gap BEFORE INSERT ON gap FOR EACH ROW EXECUTE FUNCTION reject_stale_gap()`,
			} {
				if _, err := f.db.Exec(context.Background(), statement); err != nil {
					t.Fatal(err)
				}
			}
		}},
		{"authority capture decode error", func(t *testing.T, f *componentFixture) {
			if _, err := f.db.Exec(context.Background(), `UPDATE run_scope SET final_snapshot='\x7b',final_hash=$2 WHERE run_id=$1`, f.run.ID, strings.Repeat("e", 64)); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			f := newComponentFixture(t, openFixturePool(t), fixtureKey{ID: "1", Register: true})
			planned := f.plan()
			tc.setup(t, f)
			result, err := stage.RunBatch(ctx, f.env, f.s, stage.BatchInput{RunID: f.run.ID, Stage: "extract", Batch: planned.Batches[0]}, 1, stage.BatchConfig{HeartbeatEvery: time.Hour, MaxAttempts: 1}, func(...any) {})
			if err != nil || result.Failed != 1 || result.Gap != 0 || result.Pending != 0 {
				t.Fatalf("batch=%+v err=%v", result, err)
			}
			var state string
			var gaps int
			if err = f.db.QueryRow(ctx, `SELECT state,(SELECT count(*) FROM gap WHERE run_id=$1 AND stage='extract') FROM run_item WHERE run_id=$1 AND stage='extract'`, f.run.ID).Scan(&state, &gaps); err != nil || state != "failed" || gaps != 0 {
				t.Fatalf("state=%s gaps=%d err=%v", state, gaps, err)
			}
		})
	}
}
