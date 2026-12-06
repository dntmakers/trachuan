//go:build integration

package migrations_test

import (
	"context"
	"database/sql"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"danny.vn/trachuan/apps/corpus/migrations"
	"danny.vn/trachuan/internal/testwait"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

func rollbackFixture(t *testing.T) (*sql.DB, *goose.Provider) {
	t.Helper()
	cfg, err := pgx.ParseConfig(testdb.NewEmpty(t))
	if err != nil {
		t.Fatal(err)
	}
	db := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { _ = db.Close() })
	p, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.UpTo(context.Background(), 19); err != nil {
		t.Fatal(err)
	}
	return db, p
}

func assertWideRollbackRefused(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	var mode string
	if err := db.QueryRowContext(ctx, `SELECT rel_storage_contract FROM run WHERE rel='20990101_1'`).Scan(&mode); err != nil || mode != "law-rel-storage/1" {
		t.Fatalf("wide row mode=%q error=%v", mode, err)
	}
	var version int
	var applied bool
	if err := db.QueryRowContext(ctx, `SELECT version_id, is_applied FROM goose_db_version ORDER BY id DESC LIMIT 1`).Scan(&version, &applied); err != nil || version != 19 || !applied {
		t.Fatalf("migration version=%d applied=%v error=%v", version, applied, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE run SET rel_storage_contract='legacy/1' WHERE rel='20990101_1'`); err == nil {
		t.Fatal("mode trigger missing")
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO run(country,rel,state,snapshot,rel_storage_contract) VALUES ('vn','20990229_1','failed','{}','law-rel-storage/1')`); err == nil {
		t.Fatal("wide constraint missing")
	}
}

func TestRelStorageMigration_ShortWideRollbackRefused(t *testing.T) {
	db, p := rollbackFixture(t)
	ctx := testwait.Context(t, context.Background())
	if _, err := db.ExecContext(ctx, `INSERT INTO run(country,rel,state,snapshot,rel_storage_contract) VALUES ('vn','20990101_1','failed','{}','law-rel-storage/1')`); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Down(ctx); err == nil {
		t.Fatal("downgrade accepted a short wide-mode row")
	}
	assertWideRollbackRefused(t, ctx, db)
}

func TestRelStorageMigration_ConcurrentWideInsertBlocksRollback(t *testing.T) {
	db, p := rollbackFixture(t)
	ctx, cancel := context.WithCancel(testwait.Context(t, context.Background()))
	t.Cleanup(cancel)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback() })
	var writerPID int
	if err = tx.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&writerPID); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO run(country,rel,state,snapshot,rel_storage_contract) VALUES ('vn','20990101_1','failed','{}','law-rel-storage/1')`); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, downErr := p.Down(ctx)
		done <- downErr
	}()
	for {
		var blocked bool
		err = db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_locks l WHERE l.relation='run'::regclass AND NOT l.granted AND $1 = ANY(pg_blocking_pids(l.pid)))`, writerPID).Scan(&blocked)
		if err != nil {
			t.Fatal(err)
		}
		if blocked {
			break
		}
		select {
		case err = <-done:
			t.Fatalf("downgrade returned before waiting for writer: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		default:
		}
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	select {
	case err = <-done:
		if err == nil {
			t.Fatal("downgrade accepted concurrently committed wide row")
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	assertWideRollbackRefused(t, ctx, db)
	if _, err = db.ExecContext(ctx, `DELETE FROM run WHERE rel='20990101_1'`); err != nil {
		t.Fatal(err)
	}
	if _, err = p.Down(ctx); err != nil {
		t.Fatalf("downgrade after removing fixture: %v", err)
	}
	if _, err = p.UpTo(ctx, 19); err != nil {
		t.Fatalf("upgrade after downgrade: %v", err)
	}
}
