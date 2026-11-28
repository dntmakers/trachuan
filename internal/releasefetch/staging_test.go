//go:build darwin

package releasefetch

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestStaging_WithdrawFailureKeepsCompleteOutput(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(base, "result")
	s, err := newStaging(target)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"manifest.json", "manifest.sigstore.json", "corpus.dump"} {
		f, createErr := s.create(name)
		if createErr != nil {
			t.Fatal(createErr)
		}
		if _, writeErr := f.WriteString(name); writeErr != nil {
			t.Fatal(writeErr)
		}
		if closeErr := f.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
	}
	s.syncParent = func(*os.File) error { return errors.New("sync failed") }
	s.withdraw = func(int, string, string) error { return errors.New("rename failed") }
	err = s.publish()
	if err == nil || !strings.Contains(err.Error(), "published but parent sync failed") {
		t.Fatalf("unclear failure: %v", err)
	}
	if err = s.close(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"manifest.json", "manifest.sigstore.json", "corpus.dump"} {
		data, readErr := os.ReadFile(filepath.Join(target, name))
		if readErr != nil || string(data) != name {
			t.Fatalf("output incomplete: %s", name)
		}
	}
}

func TestStaging_CleanupFailureLeavesNoOutput(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(base, "result")
	s, err := newStaging(target)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"manifest.json", "manifest.sigstore.json", "corpus.dump"} {
		f, createErr := s.create(name)
		if createErr != nil {
			t.Fatal(createErr)
		}
		if closeErr := f.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
	}
	s.syncParent = func(*os.File) error { return errors.New("sync failed") }
	called := false
	s.removeEntries = func(fd, _ int) error {
		called = true
		if _, statErr := os.Lstat(target); !os.IsNotExist(statErr) {
			t.Error("cleanup ran while output was visible")
		}
		if removeErr := unix.Unlinkat(fd, "manifest.json", 0); removeErr != nil {
			return removeErr
		}
		return errors.New("cleanup failed")
	}
	if err = s.publish(); err == nil || !called {
		t.Fatal("cleanup failure not reported")
	}
	if _, err = os.Lstat(target); !os.IsNotExist(err) {
		t.Fatal("partial output remains visible")
	}
	s.removeEntries = removeStagedEntries
	if err = s.close(); err != nil {
		t.Fatal(err)
	}
}

func TestStaging_DoesNotRemoveReplacementOnSyncFailure(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(base, "result")
	moved := filepath.Join(base, "moved")
	s, err := newStaging(target)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"manifest.json", "manifest.sigstore.json", "corpus.dump"} {
		f, createErr := s.create(name)
		if createErr != nil {
			t.Fatal(createErr)
		}
		if closeErr := f.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
	}
	s.syncParent = func(*os.File) error {
		if renameErr := os.Rename(target, moved); renameErr != nil {
			return renameErr
		}
		if mkdirErr := os.Mkdir(target, 0700); mkdirErr != nil {
			return mkdirErr
		}
		if writeErr := os.WriteFile(filepath.Join(target, "keep"), []byte("safe"), 0600); writeErr != nil {
			return writeErr
		}
		return errors.New("sync failed")
	}
	if err = s.publish(); err == nil {
		t.Fatal("accepted parent sync failure")
	}
	if err = s.close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(target, "keep"))
	if err != nil || string(data) != "safe" {
		t.Fatal("removed replacement directory")
	}
}

func TestStaging_RollsBackAfterParentSyncFailure(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(base, "result")
	s, err := newStaging(target)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"manifest.json", "manifest.sigstore.json", "corpus.dump"} {
		f, createErr := s.create(name)
		if createErr != nil {
			t.Fatal(createErr)
		}
		if closeErr := f.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
	}
	s.syncParent = func(*os.File) error { return errors.New("injected sync failure") }
	cleaned := false
	s.removeEntries = func(fd, depth int) error {
		cleaned = true
		if _, statErr := os.Lstat(target); !os.IsNotExist(statErr) {
			t.Error("cleanup ran before output was withdrawn")
		}
		return removeStagedEntries(fd, depth)
	}
	if err = s.publish(); err == nil || !cleaned {
		t.Fatal("accepted parent sync failure")
	}
	if err = s.close(); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Lstat(target); !os.IsNotExist(err) {
		t.Fatal("published output remains")
	}
	again, err := newStaging(target)
	if err != nil {
		t.Fatalf("cannot retry: %v", err)
	}
	if err = again.close(); err != nil {
		t.Fatal(err)
	}
}

func TestStaging_CleanupDoesNotFollowSymlinks(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(base, "keep")
	if err = os.WriteFile(keep, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := newStaging(filepath.Join(base, "result"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(keep, filepath.Join(s.path, "unexpected")); err != nil {
		t.Fatal(err)
	}
	if err = s.close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(keep)
	if err != nil || string(data) != "keep" {
		t.Fatal("cleanup followed symlink")
	}
}

func TestStaging_RejectsAndRemovesUnexpectedEntry(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s, err := newStaging(filepath.Join(base, "result"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"manifest.json", "manifest.sigstore.json", "corpus.dump"} {
		f, createErr := s.create(name)
		if createErr != nil {
			t.Fatal(createErr)
		}
		if closeErr := f.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
	}
	if err = os.WriteFile(filepath.Join(s.path, "unexpected"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = s.publish(); err == nil {
		t.Fatal("published unexpected file")
	}
	if err = s.close(); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(base)
	if err != nil || len(entries) != 0 {
		t.Fatal("partial staging remains")
	}
}

func TestStaging_UsesPrivateAWSConfig(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s, err := newStaging(filepath.Join(base, "out"))
	if err != nil {
		t.Fatal(err)
	}
	path, err := s.awsConfig("ap-singapore-1")
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("unsafe AWS config")
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "addressing_style = path") || !strings.Contains(string(data), "region = ap-singapore-1") {
		t.Fatal("missing AWS configuration")
	}
	if err = s.close(); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("AWS config left after cleanup")
	}
}

func TestStaging_RejectsWritableParent(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(base, 0770); err != nil {
		t.Fatal(err)
	}
	s, err := newStaging(filepath.Join(base, "release"))
	if err == nil {
		_ = s.close()
		t.Fatal("accepted group-writable output parent")
	}
}
func TestStaging_PublishesWithoutReplacement(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(base, "release")
	s, err := newStaging(target)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := s.close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	for _, name := range []string{"manifest.json", "manifest.sigstore.json", "corpus.dump"} {
		f, createErr := s.create(name)
		if createErr != nil {
			t.Fatal(createErr)
		}
		if _, err = f.Write([]byte(name)); err != nil {
			t.Fatal(err)
		}
		if err = f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if err = s.publish(); err != nil {
		t.Fatal(err)
	}
	if _, err = newStaging(target); err == nil {
		t.Fatal("accepted existing output")
	}
	for _, name := range []string{"manifest.json", "manifest.sigstore.json", "corpus.dump"} {
		if _, err = os.Stat(filepath.Join(target, name)); err != nil {
			t.Fatal(err)
		}
	}
}
func TestStaging_RefusesSymlinkAndCleansFailure(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err = os.Symlink(base, link); err != nil {
		t.Fatal(err)
	}
	if _, err = newStaging(filepath.Join(link, "output")); err == nil {
		t.Fatal("accepted symlink")
	}
	s, err := newStaging(filepath.Join(base, "output"))
	if err != nil {
		t.Fatal(err)
	}
	f, err := s.create("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	if err = s.close(); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "link" {
		t.Fatal("staging left partial output")
	}
}
