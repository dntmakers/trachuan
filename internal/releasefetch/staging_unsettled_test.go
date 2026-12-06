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

func filledStaging(t *testing.T) (*staging, string, string) {
	t.Helper()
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
	return s, base, target
}

func TestStaging_SyncFailureWithWithdrawIsNotUnsettled(t *testing.T) {
	s, _, target := filledStaging(t)
	s.withdraw = renameExclusive
	err := s.publish()
	var unsettled *OutputUnsettledError
	if err == nil || errors.As(err, &unsettled) {
		t.Fatalf("want plain sync error, got %v", err)
	}
	if err = s.close(); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Lstat(target); !os.IsNotExist(err) {
		t.Fatal("output remains")
	}
	again, err := newStaging(target)
	if err != nil {
		t.Fatalf("cannot retry: %v", err)
	}
	if err = again.close(); err != nil {
		t.Fatal(err)
	}
}

func TestStaging_BothFailCleanupSucceedsRemovesOutput(t *testing.T) {
	s, base, target := filledStaging(t)
	calls := 0
	s.syncParent = func(*os.File) error {
		calls++
		if calls == 1 {
			return errors.New("sync failed")
		}
		return nil
	}
	err := s.publish()
	var unsettled *OutputUnsettledError
	if !errors.As(err, &unsettled) || !unsettled.Cleaned {
		t.Fatalf("want cleaned unsettled error, got %v", err)
	}
	for _, want := range []string{"cannot sync output parent", "cannot withdraw published directory"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q lacks %q", err, want)
		}
	}
	if strings.Contains(err.Error(), base) {
		t.Fatal("error leaks path")
	}
	if _, err = os.Lstat(target); !os.IsNotExist(err) {
		t.Fatal("output remains")
	}
	if err = s.close(); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(base)
	if err != nil || len(entries) != 0 {
		t.Fatal("staging left entries")
	}
	again, err := newStaging(target)
	if err != nil {
		t.Fatalf("cannot retry: %v", err)
	}
	if err = again.close(); err != nil {
		t.Fatal(err)
	}
}

func TestStaging_BothFailCleanupFailsLeavesUnusableOutput(t *testing.T) {
	s, base, target := filledStaging(t)
	s.removeEntries = func(fd, _ int) error {
		if removeErr := unix.Unlinkat(fd, "corpus.dump", 0); removeErr != nil {
			return removeErr
		}
		return errors.New("cleanup failed")
	}
	err := s.publish()
	var unsettled *OutputUnsettledError
	if !errors.As(err, &unsettled) || unsettled.Cleaned {
		t.Fatalf("want uncleaned unsettled error, got %v", err)
	}
	if strings.Contains(err.Error(), base) {
		t.Fatal("error leaks path")
	}
	if _, statErr := os.Lstat(filepath.Join(target, "manifest.json")); !os.IsNotExist(statErr) {
		t.Fatal("manifest still readable")
	}
	if checkStagedEntriesForKind(int(s.dir.Fd()), false) == nil || checkStagedEntriesForKind(int(s.dir.Fd()), true) == nil {
		t.Fatal("reader would accept remaining output")
	}
	if err = s.close(); err != nil {
		t.Fatal(err)
	}
	if _, err = newStaging(target); err == nil {
		t.Fatal("accepted existing unusable output")
	}
}

func TestStaging_BothFailEveryCleanupStepFails(t *testing.T) {
	s, _, target := filledStaging(t)
	s.invalidate = func(int) error { return errors.New("cannot invalidate published directory") }
	s.removeEntries = func(int, int) error { return errors.New("cleanup failed") }
	err := s.publish()
	var unsettled *OutputUnsettledError
	if !errors.As(err, &unsettled) || unsettled.Cleaned {
		t.Fatalf("want uncleaned unsettled error, got %v", err)
	}
	for _, want := range []string{"cannot invalidate published directory", "cleanup failed", "cleanup incomplete"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q lacks %q", err, want)
		}
	}
	if err = s.close(); err != nil {
		t.Fatal(err)
	}
	if _, err = newStaging(target); err == nil {
		t.Fatal("accepted existing output")
	}
}

