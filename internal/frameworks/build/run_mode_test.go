package build

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"github.com/stretchr/testify/require"
)

func TestRunMode_InterruptedBuild(t *testing.T) {
	for _, trial := range []bool{false, true} {
		t.Run(map[bool]string{true: "trial", false: "ordinary"}[trial], func(t *testing.T) {
			work := fixture(t)
			const rel = "20990101"
			base := filepath.Join(work, rel)
			opts := RunOptions{TrialRetrieval4: trial, ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}
			var out bytes.Buffer
			run := func() error {
				out.Reset()
				return testRunWithOptions(t.Context(), rel, &out, fakeEmbedder{}, nil, opts)
			}
			require.ErrorContains(t, run(), "database builder unavailable")
			require.DirExists(t, filepath.Join(base, "embed"))
			require.NoDirExists(t, filepath.Join(base, "build"))
			leftovers, err := filepath.Glob(filepath.Join(base, ".tmp-build-*"))
			require.NoError(t, err)
			require.Len(t, leftovers, 1)
			opts.TrialRetrieval4 = !trial
			require.ErrorContains(t, run(), "run mode")
			require.Empty(t, out.String())
			require.DirExists(t, leftovers[0])
			opts.TrialRetrieval4 = trial
			require.ErrorContains(t, run(), "database builder unavailable")
			require.Contains(t, out.String(), "embed skipped")
			require.NoDirExists(t, leftovers[0])
			require.NoError(t, os.Remove(filepath.Join(base, ".run-mode")))
			for _, mode := range []bool{true, false} {
				opts.TrialRetrieval4 = mode
				require.ErrorContains(t, run(), "run mode")
				require.Empty(t, out.String())
				require.NoFileExists(t, filepath.Join(base, ".run-mode"))
			}
		})
	}
}

func TestRunMode_SealedLegacyBuild(t *testing.T) {
	work := fixture(t)
	const rel = "20990101"
	base := filepath.Join(work, rel)
	require.NoError(t, testRun(t.Context(), rel, io.Discard))
	marker := filepath.Join(base, ".run-mode")
	refuseTrial := func() {
		t.Helper()
		opts := RunOptions{ParserTable: parse.Default(), TrialRetrieval4: true, OCRCapture: &fakeCapture{}}
		var out bytes.Buffer
		require.ErrorContains(t, testRunWithOptions(t.Context(), rel, &out, fakeEmbedder{}, nil, opts), "run mode")
		require.Empty(t, out.String())
	}
	refuseTrial()
	require.NoError(t, os.Remove(marker))
	refuseTrial()
	dump := filepath.Join(base, "build/frameworks.dump")
	raw, err := os.ReadFile(dump)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(dump, []byte("altered"), 0600))
	require.Error(t, testRun(t.Context(), rel, io.Discard))
	require.NoFileExists(t, marker)
	require.NoError(t, os.WriteFile(dump, raw, 0600))
	temp := filepath.Join(base, ".tmp-run-mode")
	require.NoError(t, os.WriteFile(temp, nil, 0600))
	var out bytes.Buffer
	require.NoError(t, testRun(t.Context(), rel, &out))
	require.Contains(t, out.String(), "build skipped")
	require.FileExists(t, marker)
	require.NoFileExists(t, temp)
	refuseTrial()
}

type changeModeAfterSnapshot struct{ base string }

func (w changeModeAfterSnapshot) Write(b []byte) (int, error) {
	if string(b) == "snapshot complete\n" {
		if err := os.WriteFile(filepath.Join(w.base, ".run-mode"), []byte("ordinary\n"), 0600); err != nil {
			return 0, err
		}
	}
	return len(b), nil
}

func TestRunMode_BoundBeforeSnapshotAndCheckedAtEachStep(t *testing.T) {
	work := fixture(t)
	const rel = "20990101"
	base := filepath.Join(work, rel)
	opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}, TrialRetrieval4: true}
	err := testRunWithOptions(context.Background(), rel, changeModeAfterSnapshot{base}, fakeEmbedder{}, nil, opts)
	require.ErrorContains(t, err, "run mode")
	require.DirExists(t, filepath.Join(base, "snapshot"))
	require.NoDirExists(t, filepath.Join(base, "parse"))
	m := readRows[manifest](t, filepath.Join(base, "snapshot/manifest.json"))[0]
	require.NotNil(t, m.Inputs[".run-mode"])
	require.Equal(t, digest([]byte("trial-retrieval-4\n")), *m.Inputs[".run-mode"])
	opts.TrialRetrieval4 = false
	require.ErrorContains(t, testRunWithOptions(t.Context(), rel, io.Discard, fakeEmbedder{}, nil, opts), "run mode")
	require.NoDirExists(t, filepath.Join(base, "parse"))
}

