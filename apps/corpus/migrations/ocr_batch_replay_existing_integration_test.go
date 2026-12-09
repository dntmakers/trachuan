//go:build integration

package migrations_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
	"danny.vn/trachuan/apps/corpus/internal/ocrcheck"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"danny.vn/trachuan/apps/corpus/migrations"
	"danny.vn/trachuan/internal/testwait"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

const existingAttempts = `
INSERT INTO ocr_text (pdf_sha256, engine_id, text_sha256, bytes, origin) SELECT lpad(to_hex(n), 64, '0'), 'vision-ocr/builtin-latest', repeat('b', 64), 1, 'vision' FROM generate_series(1, 16) n;
INSERT INTO ocr_check_attempt (ocr_text_id, checker_id, mode, submission_id, batch_id, state, usage)
SELECT t.id, 'checker', v.mode, lpad(to_hex(v.n), 32, '0'), v.batch, v.state, '{"reservation_micro_usd":10}'::jsonb
FROM (VALUES
	(1, 'batch', NULL, 'preparing'), (2, 'direct', NULL, 'preparing'),
	(3, 'batch', 'batch_submitted', 'submitted'), (4, 'direct', NULL, 'submitted'),
	(5, 'batch', NULL, 'uncertain'), (6, 'direct', NULL, 'uncertain'),
	(7, 'batch', 'batch_seen', 'uncertain'), (8, 'batch', NULL, 'abandoned'),
	(9, 'direct', NULL, 'abandoned'), (10, 'batch', 'batch_complete', 'complete'),
	(11, 'direct', NULL, 'complete'), (12, 'batch', 'batch_failed', 'failed'),
	(13, 'direct', NULL, 'failed'), (14, 'batch', NULL, 'failed')
) v(n, mode, batch, state)
JOIN ocr_text t ON t.pdf_sha256 = lpad(to_hex(v.n), 64, '0');
INSERT INTO run (country, rel, state, snapshot) VALUES ('vn', '20990101_7', 'failed', '{}');
INSERT INTO submission (id, run_id, stage, provider, project_id, screen_hash, recipe, families, item_list, item_list_hash, provider_job_id, state, created_at, submitted_at, deadline_at, budget, budget_micro_usd, reserved_micro_usd, cost_micro_usd, cost_settled)
SELECT lpad(to_hex(v.n), 32, 'a'), (SELECT id FROM run WHERE rel = '20990101_7'), 'classify', v.provider, v.project, lpad(to_hex(v.n), 64, 'c'), '{}', '{}', '[]', repeat('d', 64), v.job, v.state, now(),
	CASE WHEN v.job IS NULL THEN NULL ELSE now() END, CASE WHEN v.job IS NULL THEN NULL ELSE now() + interval '26 hours' END,
	v.budget, v.micro, 0, 0, v.settled
FROM (VALUES
	(1, 'anthropic', NULL, NULL, 'preparing', 'pilot', 15000000, false), (2, 'anthropic', NULL, 'batch_c2', 'submitted', 'pilot', 15000000, false),
	(3, 'anthropic', NULL, NULL, 'uncertain', 'full', 100000000, false), (4, 'anthropic', NULL, NULL, 'abandoned', 'cap', 150000000, false),
	(5, 'anthropic', NULL, 'batch_c5', 'completed', 'trial', 200000000, true), (6, 'anthropic', NULL, 'batch_c6', 'cancelling', 'pilot', 15000000, false),
	(7, 'anthropic', NULL, 'batch_c7', 'cancelled', 'pilot', 15000000, true), (8, 'anthropic', NULL, NULL, 'failed', 'pilot', 15000000, false),
	(9, 'openai', 'proj_synthetic', 'batch_o9', 'submitted', 'openai-trial', 40000000, false)
) v(n, provider, project, job, state, budget, micro, settled);
INSERT INTO classification_attempt (submission_id, item_index, request_key, outcome, cost_micro_usd, price_version)
SELECT id, 0, repeat('e', 64), 'final', 1, 'v1' FROM submission;`

