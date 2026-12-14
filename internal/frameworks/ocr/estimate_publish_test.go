package ocr

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"golang.org/x/sys/unix"
)

func estimateTestWork(t *testing.T) string {
	t.Helper()
	requireOCRFS(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(root, "work")
	if err := os.Mkdir(work, 0700); err != nil {
		t.Fatal(err)
	}
	return work
}

func testEstimate(t *testing.T) Estimate {
	t.Helper()
	estimate, err := NewEstimate("example", "2025", strings.Repeat("a", 64), 1, parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	return estimate
}

func TestEstimate_PublishAfterSync(t *testing.T) {
	work := estimateTestWork(t)
	original := syncFile
	t.Cleanup(func() { syncFile = original })
	syncFile = func(f *os.File) error {
		files, err := filepath.Glob(filepath.Join(work, "ocr-estimates", "*.json"))
		if err != nil {
			return err
		}
		if len(files) != 0 {
			return errors.New("estimate visible before file sync")
		}
		temps, err := filepath.Glob(filepath.Join(work, "ocr-estimates", ".ocr-state-*"))
		if err != nil || len(temps) != 1 {
			return errors.New("missing temporary estimate")
		}
		other, err := os.Open(temps[0])
		if err != nil {
			return err
		}
		defer func() { _ = other.Close() }()
		lockErr := unix.Flock(int(other.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if !errors.Is(lockErr, unix.EWOULDBLOCK) && !errors.Is(lockErr, unix.EAGAIN) {
			return errors.New("temporary estimate is not locked")
		}
		return original(f)
	}
	if err := WriteEstimate(context.Background(), work, testEstimate(t), parse.Default()); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(work, "ocr-estimates", "*.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("files %v: %v", files, err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{32}\.json$`).MatchString(filepath.Base(files[0])) {
		t.Fatalf("invalid name %s", files[0])
	}
	info, err := os.Stat(files[0])
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("mode: %v %v", info, err)
	}
}

func TestEstimate_SyncFailureLeavesNoEstimate(t *testing.T) {
	work := estimateTestWork(t)
	original := syncFile
	t.Cleanup(func() { syncFile = original })
	syncFile = func(*os.File) error { return errors.New("sync failed") }
	if err := WriteEstimate(context.Background(), work, testEstimate(t), parse.Default()); err == nil {
		t.Fatal("accepted sync failure")
	}
	files, err := filepath.Glob(filepath.Join(work, "ocr-estimates", "*.json"))
	if err != nil || len(files) != 0 {
		t.Fatalf("published %v: %v", files, err)
	}
}

func TestEstimate_DirectorySyncFailureLeavesNoEstimate(t *testing.T) {
	work := estimateTestWork(t)
	original := syncDirectory
	t.Cleanup(func() { syncDirectory = original })
	calls := 0
	syncDirectory = func(f *os.File) error {
		calls++
		if calls == 2 {
			return errors.New("directory sync failed")
		}
		return original(f)
	}
	if err := WriteEstimate(context.Background(), work, testEstimate(t), parse.Default()); err == nil {
		t.Fatal("accepted directory sync failure")
	}
	files, err := filepath.Glob(filepath.Join(work, "ocr-estimates", "*.json"))
	if err != nil || len(files) != 0 {
		t.Fatalf("published %v: %v", files, err)
	}
}

func TestEstimate_CleanupOnlyUnlockedTemps(t *testing.T) {
	work := estimateTestWork(t)
	dir := filepath.Join(work, "ocr-estimates")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(dir, ".ocr-state-"+strings.Repeat("a", 32))
	locked := filepath.Join(dir, ".ocr-state-"+strings.Repeat("b", 32))
	for _, name := range []string{stale, locked} {
		if err := os.WriteFile(name, []byte("partial"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	f, err := os.OpenFile(locked, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	if err = WriteEstimate(context.Background(), work, testEstimate(t), parse.Default()); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale temp remains: %v", err)
	}
	if _, err = os.Stat(locked); err != nil {
		t.Fatalf("locked temp removed: %v", err)
	}
}
