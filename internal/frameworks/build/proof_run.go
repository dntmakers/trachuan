//go:build frameworksproof

package build

import (
	"context"
	"errors"
	"io"
	"os"

	"golang.org/x/sys/unix"
)

type ProofCoded interface {
	error
	ProofCode() string
}

func ProofRun(ctx context.Context, rel string, lock *os.File, embedder Embedder, database Database, options RunOptions, opener CalibrationOpener) error {
	evaluator, ok := database.(Evaluator)
	if embedder == nil || !ok || opener == nil {
		return proofFailure("internal", errors.New("proof run dependencies unavailable"))
	}
	options.snapshotOnly = false
	options.modeOverride = ""
	if !options.TrialRetrieval4 {
		options.modeOverride = proofModeName + "\n"
	}
	options.classifyFailure = nil
	options.heldLock = heldReleaseLock(lock)
	if err := options.requireSnapshotOnly(rel); err != nil {
		return proofRunFailure(err)
	}
	observed := &observedDatabase{Database: database, evaluator: evaluator}
	err := RunWithOptions(ctx, rel, io.Discard, embedder, observed, options, opener)
	if err != nil {
		err = errors.Join(err, observed.failure)
	}
	return proofRunFailure(err)
}

type observedDatabase struct {
	Database
	evaluator Evaluator
	failure   error
}

func (d *observedDatabase) Evaluate(ctx context.Context, req EvaluationRequest) (EvaluationResult, error) {
	result, err := d.evaluator.Evaluate(ctx, req)
	d.failure = err
	return result, err
}

func proofRunFailure(err error) error {
	if err == nil || ProofFailureCode(err) != "internal" {
		return err
	}
	var coded ProofCoded
	if errors.As(err, &coded) {
		return err
	}
	return proofFailure("build", err)
}

func (o RunOptions) requireSnapshotOnly(rel string) error {
	cfg, err := prepareConfig(o.Config)
	if err != nil {
		return err
	}
	base, lock, err := o.openRunLock(cfg.WorkDir, rel)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	entries, err := os.ReadDir(base)
	if err != nil {
		return hide("read release directory", err)
	}
	present := map[string]bool{}
	for _, entry := range entries {
		if entry.Type()&os.ModeSymlink != 0 {
			return unsafePathError{errors.New("release entry is a symbolic link")}
		}
		present[entry.Name()] = true
	}
	if len(entries) != 3 || !present[".lock"] || !present[runModeFile] || !present["snapshot"] {
		return errors.New("proof run requires a snapshot-only release")
	}
	return nil
}

func heldReleaseLock(held *os.File) func(string, string) (string, *os.File, error) {
	return func(work, rel string) (string, *os.File, error) {
		var want, named unix.Stat_t
		if err := unix.Fstat(int(held.Fd()), &want); err != nil {
			return "", nil, proofFailure("internal", err)
		}
		base, file, err := OpenRelease(work, rel, false)
		if err != nil {
			return "", nil, proofFailure("internal", err)
		}
		err = unix.Fstat(int(file.Fd()), &named)
		if err == nil && (named.Dev != want.Dev || named.Ino != want.Ino) {
			err = errors.New("held release lock does not match")
		}
		code := "internal"
		if err == nil {
			if err = unix.Flock(int(held.Fd()), unix.LOCK_EX|unix.LOCK_NB); errors.Is(err, unix.EWOULDBLOCK) {
				code = "locked"
			}
		}
		if err != nil {
			_ = file.Close()
			return "", nil, proofFailure(code, err)
		}
		return base, file, nil
	}
}
