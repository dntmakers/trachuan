package releaseverify

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestWalkDirectory_RejectsSymlinkAncestor(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "target")
	if err = os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(filepath.Join(target, "child"), 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err = os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	fd, err := WalkDirectory(filepath.Join(link, "child"), nil)
	if err == nil {
		_ = unix.Close(fd)
	}
	if err == nil {
		t.Fatal("accepted a symlink ancestor")
	}
}

func TestWalkDirectory_ClosesChildOnPolicyFailure(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	want := errors.New("refused")
	child := -1
	_, err = WalkDirectory(root, func(stage string, fd int, openErr error) error {
		if stage == "child" && openErr == nil {
			child = fd
			return want
		}
		return openErr
	})
	if !errors.Is(err, want) {
		t.Fatalf("got %v, want policy error", err)
	}
	var st unix.Stat_t
	if err = unix.Fstat(child, &st); !errors.Is(err, unix.EBADF) {
		t.Fatalf("child descriptor remains open: %v", err)
	}
}

func TestWalkDirectory_PropagatesMissingComponent(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, err = WalkDirectory(filepath.Join(root, "missing"), func(_ string, _ int, _ error) error {
		return nil
	})
	if !errors.Is(err, unix.ENOENT) {
		t.Fatalf("got %v, want missing component", err)
	}
}

func TestWalkDirectory_ReturnsOpenDirectory(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fd, err := WalkDirectory(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = unix.Close(fd) }()
	var st unix.Stat_t
	if err = unix.Fstat(fd, &st); err != nil || st.Mode&unix.S_IFMT != unix.S_IFDIR {
		t.Fatalf("directory descriptor is invalid: %v", err)
	}
}
