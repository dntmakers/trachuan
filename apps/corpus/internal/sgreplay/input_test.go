package sgreplay

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestInventory_ASCIIName(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "page 1.html"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = freeze(context.Background(), dir); err != nil {
		t.Fatal(err)
	}
}

func TestInventory_Invalid(t *testing.T) {
	for _, name := range []string{"unrelated.txt", ".hidden.html", "bad\nname.html"} {
		t.Run(name, func(t *testing.T) {
			dir, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(dir, name), nil, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err = freeze(context.Background(), dir); err == nil {
				t.Fatal("accepted invalid inventory")
			}
		})
	}
	for _, kind := range []string{"symlink", "hardlink", "directory"} {
		t.Run(kind, func(t *testing.T) {
			dir, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "a.html")
			target := filepath.Join(t.TempDir(), "target")
			if err = os.WriteFile(target, []byte("x"), 0600); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "symlink":
				err = os.Symlink(target, path)
			case "hardlink":
				err = os.Link(target, path)
			case "directory":
				err = os.Mkdir(path, 0700)
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err = freeze(context.Background(), dir); err == nil {
				t.Fatal("accepted alias or directory")
			}
		})
	}
}
