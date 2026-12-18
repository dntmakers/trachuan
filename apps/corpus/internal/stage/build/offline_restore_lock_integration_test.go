//go:build integration

package build

import (
	"context"
	"sync"
	"testing"
	"time"

	"danny.vn/trachuan/internal/testpg"
	"danny.vn/trachuan/internal/testwait"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func waitFor(ctx context.Context, t *testing.T, admin *pgx.Conn, done <-chan error, query string, args ...any) {
	t.Helper()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var found bool
		require.NoError(t, admin.QueryRow(ctx, query, args...).Scan(&found))
		if found {
			return
		}
		select {
		case err := <-done:
			t.Fatalf("operation returned before the condition: %v", err)
		case <-ctx.Done():
			t.Fatal("condition not reached")
		case <-ticker.C:
		}
	}
}

func waitForNameLock(ctx context.Context, t *testing.T, admin *pgx.Conn, done <-chan error, name string) {
	t.Helper()
	key := uint64(advisoryKey(name))
	waitFor(ctx, t, admin, done, `SELECT EXISTS(SELECT 1 FROM pg_catalog.pg_locks WHERE locktype='advisory' AND classid=$1 AND objid=$2 AND objsubid=1 AND NOT granted)`, uint32(key>>32), uint32(key))
}

func builderRole(t *testing.T, cfg Config) string {
	t.Helper()
	parsed, err := pgx.ParseConfig(cfg.BuilderURL)
	require.NoError(t, err)
	return parsed.User
}

func TestDropTemporaryDatabase_RechecksMarkerAfterSessionsEnd(t *testing.T) {
	admin, cfg, name := offlineFixture(t)
	ctx := testwait.Context(t, t.Context())
	require.NoError(t, writeMarker(ctx, admin, name, "expected"))
	target := admin.Config().Copy()
	target.Database = name
	session, err := pgx.ConnectConfig(ctx, target)
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() { done <- DropTemporaryDatabase(ctx, cfg, name, "expected") }()
	waitFor(ctx, t, admin, done, `SELECT EXISTS(SELECT 1 FROM pg_catalog.pg_stat_activity WHERE usename=$1 AND query LIKE '%pg_catalog.pg_stat_activity a WHERE a.datname%')`, builderRole(t, cfg))
	require.NoError(t, writeMarker(ctx, admin, name, "other"))
	require.NoError(t, session.Close(ctx))
	require.ErrorContains(t, <-done, "ownership mismatch")
	var exists bool
	require.NoError(t, admin.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)`, name).Scan(&exists))
	require.True(t, exists)
}

func TestDropTemporaryDatabase_KeepsExactMarker(t *testing.T) {
	admin, cfg, name := offlineFixture(t)
	ctx := t.Context()
	for _, marker := range []string{"expected ", "expectedx", "Expected"} {
		require.NoError(t, writeMarker(ctx, admin, name, marker))
		require.ErrorContains(t, DropTemporaryDatabase(ctx, cfg, name, "expected"), "ownership mismatch")
	}
	var exists bool
	require.NoError(t, admin.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)`, name).Scan(&exists))
	require.True(t, exists)
}

func TestDropTemporaryDatabase_HoldsNameLock(t *testing.T) {
	admin, cfg, name := offlineFixture(t)
	ctx := testwait.Context(t, t.Context())
	require.NoError(t, writeMarker(ctx, admin, name, "expected"))
	release := holdNameLock(t, admin, name)
	dropCtx, cancelDrop := context.WithCancel(ctx)
	done := make(chan error, 1)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		done <- DropTemporaryDatabase(dropCtx, cfg, name, "expected")
	}()
	t.Cleanup(func() {
		cancelDrop()
		<-finished
	})
	waitForNameLock(ctx, t, admin, done, name)
	var exists bool
	require.NoError(t, admin.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)`, name).Scan(&exists))
	require.True(t, exists)
	require.NoError(t, release())
	require.NoError(t, <-done)
	require.NoError(t, admin.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)`, name).Scan(&exists))
	require.False(t, exists)
}

func reservedTemporaryDatabase(t *testing.T, admin *pgx.Conn, cfg Config, cluster string) (string, string) {
	t.Helper()
	rel := testpg.Release(t)
	name, marker := "frameworks_"+rel, `{"run_key":"vn/`+rel+`"}`
	var exists bool
	require.NoError(t, admin.QueryRow(t.Context(), `SELECT EXISTS(SELECT 1 FROM pg_catalog.pg_database WHERE datname=$1)`, name).Scan(&exists))
	if exists {
		t.Fatal("reserved test database already exists")
	}
	teardown := testwait.Context(t, context.Background())
	t.Cleanup(func() {
		if err := DropTemporaryDatabase(teardown, cfg, name, marker, cluster); err != nil {
			t.Errorf("drop reserved test database: %v", err)
		}
	})
	return name, marker
}

func holdNameLock(t *testing.T, admin *pgx.Conn, name string) func() error {
	t.Helper()
	_, err := admin.Exec(t.Context(), `SELECT pg_catalog.pg_advisory_lock($1)`, advisoryKey(name))
	require.NoError(t, err)
	unlock := testwait.Context(t, context.Background())
	var once sync.Once
	var result error
	release := func() error {
		once.Do(func() {
			if admin.IsClosed() {
				return
			}
			_, result = admin.Exec(unlock, `SELECT pg_catalog.pg_advisory_unlock($1)`, advisoryKey(name))
		})
		return result
	}
	t.Cleanup(func() {
		if err := release(); err != nil {
			t.Errorf("release name lock: %v", err)
		}
	})
	return release
}

func TestCreateTemporaryDatabase_HoldsNameLock(t *testing.T) {
	admin, cfg, _ := offlineFixture(t)
	ctx := testwait.Context(t, t.Context())
	cluster, err := DatabaseClusterID(ctx, cfg)
	require.NoError(t, err)
	name, marker := reservedTemporaryDatabase(t, admin, cfg, cluster)
	createCtx, cancelCreate := context.WithCancel(ctx)
	done := make(chan error, 1)
	finished := make(chan struct{})
	started := false
	t.Cleanup(func() {
		cancelCreate()
		if started {
			<-finished
		}
	})
	release := holdNameLock(t, admin, name)
	started = true
	go func() {
		defer close(finished)
		_, createErr := CreateTemporaryDatabase(createCtx, cfg, name, marker, cluster, func(context.Context, *pgx.Conn) error { return nil })
		done <- createErr
	}()
	waitForNameLock(ctx, t, admin, done, name)
	var exists bool
	require.NoError(t, admin.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)`, name).Scan(&exists))
	require.False(t, exists)
	require.NoError(t, release())
	require.NoError(t, <-done)
	require.NoError(t, DropTemporaryDatabase(ctx, cfg, name, marker, cluster))
	require.NoError(t, admin.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)`, name).Scan(&exists))
	require.False(t, exists)
}

func TestReservedTemporaryDatabase_TeardownAfterEarlyExit(t *testing.T) {
	admin, cfg, _ := offlineFixture(t)
	cluster, err := DatabaseClusterID(testwait.Context(t, t.Context()), cfg)
	require.NoError(t, err)
	name, _ := reservedTemporaryDatabase(t, admin, cfg, cluster)
	holdNameLock(t, admin, name)
}
