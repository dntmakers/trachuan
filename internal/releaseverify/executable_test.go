package releaseverify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"danny.vn/trachuan/internal/testwait"

	"golang.org/x/sys/unix"
)

func TestManaged_RejectsForeignOwner(t *testing.T) {
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = unix.Close(fd) }()
	var info unix.Stat_t
	if err := unix.Fstat(fd, &info); err != nil {
		t.Fatal(err)
	}
	if info.Uid == uint32(os.Getuid()) {
		t.Skip("no foreign-owned root directory")
	}
	if err := checkOwned(fd, unix.S_IFDIR, uint32(info.Mode)&07777, false); err == nil {
		t.Fatal("accepted foreign owner")
	}
}

func TestRoot_RejectsFIFOWithoutBlocking(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("managed roots require macOS ACL inspection")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m, err := openManaged(root, true)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	path := filepath.Join(m.path, "trusted_root.json")
	if err := unix.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := m.root(false); done <- err }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("accepted FIFO")
		}
	case <-testwait.Context(t, context.Background()).Done():
		t.Fatal("blocked opening FIFO")
	}
}

func TestExecutable_RejectsFIFOWithoutBlocking(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("executable ACL inspection requires macOS")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "fifo")
	if err := unix.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- stagePinned(path, filepath.Join(root, "copy"), "bad") }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("accepted FIFO")
		}
	case <-testwait.Context(t, context.Background()).Done():
		t.Fatal("blocked opening FIFO")
	}
}

func TestExecutable_StagesOnlyPinnedOutsideWorktrees(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("executable ACL inspection requires macOS")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(root, "cosign")
	if err := os.WriteFile(src, []byte("binary"), 0700); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("binary"))
	pin := hex.EncodeToString(sum[:])
	if err := stagePinned(src, filepath.Join(root, "copy"), pin); err != nil {
		t.Fatal(err)
	}
	if err := stagePinned(src, filepath.Join(root, "bad"), "bad"); err == nil {
		t.Fatal("accepted wrong hash")
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(src, link); err != nil {
		t.Fatal(err)
	}
	if err := stagePinned(link, filepath.Join(root, "copy2"), pin); err == nil {
		t.Fatal("accepted symlink")
	}
	work := filepath.Join(root, "work")
	if err := os.Mkdir(work, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, ".git"), []byte("gitdir"), 0600); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(work, "cosign")
	if err := os.WriteFile(inside, []byte("binary"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := stagePinned(inside, filepath.Join(root, "copy3"), pin); err == nil {
		t.Fatal("accepted worktree path")
	}
}
