//go:build integration && frameworksproof

package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/testfixture"
	"github.com/stretchr/testify/require"
)

func workTreeDigest(t *testing.T, root string, outputRel ...string) [32]byte {
	t.Helper()
	hash := sha256.New()
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if len(outputRel) > 0 && (rel == filepath.Join(outputRel[0], "release") || rel == filepath.Join(outputRel[0], "release", "release.json")) {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if _, err = fmt.Fprintf(hash, "%q %v\n", rel, info.Mode()); err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			target, readErr := os.Readlink(path)
			if readErr != nil {
				return readErr
			}
			_, err = hash.Write([]byte(target))
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		_, err = hash.Write(data)
		return err
	})
	require.NoError(t, err)
	var result [32]byte
	copy(result[:], hash.Sum(nil))
	return result
}

func copyOrdinarySnapshot(t *testing.T, work, rel string) string {
	t.Helper()
	copyWork := t.TempDir()
	base := filepath.Join(copyWork, rel)
	require.NoError(t, os.Mkdir(base, 0700))
	source := filepath.Join(work, rel, "snapshot")
	target := filepath.Join(base, "snapshot")
	require.NoError(t, os.CopyFS(target, os.DirFS(source)))
	require.NoError(t, filepath.WalkDir(target, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return os.Chmod(path, 0700)
		}
		return os.Chmod(path, 0600)
	}))
	require.NoError(t, os.WriteFile(filepath.Join(base, ".run-mode"), []byte("ordinary\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(base, ".lock"), nil, 0600))
	t.Setenv("FRAMEWORKS_WORK_DIR", copyWork)
	return copyWork
}

func TestReleaseRow_WorkTreeIsStable(t *testing.T) {
	for _, scenario := range []string{"missing lock", "linked lock", "trial recipe", "unmarked ordinary"} {
		t.Run(scenario, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			conn, rel, builder, _ := frameworksRecipeDatabase(t)
			t.Setenv("CORPUS_BUILDER_DATABASE_URL", builder)
			work := t.TempDir()
			writeFrameworkSnapshotFixture(t, work, rel, "ordinary")
			bindFrameworkSnapshot(t, conn, work, rel)
			lock := filepath.Join(work, rel, ".lock")
			switch scenario {
			case "missing lock":
				require.NoError(t, os.Remove(lock))
			case "linked lock":
				require.NoError(t, os.Remove(lock))
				require.NoError(t, os.Symlink("missing", lock))
			case "trial recipe":
				recipes := testfixture.RecipeFixture(t, "retrieval", 4)
				_, err := conn.Exec(t.Context(), `UPDATE release SET retrieval_recipe=$1`, recipes["retrieval"])
				require.NoError(t, err)
			case "unmarked ordinary":
				require.NoError(t, os.Remove(filepath.Join(work, rel, ".run-mode")))
				t.Setenv("PATH", t.TempDir())
			}
			before := workTreeDigest(t, work)
			var out, stderr bytes.Buffer
			status := Run(t.Context(), []string{"frameworks", "release-row", rel}, &out, &stderr)
			if scenario == "unmarked ordinary" {
				require.Zero(t, status, stderr.String())
				require.FileExists(t, filepath.Join(work, rel, "release", "release.json"))
				require.Equal(t, before, workTreeDigest(t, work, rel))
			} else {
				require.NotZero(t, status)
				require.Equal(t, before, workTreeDigest(t, work))
			}
		})
	}
}

func TestReleaseRow_CopiedOrdinarySnapshotRefusesProofRows(t *testing.T) {
	for _, mode := range []string{"proof", "trial"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			conn, rel, builder, _ := frameworksRecipeDatabase(t)
			t.Setenv("CORPUS_BUILDER_DATABASE_URL", builder)
			proofWork := t.TempDir()
			options := prepareFrameworkSnapshotFixture(t, proofWork)
			options.TrialRetrieval4 = mode == "trial"
			require.NoError(t, build.ProofSnapshot(t.Context(), rel, options))
			raw, err := os.ReadFile(filepath.Join(proofWork, rel, "snapshot", "manifest.json"))
			require.NoError(t, err)
			manifestHash := sha256.Sum256(raw)
			manifestHex := hex.EncodeToString(manifestHash[:])
			encoded, err := json.Marshal(map[string]*string{"snapshot/manifest.json": &manifestHex})
			require.NoError(t, err)
			parseHash := sha256.Sum256(encoded)
			_, err = conn.Exec(t.Context(), `UPDATE release SET parse_input_hash=$1`, hex.EncodeToString(parseHash[:]))
			require.NoError(t, err)
			if mode == "trial" {
				recipes := testfixture.RecipeFixture(t, "retrieval", 4)
				_, err = conn.Exec(t.Context(), `UPDATE release SET retrieval_recipe=$1`, recipes["retrieval"])
				require.NoError(t, err)
			}
			work := t.TempDir()
			writeFrameworkSnapshotFixture(t, work, rel, "ordinary")
			work = copyOrdinarySnapshot(t, work, rel)
			before := workTreeDigest(t, work)
			var out, stderr bytes.Buffer
			require.NotZero(t, Run(t.Context(), []string{"frameworks", "release-row", rel}, &out, &stderr))
			require.Equal(t, before, workTreeDigest(t, work))
		})
	}
}
