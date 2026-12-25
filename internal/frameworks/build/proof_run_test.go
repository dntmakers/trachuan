//go:build frameworksproof

package build

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

const proofRunRel = "20990101"

type codedFailure string

func (c codedFailure) Error() string     { return string(c) }
func (c codedFailure) ProofCode() string { return string(c) }

func proofRunFixture(t *testing.T, trial bool) (string, RunOptions) {
	t.Helper()
	work := fixture(t)
	options := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}, TrialRetrieval4: trial}
	require.NoError(t, testProofSnapshot(t.Context(), proofRunRel, options))
	options = withTestConfig(options)
	options.projectDownstream = syntheticDownstreamProjector
	options.inspectRestored = syntheticRestoredInspector
	return work, options
}

func holdRelease(t *testing.T, work, rel string) *os.File {
	t.Helper()
	_, lock, err := OpenRelease(work, rel, false)
	require.NoError(t, err)
	t.Cleanup(func() { _ = lock.Close() })
	require.NoError(t, unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB))
	return lock
}

func releaseContended(t *testing.T, work, rel string) bool {
	t.Helper()
	_, probe, err := OpenRelease(work, rel, false)
	require.NoError(t, err)
	defer func() { require.NoError(t, probe.Close()) }()
	err = unix.Flock(int(probe.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if err != nil {
		require.ErrorIs(t, err, unix.EWOULDBLOCK)
	}
	return err != nil
}

func unusedOpener(context.Context, *pgx.Conn) (CalibrationEngine, func(), error) {
	return nil, nil, errors.New("invented opener")
}

func TestProofRun_HeldLockSurvivesSuccessAndError(t *testing.T) {
	for _, tc := range []struct {
		name    string
		failure error
	}{{"success", nil}, {"error", errors.New("invented")}} {
		t.Run(tc.name, func(t *testing.T) {
			work, options := proofRunFixture(t, false)
			lock := holdRelease(t, work, proofRunRel)
			err := ProofRun(t.Context(), proofRunRel, lock, fakeEmbedder{}, fakeDatabase{failure: tc.failure}, options, unusedOpener)
			if tc.failure == nil {
				require.NoError(t, err)
				require.FileExists(t, filepath.Join(work, proofRunRel, "evaluate", "manifest.json"))
			} else {
				require.ErrorIs(t, err, tc.failure)
				require.Equal(t, "build", ProofFailureCode(err))
				require.NoDirExists(t, filepath.Join(work, proofRunRel, "build"))
			}
			_, statErr := lock.Stat()
			require.NoError(t, statErr)
			require.True(t, releaseContended(t, work, proofRunRel))
			require.NoError(t, lock.Close())
			require.False(t, releaseContended(t, work, proofRunRel))
		})
	}
}

func TestProofRun_RefusesInvalidHeldLock(t *testing.T) {
	for _, name := range []string{"nil", "closed", "other release", "replaced"} {
		t.Run(name, func(t *testing.T) {
			work, options := proofRunFixture(t, false)
			base := filepath.Join(work, proofRunRel)
			var lock *os.File
			switch name {
			case "closed":
				lock = holdRelease(t, work, proofRunRel)
				require.NoError(t, lock.Close())
			case "other release":
				_, created, err := OpenRelease(work, "20990102", true)
				require.NoError(t, err)
				t.Cleanup(func() { _ = created.Close() })
				lock = created
			case "replaced":
				lock = holdRelease(t, work, proofRunRel)
				require.NoError(t, os.Remove(filepath.Join(base, ".lock")))
				require.NoError(t, os.WriteFile(filepath.Join(base, ".lock"), nil, 0600))
			}
			err := ProofRun(t.Context(), proofRunRel, lock, fakeEmbedder{}, fakeDatabase{}, options, unusedOpener)
			require.Equal(t, "internal", ProofFailureCode(err))
			require.NoDirExists(t, filepath.Join(base, "parse"))
		})
	}
	t.Run("hard link", func(t *testing.T) {
		work, options := proofRunFixture(t, false)
		lock := holdRelease(t, work, proofRunRel)
		require.NoError(t, os.Link(filepath.Join(work, proofRunRel, ".lock"), filepath.Join(work, "alias")))
		err := ProofRun(t.Context(), proofRunRel, lock, fakeEmbedder{}, fakeDatabase{}, options, unusedOpener)
		require.Equal(t, "unsafe_path", ProofFailureCode(err))
	})
	t.Run("held elsewhere", func(t *testing.T) {
		work, options := proofRunFixture(t, false)
		holdRelease(t, work, proofRunRel)
		_, second, err := OpenRelease(work, proofRunRel, false)
		require.NoError(t, err)
		defer func() { require.NoError(t, second.Close()) }()
		err = ProofRun(t.Context(), proofRunRel, second, fakeEmbedder{}, fakeDatabase{}, options, unusedOpener)
		require.Equal(t, "locked", ProofFailureCode(err))
	})
}

func TestProofRun_RequiresSnapshotOnlyRelease(t *testing.T) {
	for _, entry := range []string{"parse", "relate", "chunk", "embed", "build", "evaluate", ".tmp-parse-invented", "invented"} {
		t.Run(entry, func(t *testing.T) {
			work, options := proofRunFixture(t, false)
			path := filepath.Join(work, proofRunRel, entry)
			require.NoError(t, os.Mkdir(path, 0700))
			lock := holdRelease(t, work, proofRunRel)
			err := ProofRun(t.Context(), proofRunRel, lock, fakeEmbedder{}, fakeDatabase{}, options, unusedOpener)
			require.Equal(t, "build", ProofFailureCode(err))
			require.DirExists(t, path)
		})
	}
	for _, entry := range []string{runModeFile, "snapshot"} {
		t.Run("missing "+entry, func(t *testing.T) {
			work, options := proofRunFixture(t, false)
			require.NoError(t, os.RemoveAll(filepath.Join(work, proofRunRel, entry)))
			lock := holdRelease(t, work, proofRunRel)
			err := ProofRun(t.Context(), proofRunRel, lock, fakeEmbedder{}, fakeDatabase{}, options, unusedOpener)
			require.Equal(t, "build", ProofFailureCode(err))
			require.NoFileExists(t, filepath.Join(work, proofRunRel, entry))
		})
	}
	t.Run("second run", func(t *testing.T) {
		work, options := proofRunFixture(t, false)
		lock := holdRelease(t, work, proofRunRel)
		require.NoError(t, ProofRun(t.Context(), proofRunRel, lock, fakeEmbedder{}, fakeDatabase{}, options, unusedOpener))
		err := ProofRun(t.Context(), proofRunRel, lock, fakeEmbedder{}, fakeDatabase{}, options, unusedOpener)
		require.Equal(t, "build", ProofFailureCode(err))
	})
}

func TestProofRun_SymlinkEntryIsUnsafe(t *testing.T) {
	for _, entry := range []string{".lock", runModeFile, "snapshot", "parse", "invented"} {
		t.Run(entry, func(t *testing.T) {
			work, options := proofRunFixture(t, false)
			path, moved := filepath.Join(work, proofRunRel, entry), filepath.Join(work, "moved")
			lock := holdRelease(t, work, proofRunRel)
			if _, err := os.Lstat(path); err == nil {
				require.NoError(t, os.Rename(path, moved))
			}
			require.NoError(t, os.Symlink(moved, path))
			err := ProofRun(t.Context(), proofRunRel, lock, fakeEmbedder{}, fakeDatabase{}, options, unusedOpener)
			require.Equal(t, "unsafe_path", ProofFailureCode(err))
		})
	}
}

func TestProofRun_ModeMustMatchSnapshot(t *testing.T) {
	work, options := proofRunFixture(t, true)
	lock := holdRelease(t, work, proofRunRel)
	options.TrialRetrieval4 = false
	err := ProofRun(t.Context(), proofRunRel, lock, fakeEmbedder{}, fakeDatabase{}, options, unusedOpener)
	require.Equal(t, "build", ProofFailureCode(err))
	require.NoDirExists(t, filepath.Join(work, proofRunRel, "parse"))
}

func TestProofRun_KeepsCodedCauses(t *testing.T) {
	for _, code := range []string{"binding", "cleanup", "restore", "runtime", "locked", "internal"} {
		t.Run(code, func(t *testing.T) {
			work, options := proofRunFixture(t, false)
			lock := holdRelease(t, work, proofRunRel)
			err := ProofRun(t.Context(), proofRunRel, lock, fakeEmbedder{}, fakeDatabase{failure: errors.Join(errors.New("invented"), codedFailure(code))}, options, unusedOpener)
			var coded ProofCoded
			require.ErrorAs(t, err, &coded)
			require.Equal(t, code, coded.ProofCode())
		})
	}
	t.Run("cancelled", func(t *testing.T) {
		work, options := proofRunFixture(t, false)
		lock := holdRelease(t, work, proofRunRel)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		err := ProofRun(ctx, proofRunRel, lock, fakeEmbedder{}, fakeDatabase{}, options, unusedOpener)
		require.Equal(t, "cancelled", ProofFailureCode(err))
	})
	t.Run("missing dependencies", func(t *testing.T) {
		work, options := proofRunFixture(t, false)
		lock := holdRelease(t, work, proofRunRel)
		require.Equal(t, "internal", ProofFailureCode(ProofRun(t.Context(), proofRunRel, lock, nil, fakeDatabase{}, options, unusedOpener)))
		require.Equal(t, "internal", ProofFailureCode(ProofRun(t.Context(), proofRunRel, lock, fakeEmbedder{}, nil, options, unusedOpener)))
		require.Equal(t, "internal", ProofFailureCode(ProofRun(t.Context(), proofRunRel, lock, fakeEmbedder{}, fakeDatabase{}, options, nil)))
		require.NoDirExists(t, filepath.Join(work, proofRunRel, "parse"))
	})
}

type failingEvaluation struct {
	fakeDatabase
	failure error
}

func (d failingEvaluation) Evaluate(context.Context, EvaluationRequest) (EvaluationResult, error) {
	return EvaluationResult{}, d.failure
}

type failingCheck struct {
	fakeEmbedder
	failure error
}

func (e failingCheck) Check(context.Context) error { return e.failure }

func TestProofRun_KeepsCodedEvaluationAndEmbedderCauses(t *testing.T) {
	for _, tc := range []struct {
		name     string
		embedder Embedder
		database Database
		code     string
	}{
		{"evaluation", fakeEmbedder{}, failingEvaluation{failure: codedFailure("restore")}, "restore"},
		{"evaluation behind a static error", fakeEmbedder{}, failingEvaluation{failure: errors.Join(staticEvaluationError("invented"), codedFailure("cleanup"))}, "cleanup"},
		{"document embedder", failingCheck{failure: codedFailure("runtime")}, fakeDatabase{}, "runtime"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work, options := proofRunFixture(t, false)
			lock := holdRelease(t, work, proofRunRel)
			err := ProofRun(t.Context(), proofRunRel, lock, tc.embedder, tc.database, options, unusedOpener)
			var coded ProofCoded
			require.ErrorAs(t, err, &coded)
			require.Equal(t, tc.code, coded.ProofCode())
		})
	}
}

func TestRunWithOptions_OrdinaryLockUnchanged(t *testing.T) {
	work := fixture(t)
	require.NoError(t, testRun(t.Context(), proofRunRel, io.Discard))
	require.False(t, releaseContended(t, work, proofRunRel))
	holdRelease(t, work, proofRunRel)
	err := testRun(t.Context(), proofRunRel, io.Discard)
	require.ErrorIs(t, err, unix.EWOULDBLOCK)
	require.ErrorContains(t, err, "release locked")
	require.True(t, releaseContended(t, work, proofRunRel))
}
