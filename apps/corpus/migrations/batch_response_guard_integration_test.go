//go:build integration

package migrations_test

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"danny.vn/trachuan/apps/corpus/migrations"
	"danny.vn/trachuan/internal/testwait"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

const (
	guardSubmissionA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	guardSubmissionB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	guardSubmissionC = "cccccccccccccccccccccccccccccccc"
	guardCall        = "dddddddddddddddddddddddddddddddd"
	guardClassify    = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
	gateInsert       = `INSERT INTO batch_response_contract (format_version, reader_baseline_sequence, enabling_release_sequence, enabling_commit, enabling_authorization_sha256, recorded_at) VALUES (2, 100, 102, repeat('a', 40), repeat('b', 64), now())`
)

func guardFixture(t *testing.T, ctx context.Context) (*sql.DB, *goose.Provider) {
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
	if _, err = p.UpTo(ctx, 22); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO ocr_text (pdf_sha256, engine_id, text_sha256, bytes, origin) SELECT lpad(to_hex(n), 64, '0'), 'vision-ocr/builtin-latest', repeat('b', 64), 1, 'vision' FROM generate_series(1, 4) n`,
		`INSERT INTO ocr_check_attempt (ocr_text_id, checker_id, mode, submission_id, state) SELECT id, 'checker', 'batch', CASE WHEN id = (SELECT min(id) FROM ocr_text) THEN '` + guardSubmissionA + `' WHEN id = (SELECT max(id) FROM ocr_text) THEN '` + guardSubmissionC + `' ELSE '` + guardSubmissionB + `' END, 'preparing' FROM ocr_text`,
		`INSERT INTO ocr_check_batch_replay (submission_id, attempt_ids, account_fingerprint) SELECT submission_id, array_agg(id ORDER BY id), repeat('f', 32) FROM ocr_check_attempt WHERE submission_id IN ('` + guardSubmissionA + `', '` + guardSubmissionC + `') GROUP BY submission_id`,
		`INSERT INTO ocr_check_batch_call (capture_id, submission_id, operation) VALUES ('` + guardCall + `', '` + guardSubmissionA + `', 'create')`,
		`INSERT INTO run (country, rel, state, snapshot) VALUES ('vn', '20990101_1', 'failed', '{}')`,
		`INSERT INTO submission (id, run_id, stage, provider, screen_hash, recipe, families, item_list, item_list_hash, state, created_at, budget, budget_micro_usd, reserved_micro_usd) SELECT id, (SELECT id FROM run), 'classify', 'anthropic', repeat(left(id, 1), 64), '{}', '{}', '[]', repeat('c', 64), 'failed', now(), 'pilot', 15000000, 0 FROM (VALUES ('` + guardClassify + `'), ('` + guardSubmissionA + `')) v(id)`,
		`INSERT INTO classification_attempt (submission_id, item_index, request_key, outcome, price_version) VALUES ('` + guardClassify + `', 0, repeat('d', 64), 'failed', 'v1')`,
	} {
		if _, err = db.ExecContext(ctx, statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	return db, p
}

type guardedStatement struct {
	table, kind, sql, journal string
}

func guardedStatements() []guardedStatement {
	return []guardedStatement{
		{"ocr_check_attempt", "insert", `INSERT INTO ocr_check_attempt (ocr_text_id, checker_id, mode, submission_id, state) SELECT min(id), 'other', 'direct', repeat('9', 32), 'failed' FROM ocr_text`, ""},
		{"ocr_check_attempt", "update", `UPDATE ocr_check_attempt SET reason = 'guard' WHERE submission_id = '` + guardSubmissionB + `'`, ""},
		{"ocr_check_attempt", "delete", `DELETE FROM ocr_check_attempt WHERE submission_id = '` + guardSubmissionB + `'`, ""},
		{"ocr_check_attempt", "truncate", `TRUNCATE ocr_check_attempt`, ""},
		{"ocr_check_batch_replay", "insert", `INSERT INTO ocr_check_batch_replay (submission_id, attempt_ids, account_fingerprint) SELECT submission_id, array_agg(id ORDER BY id), repeat('f', 32) FROM ocr_check_attempt WHERE submission_id = '` + guardSubmissionB + `' GROUP BY submission_id`, ""},
		{"ocr_check_batch_replay", "update", `UPDATE ocr_check_batch_replay SET candidate_job_id = 'batch_candidate' WHERE submission_id = '` + guardSubmissionA + `'`, ""},
		{"ocr_check_batch_replay", "delete", `DELETE FROM ocr_check_batch_replay WHERE submission_id = '` + guardSubmissionC + `'`, "transition is not allowed"},
		{"ocr_check_batch_replay", "truncate", `TRUNCATE ocr_check_batch_replay, ocr_check_batch_call`, "evidence is immutable"},
		{"ocr_check_batch_call", "insert", `INSERT INTO ocr_check_batch_call (capture_id, submission_id, operation) VALUES (repeat('8', 32), '` + guardSubmissionC + `', 'create')`, ""},
		{"ocr_check_batch_call", "update", `UPDATE ocr_check_batch_call SET disposition = 'interrupted', reason = 'guard' WHERE capture_id = '` + guardCall + `'`, ""},
		{"ocr_check_batch_call", "delete", `DELETE FROM ocr_check_batch_call WHERE capture_id = '` + guardCall + `'`, "transition is not allowed"},
		{"ocr_check_batch_call", "truncate", `TRUNCATE ocr_check_batch_call`, "evidence is immutable"},
		{"submission", "insert", `INSERT INTO submission (id, run_id, stage, provider, screen_hash, recipe, families, item_list, item_list_hash, state, created_at, budget, budget_micro_usd, reserved_micro_usd) SELECT repeat('7', 32), id, 'classify', 'anthropic', repeat('7', 64), '{}', '{}', '[]', repeat('c', 64), 'failed', now(), 'pilot', 15000000, 0 FROM run`, ""},
		{"submission", "update", `UPDATE submission SET results = '{"guard":true}' WHERE id = '` + guardClassify + `'`, ""},
		{"submission", "delete", `DELETE FROM submission WHERE id = '` + guardSubmissionA + `'`, ""},
		{"submission", "truncate", `TRUNCATE submission CASCADE`, ""},
		{"classification_attempt", "insert", `INSERT INTO classification_attempt (submission_id, item_index, request_key, outcome, price_version) VALUES ('` + guardClassify + `', 1, repeat('d', 64), 'failed', 'v1')`, ""},
		{"classification_attempt", "update", `UPDATE classification_attempt SET price_version = 'v2' WHERE submission_id = '` + guardClassify + `'`, ""},
		{"classification_attempt", "delete", `DELETE FROM classification_attempt WHERE submission_id = '` + guardClassify + `'`, ""},
		{"classification_attempt", "truncate", `TRUNCATE classification_attempt`, ""},
	}
}

func runGuarded(ctx context.Context, db *sql.DB, setting *string, statement string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if setting != nil {
		if _, err = tx.ExecContext(ctx, `SELECT set_config('trachuan.batch_response_contract', $1, true)`, *setting); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, statement)
	return err
}

func expectGuard(t *testing.T, name string, err error, code, journal string) {
	t.Helper()
	switch {
	case code != "":
		if err == nil || !strings.Contains(err.Error(), "batch response "+code) {
			t.Fatalf("%s: want batch response %s, got %v", name, code, err)
		}
	case journal != "":
		if err == nil || !strings.Contains(err.Error(), journal) || strings.Contains(err.Error(), "batch response") {
			t.Fatalf("%s: want journal refusal %q, got %v", name, journal, err)
		}
	case err != nil:
		t.Fatalf("%s: refused: %v", name, err)
	}
}

func TestBatchResponseGuard_RefusalTable(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	db, _ := guardFixture(t, ctx)
	unset, empty, two, one, unknown := (*string)(nil), "", "2", "1", "v2"
	rows := []struct {
		name    string
		gate    bool
		setting *string
		code    string
	}{
		{"absent unset", false, unset, ""},
		{"absent empty", false, &empty, ""},
		{"absent 2", false, &two, "gate_missing"},
		{"absent other", false, &one, "setting_unknown"},
		{"absent unknown", false, &unknown, "setting_unknown"},
		{"gate 2", true, &two, ""},
		{"gate unset", true, unset, "writer_stale"},
		{"gate empty", true, &empty, "writer_stale"},
		{"gate other", true, &one, "setting_unknown"},
		{"gate unknown", true, &unknown, "setting_unknown"},
	}
	gated := false
	for _, row := range rows {
		if row.gate && !gated {
			if err := runCommitted(ctx, db, gateInsert); err != nil {
				t.Fatal(err)
			}
			gated = true
		}
		for _, s := range guardedStatements() {
			name := fmt.Sprintf("%s %s %s", row.name, s.table, s.kind)
			journal := ""
			if row.code == "" {
				journal = s.journal
			}
			expectGuard(t, name, runGuarded(ctx, db, row.setting, s.sql), row.code, journal)
		}
	}
}

func runCommitted(ctx context.Context, db *sql.DB, statement string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, `SELECT set_config('trachuan.batch_response_contract', '2', true)`); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, statement); err != nil {
		return err
	}
	return tx.Commit()
}

func TestBatchResponseGuard_GateTableCodes(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	db, _ := guardFixture(t, ctx)
	unknown := "3"
	expectGuard(t, "insert unset", runGuarded(ctx, db, nil, gateInsert), "writer_stale", "")
	expectGuard(t, "insert unknown", runGuarded(ctx, db, &unknown, gateInsert), "setting_unknown", "")
	for name, statement := range map[string]string{
		"floor not below release": strings.Replace(gateInsert, "102", "100", 1),
		"short commit":            strings.Replace(gateInsert, "repeat('a', 40)", "repeat('a', 39)", 1),
		"upper digest":            strings.Replace(gateInsert, "repeat('b', 64)", "repeat('B', 64)", 1),
		"format 3":                strings.Replace(gateInsert, "VALUES (2,", "VALUES (3,", 1),
		"no time":                 strings.Replace(gateInsert, "now())", "NULL)", 1),
	} {
		if err := runCommitted(ctx, db, statement); err == nil || !strings.Contains(err.Error(), "violates") {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if err := runCommitted(ctx, db, gateInsert); err != nil {
		t.Fatal(err)
	}
	if err := runCommitted(ctx, db, gateInsert); err == nil || !strings.Contains(err.Error(), "duplicate key") {
		t.Fatalf("second gate row: %v", err)
	}
	two := "2"
	for name, statement := range map[string]string{
		"update":   `UPDATE batch_response_contract SET recorded_at = now()`,
		"delete":   `DELETE FROM batch_response_contract`,
		"truncate": `TRUNCATE batch_response_contract`,
	} {
		for _, setting := range []*string{nil, &two} {
			expectGuard(t, name, runGuarded(ctx, db, setting, statement), "gate_immutable", "")
		}
	}
}

func TestBatchResponseGuard_AutocommitWriteRefusedOnceGated(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	db, _ := guardFixture(t, ctx)
	statement := `UPDATE submission SET results = '{}' WHERE id = '` + guardClassify + `'`
	if _, err := db.ExecContext(ctx, statement); err != nil {
		t.Fatalf("legacy autocommit write refused with an empty gate: %v", err)
	}
	if err := runCommitted(ctx, db, gateInsert); err != nil {
		t.Fatal(err)
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err = conn.ExecContext(ctx, `SET LOCAL trachuan.batch_response_contract = '2'`); err != nil {
		t.Fatal(err)
	}
	_, err = conn.ExecContext(ctx, statement)
	expectGuard(t, "autocommit after SET LOCAL", err, "writer_stale", "")
}

func TestBatchResponseGuard_WriterHoldsShareLockAgainstRecord(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	db, _ := guardFixture(t, ctx)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, `UPDATE submission SET results = '{}' WHERE id = '`+guardClassify+`'`); err != nil {
		t.Fatal(err)
	}
	other, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = other.Rollback() }()
	if _, err = other.ExecContext(ctx, `LOCK TABLE batch_response_contract IN EXCLUSIVE MODE NOWAIT`); err == nil {
		t.Fatal("record lock taken while a guarded writer is open")
	}
	if _, err = db.ExecContext(ctx, `UPDATE classification_attempt SET price_version = 'v1'`); err != nil {
		t.Fatalf("concurrent guarded writer waited or failed: %v", err)
	}
}

func TestBatchResponseGuard_CatalogNamesAndSearchPath(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	db, _ := guardFixture(t, ctx)
	want := map[string]string{
		"batch_response_contract_insert":    "batch_response_contract_write",
		"batch_response_contract_immutable": "batch_response_contract_write",
		"batch_response_contract_truncate":  "batch_response_contract_write",
	}
	for _, table := range []string{"ocr_check_attempt", "ocr_check_batch_replay", "ocr_check_batch_call", "submission", "classification_attempt"} {
		want[table+"_batch_response_guard"] = "batch_response_guard"
		want[table+"_batch_response_truncate"] = "batch_response_guard"
	}
	rows, err := db.QueryContext(ctx, `SELECT t.tgname, p.proname, t.tgenabled, coalesce(array_to_string(p.proconfig, ','), ''), n.nspname FROM pg_trigger t JOIN pg_proc p ON p.oid = t.tgfoid JOIN pg_namespace n ON n.oid = p.pronamespace WHERE p.proname IN ('batch_response_guard', 'batch_response_contract_write')`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	got := map[string]string{}
	for rows.Next() {
		var name, function, enabled, config, schema string
		if err = rows.Scan(&name, &function, &enabled, &config, &schema); err != nil {
			t.Fatal(err)
		}
		if enabled != "O" || config != "search_path=pg_catalog" || schema != "public" {
			t.Fatalf("trigger %s enabled %s config %q schema %s", name, enabled, config, schema)
		}
		got[name] = function
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("triggers %v, want %v", got, want)
	}
}

func TestBatchResponseGuardMigration_RollbackRefusedWhileGated(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	db, p := guardFixture(t, ctx)
	if err := runCommitted(ctx, db, gateInsert); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Down(ctx); err == nil || !strings.Contains(err.Error(), "gate prevents rollback") {
		t.Fatalf("rollback with a gate: %v", err)
	}
	var triggers int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM pg_trigger WHERE tgname LIKE '%batch_response%'`).Scan(&triggers); err != nil || triggers != 13 {
		t.Fatalf("triggers %d error %v", triggers, err)
	}
}

