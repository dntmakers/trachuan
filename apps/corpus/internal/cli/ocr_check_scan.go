package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
	"danny.vn/trachuan/apps/corpus/internal/ocrcheck"
	"github.com/jackc/pgx/v5/pgxpool"
)

func runCheckScan(ctx context.Context, args []string, stdout, stderr io.Writer) (code int) {
	if len(args) != 3 || args[2] != "--scan" {
		_, _ = fmt.Fprintln(stderr, "--scan stands alone: corpus ocr check <cc> <rel> --scan")
		return 2
	}
	root := os.Getenv("CORPUS_OCR_STORE")
	if root == "" {
		_, _ = fmt.Fprintln(stderr, "CORPUS_OCR_STORE is required")
		return 1
	}
	unlock, err := ocrcheck.LockStore(root, false)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	default:
		defer unlock()
	}
	env, inv, err := openCheckInvocation(ctx, args[0], args[1], batchapi.InvocationReadOnly)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	defer closeSubmissionRunner(func() error { return closeCheckInvocation(ctx, inv, env.db) }, stderr, &code)
	cfg := env.db.Config().Copy()
	cfg.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	defer pool.Close()
	findings, err := ocrcheck.NewGuardedDatabase(pool, env.root, inv).PreEnableScan(ctx)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	for _, finding := range findings {
		subject := finding.Subject
		if finding.ID != "" {
			subject += " " + finding.ID
		}
		_, _ = fmt.Fprintf(stdout, "%s reason=%s\n", subject, finding.Reason)
	}
	if len(findings) > 0 {
		_, _ = fmt.Fprintln(stdout, "result: would stop a format-2 run")
		return 1
	}
	_, _ = fmt.Fprintln(stdout, "result: clean")
	return 0
}
