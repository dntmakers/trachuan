//go:build integration

package ocrcheck

import (
	"context"
	"testing"

	"danny.vn/trachuan/internal/testwait"
	"github.com/jackc/pgx/v5/pgxpool"
)

func waitWorkshopSessionGone(t *testing.T, ctx context.Context, pool *pgxpool.Pool, pid int32) {
	t.Helper()
	for {
		var alive bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_catalog.pg_stat_activity WHERE pid = $1)`, pid).Scan(&alive); err != nil {
			t.Fatal(err)
		}
		if !alive {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		default:
		}
	}
}

func workshopLockFree(t *testing.T, ctx context.Context, d *Database) {
	t.Helper()
	again, err := d.LockWorkshop(ctx)
	if err != nil {
		t.Fatalf("workshop lock still held: %v", err)
	}
	if err = again.Close(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestWorkshopLock_CloseReportsAFailedUnlockOnALiveSession(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	f := newReplayFixture(t, 1)
	lock, err := f.d.LockWorkshop(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = lock.conn.Exec(ctx, `BEGIN`); err != nil {
		t.Fatal(err)
	}
	if _, err = lock.conn.Exec(ctx, `SELECT 1 / 0`); err == nil || lock.conn.IsClosed() {
		t.Fatal("the statement error did not leave a live session")
	}
	pid := lock.pid
	if err = lock.Close(ctx); err == nil {
		t.Fatal("a failed unlock on a live session was reported as done")
	}
	if err = lock.Close(ctx); err != nil {
		t.Fatalf("second close: %v", err)
	}
	waitWorkshopSessionGone(t, ctx, f.pool, pid)
	workshopLockFree(t, ctx, f.d)
}

func TestWorkshopLock_CloseAfterTheSessionDiedIsQuiet(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	f := newReplayFixture(t, 1)
	lock, err := f.d.LockWorkshop(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.pool.Exec(ctx, `SELECT pg_terminate_backend($1)`, lock.pid); err != nil {
		t.Fatal(err)
	}
	waitWorkshopSessionGone(t, ctx, f.pool, lock.pid)
	if err = lock.Close(ctx); err != nil {
		t.Fatalf("close after the session died: %v", err)
	}
	workshopLockFree(t, ctx, f.d)
}

func TestWorkshopLock_CloseAfterADroppedSocketIsQuiet(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	f := newReplayFixture(t, 1)
	lock, err := f.d.LockWorkshop(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = lock.conn.PgConn().Conn().Close(); err != nil {
		t.Fatal(err)
	}
	waitWorkshopSessionGone(t, ctx, f.pool, lock.pid)
	if err = lock.Close(ctx); err != nil {
		t.Fatalf("close after the socket dropped: %v", err)
	}
	workshopLockFree(t, ctx, f.d)
}
