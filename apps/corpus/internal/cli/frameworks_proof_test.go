package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"danny.vn/trachuan/internal/frameworks/output"
)

func TestProof_RejectsMalformedDispatch(t *testing.T) {
	for _, args := range [][]string{{"proof"}, {"proof", "unknown"}, {"proof", "freeze"}, {"proof", "run", "unexpected", "extra"}} {
		root := proofTestRoot(t)
		t.Setenv("FRAMEWORKS_WORK_DIR", root)
		var out, errout bytes.Buffer
		gate := output.New(&out, &errout, false)
		parent, cancel := context.WithCancel(context.Background())
		ctx := WithFrameworksChild(parent, gate, func() {})
		status := runFrameworksWithDeps(ctx, args, &out, &errout, frameworkBuildDeps{})
		cancel()
		gate.Close()
		if status != 2 || out.Len() != 0 || errout.Len() != 0 {
			t.Errorf("args %q: status %d, stdout %q, stderr %q", args, status, out.String(), errout.String())
		}
		if _, err := os.Stat(filepath.Join(root, "diagnostics")); err == nil {
			verb := "unknown"
			if len(args) > 1 && (args[1] == "freeze" || args[1] == "run") {
				verb = args[1]
			}
			proofAssertDiagnostics(t, root, verb+" usage\n")
		} else if !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
}

func proofTestRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	return root
}

func proofAssertDiagnostics(t *testing.T, root, want string) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		return
	}
	entries, err := os.ReadDir(filepath.Join(root, "diagnostics"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("diagnostics: %v, %d entries", err, len(entries))
	}
	data, err := os.ReadFile(filepath.Join(root, "diagnostics", entries[0].Name()))
	if err != nil || string(data) != want {
		t.Fatalf("diagnostics: %q, %v; want %q", data, err, want)
	}
}
