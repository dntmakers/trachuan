//go:build frameworksproof

package cli

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"danny.vn/trachuan/internal/frameworks/output"
)

func TestProof_TaggedTestsIgnoreInheritedRoot(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("private filesystem ACL checks require Darwin")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestProof_TaggedDispatch$")
	cmd.Env = append(os.Environ(), "FRAMEWORKS_WORK_DIR="+root)
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("child failed: %v: %s", err, data)
	}
	if _, err := os.Stat(filepath.Join(root, "diagnostics")); !os.IsNotExist(err) {
		t.Fatalf("inherited root was used: %v", err)
	}
}

func TestProof_TaggedDispatch(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want int
	}{
		{[]string{"proof", "unknown"}, 2},
		{[]string{"proof", "run"}, 2},
		{[]string{"proof", "run", "0123456789abcdef0123456789abcdef"}, 1},
	} {
		root := proofTestRoot(t)
		t.Setenv("FRAMEWORKS_WORK_DIR", root)
		var out, errout bytes.Buffer
		gate := output.New(&out, &errout, false)
		ctx := WithFrameworksChild(context.Background(), gate, func() {})
		if got := runFrameworksWithDeps(ctx, tc.args, &out, &errout, frameworkBuildDeps{}); got != tc.want || out.Len() != 0 || errout.Len() != 0 {
			t.Errorf("status %d, want %d, stdout %q, stderr %q", got, tc.want, out.String(), errout.String())
		}
		want := "unknown usage\n"
		if tc.args[1] == "run" {
			want = "run usage\n"
			if tc.want == 1 {
				want = "run internal\n"
			}
		}
		proofAssertDiagnostics(t, root, want)
	}
}
