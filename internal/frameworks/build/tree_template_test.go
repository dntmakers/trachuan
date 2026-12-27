package build

import (
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

const completedRel = "20990101"

type treeEntry struct {
	path string
	mode fs.FileMode
	data []byte
}

type treeStore struct {
	mu    sync.Mutex
	trees map[string][]treeEntry
}

var completedTrees = &treeStore{trees: map[string][]treeEntry{}}

func (s *treeStore) get(name string) []treeEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.trees[name]
}

func (s *treeStore) put(name string, entries []treeEntry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.trees[name] = entries
}

func completedFixture(t *testing.T) string {
	t.Helper()
	return completedFixtureFloors(t, "")
}

func completedFixtureFloors(t *testing.T, floors string) string {
	t.Helper()
	work := fixture(t)
	if floors != "" {
		require.NoError(t, os.WriteFile("sources/frameworks-floors.yaml", []byte(floors), 0600))
	}
	completeOnce(t, work, "floors:"+floors, func() error {
		return testRun(context.Background(), completedRel, io.Discard)
	})
	return work
}

func builtFixture(t *testing.T) string {
	t.Helper()
	work := completedFixture(t)
	require.NoError(t, os.RemoveAll(filepath.Join(work, completedRel, "evaluate")))
	return work
}

func completeOnce(t *testing.T, work, name string, run func() error) {
	t.Helper()
	if entries := completedTrees.get(name); entries != nil {
		restoreTree(t, work, entries)
		return
	}
	require.NoError(t, run())
	completedTrees.put(name, captureTree(t, filepath.Dir(work), work))
}

func captureTree(t *testing.T, root, dir string) []treeEntry {
	t.Helper()
	realRoot, err := filepath.EvalSymlinks(root)
	require.NoError(t, err)
	rootSuffix := strings.TrimPrefix(realRoot, "/private")
	var entries []treeEntry
	require.NoError(t, filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		item := treeEntry{path: rel, mode: info.Mode()}
		if !entry.IsDir() {
			require.True(t, info.Mode().IsRegular(), rel)
			if item.data, err = os.ReadFile(path); err != nil {
				return err
			}
			require.NotContains(t, string(item.data), rootSuffix, rel)
		}
		entries = append(entries, item)
		return nil
	}))
	return entries
}

func restoreTree(t *testing.T, dir string, entries []treeEntry) {
	t.Helper()
	for _, entry := range entries {
		path := filepath.Join(dir, entry.path)
		if entry.mode.IsDir() {
			require.NoError(t, os.MkdirAll(path, 0700))
		} else {
			require.NoError(t, os.WriteFile(path, entry.data, 0600))
		}
		require.NoError(t, os.Chmod(path, entry.mode.Perm()))
	}
}
