package ocr

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func reviewFixture(t *testing.T) (*ledger, *boundCheck, string, string) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	managed, work := filepath.Join(root, "managed"), filepath.Join(root, "work")
	for _, p := range []string{managed, work} {
		if err = os.Mkdir(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err = initializeLedger(managed, work, time.Now()); err != nil {
		t.Fatal(err)
	}
	l, err := openLedgerWithContext(context.Background(), managed, work, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	b := &boundCheck{binding: waiverBinding{Code: "example", Version: "1", PDFSHA256: strings.Repeat("a", 64), CheckManifestSHA256: strings.Repeat("b", 64)}, result: &validatedCheck{}}
	return l, b, managed, work
}

func TestReviewQueue_ReuseSyncsFileAndDirectory(t *testing.T) {
	l, b, _, work := reviewFixture(t)
	if err := publishReviewQueue(l, b); err != nil {
		t.Fatal(err)
	}
	fileSync, dirSync := syncFile, syncDirectory
	defer func() { syncFile, syncDirectory = fileSync, dirSync }()
	var events []string
	dirInfo, err := os.Stat(filepath.Join(work, "ocr", "review"))
	if err != nil {
		t.Fatal(err)
	}
	syncFile = func(f *os.File) error {
		if f.Name() == b.binding.CheckManifestSHA256+".json" {
			events = append(events, "file")
		}
		return fileSync(f)
	}
	syncDirectory = func(f *os.File) error {
		if info, err := f.Stat(); err == nil && os.SameFile(info, dirInfo) {
			events = append(events, "directory")
		}
		return dirSync(f)
	}
	if err := publishReviewQueue(l, b); err != nil {
		t.Fatal(err)
	}
	if strings.Join(events, ",") != "file,directory,file" {
		t.Fatalf("reuse sync order: %v", events)
	}
}

func TestReviewQueue_RejectsSyncedDirectory(t *testing.T) {
	l, b, _, work := reviewFixture(t)
	dir := filepath.Join(work, "ocr", "review")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".dropbox"), []byte("marker"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := publishReviewQueue(l, b); err == nil {
		t.Fatal("accepted synced review directory")
	}
	opened, _, err := recoveryDirectory(dir)
	if opened != nil {
		_ = opened.Close()
	}
	if err == nil {
		t.Fatal("listed synced review directory during recovery")
	}
}

func TestReviewQueue_RecoveryRemovesTemporary(t *testing.T) {
	l, b, managed, work := reviewFixture(t)
	if err := publishReviewQueue(l, b); err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(work, "ocr", "review", ".ocr-state-"+strings.Repeat("a", 32))
	if err := os.WriteFile(tmp, []byte("partial"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := openLedgerWithContext(context.Background(), managed, work, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close() }()
	if _, err := os.Lstat(tmp); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temporary remains: %v", err)
	}
}

func TestReviewQueue_ExclusivePublicationRace(t *testing.T) {
	l, b, _, work := reviewFixture(t)
	original := renamePublished
	defer func() { renamePublished = original }()
	name := b.binding.CheckManifestSHA256 + ".json"
	renamePublished = func(fd int, from, to string, replace bool) error {
		if to == name {
			f, err := unix.Openat(fd, to, unix.O_CREAT|unix.O_EXCL|unix.O_WRONLY, 0600)
			if err != nil {
				return err
			}
			if _, err = unix.Write(f, []byte("conflict")); err != nil {
				_ = unix.Close(f)
				return err
			}
			if err = unix.Close(f); err != nil {
				return err
			}
		}
		return original(fd, from, to, replace)
	}
	if err := publishReviewQueue(l, b); err == nil {
		t.Fatal("accepted competing queue")
	}
	got, err := os.ReadFile(filepath.Join(work, "ocr", "review", name))
	if err != nil || string(got) != "conflict" {
		t.Fatalf("conflict overwritten: %q %v", got, err)
	}
}
