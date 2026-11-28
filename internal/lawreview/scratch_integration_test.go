//go:build integration

package lawreview

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/testwait"

	"github.com/jackc/pgx/v5/pgconn"

	"danny.vn/trachuan/internal/testpg"
	"github.com/jackc/pgx/v5"
)

type scratchCollisionProbe struct {
	*pgx.Conn
	winner *pgx.Conn
}

func (c *scratchCollisionProbe) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if strings.HasPrefix(sql, "CREATE DATABASE ") {
		if _, err := c.winner.Exec(ctx, sql, args...); err != nil {
			return pgconn.CommandTag{}, err
		}
		return pgconn.CommandTag{}, &pgconn.PgError{Code: "23505", Message: "injected concurrent create collision"}
	}
	return c.Conn.Exec(ctx, sql, args...)
}

func TestScratchRecovery_WaitsForOldBackend(t *testing.T) {
	ctx := context.Background()
	builder := testpg.NewBuilder(t)
	cfg, err := pgx.ParseConfig(builder.URL)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Database = "postgres"
	old, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = old.Close(ctx) }()
	observer, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = observer.Close(ctx) }()
	if _, err = old.Exec(ctx, `SELECT pg_advisory_lock(hashtextextended('lawreview-scratch-namespace',0))`); err != nil {
		t.Fatal(err)
	}
	locked := true
	name := "lawreview_late_" + builder.Role[len(builder.Role)-12:]
	recoveryConfig := cfg.Copy()
	recoveryConfig.RuntimeParams["application_name"] = name
	done := make(chan error, 1)
	finished := false
	go func() { done <- recoverScratch(recoveryConfig, name, 0) }()
	defer func() {
		if locked {
			_, _ = old.Exec(context.Background(), scratchUnlock)
		}
		if !finished {
			select {
			case recoveryErr := <-done:
				if recoveryErr != nil {
					t.Errorf("recovery failed during cleanup: %v", recoveryErr)
				}
			case <-testwait.Context(t, context.Background()).Done():
				t.Error("recovery goroutine did not finish")
			}
		}
	}()
	waitCtx, cancel := context.WithCancel(testwait.Context(t, ctx))
	defer cancel()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var waiting bool
		if err = observer.QueryRow(waitCtx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE application_name=$1 AND wait_event_type='Lock' AND wait_event='advisory')`, name).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		select {
		case result := <-done:
			finished = true
			t.Fatalf("recovery returned before old backend released lock: %v", result)
		case <-waitCtx.Done():
			t.Fatal("recovery did not wait on advisory lock")
		case <-ticker.C:
		}
	}
	cancel()
	_, err = old.Exec(ctx, `CREATE DATABASE `+pgx.Identifier{name}.Sanitize()+` WITH TEMPLATE `+pgx.Identifier{builder.Template}.Sanitize()+` ALLOW_CONNECTIONS false`)
	if err != nil {
		t.Fatal(err)
	}
	var oid uint32
	if err = old.QueryRow(ctx, `SELECT oid FROM pg_database WHERE datname=$1`, name).Scan(&oid); err != nil {
		t.Fatal(err)
	}
	defer func() {
		var exists bool
		if e := observer.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)`, name).Scan(&exists); e != nil {
			t.Error(e)
		} else if exists {
			if e = dropScratchByOID(ctx, observer, name, oid); e != nil {
				t.Error(e)
			}
		}
	}()
	if err = old.Close(ctx); err != nil {
		t.Fatal(err)
	}
	locked = false
	select {
	case result := <-done:
		finished = true
		if result != nil {
			t.Fatal(result)
		}
	case <-testwait.Context(t, context.Background()).Done():
		t.Fatal("recovery did not complete")
	}
	var exists bool
	if err = observer.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)`, name).Scan(&exists); err != nil || exists {
		t.Fatalf("late database remains: %v %v", exists, err)
	}
}

func TestScratch_ConcurrentUniqueViolationPreservesWinner(t *testing.T) {
	ctx := context.Background()
	builder := testpg.NewBuilder(t)
	cfg, err := pgx.ParseConfig(builder.URL)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Database = "postgres"
	admin, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close(ctx) }()
	winner, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = winner.Close(ctx) }()
	name := "lawreview_collision_" + builder.Role[len(builder.Role)-12:]
	probe := &scratchCollisionProbe{Conn: admin, winner: winner}
	_, createErr := createScratchWithRecovery(ctx, probe, cfg, builder.Template, name, "lawreview:test")
	if createErr == nil {
		t.Fatal("collision accepted")
	}
	var oid uint32
	if err = admin.QueryRow(ctx, `SELECT oid FROM pg_database WHERE datname=$1`, name).Scan(&oid); err != nil {
		t.Fatalf("winning database was removed: %v", err)
	}
	defer func() {
		if e := dropScratchByOID(ctx, admin, name, oid); e != nil {
			t.Error(e)
		}
	}()
}

type scratchLockProbe struct {
	*pgx.Conn
	observer *pgx.Conn
	held     bool
}

func (c *scratchLockProbe) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if strings.HasPrefix(sql, "COMMENT ON DATABASE ") {
		var acquired bool
		err := c.observer.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended('lawreview-scratch-namespace',0))`).Scan(&acquired)
		if err != nil {
			return pgconn.CommandTag{}, err
		}
		c.held = !acquired
		if acquired {
			_, err = c.observer.Exec(ctx, `SELECT pg_advisory_unlock(hashtextextended('lawreview-scratch-namespace',0))`)
			if err != nil {
				return pgconn.CommandTag{}, err
			}
		}
	}
	return c.Conn.Exec(ctx, sql, args...)
}

