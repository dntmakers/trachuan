//go:build integration

package migrations_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"danny.vn/trachuan/apps/corpus/migrations"
	"danny.vn/trachuan/internal/testwait"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

func replayMigrationFixture(t *testing.T, ctx context.Context) (*sql.DB, *goose.Provider) {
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
	if _, err = p.UpTo(ctx, 21); err != nil {
		t.Fatal(err)
	}
	return db, p
}

func replayTablesExist(t *testing.T, ctx context.Context, db *sql.DB) bool {
	t.Helper()
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM pg_class WHERE relname IN ('ocr_check_batch_replay', 'ocr_check_batch_call')`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n == 2
}

func TestOCRBatchReplayMigration_RollbackKeepsAttempts(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	db, p := replayMigrationFixture(t, ctx)
	if _, err := db.ExecContext(ctx, `INSERT INTO ocr_text (pdf_sha256, engine_id, text_sha256, bytes, origin) VALUES (repeat('a', 64), 'vision-ocr/builtin-latest', repeat('b', 64), 1, 'vision')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO ocr_check_attempt (ocr_text_id, checker_id, mode, submission_id, batch_id, state) SELECT id, 'checker', 'batch', repeat('c', 32), 'batch_synthetic', 'submitted' FROM ocr_text`); err != nil {
		t.Fatal(err)
	}
	if !replayTablesExist(t, ctx, db) {
		t.Fatal("replay tables missing after upgrade")
	}
	if _, err := p.Down(ctx); err != nil {
		t.Fatal(err)
	}
	if replayTablesExist(t, ctx, db) {
		t.Fatal("replay tables remain after rollback")
	}
	if _, err := db.ExecContext(ctx, `UPDATE ocr_check_attempt SET checker_id = 'other'`); err != nil {
		t.Fatalf("rollback left attempt guards: %v", err)
	}
	if _, err := p.UpTo(ctx, 21); err != nil {
		t.Fatalf("upgrade after rollback: %v", err)
	}
}

func TestOCRBatchReplayMigration_RecordsRefuseRollback(t *testing.T) {
	for name, statement := range map[string]string{
		"replay": `INSERT INTO ocr_text (pdf_sha256, engine_id, text_sha256, bytes, origin) VALUES (repeat('a', 64), 'vision-ocr/builtin-latest', repeat('b', 64), 1, 'vision');
INSERT INTO ocr_check_attempt (ocr_text_id, checker_id, mode, submission_id, state) SELECT id, 'checker', 'batch', repeat('c', 32), 'preparing' FROM ocr_text;
INSERT INTO ocr_check_batch_replay (submission_id, attempt_ids, account_fingerprint) SELECT repeat('c', 32), array_agg(id), repeat('e', 32) FROM ocr_check_attempt`,
		"call": `INSERT INTO ocr_text (pdf_sha256, engine_id, text_sha256, bytes, origin) VALUES (repeat('a', 64), 'vision-ocr/builtin-latest', repeat('b', 64), 1, 'vision');
INSERT INTO ocr_check_attempt (ocr_text_id, checker_id, mode, submission_id, state) SELECT id, 'checker', 'batch', repeat('c', 32), 'preparing' FROM ocr_text;
INSERT INTO ocr_check_batch_replay (submission_id, attempt_ids, account_fingerprint) SELECT repeat('c', 32), array_agg(id), repeat('e', 32) FROM ocr_check_attempt;
INSERT INTO ocr_check_batch_call (capture_id, submission_id, operation) VALUES (repeat('d', 32), repeat('c', 32), 'create')`,
	} {
		t.Run(name, func(t *testing.T) {
			ctx := testwait.Context(t, context.Background())
			db, p := replayMigrationFixture(t, ctx)
			if _, err := db.ExecContext(ctx, statement); err != nil {
				t.Fatal(err)
			}
			if _, err := p.Down(ctx); err == nil || !strings.Contains(err.Error(), "records prevent rollback") {
				t.Fatalf("rollback with replay records: %v", err)
			}
			if !replayTablesExist(t, ctx, db) {
				t.Fatal("refused rollback dropped replay tables")
			}
		})
	}
}
