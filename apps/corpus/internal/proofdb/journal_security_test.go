//go:build frameworksproof

package proofdb

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"danny.vn/trachuan/internal/releaseverify"
	"github.com/stretchr/testify/require"
)

func TestJournal_RejectsSyncedWork(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("private filesystem ACL checks require Darwin")
	}
	home, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.Chmod(home, 0700))
	t.Setenv("HOME", home)
	work := filepath.Join(home, "Dropbox", "work")
	id := "0123456789abcdef0123456789abcdef"
	require.NoError(t, os.MkdirAll(filepath.Join(work, "proof", id), 0700))
	j, err := openJournal(work, id)
	if j != nil {
		_ = j.close()
	}
	require.Error(t, err)
}

func TestJournal_RejectsNestedSyncMarker(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("private filesystem ACL checks require Darwin")
	}
	work, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.Chmod(work, 0700))
	id := "0123456789abcdef0123456789abcdef"
	proofDir := filepath.Join(work, "proof", id)
	require.NoError(t, os.MkdirAll(proofDir, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(proofDir, ".dropbox"), []byte("marker"), 0600))
	j, err := openJournal(work, id)
	if j != nil {
		_ = j.close()
	}
	require.Error(t, err)
}

func TestJournal_RejectsSyncedCleanup(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("private filesystem ACL checks require Darwin")
	}
	work, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.Chmod(work, 0700))
	id := "0123456789abcdef0123456789abcdef"
	cleanup := filepath.Join(work, "proof", id, "cleanup")
	require.NoError(t, os.MkdirAll(cleanup, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(cleanup, ".dropbox"), []byte("marker"), 0600))
	j, err := openJournal(work, id)
	if j != nil {
		_ = j.close()
	}
	require.ErrorIs(t, err, releaseverify.ErrUnsafePath)
}

func TestJournal_RejectsChangedEntriesAndLinks(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("private filesystem ACL checks require Darwin")
	}
	work, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.Chmod(work, 0700))
	id := "0123456789abcdef0123456789abcdef"
	require.NoError(t, os.MkdirAll(filepath.Join(work, "proof", id), 0700))
	j, err := openJournal(work, id)
	require.NoError(t, err)
	defer func() { require.NoError(t, j.close()) }()
	slot, err := j.nextSlot()
	require.NoError(t, err)
	entry, err := newEntry(work, id, "20990101", "fedcba9876543210fedcba9876543210", slot)
	require.NoError(t, err)
	entry.Cluster = "1"
	require.NoError(t, j.record(entry))
	path := filepath.Join(work, "proof", id, "cleanup", "0.json")
	entry.Marker = "other"
	raw, err := json.Marshal(entry)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, append(raw, '\n'), 0600))
	_, err = j.entries()
	require.Error(t, err)
	entry, err = newEntry(work, id, "20990101", "fedcba9876543210fedcba9876543210", slot)
	require.NoError(t, err)
	entry.Name = "frameworks_20990101"
	raw, err = json.Marshal(entry)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, append(raw, '\n'), 0600))
	_, err = j.entries()
	require.Error(t, err)
	require.NoError(t, os.Remove(path))
	require.NoError(t, os.Symlink("next", path))
	_, err = j.entries()
	require.Error(t, err)
}
