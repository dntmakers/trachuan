//go:build integration

package extract

import (
	"context"
	"errors"
	"sync"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/ocrstore"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/membership"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"danny.vn/trachuan/internal/testwait"
)

type blockingOCR struct{ entered, release chan struct{} }

func (b *blockingOCR) Lookup(ctx context.Context, _ []string, _ []string, _ string) (map[string]ocrstore.Entry, error) {
	select {
	case b.entered <- struct{}{}:
	default:
	}
	select {
	case <-b.release:
		return map[string]ocrstore.Entry{}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (*blockingOCR) ReadText(store.OcrText) ([]byte, error) { return nil, errors.New("unused") }

func TestComponentPlanStage_SelectionWorkRunsOutsideRunLock(t *testing.T) {
	for _, drift := range []bool{false, true} {
		name := "lock free"
		if drift {
			name = "authority changed"
		}
		t.Run(name, func(t *testing.T) {
			ctx := testwait.Context(t, context.Background())
			f := newComponentFixture(t, openFixturePool(t), fixtureKey{ID: "1", Active: true, PDF: true})
			blocker := &blockingOCR{entered: make(chan struct{}, 1), release: make(chan struct{})}
			f.s.ocr = blocker
			var once sync.Once
			release := func() { once.Do(func() { close(blocker.release) }) }
			t.Cleanup(release)
			done := make(chan error, 1)
			go func() {
				_, err := stage.PlanStage(ctx, f.env, f.s, stage.StageInput{RunID: f.run.ID, Stage: "extract"}, f.run.Snapshot.Recipes)
				done <- err
			}()
			select {
			case <-blocker.entered:
			case err := <-done:
				t.Fatalf("plan finished before selection: %v", err)
			case <-ctx.Done():
				t.Fatal("selection never started")
			}
			tx, err := f.db.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
			if _, err = tx.Exec(ctx, `SET LOCAL lock_timeout='1s'`); err != nil {
				t.Fatal(err)
			}
			var id int64
			if err = tx.QueryRow(ctx, `SELECT id FROM run WHERE id=$1 FOR NO KEY UPDATE NOWAIT`, f.run.ID).Scan(&id); err != nil {
				t.Fatalf("run row is locked while selections are computed: %v", err)
			}
			_ = tx.Rollback(ctx)
			var open int
			if err = f.db.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND pid<>pg_backend_pid() AND state LIKE 'idle in transaction%'`).Scan(&open); err != nil || open != 0 {
				t.Fatalf("transactions open during selection work: %d err=%v", open, err)
			}
			if drift {
				seeds := []membership.Entry{{DocumentKey: "vn:vbpl:1", Source: "vbpl", SourceID: "1", Class: "primary", Disposition: "active"}}
				final := append(append([]membership.Entry{}, seeds...), membership.Entry{DocumentKey: "vn:vbpl:2", Source: "vbpl", SourceID: "2", Class: "primary", Disposition: "withdrawn"})
				setComponentTestAuthority(t, f.db, f.run.ID, &f.run.Snapshot, seeds, final)
			}
			release()
			err = <-done
			var items, selections int
			if scanErr := f.db.QueryRow(ctx, `SELECT (SELECT count(*) FROM run_item WHERE run_id=$1 AND stage='extract'),(SELECT count(*) FROM run_ocr_selection WHERE run_id=$1)`, f.run.ID).Scan(&items, &selections); scanErr != nil {
				t.Fatal(scanErr)
			}
			if drift && (!errors.Is(err, errComponentPlanChanged) || items != 0 || selections != 0) {
				t.Fatalf("changed authority planned: err=%v items=%d selections=%d", err, items, selections)
			}
			if !drift && (err != nil || items != 1 || selections != 1) {
				t.Fatalf("plan err=%v items=%d selections=%d", err, items, selections)
			}
		})
	}
}