func TestRunMode_MissingOrCorruptState(t *testing.T) {
	work := fixture(t)
	const rel = "20990101"
	base := filepath.Join(work, rel)
	require.NoError(t, os.MkdirAll(base, 0700))
	opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}, TrialRetrieval4: true}
	marker := filepath.Join(base, ".run-mode")
	for _, value := range []string{"", "unknown\n", "trial-retrieval-4\nextra"} {
		require.NoError(t, os.WriteFile(marker, []byte(value), 0600))
		require.ErrorContains(t, testRunWithOptions(t.Context(), rel, io.Discard, fakeEmbedder{}, nil, opts), ".run-mode")
		require.NoDirExists(t, filepath.Join(base, "snapshot"))
	}
	require.NoError(t, os.Remove(marker))
	require.NoError(t, os.Mkdir(filepath.Join(base, ".tmp-snapshot-crash"), 0700))
	require.ErrorContains(t, testRunWithOptions(t.Context(), rel, io.Discard, fakeEmbedder{}, nil, opts), "run mode")
	require.DirExists(t, filepath.Join(base, ".tmp-snapshot-crash"))
}

func TestRunMode_InterruptedMarkerPublication(t *testing.T) {
	for _, trial := range []bool{false, true} {
		t.Run(map[bool]string{true: "trial", false: "ordinary"}[trial], func(t *testing.T) {
			work := fixture(t)
			const rel = "20990101"
			base := filepath.Join(work, rel)
			require.NoError(t, os.MkdirAll(base, 0700))
			temp := filepath.Join(base, ".tmp-run-mode")
			require.NoError(t, os.WriteFile(temp, nil, 0600))
			opts := RunOptions{TrialRetrieval4: trial, ParserTable: parse.Default(), OCRCapture: &fakeCapture{failure: context.Canceled}}
			err := testRunWithOptions(t.Context(), rel, io.Discard, fakeEmbedder{}, nil, opts)
			require.ErrorIs(t, err, context.Canceled)
			require.NoFileExists(t, temp)
			marker := filepath.Join(base, ".run-mode")
			data, err := os.ReadFile(marker)
			require.NoError(t, err)
			require.Equal(t, map[bool]string{true: "trial-retrieval-4\n", false: "ordinary\n"}[trial], string(data))
			info, err := os.Stat(marker)
			require.NoError(t, err)
			require.Equal(t, os.FileMode(0600), info.Mode().Perm())
		})
	}
}

func TestRunMode_RetrySyncsVisibleMarkerBeforeSnapshot(t *testing.T) {
	for _, trial := range []bool{false, true} {
		t.Run(map[bool]string{true: "trial", false: "ordinary"}[trial], func(t *testing.T) {
			work := fixture(t)
			const rel = "20990101"
			base := filepath.Join(work, rel)
			capture := &fakeCapture{failure: context.Canceled}
			opts := RunOptions{TrialRetrieval4: trial, ParserTable: parse.Default(), OCRCapture: capture}
			opts.syncRunDir = func(dir string) error {
				resolved, resolveErr := filepath.EvalSymlinks(base)
				require.NoError(t, resolveErr)
				require.Equal(t, resolved, dir)
				_, err := os.Lstat(filepath.Join(dir, ".run-mode"))
				if os.IsNotExist(err) {
					return syncDirectory(dir)
				}
				require.NoError(t, err)
				return io.ErrUnexpectedEOF
			}
			run := func() error { return testRunWithOptions(t.Context(), rel, io.Discard, fakeEmbedder{}, nil, opts) }
			for range 2 {
				require.ErrorIs(t, run(), io.ErrUnexpectedEOF)
				require.FileExists(t, filepath.Join(base, ".run-mode"))
				leftovers, err := filepath.Glob(filepath.Join(base, ".tmp-snapshot-*"))
				require.NoError(t, err)
				require.Empty(t, leftovers)
				require.Zero(t, capture.calls)
			}
			opts.syncRunDir = nil
			require.ErrorIs(t, run(), context.Canceled)
			require.Equal(t, 1, capture.calls)
		})
	}
}
