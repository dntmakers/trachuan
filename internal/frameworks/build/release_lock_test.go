//go:build frameworksproof

package build

import (
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/releaseverify"
	"github.com/stretchr/testify/require"
)

func TestProofSnapshot_RejectsDanglingAndLoopingReleaseLinks(t *testing.T) {
	for _, target := range []string{"missing", "20990101"} {
		t.Run(target, func(t *testing.T) {
			work := fixture(t)
			require.NoError(t, os.MkdirAll(work, 0700))
			require.NoError(t, os.Symlink(target, filepath.Join(work, "20990101")))
			opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}
			err := testProofSnapshot(t.Context(), "20990101", opts)
			require.Equal(t, "unsafe_path", ProofFailureCode(err))
			_, lock, err := OpenRelease(work, "20990101", false)
			if lock != nil {
				_ = lock.Close()
			}
			require.Equal(t, "unsafe_path", ProofFailureCode(err))
		})
	}
}

func TestOpenRelease_RejectsHardLinkedLock(t *testing.T) {
	work, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	base := filepath.Join(work, "20990101")
	require.NoError(t, os.Mkdir(base, 0700))
	lock := filepath.Join(base, ".lock")
	require.NoError(t, os.WriteFile(lock, nil, 0600))
	require.NoError(t, os.Link(lock, filepath.Join(work, "other")))
	for _, create := range []bool{false, true} {
		_, file, err := OpenRelease(work, "20990101", create)
		if file != nil {
			_ = file.Close()
		}
		require.Error(t, err)
		require.Equal(t, "unsafe_path", ProofFailureCode(err))
	}
}

func TestOpenRelease_UnsafePaths(t *testing.T) {
	for _, scenario := range []string{"release link", "release mode", "lock link", "lock mode", "lock read-only", "lock directory"} {
		t.Run(scenario, func(t *testing.T) {
			work, err := filepath.EvalSymlinks(t.TempDir())
			require.NoError(t, err)
			rel := filepath.Join(work, "20990101")
			if scenario == "release link" {
				target := filepath.Join(work, "target")
				require.NoError(t, os.Mkdir(target, 0700))
				require.NoError(t, os.Symlink(target, rel))
			} else {
				require.NoError(t, os.Mkdir(rel, 0700))
				lock := filepath.Join(rel, ".lock")
				switch scenario {
				case "release mode":
					require.NoError(t, os.Chmod(rel, 0755))
				case "lock link":
					require.NoError(t, os.Symlink(filepath.Join(rel, "target"), lock))
				case "lock mode":
					require.NoError(t, os.WriteFile(lock, nil, 0644))
					require.NoError(t, os.Chmod(lock, 0644))
				case "lock read-only":
					require.NoError(t, os.WriteFile(lock, nil, 0600))
					require.NoError(t, os.Chmod(lock, 0400))
				case "lock directory":
					require.NoError(t, os.Mkdir(lock, 0700))
				}
			}
			_, file, err := OpenRelease(work, "20990101", false)
			if file != nil {
				_ = file.Close()
			}
			require.Error(t, err)
			require.Equal(t, "unsafe_path", ProofFailureCode(err))
		})
	}
	require.Equal(t, "unsafe_path", ProofFailureCode(releaseverify.ErrUnsafePath))
}
