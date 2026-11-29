package ocr

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSealedReader_Binding(t *testing.T) {
	requireOCRFS(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.Mkdir(filepath.Join(root, "ocr"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(root, "ocr", "data"), []byte("abc"), 0600))
	for _, tc := range []struct {
		name, path, digest string
		limit              int64
		ok                 bool
	}{
		{"match", "ocr/data", hashLine([]byte("abc")), 3, true},
		{"mismatch", "ocr/data", hashLine([]byte("other")), 3, false},
		{"unbound", "ocr/other", "", 3, false},
		{"over limit", "ocr/data", hashLine([]byte("abc")), 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader := sealedFileReader{root: root, bound: map[string]string{"ocr/data": tc.digest}}
			got, err := reader.read(tc.path, tc.limit)
			if tc.ok {
				require.NoError(t, err)
				require.Equal(t, []byte("abc"), got)
			} else {
				require.Error(t, err)
				require.Nil(t, got)
			}
		})
	}
}