func TestStaging_BothFailLeavesReplacementOnFinalRemoval(t *testing.T) {
	s, base, target := filledStaging(t)
	moved := filepath.Join(base, "moved")
	s.removeEntries = func(fd, depth int) error {
		if removeErr := removeStagedEntries(fd, depth); removeErr != nil {
			return removeErr
		}
		if renameErr := os.Rename(target, moved); renameErr != nil {
			return renameErr
		}
		if mkdirErr := os.Mkdir(target, 0700); mkdirErr != nil {
			return mkdirErr
		}
		return os.WriteFile(filepath.Join(target, "keep"), []byte("safe"), 0600)
	}
	err := s.publish()
	var unsettled *OutputUnsettledError
	if !errors.As(err, &unsettled) || unsettled.Cleaned {
		t.Fatalf("want uncleaned unsettled error, got %v", err)
	}
	if err = s.close(); err != nil {
		t.Fatal(err)
	}
	if data, readErr := os.ReadFile(filepath.Join(target, "keep")); readErr != nil || string(data) != "safe" {
		t.Fatal("removed replacement directory")
	}
}

func TestStaging_ReplacementBeforeRollbackIsUnsettled(t *testing.T) {
	s, base, target := filledStaging(t)
	s.syncParent = func(*os.File) error {
		if renameErr := os.Rename(target, filepath.Join(base, "moved")); renameErr != nil {
			return renameErr
		}
		if mkdirErr := os.Mkdir(target, 0700); mkdirErr != nil {
			return mkdirErr
		}
		return errors.New("sync failed")
	}
	err := s.publish()
	var unsettled *OutputUnsettledError
	if !errors.As(err, &unsettled) || unsettled.Cleaned {
		t.Fatalf("want uncleaned unsettled error, got %v", err)
	}
	if err = s.close(); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Lstat(target); err != nil {
		t.Fatal("removed replacement directory")
	}
}

func TestStaging_BothFailEntriesRemovedButParentSyncFailsIsNotCleaned(t *testing.T) {
	s, base, target := filledStaging(t)
	err := s.publish()
	var unsettled *OutputUnsettledError
	if !errors.As(err, &unsettled) || unsettled.Cleaned || !strings.Contains(err.Error(), "cannot sync output parent after cleanup") {
		t.Fatalf("want uncleaned unsettled error, got %v", err)
	}
	if _, err = os.Lstat(target); !os.IsNotExist(err) {
		t.Fatal("output remains")
	}
	if err = s.close(); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(base)
	if err != nil || len(entries) != 0 {
		t.Fatal("staging left entries")
	}
}

func TestStaging_BothFailDirectorySyncFailsIsNotCleaned(t *testing.T) {
	s, _, target := filledStaging(t)
	calls := 0
	s.syncParent = func(*os.File) error {
		calls++
		if calls == 1 {
			return errors.New("sync failed")
		}
		return nil
	}
	s.syncDir = func(*os.File) error { return errors.New("dir sync failed") }
	err := s.publish()
	var unsettled *OutputUnsettledError
	if !errors.As(err, &unsettled) || unsettled.Cleaned || !strings.Contains(err.Error(), "cannot sync emptied output directory") {
		t.Fatalf("want uncleaned unsettled error, got %v", err)
	}
	if _, err = os.Lstat(target); !os.IsNotExist(err) {
		t.Fatal("output remains")
	}
	if err = s.close(); err != nil {
		t.Fatal(err)
	}
}

func TestStaging_MovedOutputLosesManifestBeforeIdentityCheck(t *testing.T) {
	s, base, target := filledStaging(t)
	moved := filepath.Join(base, "moved")
	s.syncParent = func(*os.File) error {
		if renameErr := os.Rename(target, moved); renameErr != nil {
			return renameErr
		}
		return errors.New("sync failed")
	}
	err := s.publish()
	var unsettled *OutputUnsettledError
	if !errors.As(err, &unsettled) || unsettled.Cleaned {
		t.Fatalf("want uncleaned unsettled error, got %v", err)
	}
	if _, statErr := os.Lstat(filepath.Join(moved, "manifest.json")); !os.IsNotExist(statErr) {
		t.Fatal("moved directory keeps manifest")
	}
	if err = s.close(); err != nil {
		t.Fatal(err)
	}
}

func TestStaging_InvalidatesBeforeIdentityCheck(t *testing.T) {
	s, _, target := filledStaging(t)
	order := []string{}
	s.invalidate = func(fd int) error {
		order = append(order, "invalidate")
		if _, statErr := os.Lstat(filepath.Join(target, "manifest.json")); statErr != nil {
			t.Error("manifest missing before invalidate")
		}
		return unlinkManifest(fd)
	}
	s.withdraw = func(int, string, string) error {
		order = append(order, "withdraw")
		return errors.New("rename failed")
	}
	if err := s.publish(); err == nil {
		t.Fatal("accepted failure")
	}
	if len(order) != 2 || order[0] != "invalidate" {
		t.Fatalf("order = %v", order)
	}
	if err := s.close(); err != nil {
		t.Fatal(err)
	}
}
