//go:build integration

package stage

import (
	"context"
	"testing"
	"time"

	"danny.vn/trachuan/internal/testwait"
	"github.com/jackc/pgx/v5"
)

func TestCommitItem_ExclusiveRunLockPrecedesItem(t *testing.T) {
	pool, id := setup(t)
	ctx, cancel := context.WithCancel(testwait.Context(t, context.Background()))
	defer cancel()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err = tx.Exec(ctx, `SELECT id FROM run WHERE id=$1 FOR SHARE`, id); err != nil {
		t.Fatal(err)
	}
	c := testCommit(id)
	c.LockRunExclusive = true
	done := make(chan error, 1)
	go func() { _, e := CommitItem(ctx, pool, c); done <- e }()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var blocked bool
		err = pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock' AND query LIKE '%GetControlRunForUpdate%')`).Scan(&blocked)
		if err != nil {
			t.Fatal(err)
		}
		if blocked {
			break
		}
		select {
		case e := <-done:
			t.Fatalf("commit did not wait for run: %v", e)
		case <-ctx.Done():
			t.Fatal("commit did not reach run lock")
		case <-ticker.C:
		}
	}
	probe, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = probe.Exec(ctx, `SELECT run_id FROM run_item WHERE run_id=$1 AND stage='fetch' AND item_key='item' FOR UPDATE NOWAIT`, id); err != nil {
		_ = probe.Rollback(ctx)
		t.Fatalf("item locked before run: %v", err)
	}
	if err = probe.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
}

func TestCommitItem_CompetingExclusiveCommitsSerialize(t *testing.T) {
	pool, id := setup(t)
	ctx, cancel := context.WithCancel(testwait.Context(t, context.Background()))
	defer cancel()
	entered, release := make(chan struct{}), make(chan struct{})
	c := testCommit(id)
	c.LockRunExclusive = true
	c.Gaps = []Gap{{Kind: "not_found", Detail: "synthetic"}}
	c.RunRows = func(ctx context.Context, _ pgx.Tx) error {
		close(entered)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	type result struct {
		applied bool
		err     error
	}
	first, second := make(chan result, 1), make(chan result, 1)
	go func() { applied, err := CommitItem(ctx, pool, c); first <- result{applied, err} }()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("first commit did not enter")
	}
	go func() { applied, err := CommitItem(ctx, pool, c); second <- result{applied, err} }()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var blocked bool
		err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock' AND query LIKE '%GetControlRunForUpdate%')`).Scan(&blocked)
		if err != nil {
			t.Fatal(err)
		}
		if blocked {
			break
		}
		select {
		case r := <-second:
			t.Fatalf("second commit did not wait: %+v", r)
		case <-ctx.Done():
			t.Fatal("second commit did not reach run lock")
		case <-ticker.C:
		}
	}
	close(release)
	a, b := <-first, <-second
	if a.err != nil || !a.applied || b.err != nil || b.applied {
		t.Fatalf("results: %+v %+v", a, b)
	}
}
