package sgcache

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestStore_SyncsParentsOnCreationAndExisting(t *testing.T) {
	root := testRoot(t)
	for _, round := range []string{"create", "existing"} {
		t.Run(round, func(t *testing.T) {
			var seen []identity
			syncDir := func(fd int) error {
				var st unix.Stat_t
				if err := unix.Fstat(fd, &st); err != nil {
					return err
				}
				seen = append(seen, identity{uint64(st.Dev), st.Ino})
				return unix.Fsync(fd)
			}
			if _, err := openStore(root, "trials", "one", syncDir); err != nil {
				t.Fatal(err)
			}
			paths := []string{root, filepath.Join(root, "trials"), filepath.Join(root, "trials", "one")}
			if len(seen) != len(paths) {
				t.Fatalf("synced %d parents, want %d", len(seen), len(paths))
			}
			for i, path := range paths {
				var st unix.Stat_t
				if err := unix.Stat(path, &st); err != nil {
					t.Fatal(err)
				}
				if seen[i] != (identity{uint64(st.Dev), st.Ino}) {
					t.Fatalf("wrong parent synced at %s", path)
				}
			}
		})
	}
}

func TestStore_PropagatesParentSyncFailure(t *testing.T) {
	root := testRoot(t)
	expected := errors.New("sync failed")
	for _, round := range []string{"create", "existing"} {
		t.Run(round, func(t *testing.T) {
			if _, err := openStore(root, "production", "", func(int) error { return expected }); !errors.Is(err, expected) {
				t.Fatalf("sync: %v", err)
			}
		})
	}
}

func TestObject_VerifiesInstalledDestination(t *testing.T) {
	root := testRoot(t)
	store, err := Open(root, "production", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, race := range []bool{false, true} {
		if race {
			entries, readErr := os.ReadDir(filepath.Join(root, "production", "objects"))
			if readErr != nil {
				t.Fatal(readErr)
			}
			for _, entry := range entries {
				if removeErr := os.Remove(filepath.Join(root, "production", "objects", entry.Name())); removeErr != nil {
					t.Fatal(removeErr)
				}
			}
		}
		corruptInstall := func(dir int, temp, name string) error {
			if race {
				if writeErr := os.WriteFile(filepath.Join(root, "production", "objects", name), []byte("jello"), 0600); writeErr != nil {
					return writeErr
				}
				return unix.EEXIST
			}
			if installErr := install(dir, temp, name); installErr != nil {
				return installErr
			}
			return os.WriteFile(filepath.Join(root, "production", "objects", name), []byte("jello"), 0600)
		}
		if _, putErr := store.put(context.Background(), []byte("hello"), corruptInstall); !errors.Is(putErr, ErrCorrupt) {
			t.Fatalf("race=%v installed object: %v", race, putErr)
		}
	}
}