func TestOCRBatchReplayMigration_ExistingRowsKeepTheirWriters(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	url := testdb.NewEmpty(t)
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	db := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { _ = db.Close() })
	p, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.UpTo(ctx, 20); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, existingAttempts); err != nil {
		t.Fatal(err)
	}
	if _, err = p.UpTo(ctx, 22); err != nil {
		t.Fatalf("migrate existing rows: %v", err)
	}
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	q := store.New(pool)
	text := func(n int) store.OcrText {
		entry, getErr := q.GetOCRText(ctx, store.GetOCRTextParams{PdfSha256: fmt.Sprintf("%064x", n), EngineID: "vision-ocr/builtin-latest"})
		if getErr != nil {
			t.Fatal(getErr)
		}
		return entry
	}
	submission := func(n int) string { return fmt.Sprintf("%032x", n) }
	inv, err := batchapi.OpenInvocation(ctx, pool, batchapi.StoreRoots{OCR: t.TempDir(), Submissions: t.TempDir()}, batchapi.InvocationWrite)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := inv.Close(context.Background()); closeErr != nil {
			t.Error(closeErr)
		}
	})
	d := ocrcheck.NewGuardedDatabase(pool, t.TempDir(), inv)
	now := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	for i, mode := range []string{"batch", "direct"} {
		if _, err = d.Begin(ctx, []ocrcheck.Intent{{Entry: text(15 + i), Usage: ocrcheck.Usage{ReservationMicroUSD: 10}}}, "checker", mode, submission(20+i), now); err != nil {
			t.Fatalf("begin %s: %v", mode, err)
		}
	}
	open, err := d.Open(ctx, "checker")
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range open {
		if a.SubmissionID == submission(3) {
			if err = d.Finish(ctx, a, text(3), ocrcheck.Usage{Final: true}, nil, "api_error"); err != nil {
				t.Fatalf("finish: %v", err)
			}
		}
	}
	for name, write := range map[string]func() error{
		"submitted":        func() error { return d.Submitted(ctx, submission(1), "batch_new") },
		"submitted direct": func() error { return d.Submitted(ctx, submission(2), "") },
		"uncertain":        func() error { return d.Uncertain(ctx, submission(20)) },
		"abandon batch":    func() error { return d.Abandon(ctx, submission(5)) },
		"abandon direct":   func() error { return d.Abandon(ctx, submission(6)) },
	} {
		if err = write(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	rows, err := q.ListClassificationSubmissions(ctx)
	if err != nil || len(rows) != 9 {
		t.Fatalf("submissions %d error %v", len(rows), err)
	}
	for _, v := range rows {
		state := v.State
		if state == "preparing" {
			state = "uncertain"
		}
		err = q.SaveClassificationSubmission(ctx, store.SaveClassificationSubmissionParams{ID: v.ID, RunID: v.RunID, ScreenHash: v.ScreenHash, Recipe: v.Recipe, Families: v.Families, ItemList: v.ItemList, ItemListHash: v.ItemListHash, State: state, CreatedAt: v.CreatedAt, Budget: v.Budget, BudgetMicroUsd: v.BudgetMicroUsd, ReservedMicroUsd: v.ReservedMicroUsd, CostMicroUsd: v.CostMicroUsd, CostSettled: v.CostSettled, Results: v.Results, KeyVersion: v.KeyVersion, Provider: v.Provider, ProjectID: v.ProjectID, ProviderJobID: v.ProviderJobID, SubmittedAt: v.SubmittedAt, DeadlineAt: v.DeadlineAt, PriceVersion: v.PriceVersion})
		if err != nil {
			t.Fatalf("save submission %s: %v", v.State, err)
		}
		if err = q.IndexClassificationAttempt(ctx, store.IndexClassificationAttemptParams{SubmissionID: v.ID, ItemIndex: 1, RequestKey: fmt.Sprintf("%064x", 1), Outcome: "failed", PriceVersion: "v1"}); err != nil {
			t.Fatalf("index attempt: %v", err)
		}
	}
	if err = q.DeleteClassificationAttemptIndex(ctx); err != nil {
		t.Fatalf("clear attempt index: %v", err)
	}
	var states string
	if err = pool.QueryRow(ctx, `SELECT string_agg(mode || ':' || state, ',' ORDER BY id) FROM ocr_check_attempt`).Scan(&states); err != nil {
		t.Fatal(err)
	}
	want := "batch:submitted,direct:submitted,batch:failed,direct:submitted,batch:abandoned,direct:abandoned,batch:uncertain,batch:abandoned,direct:abandoned,batch:complete,direct:complete,batch:failed,direct:failed,batch:failed,batch:uncertain,direct:preparing"
	if states != want {
		t.Fatalf("attempt states %s", states)
	}
}
