//go:build integration

package extract

import (
	"context"
	"errors"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/membership"
)

type driftStage struct {
	*Stage
	before, between func()
	err             error
}

func (d *driftStage) Process(ctx context.Context, env stage.Env, run stage.Run, item stage.Item) (stage.Output, error) {
	d.before()
	authority, err := captureComponentAuthority(ctx, env, run, item)
	if err != nil {
		d.err = err
		return stage.Output{}, err
	}
	d.between()
	d.err = checkComponentCurrent(ctx, env, run, item, authority)
	return stage.Output{}, d.err
}

func TestComponentRunBatch_AuthorityDriftIsFencedFailure(t *testing.T) {
	for _, tc := range []string{"capture", "check"} {
		t.Run(tc, func(t *testing.T) {
			ctx := context.Background()
			f := newComponentFixture(t, openFixturePool(t), fixtureKey{ID: "1", Active: true})
			planned := f.plan()
			drift := &driftStage{Stage: f.s, before: func() {}, between: func() {}}
			if tc == "capture" {
				drift.before = func() {
					if _, err := f.db.Exec(ctx, `UPDATE run_item SET component_action='inactive' WHERE run_id=$1 AND stage='extract'`, f.run.ID); err != nil {
						t.Error(err)
					}
				}
			} else {
				drift.between = func() {
					seeds := []membership.Entry{{DocumentKey: "vn:vbpl:1", Source: "vbpl", SourceID: "1", Class: "primary", Disposition: "active"}}
					final := append(append([]membership.Entry{}, seeds...), membership.Entry{DocumentKey: "vn:vbpl:2", Source: "vbpl", SourceID: "2", Class: "primary", Disposition: "withdrawn"})
					setComponentTestAuthority(t, f.db, f.run.ID, &f.run.Snapshot, seeds, final)
				}
			}
			result, err := stage.RunBatch(ctx, f.env, drift, stage.BatchInput{RunID: f.run.ID, Stage: "extract", Batch: planned.Batches[0]}, 1, stage.BatchConfig{HeartbeatEvery: time.Hour, MaxAttempts: 1}, func(...any) {})
			if err != nil || result.Failed != 1 || result.Pending != 0 {
				t.Fatalf("batch=%+v err=%v", result, err)
			}
			var retry *stage.RetryableError
			if !errors.Is(drift.err, membership.ErrComponentChanged) || errors.Is(drift.err, stage.ErrSuperseded) || errors.As(drift.err, &retry) {
				t.Fatalf("drift classified as %v", drift.err)
			}
			var state string
			if err = f.db.QueryRow(ctx, `SELECT state FROM run_item WHERE run_id=$1 AND stage='extract'`, f.run.ID).Scan(&state); err != nil || state != "failed" {
				t.Fatalf("state=%s err=%v", state, err)
			}
		})
	}
}
