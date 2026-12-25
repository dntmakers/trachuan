package lawinput

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestInputDirectory_UnsafePathSentinel(t *testing.T) {
	_, err := openInputDirectory("relative")
	if !errors.Is(err, ErrUnsafePath) {
		t.Fatal("unsafe path was not classified")
	}
	if err.Error() != "law input directory must be a clean absolute path" {
		t.Fatal("path error message changed")
	}
}

func TestInputDirectory_RejectsLinksAndNonregularFiles(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err = os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	_, err = openInputDirectory(link)
	if !errors.Is(err, ErrUnsafePath) {
		t.Fatal("linked directory not classified")
	}
	dir, err := os.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dir.Close() }()
	_, _, err = openRegularAt(int(dir.Fd()), "link")
	if !errors.Is(err, ErrUnsafePath) {
		t.Fatal("linked file not classified")
	}
	if err = os.Mkdir(filepath.Join(root, "directory"), 0700); err != nil {
		t.Fatal(err)
	}
	_, _, err = openRegularAt(int(dir.Fd()), "directory")
	if !errors.Is(err, ErrUnsafePath) {
		t.Fatal("nonregular file not classified")
	}
}
