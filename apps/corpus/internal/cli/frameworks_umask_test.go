package cli

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestFrameworksUmaskHelper(t *testing.T) {
	if os.Getenv("FRAMEWORKS_UMASK_PARENT") != "1" {
		return
	}
	unix.Umask(0)
	path := filepath.Join(t.TempDir(), "child-mask")
	if err := os.Setenv("FRAMEWORKS_UMASK_CHILD_PATH", path); err != nil {
		t.Fatal(err)
	}
	if code := runFrameworkIsolated(context.Background(), []string{"build", "20990101"}, io.Discard, io.Discard); code != 0 {
		t.Fatalf("child exit %d", code)
	}
	mask := unix.Umask(0)
	unix.Umask(mask)
	if mask != 0077 {
		t.Fatalf("parent mask %04o", mask)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "0077" {
		t.Fatalf("child mask %q: %v", data, err)
	}
}

func TestFrameworksIsolation_SetsPrivateUmask(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestFrameworksUmaskHelper$")
	cmd.Env = append(os.Environ(), "FRAMEWORKS_UMASK_PARENT=1")
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("helper: %v %s", err, data)
	}
}
