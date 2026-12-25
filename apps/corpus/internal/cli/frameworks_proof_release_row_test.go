//go:build frameworksproof

package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"github.com/stretchr/testify/require"
)

func TestReleaseRow_RejectsMissingLock(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	work := t.TempDir()
	writeFrameworkSnapshotFixture(t, work, "20990101", "ordinary")
	require.NoError(t, os.Remove(filepath.Join(work, "20990101", ".lock")))
	var stderr bytes.Buffer
	code := runFrameworksReleaseRowWith(t.Context(), "20990101", work, &stderr, func(context.Context, string, string) ([]byte, error) { return []byte(`{}`), nil })
	require.NotZero(t, code)
	require.NoFileExists(t, filepath.Join(work, "20990101", ".lock"))
}

func TestProof_RefusedExportDoesNotCreateOutput(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	work := t.TempDir()
	writeFrameworkSnapshotFixture(t, work, "20990101", "ordinary")
	base := filepath.Join(work, "20990101")
	require.NoError(t, os.Remove(filepath.Join(base, "snapshot", "manifest.json")))
	var stderr bytes.Buffer
	code := runFrameworksReleaseRowWith(t.Context(), "20990101", work, &stderr, func(context.Context, string, string) ([]byte, error) { return []byte(`{}`), nil })
	require.NotZero(t, code)
	require.NoDirExists(t, filepath.Join(base, "release"))
}

func TestProof_BaselineNeverSignable(t *testing.T) {
	for _, tc := range []struct {
		name, mode, mutation string
		signable             bool
	}{
		{"proof", "proof", "", false},
		{"trial", "trial", "", false},
		{"proof marker removed", "proof", "removed", false},
		{"proof marker replaced", "proof", "replaced", false},
		{"trial marker removed", "trial", "removed", false},
		{"trial marker replaced", "trial", "replaced", false},
		{"proof snapshot and marker removed", "proof", "snapshot removed", false},
		{"ordinary", "ordinary", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			work := t.TempDir()
			if tc.mode == "ordinary" {
				writeFrameworkSnapshotFixture(t, work, "20990101", "ordinary")
			} else {
				options := prepareFrameworkSnapshotFixture(t, work)
				options.TrialRetrieval4 = tc.mode == "trial"
				require.NoError(t, build.ProofSnapshot(t.Context(), "20990101", options))
			}
			base := filepath.Join(work, "20990101")
			marker := filepath.Join(base, ".run-mode")
			switch tc.mutation {
			case "removed":
				require.NoError(t, os.Remove(marker))
			case "replaced":
				require.NoError(t, os.WriteFile(marker, []byte("ordinary\n"), 0600))
			case "snapshot removed":
				require.NoError(t, os.Remove(marker))
				require.NoError(t, os.RemoveAll(filepath.Join(base, "snapshot")))
			}
			var stderr bytes.Buffer
			called := false
			code := runFrameworksReleaseRowWith(t.Context(), "20990101", work, &stderr, func(context.Context, string, string) ([]byte, error) { called = true; return []byte(`{}`), nil })
			if tc.signable {
				require.Zero(t, code, stderr.String())
				require.True(t, called)
			} else {
				require.NotZero(t, code)
				require.False(t, called)
			}
		})
	}
}
