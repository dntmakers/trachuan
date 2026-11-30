package build

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSnapshotReader_RejectsReorderedCheckerRegistry(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(root, "sources"), 0700))
	first := "checkers:\n  - checker_recipe: claude\n  - checker_recipe: openai\n"
	reordered := "checkers:\n  - checker_recipe: openai\n  - checker_recipe: claude\n"
	path := filepath.Join(root, "sources", "frameworks.yaml")
	require.NoError(t, os.WriteFile(path, []byte(first), 0600))
	newReader := func() *snapshotParseInputs {
		return &snapshotParseInputs{dir: root, outputs: map[string]string{"sources/frameworks.yaml": digest([]byte(first))}, files: map[string][]byte{}, hashes: map[string]string{}, loaded: map[string]bool{}}
	}
	data, err := newReader().read("sources/frameworks.yaml", false)
	require.NoError(t, err)
	require.Equal(t, first, string(data))
	require.NoError(t, os.WriteFile(path, []byte(reordered), 0600))
	_, err = newReader().read("sources/frameworks.yaml", false)
	require.ErrorContains(t, err, "snapshot input changed")
}