func TestScratch_NamespaceLockedThroughMark(t *testing.T) {
	ctx := context.Background()
	builder := testpg.NewBuilder(t)
	cfg, err := pgx.ParseConfig(builder.URL)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Database = "postgres"
	admin, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close(ctx) }()
	observer, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = observer.Close(ctx) }()
	probe := &scratchLockProbe{Conn: admin, observer: observer}
	name := "lawreview_lock_" + builder.Role[len(builder.Role)-12:]
	oid, err := createScratchWithRecovery(ctx, probe, cfg, builder.Template, name, "lawreview:test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if e := dropScratchByOID(ctx, admin, name, oid); e != nil {
			t.Error(e)
		}
	}()
	if !probe.held {
		t.Fatal("namespace lock was not held during marking")
	}
}

type injectedScratchConn struct {
	*pgx.Conn
	failOID, failMark bool
	created           bool
	oid               uint32
}

func (c *injectedScratchConn) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if c.failMark && strings.HasPrefix(sql, "COMMENT ON DATABASE ") {
		_ = c.Close(context.Background())
		return pgconn.CommandTag{}, errors.New("injected connection loss during mark")
	}
	tag, err := c.Conn.Exec(ctx, sql, args...)
	if err == nil && strings.HasPrefix(sql, "CREATE DATABASE ") {
		c.created = true
	}
	return tag, err
}

func (c *injectedScratchConn) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if c.created && strings.HasPrefix(sql, "SELECT oid FROM pg_catalog.pg_database") {
		if err := c.Conn.QueryRow(ctx, sql, args...).Scan(&c.oid); err != nil {
			return scratchErrorRow{err}
		}
		if c.failOID {
			return scratchErrorRow{context.DeadlineExceeded}
		}
		return scratchOIDRow{c.oid}
	}
	return c.Conn.QueryRow(ctx, sql, args...)
}

type scratchErrorRow struct{ err error }

func (r scratchErrorRow) Scan(...any) error { return r.err }

type scratchOIDRow struct{ oid uint32 }

func (r scratchOIDRow) Scan(dest ...any) error { *dest[0].(*uint32) = r.oid; return nil }

