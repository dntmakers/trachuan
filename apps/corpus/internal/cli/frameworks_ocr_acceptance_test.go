package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAcceptance_FailureDiagnostic(t *testing.T) {
	t.Setenv("FRAMEWORKS_WORK_DIR", "")
	t.Setenv("FRAMEWORKS_SOURCE_DIR", "")
	for _, tc := range []struct {
		args []string
		want int
	}{
		{[]string{"example"}, 2},
		{[]string{"example", "1", "extra"}, 2},
		{[]string{"example", "1"}, 1},
	} {
		var out, errout bytes.Buffer
		if status := runAcceptance(context.Background(), tc.args, &out, &errout); status != tc.want || out.Len() != 0 || errout.Len() == 0 {
			t.Fatalf("args %v status %d stdout %q diagnostic %q", tc.args, status, out.String(), errout.String())
		}
	}
}

func TestAcceptance_ProcessSilence(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "corpus")
	build := exec.Command("go", "build", "-o", binary, "../../cmd/corpus")
	build.Env = append(os.Environ(), "GOPROXY=off")
	output, err := build.CombinedOutput()
	require.NoError(t, err, "%s", output)
	for _, tc := range []struct {
		args []string
		code int
	}{
		{[]string{"acceptance"}, 2},
		{[]string{"acceptance", "code", "version"}, 1},
	} {
		cmd := exec.Command(binary, append([]string{"frameworks", "ocr"}, tc.args...)...)
		fixture := t.TempDir()
		cmd.Dir = fixture
		for _, entry := range os.Environ() {
			if !strings.HasPrefix(entry, "FRAMEWORKS_") && !strings.HasPrefix(entry, "TRACHUAN_FRAMEWORKS_INTERNAL_CHILD_") && !strings.HasPrefix(entry, "HOME=") && !strings.HasPrefix(entry, "TMPDIR=") && !strings.HasPrefix(entry, "XDG_") {
				cmd.Env = append(cmd.Env, entry)
			}
		}
		cmd.Env = append(cmd.Env, "HOME="+fixture, "TMPDIR="+fixture)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err = cmd.Run()
		var exit *exec.ExitError
		require.ErrorAs(t, err, &exit)
		require.Equal(t, tc.code, exit.ExitCode())
		require.Empty(t, stdout.String())
		require.Empty(t, stderr.String())
	}
}

func TestAcceptance_ProcessOutput(t *testing.T) {
	dir := t.TempDir()
	root, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "apps/corpus/internal/cli/frameworks_ocr_acceptance.go")
	replacement := filepath.Join(dir, "acceptance.go")
	fake := `package cli
import ("context";"fmt";"io";"os")
func runAcceptance(_ context.Context, args []string, out, errout io.Writer) int { if len(args)>0 && args[0]=="fail" { _,_=fmt.Fprintln(errout,"synthetic private failure"); return 1 }; _,_=fmt.Fprint(os.Stderr,"private diagnostic"); _,_=fmt.Fprintln(out,"0123456789abcdef0123456789abcdef"); return 0 }
`
	if err = os.WriteFile(replacement, []byte(fake), 0600); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(map[string]any{"Replace": map[string]string{source: replacement}})
	if err != nil {
		t.Fatal(err)
	}
	overlay := filepath.Join(dir, "overlay.json")
	if err = os.WriteFile(overlay, data, 0600); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(dir, "corpus")
	build := exec.Command("go", "build", "-overlay", overlay, "-o", binary, "./apps/corpus/cmd/corpus")
	build.Dir = root
	build.Env = append(os.Environ(), "GOPROXY=off")
	if out, e := build.CombinedOutput(); e != nil {
		t.Fatalf("build: %v %s", e, out)
	}
	cmd := exec.Command(binary, "frameworks", "ocr", "acceptance", "example", "1")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err = cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if stdout.String() != "0123456789abcdef0123456789abcdef\n" || stderr.Len() != 0 {
		t.Fatalf("stdout %q stderr %q", stdout.String(), stderr.String())
	}
	if runtime.GOOS != "darwin" {
		return
	}
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(base, "work")
	if err = os.Mkdir(work, 0700); err != nil {
		t.Fatal(err)
	}
	cmd = exec.Command(binary, "frameworks", "ocr", "acceptance", "fail", "1")
	cmd.Env = append(os.Environ(), "FRAMEWORKS_WORK_DIR="+work)
	stdout.Reset()
	stderr.Reset()
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err = cmd.Run(); err == nil || stdout.Len() != 0 || stderr.Len() != 0 {
		t.Fatalf("failure %v stdout %q stderr %q", err, stdout.String(), stderr.String())
	}
	entries, err := os.ReadDir(filepath.Join(work, "diagnostics"))
	if err != nil || len(entries) == 0 {
		t.Fatalf("missing private diagnostic: %v", err)
	}
	found := false
	for _, entry := range entries {
		content, e := os.ReadFile(filepath.Join(work, "diagnostics", entry.Name()))
		if e != nil {
			t.Fatal(e)
		}
		found = found || bytes.Contains(content, []byte("synthetic private failure"))
	}
	if !found {
		t.Fatal("missing failure in diagnostics")
	}
}
