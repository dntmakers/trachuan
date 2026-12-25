//go:build integration

package build

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
	"github.com/stretchr/testify/require"
)

type cancelSnapshot struct {
	*fakeCapture
	cancel context.CancelFunc
}

func (c cancelSnapshot) Capture(ctx context.Context, req OCRCaptureRequest) ([]CapturedFile, error) {
	files, err := c.fakeCapture.Capture(ctx, req)
	c.cancel()
	return files, err
}

func interruptTrialSnapshot(t *testing.T, base string) {
	t.Helper()
	const path = "sources/frameworks.yaml"
	original, err := os.ReadFile(path)
	require.NoError(t, err)
	editRegistry(t, func(reg *registry.Registry) { reg.Frameworks[0].Name = "Invented trial name" })
	goldenInput(t, "titles.csv", "code,version,citation,title\nfw-alpha,v1,A-2,Invented trial title\n")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	capture := cancelSnapshot{&fakeCapture{selection: []byte("trial only")}, cancel}
	opts := RunOptions{TrialRetrieval4: true, ParserTable: parse.Default(), OCRCapture: capture}
	require.ErrorIs(t, testRunWithOptions(ctx, filepath.Base(base), io.Discard, fakeEmbedder{}, nil, opts), context.Canceled)
	require.NoDirExists(t, filepath.Join(base, "snapshot"))
	temp, err := filepath.Glob(filepath.Join(base, ".tmp-snapshot-*"))
	require.NoError(t, err)
	require.Len(t, temp, 1)
	for _, name := range []string{".run-mode", "sources/frameworks.yaml", "trachuan/titles.csv", "ocr/selection.jsonl"} {
		require.FileExists(t, filepath.Join(temp[0], name))
	}
	require.NoError(t, os.WriteFile(filepath.Join(base, ".run-mode"), []byte("ordinary\n"), 0600))
	require.NoError(t, os.WriteFile(path, original, 0600))
}

func ordinaryFixtureHashes(t *testing.T, interrupted bool) map[string]string {
	t.Helper()
	const rel = "20990101"
	base := filepath.Join(fixture(t), rel)
	if interrupted {
		interruptTrialSnapshot(t, base)
	}
	_, opener := inventedCalibration(t)
	goldenInput(t, "titles.csv", "code,version,citation,title\nfw-alpha,v1,A,Family\nfw-alpha,v1,A-2,Control\nfw-alpha,v1,A-2(1),Child\n")
	floors := "baselines:\n" + floorEntry(50, "")
	goldenInput(t, "floors.yaml", floors)
	require.NoError(t, os.WriteFile("sources/frameworks-floors.yaml", []byte(floors), 0600))
	db := sourceTestDatabase{conn: frameworkDB(t)}
	opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}
	require.NoError(t, testRunWithOptions(t.Context(), rel, io.Discard, fakeEmbedder{}, fourDatabase{db}, opts, opener))
	require.True(t, readRows[EvaluationReport](t, filepath.Join(base, "evaluate/report.json"))[0].QualityPass)
	leftovers, err := filepath.Glob(filepath.Join(base, ".tmp-*"))
	require.NoError(t, err)
	require.Empty(t, leftovers)
	export, err := OrderedExport(t.Context(), db.conn)
	require.NoError(t, err)
	hashes := map[string]string{"OrderedExport": digest(export)}
	require.NoError(t, filepath.WalkDir(base, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return walkErr
		}
		name, relErr := filepath.Rel(base, path)
		if relErr != nil {
			return relErr
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		hashes[name] = digest(data)
		return nil
	}))
	return hashes
}

func TestRunMode_InterruptedSnapshotLeavesNoTrialInputs(t *testing.T) {
	var fresh, retried map[string]string
	t.Run("fresh", func(t *testing.T) { fresh = ordinaryFixtureHashes(t, false) })
	t.Run("retried", func(t *testing.T) { retried = ordinaryFixtureHashes(t, true) })
	require.NotEmpty(t, fresh)
	require.Equal(t, fresh, retried)
}
