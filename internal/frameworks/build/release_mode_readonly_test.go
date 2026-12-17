package build

import (
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"github.com/stretchr/testify/require"
)

func releaseTreeHash(t *testing.T, base string) [32]byte {
	t.Helper()
	h := sha256.New()
	err := filepath.WalkDir(base, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(base, path)
		if err != nil {
			return err
		}
		if rel == ".lock" {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if _, err = fmt.Fprintf(h, "%q %v\n", rel, info.Mode()); err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(h, "%x\n", sha256.Sum256(data))
		return err
	})
	require.NoError(t, err)
	var sum [32]byte
	copy(sum[:], h.Sum(nil))
	return sum
}

func TestSignableVerifier_RefusalDoesNotModifyRelease(t *testing.T) {
	for _, tc := range []string{"unsealed snapshot", "legacy unsealed step", "legacy changed dump"} {
		t.Run(tc, func(t *testing.T) {
			work := fixture(t)
			const rel = "20990101"
			require.NoError(t, testRun(t.Context(), rel, io.Discard))
			base := filepath.Join(work, rel)
			switch tc {
			case "unsealed snapshot":
				require.NoError(t, os.Remove(filepath.Join(base, "snapshot", "manifest.json")))
			case "legacy unsealed step":
				require.NoError(t, os.Remove(filepath.Join(base, ".run-mode")))
				require.NoError(t, os.Remove(filepath.Join(base, "parse", "manifest.json")))
			case "legacy changed dump":
				require.NoError(t, os.Remove(filepath.Join(base, ".run-mode")))
				require.NoError(t, os.WriteFile(filepath.Join(base, "build", "frameworks.dump"), []byte("changed"), 0600))
			}
			before := releaseTreeHash(t, base)
			opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}
			require.Error(t, CheckSignableMode(t.Context(), base, opts, fakeEmbedder{}))
			require.Equal(t, before, releaseTreeHash(t, base))
		})
	}
}
