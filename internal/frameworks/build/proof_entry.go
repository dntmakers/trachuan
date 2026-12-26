//go:build frameworksproof

package build

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"

	"danny.vn/trachuan/internal/frameworks/lawinput"
	"danny.vn/trachuan/internal/releaseverify"
	"github.com/jackc/pgx/v5"
	"golang.org/x/sys/unix"
)

type proofError struct {
	code  string
	cause error
}

func (e *proofError) Error() string             { return e.code }
func (e *proofError) Unwrap() error             { return e.cause }
func (e *proofError) ProofCode() string         { return e.code }
func proofFailure(code string, err error) error { return &proofError{code: code, cause: err} }

func ProofFailureCode(err error) string {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return "cancelled"
	}
	if errors.Is(err, errUnsafePath) || errors.Is(err, lawinput.ErrUnsafePath) || errors.Is(err, releaseverify.ErrUnsafePath) {
		return "unsafe_path"
	}
	var failure *proofError
	if errors.As(err, &failure) {
		return failure.code
	}
	return "internal"
}

func ProofSnapshot(ctx context.Context, rel string, options RunOptions) error {
	options.snapshotOnly = true
	if !options.TrialRetrieval4 {
		options.modeOverride = proofModeName + "\n"
	}
	options.classifyFailure = proofFailure
	return RunWithOptions(ctx, rel, io.Discard, nil, nil, options)
}

func ProofBuildFixture(ctx context.Context, rel string, cfg Config, conn *pgx.Conn, embedder Embedder, options RunOptions, calibration ...CalibrationOpener) error {
	if conn == nil {
		return fmt.Errorf("database connection is required")
	}
	if cfg.IsZero() {
		return fmt.Errorf("build configuration is required")
	}
	if embedder == nil {
		return fmt.Errorf("embedder unavailable")
	}
	if len(calibration) > 1 {
		return fmt.Errorf("multiple calibration engine openers")
	}
	options.ParserTable = options.ParserTable.Clone()
	if err := options.ParserTable.Validate(); err != nil {
		return err
	}
	if !regexp.MustCompile(`^[0-9]{8}(_[0-9]{1,2})?$`).MatchString(rel) {
		return fmt.Errorf("invalid release id")
	}
	resolved, err := prepareConfig(cfg)
	if err != nil {
		return err
	}
	options.Config = resolved
	if options.TrialRetrieval4 {
		options.modeOverride = proofFixture4Mode
	} else {
		options.modeOverride = proofFixture2Mode
	}
	options.classifyFailure = proofFailure
	if err = CheckReleaseEntry(resolved.WorkDir, rel); err != nil {
		return err
	}
	base, err := checkedDir(filepath.Join(resolved.WorkDir, rel))
	if err != nil {
		return err
	}
	if !contained(base, resolved.WorkDir) {
		return unsafePathError{fmt.Errorf("release directory outside work directory")}
	}
	base, lock, err := OpenRelease(resolved.WorkDir, rel, true)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	if err = unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return options.lockFailure(err)
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		return hide("read release directory", err)
	}
	options.state = &runState{parserTable: options.ParserTable}
	if err = options.bindRunMode(base, entries); err != nil {
		return err
	}
	id := make([]byte, 16)
	if _, err = rand.Read(id); err != nil {
		return hide("create run id", err)
	}
	options.validateReleaseRecipe = true
	request := DatabaseRequest{WorkDir: resolved.WorkDir, TempDir: resolved.TempDir, Rel: rel, RunID: fmt.Sprintf("%x", id)}
	for _, step := range []string{"snapshot", "parse", "relate", "chunk", "embed"} {
		if err = ctx.Err(); err != nil {
			return fmt.Errorf("%s: %w", step, err)
		}
		if !options.state.legacy {
			if err = options.checkRunMode(base); err != nil {
				return fmt.Errorf("%s: %w", step, err)
			}
		}
		if err = runStep(ctx, base, step, request, resolved.SourceDir, io.Discard, embedder, nil, options); err != nil {
			return options.stepFailure(step, err)
		}
	}
	var opener CalibrationOpener
	if len(calibration) > 0 {
		opener = calibration[0]
	}
	return proofLoadAndCalibrate(ctx, base, request, conn, embedder, options, opener)
}

func proofLoadAndCalibrate(ctx context.Context, base string, request DatabaseRequest, conn *pgx.Conn, embedder Embedder, options RunOptions, opener CalibrationOpener) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("build: %w", err)
	}
	if !options.state.legacy {
		if err := options.checkRunMode(base); err != nil {
			return fmt.Errorf("build: %w", err)
		}
	}
	frozen, err := readSnapshotWithManifest(base, options.ParserTable, options.state.snapshotManifest)
	if err != nil {
		return options.stepFailure("build", err)
	}
	frozen.state = options.state
	frozen.ocr = options.OCRCapture
	if err = verifyReadSnapshot(frozen, options.OCRCapture); err != nil {
		return options.stepFailure("build", err)
	}
	expected, err := options.runBuildRecipe(base, frozen, false)
	if err != nil {
		return options.stepFailure("build", err)
	}
	data, err := readDatabaseInputsContext(ctx, base, frozen, expected)
	if err != nil {
		return options.stepFailure("build", err)
	}
	if err = writableRecipePair(data.steps); err != nil {
		return options.stepFailure("build", err)
	}
	current, err := releaseBuildRecipe(base, frozen, expected.Version)
	if err != nil {
		return options.stepFailure("build", err)
	}
	if !sameRecipe(current, expected) {
		return options.stepFailure("build", fmt.Errorf("inputs or recipe changed"))
	}
	if expected.Version == 4 && data.caseHash == "" {
		return options.stepFailure("build", fmt.Errorf("retrieval 4 requires reviewed cases"))
	}
	if err = loadDatabase(ctx, conn, base, request.Rel, data, embedder); err != nil {
		return options.stepFailure("build", err)
	}
	scratch := ""
	if data.caseHash != "" {
		scratch, err = checkedDir(filepath.Join(base, ".tmp-proof-calibration-"+request.RunID))
		if err != nil {
			return options.stepFailure("build", err)
		}
		if !contained(scratch, base) {
			return options.stepFailure("build", unsafePathError{fmt.Errorf("temporary directory outside release directory")})
		}
		if err = os.Mkdir(scratch, 0700); err != nil {
			return options.stepFailure("build", hide("create calibration scratch directory", err))
		}
		defer func() { _ = removeTemp(scratch) }()
	}
	if _, _, err = calibrateBuild(ctx, conn, scratch, data, opener, nil); err != nil {
		return options.stepFailure("build", err)
	}
	if scratch != "" {
		if err = removeTemp(scratch); err != nil {
			return options.stepFailure("build", err)
		}
	}
	if err = ctx.Err(); err != nil {
		return fmt.Errorf("build: %w", err)
	}
	return nil
}
