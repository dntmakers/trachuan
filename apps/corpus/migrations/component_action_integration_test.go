//go:build integration

package migrations_test

import (
	"context"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"danny.vn/trachuan/apps/corpus/migrations"
	"danny.vn/trachuan/internal/testwait"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

func TestComponentActionMigration_ConcurrentInsert(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	cfg, err := pgx.ParseConfig(testdb.NewEmpty(t))
	if err != nil {
		t.Fatal(err)
	}
	db := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { _ = db.Close() })
	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = provider.UpTo(ctx, 20); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err = db.QueryRowContext(ctx, `INSERT INTO run(country,rel,state,snapshot) VALUES ('vn','20990101','running','{}') RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback() })
	var pid int
	if err = tx.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch,component_action) VALUES ($1,'extract','vn:vbpl:1','pending',0,'inactive')`, id); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, downErr := provider.Down(ctx); done <- downErr }()
	for {
		var blocked bool
		if err = db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_locks l WHERE l.relation='run_item'::regclass AND NOT l.granted AND $1 = ANY(pg_blocking_pids(l.pid)))`, pid).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
		if blocked {
			break
		}
		select {
		case downErr := <-done:
			t.Fatalf("rollback returned before writer: %v", downErr)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		default:
		}
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	select {
	case downErr := <-done:
		if downErr == nil {
			t.Fatal("rollback lost concurrent action")
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	var action string
	if err = db.QueryRowContext(ctx, `SELECT component_action FROM run_item WHERE run_id=$1`, id).Scan(&action); err != nil || action != "inactive" {
		t.Fatalf("action=%s err=%v", action, err)
	}
}

func TestComponentActionMigration_Rollback(t *testing.T) {
	ctx := context.Background()
	cfg, err := pgx.ParseConfig(testdb.NewEmpty(t))
	if err != nil {
		t.Fatal(err)
	}
	db := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { _ = db.Close() })
	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = provider.UpTo(ctx, 20); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err = db.QueryRowContext(ctx, `INSERT INTO run(country,rel,state,snapshot) VALUES ('vn','20990101','running','{}') RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch,component_action) VALUES ($1,'extract','vn:vbpl:1','pending',0,'inactive')`, id); err != nil {
		t.Fatal(err)
	}
	if _, err = provider.Down(ctx); err == nil {
		t.Fatal("rollback erased planned action")
	}
	var action string
	if err = db.QueryRowContext(ctx, `SELECT component_action FROM run_item WHERE run_id=$1`, id).Scan(&action); err != nil || action != "inactive" {
		t.Fatalf("action=%s err=%v", action, err)
	}
	if _, err = db.ExecContext(ctx, `DELETE FROM run_item WHERE run_id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err = provider.Down(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = provider.UpTo(ctx, 20); err != nil {
		t.Fatal(err)
	}
}

func TestComponentBindingColumns_Constraints(t *testing.T) {
	ctx := context.Background()
	cfg, err := pgx.ParseConfig(testdb.NewEmpty(t))
	if err != nil {
		t.Fatal(err)
	}
	db := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { _ = db.Close() })
	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = provider.UpTo(ctx, 20); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err = db.QueryRowContext(ctx, `INSERT INTO run(country,rel,state,snapshot) VALUES ('vn','20990101','running','{}') RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	digest := strings.Repeat("a", 64)
	for _, tc := range []struct {
		name, action, scope, fetch string
		ok                         bool
	}{
		{"complete", "present", digest, digest, true},
		{"absent without fetch", "absent", digest, "", true},
		{"scope without action", "", digest, "", false},
		{"short scope", "present", "abc", digest, false},
		{"uppercase fetch", "present", digest, strings.Repeat("A", 64), false},
		{"fetch without scope", "present", "", digest, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nullable := func(v string) any {
				if v == "" {
					return nil
				}
				return v
			}
			_, execErr := db.ExecContext(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch,component_action,component_scope_hash,component_fetch_sha256) VALUES ($1,'extract',$2,'pending',0,$3,$4,$5)`, id, "vn:vbpl:"+strings.ReplaceAll(tc.name, " ", "_"), nullable(tc.action), nullable(tc.scope), nullable(tc.fetch))
			if tc.ok != (execErr == nil) {
				t.Fatalf("insert err=%v want ok=%v", execErr, tc.ok)
			}
		})
	}
	if _, err = provider.Down(ctx); err == nil {
		t.Fatal("rollback erased component bindings")
	}
}