func TestBatchResponseGuardMigration_RollbackWithoutGate(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	db, p := guardFixture(t, ctx)
	if _, err := p.Down(ctx); err != nil {
		t.Fatal(err)
	}
	var objects int
	if err := db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM pg_trigger WHERE tgname LIKE '%batch_response%') + (SELECT count(*) FROM pg_proc WHERE proname IN ('batch_response_guard', 'batch_response_contract_write')) + (SELECT count(*) FROM pg_class WHERE relname = 'batch_response_contract')`).Scan(&objects); err != nil || objects != 0 {
		t.Fatalf("objects %d error %v", objects, err)
	}
	if _, err := db.ExecContext(ctx, `SELECT set_config('trachuan.batch_response_contract', '', false); UPDATE submission SET results = '{}'`); err != nil {
		t.Fatalf("write after rollback: %v", err)
	}
	if _, err := p.UpTo(ctx, 22); err != nil {
		t.Fatalf("upgrade after rollback: %v", err)
	}
}

func TestBatchResponseGuard_GuardTriggersFireFirst(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	db, _ := guardFixture(t, ctx)
	for _, table := range []string{"ocr_check_attempt", "ocr_check_batch_replay", "ocr_check_batch_call", "submission", "classification_attempt"} {
		for level, want := range map[int]string{1: table + "_batch_response_guard", 0: table + "_batch_response_truncate"} {
			var first string
			err := db.QueryRowContext(ctx, `SELECT min(tgname COLLATE "C") FROM pg_trigger WHERE tgrelid = $1::regclass AND NOT tgisinternal AND tgtype & 2 = 2 AND tgtype & 1 = $2`, table, level).Scan(&first)
			if err != nil || first != want {
				t.Fatalf("%s level %d: first trigger %q, want %q, error %v", table, level, first, want, err)
			}
		}
	}
	if err := runCommitted(ctx, db, gateInsert); err != nil {
		t.Fatal(err)
	}
	for name, statement := range map[string]string{
		"allocation gap":    `INSERT INTO ocr_check_batch_call (capture_id, submission_id, operation, get_sequence) VALUES (repeat('6', 32), '` + guardSubmissionA + `', 'get', 9)`,
		"membership":        `INSERT INTO ocr_check_batch_replay (submission_id, attempt_ids, account_fingerprint) VALUES ('` + guardSubmissionB + `', '{1}', repeat('f', 32))`,
		"replay transition": `UPDATE ocr_check_batch_replay SET account_fingerprint = repeat('0', 32)`,
		"call transition":   `DELETE FROM ocr_check_batch_call`,
		"frozen attempt":    `UPDATE ocr_check_attempt SET checker_id = 'other'`,
		"journal truncate":  `TRUNCATE ocr_check_batch_replay, ocr_check_batch_call`,
	} {
		expectGuard(t, name, runGuarded(ctx, db, nil, statement), "writer_stale", "")
	}
}
