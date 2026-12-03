package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFrameworksOutput_UnclassifiedBuild(t *testing.T) {
	t.Setenv("FRAMEWORKS_SOURCE_DIR", "")
	t.Setenv("FRAMEWORKS_WORK_DIR", "")
	t.Chdir(t.TempDir())
	var out, errout bytes.Buffer
	code := Run(context.Background(), []string{"frameworks", "build", "20990101"}, &out, &errout)
	require.Equal(t, 1, code)
	require.Equal(t, "frameworks build started\n", out.String())
	require.Empty(t, errout.String())
}

func TestFrameworksOutput_PublicBuild(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("HOME", root)
	t.Setenv("TMPDIR", root)
	t.Setenv("FRAMEWORKS_SOURCE_DIR", filepath.Join(root, "source"))
	t.Setenv("FRAMEWORKS_WORK_DIR", filepath.Join(root, "work"))
	t.Setenv("CORPUS_EMBEDDER_URL", "")
	require.NoError(t, os.Mkdir("sources", 0700))
	require.NoError(t, os.Mkdir("source", 0700))
	data := []byte(`{"catalog":{"groups":[{"id":"aa","title":"invented"}]}}`)
	require.NoError(t, os.WriteFile("source/catalog.json", data, 0600))
	reg := fmt.Sprintf("frameworks:\n  - code: fw-alpha\n    version: v1\n    name: Invented\n    publisher: Invented\n    language: en\n    access: free\n    licence_kind: cc0\n    licence_url: https://example.invalid/license\n    ordinal: 1\n    citation_scheme: oscal-catalog\n    parser: nist-oscal-800-53\n    expected_controls: 1\n    files:\n      - path: catalog.json\n        sha256: %x\n        size: %d\n        role: catalog\n        format: oscal-json\n", sha256.Sum256(data), len(data)) //nolint:misspell // Match registry field names.
	require.NoError(t, os.WriteFile("sources/frameworks.yaml", []byte(reg), 0600))
	var out, errout bytes.Buffer
	require.Equal(t, 1, Run(context.Background(), []string{"frameworks", "build", "20990101"}, &out, &errout))
	require.Contains(t, out.String(), "snapshot complete\n")
	require.NotEmpty(t, errout.String())
}

func TestFrameworksOutput_PrivateDiagnostics(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.Chmod(root, 0700))
	t.Setenv("HOME", root)
	t.Setenv("FRAMEWORKS_WORK_DIR", root)
	t.Setenv("FRAMEWORKS_SOURCE_DIR", "")
	var out, errout bytes.Buffer
	require.Equal(t, 1, Run(context.Background(), []string{"frameworks", "build", "20990101"}, &out, &errout))
	require.Equal(t, "frameworks build started\n", out.String())
	require.Empty(t, errout.String())
	files, err := filepath.Glob(filepath.Join(root, "diagnostics", "*.log"))
	require.NoError(t, err)
	if runtime.GOOS != "darwin" {
		require.Empty(t, files)
		return
	}
	require.Len(t, files, 1)
	require.Regexp(t, `^[0-9]{8}T[0-9]{6}\.[0-9]{9}Z-[0-9a-f]{32}\.log$`, filepath.Base(files[0]))
	info, err := os.Stat(files[0])
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), info.Mode().Perm())
	data, err := os.ReadFile(files[0])
	require.NoError(t, err)
	require.Contains(t, string(data), "FRAMEWORKS_SOURCE_DIR is required")
}

func TestFrameworksOutput_UnsafeDiagnosticsDropped(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.Chmod(root, 0700))
	target := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("FRAMEWORKS_WORK_DIR", root)
	t.Setenv("FRAMEWORKS_SOURCE_DIR", "")
	require.NoError(t, os.Symlink(target, filepath.Join(root, "diagnostics")))
	var out, errout bytes.Buffer
	require.Equal(t, 1, Run(context.Background(), []string{"frameworks", "build", "20990101"}, &out, &errout))
	require.Equal(t, "frameworks build started\n", out.String())
	require.Empty(t, errout.String())
	entries, err := os.ReadDir(target)
	require.NoError(t, err)
	require.Empty(t, entries)
}

func TestFrameworksOutput_OCRPrivateDiagnostics(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.Chmod(root, 0700))
	t.Setenv("HOME", root)
	t.Setenv("FRAMEWORKS_WORK_DIR", root)
	var out, errout bytes.Buffer
	require.Equal(t, 1, Run(context.Background(), []string{"frameworks", "ocr", "--abandon", "invalid"}, &out, &errout))
	require.Empty(t, out.String())
	require.Empty(t, errout.String())
	files, err := filepath.Glob(filepath.Join(root, "diagnostics", "*.log"))
	require.NoError(t, err)
	if runtime.GOOS != "darwin" {
		require.Empty(t, files)
		return
	}
	require.Len(t, files, 1)
	data, err := os.ReadFile(files[0])
	require.NoError(t, err)
	require.Contains(t, string(data), "invalid OCR attempt ID")
}

func TestFrameworksOutput_OCRCommands(t *testing.T) {
	for _, args := range [][]string{
		{"frameworks", "ocr", "init", "--work-root", "relative"},
		{"frameworks", "ocr", "--abandon", "invented"},
	} {
		var out, errout bytes.Buffer
		require.Equal(t, 1, Run(context.Background(), args, &out, &errout))
		require.Empty(t, out.String())
		require.Empty(t, errout.String())
	}
}
