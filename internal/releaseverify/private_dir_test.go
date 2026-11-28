package releaseverify

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestOpenManagedDirectory_CreatesWithoutFollowingLinks(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir, err := OpenManagedDirectory(home, []string{"Library", "State", "ocr"}, true)
	if runtime.GOOS != "darwin" {
		if err == nil {
			_ = dir.Close()
			t.Fatal("accepted unsupported ACL inspection")
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if testErr := dir.Close(); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := os.Symlink("ocr", filepath.Join(home, "Library", "State", "link")); testErr != nil {
		t.Fatal(testErr)
	}
	if _, testErr := OpenManagedDirectory(home, []string{"Library", "State", "link"}, true); testErr == nil {
		t.Fatal("accepted managed symlink")
	}
}

func TestOpenPrivateDirectory_RefusesLinks(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(root, "real")
	if testErr := os.Mkdir(real, 0700); testErr != nil {
		t.Fatal(testErr)
	}
	link := filepath.Join(root, "link")
	if testErr := os.Symlink(real, link); testErr != nil {
		t.Fatal(testErr)
	}
	if _, testErr := OpenPrivateDirectory(link); testErr == nil {
		t.Fatal("accepted symlink directory")
	}
	f, err := OpenPrivateDirectory(real)
	if runtime.GOOS != "darwin" {
		if err == nil {
			_ = f.Close()
			t.Fatal("accepted unsupported ACL inspection")
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if testErr := f.Close(); testErr != nil {
		t.Fatal(testErr)
	}
}
