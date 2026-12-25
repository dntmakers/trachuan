package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/parse"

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
		cfg, cfgErr := build.ConfigFromEnv()
		var out, errout bytes.Buffer
		if status := runAcceptance(context.Background(), tc.args, &out, &errout, parse.Default(), cfg, cfgErr); status != tc.want || out.Len() != 0 || errout.Len() == 0 {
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
import ("context";"fmt";"io";"os";"danny.vn/trachuan/internal/frameworks/build";"danny.vn/trachuan/internal/frameworks/parse")
func runAcceptance(_ context.Context, args []string, out, errout io.Writer, _ parse.Table, _ build.Config, _ error) int { if len(args)>0 && args[0]=="retarget" { link, other := os.Getenv("ACCEPTANCE_TEST_LINK"), os.Getenv("ACCEPTANCE_TEST_OTHER"); _ = os.Remove(link); _ = os.Symlink(other, link); _,_=fmt.Fprintln(errout,"synthetic retarget "+os.Getenv("FRAMEWORKS_WORK_DIR")); return 1 }; if len(args)>0 && args[0]=="fail" { _,_=fmt.Fprintln(errout,"synthetic private failure"); return 1 }; _,_=fmt.Fprint(os.Stderr,"private diagnostic"); _,_=fmt.Fprintln(out,"0123456789abcdef0123456789abcdef"); return 0 }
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
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(base, "work")
	if err = os.Mkdir(work, 0700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binary, "frameworks", "ocr", "acceptance", "example", "1")
	cmd.Env = append(os.Environ(), "FRAMEWORKS_WORK_DIR="+work)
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
	if !diagnosticContains(t, work, "private diagnostic") {
		t.Fatal("successful run dropped the child warning")
	}
	cmd = exec.Command(binary, "frameworks", "ocr", "acceptance", "fail", "1")
	cmd.Dir = base
	cmd.Env = append(os.Environ(), "FRAMEWORKS_WORK_DIR=work")
	stdout.Reset()
	stderr.Reset()
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err = cmd.Run(); err == nil || stdout.Len() != 0 || stderr.Len() != 0 {
		t.Fatalf("failure %v stdout %q stderr %q", err, stdout.String(), stderr.String())
	}
	if !diagnosticContains(t, work, "synthetic private failure") {
		t.Fatal("missing failure in diagnostics for a relative work directory")
	}
	other := filepath.Join(base, "other")
	link := filepath.Join(base, "link")
	if err = os.Mkdir(other, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(work, link); err != nil {
		t.Fatal(err)
	}
	cmd = exec.Command(binary, "frameworks", "ocr", "acceptance", "retarget", "1")
	cmd.Env = append(os.Environ(), "FRAMEWORKS_WORK_DIR="+link, "ACCEPTANCE_TEST_LINK="+link, "ACCEPTANCE_TEST_OTHER="+other)
	stdout.Reset()
	stderr.Reset()
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err = cmd.Run(); err == nil || stdout.Len() != 0 || stderr.Len() != 0 {
		t.Fatalf("retarget %v stdout %q stderr %q", err, stdout.String(), stderr.String())
	}
	if !diagnosticContains(t, work, "synthetic retarget "+work+"\n") {
		t.Fatal("parent did not log to the work root the child received")
	}
	if _, err = os.Lstat(filepath.Join(other, "diagnostics")); !os.IsNotExist(err) {
		t.Fatalf("diagnostics followed the retargeted link: %v", err)
	}
}

func diagnosticContains(t *testing.T, work, text string) bool {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(work, "diagnostics"))
	if err != nil {
		return false
	}
	for _, entry := range entries {
		content, e := os.ReadFile(filepath.Join(work, "diagnostics", entry.Name()))
		if e != nil {
			t.Fatal(e)
		}
		if bytes.Contains(content, []byte(text)) {
			return true
		}
	}
	return false
}

