//go:build darwin

package releasefetch

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLocalDump_RefusesSymlinksAndNonRegular(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(base, "dump")
	if err = os.WriteFile(source, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := openLocal(source)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err = os.Symlink(source, link); err != nil {
		t.Fatal(err)
	}
	if f, err = openLocal(link); err == nil {
		_ = f.Close()
		t.Fatal("accepted symlink")
	}
	if f, err = openLocal(base); err == nil {
		_ = f.Close()
		t.Fatal("accepted directory")
	}
}
