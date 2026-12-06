//go:build integration

package eval

import (
	"context"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"danny.vn/trachuan/internal/testwait"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestGapCommitDoesNotBlockUnrelatedRun(t *testing.T) {
	ctx, cancel := context.WithCancel(testwait.Context(t, context.Background()))
	defer cancel()
	pool, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var a, b int64
	for i, id := range []*int64{&a, &b} {
		rel := []string{"20990101_1", "20990101_2"}[i]
		if err = pool.QueryRow(ctx, `INSERT INTO run(country,rel,state,generation,snapshot) VALUES ('vn',$1,'running',1,'{}') RETURNING id`, rel).Scan(id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = pool.Exec(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch,generation,attempt) VALUES ($1,'eval','eval','pending',0,1,1)`, a); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err = tx.Exec(ctx, `INSERT INTO gap(run_id,stage,item_key,kind,detail) VALUES ($1,'fetch','other','not_found','')`, b); err != nil {
		t.Fatal(err)
	}
	run := stage.Run{ID: a}
	c := stage.Commit{RunID: a, Stage: "eval", ItemKey: "eval", Generation: 1, Attempt: 1, State: "done", LockRunExclusive: true, RunRows: func(ctx context.Context, tx pgx.Tx) error {
		return verifyGapInventory(ctx, tx, run, "eval", []byte("[]"), nil)
	}}
	applied, err := stage.CommitItem(ctx, pool, c)
	if err != nil || !applied {
		t.Fatalf("unrelated run blocked commit: applied=%v err=%v", applied, err)
	}
}

func TestGapCommitsDifferentRunsInsertConcurrently(t *testing.T) {
	ctx, cancel := context.WithCancel(testwait.Context(t, context.Background()))
	defer cancel()
	pool, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	ready, release := make(chan struct{}, 2), make(chan struct{})
	type result struct {
		applied bool
		err     error
	}
	done := make(chan result, 2)
	for _, rel := range []string{"20990102_1", "20990102_2"} {
		var id int64
		if err = pool.QueryRow(ctx, `INSERT INTO run(country,rel,state,generation,snapshot) VALUES ('vn',$1,'running',1,'{}') RETURNING id`, rel).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if _, err = pool.Exec(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch,generation,attempt) VALUES ($1,'eval','eval','pending',0,1,1)`, id); err != nil {
			t.Fatal(err)
		}
		run := stage.Run{ID: id}
		gaps := []stage.Gap{{Kind: "eval_floor_failed", Detail: "exact:mrr"}}
		c := stage.Commit{RunID: id, Stage: "eval", ItemKey: "eval", Generation: 1, Attempt: 1, State: "done", LockRunExclusive: true, Gaps: gaps, RunRows: func(ctx context.Context, tx pgx.Tx) error {
			if err := verifyGapInventory(ctx, tx, run, "eval", []byte(`[["eval","eval","eval_floor_failed","exact:mrr"]]`), gaps); err != nil {
				return err
			}
			ready <- struct{}{}
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}}
		go func() { applied, e := stage.CommitItem(ctx, pool, c); done <- result{applied, e} }()
	}
	for range 2 {
		select {
		case <-ready:
		case r := <-done:
			t.Fatalf("commit ended before both snapshots: %+v", r)
		case <-ctx.Done():
			t.Fatal("commits did not reach both snapshots")
		}
	}
	close(release)
	for range 2 {
		r := <-done
		if r.err != nil || !r.applied {
			t.Fatalf("commit: %+v", r)
		}
	}
}

func TestGapCommitRejectsConcurrentSameRunMutation(t *testing.T) {
	ctx, cancel := context.WithCancel(testwait.Context(t, context.Background()))
	defer cancel()
	pool, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var id int64
	if err = pool.QueryRow(ctx, `INSERT INTO run(country,rel,state,generation,snapshot) VALUES ('vn','20990103_1','running',1,'{}') RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch,generation,attempt) VALUES ($1,'eval','eval','pending',0,1,1)`, id); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err = tx.Exec(ctx, `SELECT id FROM run WHERE id=$1 FOR SHARE`, id); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO gap(run_id,stage,item_key,kind,detail) VALUES ($1,'fetch','changed','not_found','')`, id); err != nil {
		t.Fatal(err)
	}
	c := stage.Commit{RunID: id, Stage: "eval", ItemKey: "eval", Generation: 1, Attempt: 1, State: "done", LockRunExclusive: true, RunRows: func(ctx context.Context, tx pgx.Tx) error {
		return verifyGapInventory(ctx, tx, stage.Run{ID: id}, "eval", []byte("[]"), nil)
	}}
	type result struct {
		applied bool
		err     error
	}
	done := make(chan result, 1)
	go func() { a, e := stage.CommitItem(ctx, pool, c); done <- result{a, e} }()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var blocked bool
		if err = pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock' AND query LIKE '%GetControlRunForUpdate%')`).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
		if blocked {
			break
		}
		select {
		case r := <-done:
			t.Fatalf("commit did not wait for mutation: %+v", r)
		case <-ctx.Done():
			t.Fatal("commit did not wait for run lock")
		case <-ticker.C:
		}
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	r := <-done
	if r.err == nil || r.applied {
		t.Fatalf("changed inventory accepted: %+v", r)
	}
	var state string
	if err = pool.QueryRow(ctx, `SELECT state FROM run_item WHERE run_id=$1`, id).Scan(&state); err != nil || state != "pending" {
		t.Fatalf("state=%s err=%v", state, err)
	}
}
