package admission

import (
	"os"
	"runtime"
	"syscall"
	"testing"
)

func TestSSO_PrivateDirectory(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("foreign-owned test directory is platform-specific")
	}
	const dir = "/private/var/audit"
	info, err := os.Lstat(dir)
	if err != nil {
		t.Skipf("foreign-owned directory unavailable: %v", err)
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.IsDir() || info.Mode().Perm() != 0700 || stat.Uid == uint32(os.Geteuid()) {
		t.Skip("foreign-owned 0700 directory unavailable")
	}
	if err := privateDir(dir); err == nil {
		t.Fatal("accepted foreign-owned 0700 directory")
	}
}
