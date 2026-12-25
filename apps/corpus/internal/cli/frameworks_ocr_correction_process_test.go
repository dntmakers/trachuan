package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestCorrectionExport_ProcessOutput(t *testing.T) {
	dir := t.TempDir()
	root, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "apps/corpus/internal/cli/frameworks_ocr_correction.go")
	replacement := filepath.Join(dir, "correction.go")
	fake := `package cli
import ("context";"fmt";"io";"os";"danny.vn/trachuan/internal/frameworks/build";"danny.vn/trachuan/internal/frameworks/parse")
func runCorrectionExport(_ context.Context, args []string, out, errout io.Writer, _ parse.Table, _ build.Config, _ error) int { if len(args)>0 && args[0]=="fail" { _,_=fmt.Fprintln(errout,"synthetic private failure"); return 1 }; _,_=fmt.Fprint(os.Stderr,"private diagnostic"); _,_=fmt.Fprintln(out,"0123456789abcdef0123456789abcdef"); return 0 }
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
	cmd := exec.Command(binary, "frameworks", "ocr", "correction-export", "example", "1", "--handoff", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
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
	cmd = exec.Command(binary, "frameworks", "ocr", "correction-export", "fail", "1", "--handoff", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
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
		data, e := os.ReadFile(filepath.Join(work, "diagnostics", entry.Name()))
		if e != nil {
			t.Fatal(e)
		}
		if bytes.Contains(data, []byte("synthetic private failure")) {
			found = true
		}
	}
	if !found {
		t.Fatal("missing failure in diagnostics")
	}
}
