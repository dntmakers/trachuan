package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"github.com/stretchr/testify/require"
)

func TestFrameworksAbandon_RefusesNonCanonicalWorkRoot(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		absolute    bool
		refused     bool
	}{
		{"link", "link", true, true},
		{"trailing separator", "work/", true, true},
		{"parent step", "work/../work", true, true},
		{"relative", "work", false, false},
		{"relative link", "link", false, true},
		{"relative trailing separator", "work/", false, true},
		{"relative parent step", "work/../work", false, true},
		{"canonical", "work", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, err := build.CheckedDirectory(t.TempDir())
			require.NoError(t, err)
			work := filepath.Join(base, "work")
			require.NoError(t, os.MkdirAll(filepath.Join(work, "ocr"), 0700))
			require.NoError(t, os.Symlink(work, filepath.Join(base, "link")))
			ledger := filepath.Join(work, "ocr", "ledger.jsonl")
			require.NoError(t, os.WriteFile(ledger, []byte("invented\n"), 0600))
			t.Chdir(base)
			input := tc.input
			if tc.absolute {
				input = base + "/" + input
			}
			started := filepath.Join(t.TempDir(), "child")
			t.Setenv("FRAMEWORKS_WORK_DIR_CHILD_PATH", started)
			t.Setenv("FRAMEWORKS_WORK_DIR", input)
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
			if runtime.GOOS != "darwin" {
				return
			}
			require.True(t, diagnosticContains(t, work, "OCR work root is not canonical"))
		})
	}
}
