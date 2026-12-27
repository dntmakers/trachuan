package releaseverify

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestOpenPrivateDirectory_ChecksEveryAncestor(t *testing.T) {
	for _, tc := range []struct {
		name, target string
		change       func(*testing.T, string)
		accept       bool
	}{
		{"private", "ancestor", func(*testing.T, string) {}, true},
		{"group-writable ancestor", "ancestor", addMode(0770), false},
		{"allow ACL on ancestor", "ancestor", addACL("everyone allow read"), false},
		{"deny ACL on ancestor", "ancestor", addACL("everyone deny delete"), true},
		{"allow ACL on directory", "ancestor/state", addACL("everyone allow read"), false},
		{"worktree in ancestor", "ancestor", addGit, false},
		{"worktree in directory", "ancestor/state", addGit, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			state := filepath.Join(root, "ancestor", "state")
			if err = os.MkdirAll(state, 0700); err != nil {
				t.Fatal(err)
			}
			tc.change(t, filepath.Join(root, tc.target))
			dir, err := OpenPrivateDirectory(state)
			if err == nil {
				_ = dir.Close()
			}
			if (err == nil) != tc.accept || (err != nil && !errors.Is(err, ErrUnsafePath)) {
				t.Fatalf("accepted=%t, error=%v", err == nil, err)
			}
		})
	}
}

func addMode(mode os.FileMode) func(*testing.T, string) {
	return func(t *testing.T, path string) {
		t.Helper()
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
}

func addACL(entry string) func(*testing.T, string) {
	return func(t *testing.T, path string) {
		t.Helper()
		if output, err := exec.Command("/bin/chmod", "+a", entry, path).CombinedOutput(); err != nil {
			t.Fatalf("chmod ACL: %v: %s", err, output)
		}
		t.Cleanup(func() { _ = exec.Command("/bin/chmod", "-N", path).Run() })
	}
}

func addGit(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(path, ".git"), nil, 0600); err != nil {
		t.Fatal(err)
	}
}