func TestScratch_RecoversAfterCreateOrMarkFailure(t *testing.T) {
	ctx := context.Background()
	builder := testpg.NewBuilder(t)
	cfg, err := pgx.ParseConfig(builder.URL)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Database = "postgres"
	for _, tc := range []struct {
		name              string
		failOID, failMark bool
	}{
		{"deadline-after-create", true, false},
		{"connection-lost-during-mark", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn, connectErr := pgx.ConnectConfig(ctx, cfg)
			if connectErr != nil {
				t.Fatal(connectErr)
			}
			defer func() { _ = conn.Close(ctx) }()
			name := "lawreview_r12_" + builder.Role[len(builder.Role)-12:] + "_" + strings.ReplaceAll(tc.name, "-", "_")
			injected := &injectedScratchConn{Conn: conn, failOID: tc.failOID, failMark: tc.failMark}
			t.Cleanup(func() {
				check, e := pgx.ConnectConfig(context.Background(), cfg)
				if e != nil {
					t.Errorf("connect cleanup: %v", e)
					return
				}
				defer func() { _ = check.Close(context.Background()) }()
				var exists bool
				if e = check.QueryRow(context.Background(), `SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)`, name).Scan(&exists); e != nil {
					t.Errorf("inspect cleanup: %v", e)
					return
				}
				if exists && injected.oid != 0 {
					if e = dropScratchByOID(context.Background(), check, name, injected.oid); e != nil {
						t.Errorf("remove scratch: %v", e)
					}
				}
			})
			_, createErr := createScratchWithRecovery(ctx, injected, cfg, builder.Template, name, "lawreview:test")
			if createErr == nil {
				t.Fatal("injected failure accepted")
			}
			check, connectErr := pgx.ConnectConfig(ctx, cfg)
			if connectErr != nil {
				t.Fatal(connectErr)
			}
			defer func() { _ = check.Close(ctx) }()
			var exists bool
			if e := check.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)`, name).Scan(&exists); e != nil {
				t.Fatal(e)
			}
			if exists {
				t.Fatal("failed scratch creation left a database")
			}
		})
	}
}

func TestScratch_RestrictedAndCreatedDespiteCancellation(t *testing.T) {
	ctx := context.Background()
	builder := testpg.NewBuilder(t)
	cfg, err := pgx.ParseConfig(builder.URL)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Database = "postgres"
	admin, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close(ctx) }()
	name := "lawreview_test_" + builder.Role[len(builder.Role)-12:]
	marker := "lawreview:test"
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	oid, err := createScratch(canceled, admin, builder.Template, name, marker)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanup, connectErr := pgx.ConnectConfig(context.Background(), cfg)
		if connectErr != nil {
			t.Error(connectErr)
			return
		}
		defer func() { _ = cleanup.Close(context.Background()) }()
		if callErr := dropScratchByOID(ctx, cleanup, name, oid); callErr != nil {
			t.Errorf("cleanup: %v", callErr)
		}
	}()
	var allowed, public bool
	if err = admin.QueryRow(ctx, `SELECT datallowconn,EXISTS(SELECT 1 FROM aclexplode(COALESCE(datacl,acldefault('d',datdba))) WHERE grantee=0) FROM pg_database WHERE oid=$1`, oid).Scan(&allowed, &public); err != nil {
		t.Fatal(err)
	}
	if !allowed || public {
		t.Fatalf("allowconn=%v public_connect=%v", allowed, public)
	}
	if _, err = createScratch(ctx, admin, builder.Template, name, marker); err == nil {
		t.Fatal("existing scratch name accepted")
	}
	var original uint32
	if err = admin.QueryRow(ctx, `SELECT oid FROM pg_database WHERE datname=$1`, name).Scan(&original); err != nil || original != oid {
		t.Fatalf("existing scratch database changed: oid=%d err=%v", original, err)
	}
	failedName := name + "b"
	if _, err = createScratch(ctx, admin, builder.Template, failedName, "\x00"); err == nil {
		t.Fatal("invalid marker accepted")
	}
	check, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = check.Close(ctx) }()
	var exists bool
	if err = check.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)`, failedName).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if exists {
		t.Fatal("unmarked database leaked")
	}
}
