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

func TestFrameworksAbandon_RefusesNonCanonicalWorkRoot(t *testing.T) {
	base, err := build.CheckedDirectory(t.TempDir())
	require.NoError(t, err)
	work, link := filepath.Join(base, "work"), filepath.Join(base, "link")
	require.NoError(t, os.MkdirAll(filepath.Join(work, "ocr"), 0700))
	require.NoError(t, os.Symlink(work, link))
	ledger := filepath.Join(work, "ocr", "ledger.jsonl")
	require.NoError(t, os.WriteFile(ledger, []byte("invented\n"), 0600))
	t.Chdir(base)
	for _, tc := range []struct {
		name, input string
		refused     bool
	}{
		{"link", link, true},
		{"trailing separator", work + "/", true},
		{"parent step", work + "/../work", true},
		{"relative", "work", false},
		{"relative link", "link", true},
		{"relative trailing separator", "work/", true},
		{"relative parent step", "work/../work", true},
		{"canonical", work, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			started := filepath.Join(t.TempDir(), "child")
			t.Setenv("FRAMEWORKS_WORK_DIR_CHILD_PATH", started)
			t.Setenv("FRAMEWORKS_WORK_DIR", tc.input)
			var out, errout bytes.Buffer
			status := Run(context.Background(), []string{"frameworks", "ocr", "--abandon", "0123456789abcdef0123456789abcdef"}, &out, &errout)
			require.Empty(t, out.String())
			require.Empty(t, errout.String())
			data, err := os.ReadFile(ledger)
			require.NoError(t, err)
			require.Equal(t, "invented\n", string(data))
			if !tc.refused {
				require.Zero(t, status)
				received, err := os.ReadFile(started)
				require.NoError(t, err)
				require.Equal(t, work, string(received))
				return
			}
			require.Equal(t, 1, status)
			require.NoFileExists(t, started)
			require.True(t, diagnosticContains(t, work, "OCR work root is not canonical"))
		})
	}
}
