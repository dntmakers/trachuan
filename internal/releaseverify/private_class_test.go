package releaseverify

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestPrivateDirectory_ErrorClasses(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("private directory ACL checks require Darwin")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, err = OpenPrivateDirectory(filepath.Join(root, "missing"))
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing: %v", err)
	}
	if err = os.Symlink(root, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	_, err = OpenPrivateDirectory(filepath.Join(root, "link"))
	if !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("link: %v", err)
	}
	if err = os.Mkdir(filepath.Join(root, "bad"), 0755); err != nil {
		t.Fatal(err)
	}
	_, err = OpenPrivateDirectory(filepath.Join(root, "bad"))
	if !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("mode: %v", err)
	}
	_, err = OpenPrivateDirectory(filepath.Join(root, "missing", "child"))
	if !errors.Is(err, ErrPrivateIO) || errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing intermediate: %v", err)
	}
	_, err = OpenPrivateDirectory(filepath.Join(root, strings.Repeat("x", 300)))
	if !errors.Is(err, ErrPrivateIO) || !errors.Is(err, unix.ENAMETOOLONG) || errors.Is(err, ErrUnsafePath) || errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("I/O: %v", err)
	}
}
