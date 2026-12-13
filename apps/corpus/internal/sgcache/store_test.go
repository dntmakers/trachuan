package sgcache

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStore_UnsafePaths(t *testing.T) {
	root := testRoot(t)
	for _, p := range []string{"relative/sso-v1", root + "/..", filepath.Join(filepath.Dir(root), "other")} {
		if _, err := Open(p, "production", ""); err == nil {
			t.Errorf("accepted root %q", p)
		}
	}
	for _, id := range []string{"", "Upper", "x/../y", "x-", strings.Repeat("a", 65)} {
		if _, err := Open(root, "trials", id); err == nil {
			t.Errorf("accepted id %q", id)
		}
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "production")); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(root, "production", ""); err == nil {
		t.Fatal("accepted symlink")
	}
}

func TestStore_NamespaceChanged(t *testing.T) {
	root := testRoot(t)
	s, err := Open(root, "production", "")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(root, "production", "objects")
	if err := os.Rename(p, p+"-old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(p, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Put(context.Background(), []byte("x")); err == nil {
		t.Fatal("accepted changed namespace")
	}
}

func TestStore_MissingNamespaceIsNotObjectMiss(t *testing.T) {
	root := testRoot(t)
	s, err := Open(root, "production", "")
	if err != nil {
		t.Fatal(err)
	}
	if removeErr := os.Remove(filepath.Join(root, "production", "objects")); removeErr != nil {
		t.Fatal(removeErr)
	}
	_, err = s.Read(context.Background(), Ref{SHA256: strings.Repeat("0", 64), Size: 0})
	if err == nil || errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing namespace: %v", err)
	}
}

func TestObject_UnsafeAndBounds(t *testing.T) {
	root := testRoot(t)
	s, err := Open(root, "production", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, putErr := s.Put(context.Background(), make([]byte, MaxBytes+1)); putErr == nil {
		t.Fatal("accepted oversized object")
	}
	ref, err := s.Put(context.Background(), []byte("hello"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "production", "objects", ref.SHA256)
	if _, err := s.Read(context.Background(), Ref{SHA256: ref.SHA256, Size: 4}); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("size: %v", err)
	}
	if err := os.Link(path, filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Read(context.Background(), ref); err == nil {
		t.Fatal("accepted hardlink")
	}
	if err := os.Remove(filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Read(context.Background(), ref); err == nil {
		t.Fatal("accepted permissions")
	}
}

func TestObject_NoTemporaryResidue(t *testing.T) {
	root := testRoot(t)
	s, err := Open(root, "production", "")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, putErr := s.Put(context.Background(), []byte("hello")); putErr != nil {
			t.Fatal(putErr)
		}
	}
	entries, err := os.ReadDir(filepath.Join(root, "production", "objects"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("object entries: %v", entries)
	}
}
