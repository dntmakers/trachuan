package registry

import (
	"context"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/testwait"
	"golang.org/x/sys/unix"
)

func TestRead_RejectsFIFOWithoutWriter(t *testing.T) {
	dir := t.TempDir()
	if err := unix.Mkfifo(filepath.Join(dir, "input.pdf"), 0600); err != nil {
		t.Fatal(err)
	}
	reg := Registry{Frameworks: []Framework{{Files: []File{{Path: "input.pdf", Size: 1}}}}}
	done := make(chan error, 1)
	go func() { _, err := reg.ReadAt(dir, "input.pdf", parse.Default()); done <- err }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("accepted FIFO")
		}
	case <-testwait.Context(t, context.Background()).Done():
		t.Fatal("reader blocked on FIFO")
	}
}
