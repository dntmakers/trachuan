package adminportal

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestLiveSocket(t *testing.T) {
	path := filepath.Join(t.TempDir(), "admin.sock")
	live, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = live.Close() })
	if l, listenErr := Listen(path); listenErr == nil {
		_ = l.Close()
		t.Fatal("live socket accepted")
	}
	conn, err := net.Dial("unix", path)
	if err != nil {
		t.Fatalf("original socket no longer accepts connections: %v", err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestSocketStale(t *testing.T) {
	path := filepath.Join(t.TempDir(), "admin.sock")
	stale, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	stale.SetUnlinkOnClose(false)
	if err = stale.Close(); err != nil {
		t.Fatal(err)
	}
	l, err := Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("target", path); err != nil {
		t.Fatal(err)
	}
	if l, listenErr := Listen(path); listenErr == nil {
		_ = l.Close()
		t.Fatal("symlink accepted")
	}
}

func TestListener_LockAndCleanup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "admin.sock")
	l, err := Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(path)
	if err != nil || info.Mode().Perm() != 0660 {
		t.Fatalf("socket mode: %v %v", info, err)
	}
	if second, secondErr := Listen(path); secondErr == nil {
		_ = second.Close()
		t.Fatal("second listener succeeded")
	}
	conn, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	if err = conn.Close(); err != nil {
		t.Fatal(err)
	}
	if err = l.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("socket remains: %v", err)
	}
}
