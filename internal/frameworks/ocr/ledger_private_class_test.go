package ocr

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/releaseverify"
)

func TestReadPrivateAt_Missing(t *testing.T) {
	requireOCRFS(t)
	dir, err := os.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dir.Close() }()
	_, err = readPrivateAt(dir, "missing/child", 100)
	if !errors.Is(err, releaseverify.ErrUnsafePath) {
		t.Fatalf("nested member: %v", err)
	}
	_, err = readPrivateAt(dir, "missing", 100)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing member: %v", err)
	}
	if err = os.WriteFile(filepath.Join(dir.Name(), "file"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink("file", filepath.Join(dir.Name(), "link")); err != nil {
		t.Fatal(err)
	}
	_, err = readPrivateAt(dir, "link", 100)
	if !errors.Is(err, releaseverify.ErrUnsafePath) {
		t.Fatalf("link: %v", err)
	}
	if err = os.Chmod(filepath.Join(dir.Name(), "file"), 0644); err != nil {
		t.Fatal(err)
	}
	_, err = readPrivateAt(dir, "file", 100)
	if !errors.Is(err, releaseverify.ErrUnsafePath) {
		t.Fatalf("mode: %v", err)
	}
	if err = dir.Close(); err != nil {
		t.Fatal(err)
	}
	_, err = readPrivateAt(dir, "file", 100)
	if !errors.Is(err, releaseverify.ErrPrivateIO) || errors.Is(err, releaseverify.ErrUnsafePath) || errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("closed directory: %v", err)
	}
}

func TestVerifyBundleMember_Classes(t *testing.T) {
	requireOCRFS(t)
	dir, err := os.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dir.Close() }()
	ref := fileReference{SHA256: hashLine([]byte("x")), Size: 1}
	if err = verifyBundleMember(dir, "missing", ref, 100, nil); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing: %v", err)
	}
	if err = os.WriteFile(filepath.Join(dir.Name(), "file"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink("file", filepath.Join(dir.Name(), "link")); err != nil {
		t.Fatal(err)
	}
	if err = verifyBundleMember(dir, "link", ref, 100, nil); !errors.Is(err, releaseverify.ErrUnsafePath) {
		t.Fatalf("link: %v", err)
	}
	if err = dir.Close(); err != nil {
		t.Fatal(err)
	}
	if err = verifyBundleMember(dir, "file", ref, 100, nil); !errors.Is(err, releaseverify.ErrPrivateIO) {
		t.Fatalf("closed: %v", err)
	}
}
