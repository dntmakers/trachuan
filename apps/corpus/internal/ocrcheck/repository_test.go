package ocrcheck

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestGuardedDatabase_RefusesWritesWithoutAnInvocation(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, "postgres://synthetic@127.0.0.1:1/none")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	d := NewGuardedDatabase(pool, t.TempDir(), nil)
	attempts := []Attempt{{ID: 1, SubmissionID: "abababababababababababababababab"}}
	_, begin := d.Begin(ctx, nil, "checker", "direct", attempts[0].SubmissionID, time.Time{})
	for name, err := range map[string]error{
		"begin":                begin,
		"submitted":            d.Submitted(ctx, attempts[0].SubmissionID, "batch_synthetic"),
		"uncertain":            d.Uncertain(ctx, attempts[0].SubmissionID),
		"uncertain with error": d.UncertainWithError(ctx, attempts, Usage{}),
		"abandon":              d.Abandon(ctx, attempts[0].SubmissionID),
		"finish":               d.Finish(ctx, attempts[0], store.OcrText{}, Usage{Final: true}, nil, "api_error"),
	} {
		if err == nil || !strings.Contains(err.Error(), "require the batch response invocation") {
			t.Fatalf("%s without an invocation: %v", name, err)
		}
	}
}

type legacyWriter struct{}

func (legacyWriter) WriteTx(ctx context.Context, db batchapi.TxStarter, fn func(pgx.Tx) error) error {
	tx, err := db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin legacy write: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func NewDatabase(pool *pgxpool.Pool, root string) *Database {
	return &Database{pool: pool, root: root, contract: legacyWriter{}}
}
