package cli

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/parse"
	"github.com/stretchr/testify/require"
)

func prepareFrameworkSnapshotFixture(t *testing.T, work string) build.RunOptions {
	t.Helper()
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("FRAMEWORKS_SOURCE_DIR", filepath.Join(root, "source"))
	t.Setenv("FRAMEWORKS_WORK_DIR", work)
	require.NoError(t, os.Mkdir("sources", 0700))
	require.NoError(t, os.Mkdir("source", 0700))
	data := []byte(`{"catalog":{"groups":[{"id":"aa","title":"invented"}]}}`)
	require.NoError(t, os.WriteFile("source/catalog.json", data, 0600))
	//nolint:misspell // Registry fields follow the design.
	registry := fmt.Sprintf("frameworks:\n  - code: fw-alpha\n    version: v1\n    name: Invented\n    publisher: Invented\n    language: en\n    access: free\n    licence_kind: cc0\n    licence_url: https://example.invalid/license\n    ordinal: 1\n    citation_scheme: oscal-catalog\n    parser: nist-oscal-800-53\n    expected_controls: 1\n    files:\n      - path: catalog.json\n        sha256: %x\n        size: %d\n        role: catalog\n        format: oscal-json\n", sha256.Sum256(data), len(data))
	require.NoError(t, os.WriteFile("sources/frameworks.yaml", []byte(registry), 0600))
	options := newFrameworkBuildOptions(build.NewLazyPDFRuntime(t.Context()), parse.Default())
	var err error
	options.Config, err = build.ConfigFromEnv()
	require.NoError(t, err)
	return options
}

func writeFrameworkSnapshotFixture(t *testing.T, work, rel, mode string) {
	t.Helper()
	require.Equal(t, "ordinary", mode)
	options := prepareFrameworkSnapshotFixture(t, work)
	_ = build.RunWithOptions(t.Context(), rel, io.Discard, nil, nil, options)
	require.FileExists(t, filepath.Join(work, rel, "snapshot", "manifest.json"))
}
