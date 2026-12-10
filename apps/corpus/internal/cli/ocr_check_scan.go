package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"regexp"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
	"danny.vn/trachuan/apps/corpus/internal/config"
	"danny.vn/trachuan/apps/corpus/internal/ocrcheck"
	"github.com/jackc/pgx/v5/pgxpool"
)

func runCheckScan(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) != 3 || args[2] != "--scan" {
		_, _ = fmt.Fprintln(stderr, "--scan stands alone: corpus ocr check <cc> <rel> --scan")
		return 2
	}
	if !regexp.MustCompile(`^[a-z]{2}$`).MatchString(args[0]) || !regexp.MustCompile(`^[0-9]{8}(_[0-9]{1,2})?$`).MatchString(args[1]) {
		_, _ = fmt.Fprintln(stderr, "--scan needs a two-letter country and a release such as 20990101 or 20990101_2")
		return 2
	}
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	roots, err := batchapi.ResolveStoreRoots(cfg, os.Getenv)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	unlock, err := ocrcheck.LockStore(roots.OCR, false)
	var pathErr *fs.PathError
	switch {
	case errors.Is(err, os.ErrNotExist):
	case errors.As(err, &pathErr):
		_, _ = fmt.Fprintf(stderr, "open OCR check lock: %v\n", pathErr.Err)
		return 1
	case err != nil:
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	default:
		defer unlock()
	}
	lines, err := preEnableScan(ctx, cfg.DatabaseURL, roots)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	for _, line := range lines {
		_, _ = fmt.Fprintln(stdout, line)
	}
	if len(lines) > 0 {
		_, _ = fmt.Fprintln(stdout, "result: would stop a format-2 run")
		return 1
	}
	_, _ = fmt.Fprintln(stdout, "result: clean")
	return 0
}

func preEnableScan(ctx context.Context, databaseURL string, roots batchapi.StoreRoots) (lines []string, err error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, errors.New("invalid workshop database configuration")
	}
	cfg.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("open the workshop database: %w", err)
	}
	defer pool.Close()
	inv, err := batchapi.OpenInvocation(ctx, pool, roots, batchapi.InvocationReadOnly)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, inv.Close(ctx)) }()
	findings, err := ocrcheck.NewGuardedDatabase(pool, roots.OCR, inv).PreEnableScan(ctx)
	if err != nil {
		return nil, err
	}
	for _, finding := range findings {
		subject := finding.Subject
		if finding.ID != "" {
			subject += " " + finding.ID
		}
		lines = append(lines, subject+" reason="+finding.Reason)
	}
	return lines, nil
}
