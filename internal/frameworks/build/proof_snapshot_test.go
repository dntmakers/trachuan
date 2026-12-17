package build

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/lawinput"
	"danny.vn/trachuan/internal/frameworks/parse"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

func TestSignableVerifier_NoRunStep(t *testing.T) {
	data, err := os.ReadFile("release_mode.go")
	require.NoError(t, err)
	require.False(t, strings.Contains(string(data), "runStep("))
}

func TestProofSnapshot_LockCodeOnlyForContention(t *testing.T) {
	opts := RunOptions{proofSnapshot: true}
	require.Equal(t, "locked", ProofFailureCode(opts.lockFailure(unix.EWOULDBLOCK)))
	require.Equal(t, "internal", ProofFailureCode(opts.lockFailure(unix.EIO)))
	require.Equal(t, "unsafe_path", ProofFailureCode(proofFailure("snapshot", lawinput.ErrUnsafePath)))
}

func TestProofSnapshot_FailureCodes(t *testing.T) {
	for _, tc := range []struct{ name, want string }{{"locked", "locked"}, {"cancelled", "cancelled"}, {"capture", "snapshot"}} {
		t.Run(tc.name, func(t *testing.T) {
			work := fixture(t)
			ctx := t.Context()
			opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}
			switch tc.name {
			case "locked":
				base := filepath.Join(work, "20990101")
				require.NoError(t, os.MkdirAll(base, 0700))
				fd, err := unix.Open(filepath.Join(base, ".lock"), unix.O_CREAT|unix.O_RDWR, 0600)
				require.NoError(t, err)
				t.Cleanup(func() { _ = unix.Close(fd) })
				require.NoError(t, unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB))
			case "cancelled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			case "capture":
				opts.OCRCapture = &fakeCapture{failure: errors.New("invented")}
			}
			err := ProofSnapshot(ctx, "20990101", opts)
			require.Equal(t, tc.want, ProofFailureCode(err))
		})
	}
}

func TestProofSnapshot_RejectsLinkedPrivateInput(t *testing.T) {
	fixture(t)
	source := os.Getenv("FRAMEWORKS_SOURCE_DIR")
	path := filepath.Join(source, "trachuan", "titles.csv")
	require.NoError(t, os.Remove(path))
	require.NoError(t, os.Symlink(filepath.Join(source, "fw-alpha.json"), path))
	err := ProofSnapshot(t.Context(), "20990101", RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}})
	require.Equal(t, "unsafe_path", ProofFailureCode(err))
}

func TestProofSnapshot_RejectsSyncedSource(t *testing.T) {
	fixture(t)
	source := filepath.Join(os.Getenv("HOME"), "Dropbox", "source")
	require.NoError(t, os.MkdirAll(source, 0700))
	t.Setenv("FRAMEWORKS_SOURCE_DIR", source)
	err := ProofSnapshot(t.Context(), "20990101", RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}})
	require.Equal(t, "unsafe_path", ProofFailureCode(err))
}

func TestProofSnapshot_SignabilityRequiresSnapshot(t *testing.T) {
	work := fixture(t)
	base := filepath.Join(work, "20990101")
	require.NoError(t, os.MkdirAll(base, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(base, ".run-mode"), []byte("ordinary\n"), 0600))
	require.Error(t, CheckSignableMode(t.Context(), base, RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}, fakeEmbedder{}))
}

func TestProofSnapshot_OrdinaryAndLegacy(t *testing.T) {
	work := fixture(t)
	const rel = "20990101"
	require.NoError(t, testRun(t.Context(), rel, io.Discard))
	base := filepath.Join(work, rel)
	require.NoError(t, CheckSignableMode(t.Context(), base, RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}, fakeEmbedder{}))
	require.NoError(t, os.Remove(filepath.Join(base, ".run-mode")))
	require.NoError(t, CheckSignableMode(t.Context(), base, RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}, fakeEmbedder{}))
	require.NoError(t, os.WriteFile(filepath.Join(base, "build", "frameworks.dump"), []byte("changed"), 0600))
	require.Error(t, CheckSignableMode(t.Context(), base, RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}, fakeEmbedder{}))
}

func TestProofSnapshot_BaselineFence(t *testing.T) {
	work := fixture(t)
	const rel = "20990101"
	opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}
	require.NoError(t, ProofSnapshot(t.Context(), rel, opts))
	base := filepath.Join(work, rel)
	marker, err := os.ReadFile(filepath.Join(base, ".run-mode"))
	require.NoError(t, err)
	require.Equal(t, "proof-retrieval-2\n", string(marker))
	m := readRows[manifest](t, filepath.Join(base, "snapshot/manifest.json"))[0]
	require.Equal(t, digest(marker), *m.Inputs[".run-mode"])
	require.NoDirExists(t, filepath.Join(base, "parse"))
	for _, trial := range []bool{false, true} {
		opts.TrialRetrieval4 = trial
		require.Error(t, RunWithOptions(t.Context(), rel, io.Discard, fakeEmbedder{}, nil, opts))
	}
	require.Error(t, CheckSignableMode(t.Context(), base, RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}, fakeEmbedder{}))
	require.NoError(t, os.Remove(filepath.Join(base, ".run-mode")))
	require.Error(t, CheckSignableMode(t.Context(), base, RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}, fakeEmbedder{}))
	require.NoError(t, os.WriteFile(filepath.Join(base, ".run-mode"), []byte("ordinary\n"), 0600))
	require.Error(t, CheckSignableMode(t.Context(), base, RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}, fakeEmbedder{}))
}
