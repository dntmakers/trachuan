package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/parse"

	"github.com/stretchr/testify/require"
)

func TestCorrectionImport_Usage(t *testing.T) {
	var out, errout bytes.Buffer
	status := runCorrectionImport(context.Background(), nil, &out, &errout, parse.Default(), build.Config{}, nil)
	require.Equal(t, 2, status)
	require.Contains(t, errout.String(), "correction-import")
}

func TestCorrectionImport_SetupFailureWritesPrivateDiagnostic(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.Chmod(root, 0700))
	t.Setenv("HOME", root)
	t.Setenv("FRAMEWORKS_WORK_DIR", root)
	t.Setenv("FRAMEWORKS_SOURCE_DIR", "")
	var out, errout bytes.Buffer
	status := Run(context.Background(), []string{"frameworks", "ocr", "correction-import", "code", "version", "--run-id", "0123456789abcdef0123456789abcdef"}, &out, &errout)
	require.Equal(t, 1, status)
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
	require.Contains(t, string(data), "correction import failed: phase=safety")
	require.NotContains(t, string(data), root)
}
