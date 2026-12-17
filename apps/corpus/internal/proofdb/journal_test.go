//go:build frameworksproof

package proofdb

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"danny.vn/trachuan/internal/releaseverify"
	"github.com/stretchr/testify/require"
)

func TestJournal_PersistsUniqueSlotsAndEntries(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("private filesystem ACL checks require Darwin")
	}
	work, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.Chmod(work, 0700))
	id := "0123456789abcdef0123456789abcdef"
	require.NoError(t, os.MkdirAll(filepath.Join(work, "proof", id), 0700))
	root, err := releaseverify.OpenPrivateDirectory(work)
	require.NoError(t, err)
	require.NoError(t, root.Close())
	proofDir, err := releaseverify.OpenPrivateDirectory(filepath.Join(work, "proof", id))
	require.NoError(t, err)
	require.NoError(t, proofDir.Close())
	j, err := openJournal(work, id)
	require.NoError(t, err)
	slot, err := j.nextSlot()
	require.NoError(t, err)
	entry, err := newEntry(work, id, "20990101", "fedcba9876543210fedcba9876543210", slot)
	require.NoError(t, err)
	require.NoError(t, j.record(entry))
	records, err := j.entries()
	require.NoError(t, err)
	require.Equal(t, []journalEntry{entry}, records)
	require.NoError(t, j.close())
	j, err = openJournal(work, id)
	require.NoError(t, err)
	defer func() { require.NoError(t, j.close()) }()
	next, err := j.nextSlot()
	require.NoError(t, err)
	require.Greater(t, next, slot)
	records, err = j.entries()
	require.NoError(t, err)
	require.Equal(t, []journalEntry{entry}, records)
}
