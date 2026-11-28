//go:build darwin

package releaseverify

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestTransportExecutable_RejectsAllowACL(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "tool")
	if err = os.WriteFile(source, []byte("tool"), 0700); err != nil {
		t.Fatal(err)
	}
	if output, chmodErr := exec.Command("/bin/chmod", "+a", "everyone allow write", source).CombinedOutput(); chmodErr != nil {
		t.Fatalf("chmod: %v: %s", chmodErr, output)
	}
	if CheckTransportExecutable(source) == nil {
		t.Fatal("accepted executable allow ACL")
	}
}
func TestTransportExecutable_RejectsWritableParent(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "parent")
	if err = os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(dir, "tool")
	if err = os.WriteFile(source, []byte("tool"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(dir, 0770); err != nil {
		t.Fatal(err)
	}
	if CheckTransportExecutable(source) == nil {
		t.Fatal("accepted group-writable ancestor")
	}
}
func TestTransportExecutable_RejectsForeignAndWritableFile(t *testing.T) {
	if executableMode(502, 0100755, 501) == nil {
		t.Fatal("accepted foreign executable")
	}
	if executableMode(501, 0100775, 501) == nil {
		t.Fatal("accepted group-writable executable")
	}
	if err := executableMode(0, 0100755, 501); err != nil {
		t.Fatal(err)
	}
}
func TestTransportExecutable_RejectsWorktreeAndSymlink(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "tool")
	if err = os.WriteFile(source, []byte("tool"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = CheckTransportExecutable(source); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err = os.Symlink(source, link); err != nil {
		t.Fatal(err)
	}
	if CheckTransportExecutable(link) == nil {
		t.Fatal("accepted symlink")
	}
	if err = os.Mkdir(filepath.Join(root, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	if CheckTransportExecutable(source) == nil {
		t.Fatal("accepted worktree executable")
	}
}