func TestAcceptance_ReportsPublishedRunOnFailure(t *testing.T) {
	run := "0123456789abcdef0123456789abcdef"
	var out, errout bytes.Buffer
	if status := reportAcceptance(&out, &errout, run, errors.New("sync failed")); status != 1 || out.Len() != 0 || !strings.Contains(errout.String(), run) || !strings.Contains(errout.String(), "sync failed") {
		t.Fatalf("status %d stdout %q diagnostic %q", status, out.String(), errout.String())
	}
	out.Reset()
	errout.Reset()
	if status := reportAcceptance(&out, &errout, run, nil); status != 0 || out.String() != run+"\n" || errout.Len() != 0 {
		t.Fatalf("status %d stdout %q diagnostic %q", status, out.String(), errout.String())
	}
}

func symlinkedRegistryConfig(t *testing.T) (build.Config, error) {
	t.Helper()
	t.Setenv("TMPDIR", os.TempDir())
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"source", "work", "sources"} {
		if err = os.Mkdir(filepath.Join(base, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	registryPath, err := filepath.Abs("../../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(registryPath, filepath.Join(base, "sources", "frameworks.yaml")); err != nil {
		t.Fatal(err)
	}
	t.Chdir(base)
	t.Setenv("FRAMEWORKS_SOURCE_DIR", filepath.Join(base, "source"))
	t.Setenv("FRAMEWORKS_WORK_DIR", filepath.Join(base, "work"))
	return build.ConfigFromEnv()
}

func TestAcceptance_RegistryIsRegularFile(t *testing.T) {
	cfg, cfgErr := symlinkedRegistryConfig(t)
	var out, errout bytes.Buffer
	if status := runAcceptance(context.Background(), []string{"example", "1"}, &out, &errout, parse.Default(), cfg, cfgErr); status != 1 || out.Len() != 0 || !strings.Contains(errout.String(), "regular file") {
		t.Fatalf("status %d stdout %q diagnostic %q", status, out.String(), errout.String())
	}
}

func TestAcceptance_UsesDispatcherConfig(t *testing.T) {
	cfg, cfgErr := symlinkedRegistryConfig(t)
	require.NoError(t, cfgErr)
	t.Chdir(t.TempDir())
	t.Setenv("FRAMEWORKS_SOURCE_DIR", "")
	t.Setenv("FRAMEWORKS_WORK_DIR", "")
	var out, errout bytes.Buffer
	status := runAcceptance(context.Background(), []string{"example", "1"}, &out, &errout, parse.Default(), cfg, nil)
	require.Equal(t, 1, status)
	require.Contains(t, errout.String(), "regular file")
	errout.Reset()
	status = runAcceptance(context.Background(), []string{"example", "1"}, &out, &errout, parse.Default(), cfg, errors.New("dispatcher configuration refused"))
	require.Equal(t, 1, status)
	require.Contains(t, errout.String(), "dispatcher configuration refused")
	require.Zero(t, out.Len())
}

func TestFrameworkChildEnv_ResolvedWorkRootOnlyForAcceptance(t *testing.T) {
	environ := []string{"FRAMEWORKS_WORK_DIR=/link/work", "OTHER=1"}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"ocr", "--abandon", "0123456789abcdef0123456789abcdef"}, "FRAMEWORKS_WORK_DIR=/link/work"},
		{[]string{"ocr", "correction-export", "code", "1", "--handoff", "0123456789abcdef0123456789abcdef"}, "FRAMEWORKS_WORK_DIR=/link/work"},
		{[]string{"build", "rel"}, "FRAMEWORKS_WORK_DIR=/link/work"},
		{[]string{"ocr", "acceptance", "code", "1"}, "FRAMEWORKS_WORK_DIR=/real/work"},
	} {
		env := frameworkChildEnv(tc.args, environ, "/real/work", "token")
		count := 0
		for _, entry := range env {
			if strings.HasPrefix(entry, "FRAMEWORKS_WORK_DIR=") {
				count++
				if entry != tc.want {
					t.Errorf("args %v env %q want %q", tc.args, entry, tc.want)
				}
			}
		}
		if count != 1 || !slices.Contains(env, "OTHER=1") {
			t.Errorf("args %v env %v", tc.args, env)
		}
	}
}
