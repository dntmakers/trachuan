package pgrestore

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestOpenDump_RejectsFIFOAndSymlink(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "fifo")
	if err := unix.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	if f, err := openDump(fifo, 0); err == nil {
		_ = f.Close()
		t.Fatal("FIFO accepted")
	}
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if f, err := openDump(link, 3); err == nil {
		_ = f.Close()
		t.Fatal("symlink accepted")
	}
}

func TestCopyVerified_DetachesSourceAndRejectsMismatch(t *testing.T) {
	source := filepath.Join(t.TempDir(), "source.dump")
	if err := os.WriteFile(source, []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	path, cleanup, err := CopyVerified(source, "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad", 3)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if err = os.WriteFile(source, []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "abc" {
		t.Fatalf("copy changed: %q %v", got, err)
	}
	if _, clean, err := CopyVerified(source, "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad", 3); err == nil {
		clean()
		t.Fatal("accepted wrong digest")
	}
}
