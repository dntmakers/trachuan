package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProof_ChildUsesCheckedRoot(t *testing.T) {
	for _, tc := range []struct{ checked, want string }{
		{"/checked/root", "FRAMEWORKS_WORK_DIR=/checked/root"},
		{"", "FRAMEWORKS_WORK_DIR="},
	} {
		env := frameworkChildEnv([]string{"proof", "run"}, []string{"FRAMEWORKS_WORK_DIR=/original/link"}, tc.checked, "token")
		var got string
		for _, entry := range env {
			if strings.HasPrefix(entry, "FRAMEWORKS_WORK_DIR=") {
				got = entry
			}
		}
		if got != tc.want {
			t.Errorf("checked %q: got %q, want %q", tc.checked, got, tc.want)
		}
	}
}

func TestProof_ChildRootIgnoresRetargetedLink(t *testing.T) {
	root := proofTestRoot(t)
	first, second := filepath.Join(root, "first"), filepath.Join(root, "second")
	for _, path := range []string{first, second} {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(first, link); err != nil {
		t.Fatal(err)
	}
	env := frameworkChildEnv([]string{"proof", "run"}, []string{"FRAMEWORKS_WORK_DIR=" + link}, first, "token")
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(second, link); err != nil {
		t.Fatal(err)
	}
	for _, entry := range env {
		if strings.HasPrefix(entry, "FRAMEWORKS_WORK_DIR=") {
			if entry != "FRAMEWORKS_WORK_DIR="+first {
				t.Fatalf("child root changed: %s", entry)
			}
			return
		}
	}
	t.Fatal("child root missing")
}
