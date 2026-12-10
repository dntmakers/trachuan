package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"runtime/debug"
	"strconv"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
	"danny.vn/trachuan/apps/corpus/internal/config"
	"danny.vn/trachuan/apps/corpus/internal/ocrcheck"
	"danny.vn/trachuan/internal/releaseverify"
	"github.com/jackc/pgx/v5"
)

type batchContractDependencies struct {
	verify    batchapi.AuthorizationVerifier
	home      func() (string, error)
	buildInfo func() (*debug.BuildInfo, bool)
}

func runBatchContract(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return productionBatchContract().run(ctx, args, stdout, stderr)
}

func productionBatchContract() batchContractDependencies {
	return batchContractDependencies{verify: releaseverify.VerifyWorkshopAuthorization, home: accountHome, buildInfo: debug.ReadBuildInfo}
}

func accountHome() (string, error) {
	account, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil || account.HomeDir == "" || !filepath.IsAbs(account.HomeDir) {
		return "", errors.New("cannot locate the account home")
	}
	return filepath.Clean(account.HomeDir), nil
}

func (d batchContractDependencies) run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) != 3 || args[0] != "record" || args[1] != "--authorization" || args[2] == "" {
		_, _ = fmt.Fprintln(stderr, "usage: corpus batch-contract record --authorization <dir>")
		return 2
	}
	recorder, err := d.recorder()
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	var res batchapi.RecordResult
	files, err := batchapi.ReadAuthorizationDirectory(args[2])
	if err != nil {
		res.Notice = recorder.Notice(ctx)
	} else {
		res, err = recorder.Record(ctx, files)
	}
	for _, line := range res.ScanFindings {
		_, _ = fmt.Fprintln(stderr, line)
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		if res.Notice != "" {
			_, _ = fmt.Fprintln(stderr, res.Notice)
		}
		return 1
	}
	for _, item := range res.Published {
		_, _ = fmt.Fprintf(stdout, "published %s\n", item)
	}
	outcome := "unchanged"
	if res.Recorded {
		outcome = "recorded"
	}
	g := res.Gate
	_, _ = fmt.Fprintf(stdout, "batch response contract %s: baseline %d, release sequence %d, commit %s, authorization %s\n", outcome, g.ReaderBaselineSequence, g.EnablingReleaseSequence, g.EnablingCommit, g.AuthorizationSHA256)
	return 0
}

func (d batchContractDependencies) recorder() (batchapi.Recorder, error) {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return batchapi.Recorder{}, err
	}
	roots, err := batchapi.ResolveStoreRoots(cfg, os.Getenv)
	if err != nil {
		return batchapi.Recorder{}, err
	}
	home, err := d.home()
	if err != nil {
		return batchapi.Recorder{}, err
	}
	return batchapi.Recorder{
		Roots:        roots,
		Home:         home,
		Verify:       d.verify,
		BuildInfo:    d.buildInfo,
		Connect:      func(ctx context.Context) (*pgx.Conn, error) { return pgx.Connect(ctx, cfg.DatabaseURL) },
		LockOCRStore: func() (func(), error) { return ocrcheck.LockStore(roots.OCR, false) },
		Scan:         func(ctx context.Context) ([]string, error) { return preEnableScan(ctx, cfg.DatabaseURL, roots) },
	}, nil
}
