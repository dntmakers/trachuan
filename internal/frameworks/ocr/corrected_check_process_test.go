package ocr

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func TestCorrectedCheck_ProcessOutput(t *testing.T) {
	t.Parallel()
	f := newCorrectedFixture(t, false)
	handoff := f.request(t, "corrected_check", f.manifest)
	binary, dir := agentImportProcessBinary(t)
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(dir, "home")
	managed := filepath.Join(home, "Library", "Application Support", "trachuan", "frameworks-ocr")
	if err = os.MkdirAll(filepath.Dir(managed), 0700); err != nil {
		t.Fatal(err)
	}
	oldManaged := f.l.lock.path
	if err = f.l.Close(); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(oldManaged, managed); err != nil {
		t.Fatal(err)
	}
	fixture, source := filepath.Join(dir, "fixture"), filepath.Join(dir, "source")
	for _, path := range []string{fixture, filepath.Join(fixture, "sources"), source} {
		if err = os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := yaml.Marshal(f.reg)
	if err != nil {
		t.Fatal(err)
	}
	for path, data := range map[string][]byte{filepath.Join(fixture, "sources", "frameworks.yaml"): raw, filepath.Join(source, "source.pdf"): f.pdf, filepath.Join(dir, "page.jpg"): f.jpegs[0]} {
		if err = os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	env := append(os.Environ(), "HOME="+home, "FRAMEWORKS_WORK_DIR="+f.work, "FRAMEWORKS_SOURCE_DIR="+source, "TEST_AGENT_IMAGE="+filepath.Join(dir, "page.jpg"))
	command := func(args ...string) (string, string, int) {
		t.Helper()
		cmd := exec.Command(binary, append([]string{"frameworks", "ocr"}, args...)...)
		cmd.Dir, cmd.Env = fixture, env
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		status := 0
		if runErr := cmd.Run(); runErr != nil {
			exit, ok := runErr.(*exec.ExitError)
			if !ok {
				t.Fatal(runErr)
			}
			status = exit.ExitCode()
		}
		return stdout.String(), stderr.String(), status
	}
	stdout, stderr, status := command("agent-export", f.code, f.version, "--handoff", handoff)
	run := strings.TrimSuffix(stdout, "\n")
	if status != 0 || stderr != "" || !validHex(run, 32) || stdout != run+"\n" {
		t.Fatalf("CLI export status %d stdout %q stderr %q", status, stdout, stderr)
	}
	f.writeCheck(t, run, "sol-model", [][]byte{f.envelope(t, run, run, "corrected_check", 1, cleanCheckResult(1))}, f.at.Add(time.Minute))
	handoffPath := filepath.Join(f.work, "ocr", "agent", run, "handoff.json")
	original, err := os.ReadFile(handoffPath)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(handoffPath, []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"agent-import", f.code, f.version, "--run-id", run}, {"agent-import", f.code, f.version, "--run-id", strings.Repeat("0", 32)}} {
		if stdout, stderr, status = command(args...); status != 1 || stdout != "" || stderr != "" {
			t.Fatalf("broken import %v: status %d stdout %q stderr %q", args, status, stdout, stderr)
		}
	}
	if err = os.WriteFile(handoffPath, original, 0600); err != nil {
		t.Fatal(err)
	}
	if stdout, stderr, status = command("agent-import", f.code, f.version, "--run-id", run); status != 0 || stdout != "" || stderr != "" {
		t.Fatalf("CLI import status %d stdout %q stderr %q", status, stdout, stderr)
	}
	outcome := f.outcome(t, run)
	if outcome.Operation != "corrected_check" || outcome.OutputKey == nil || outcome.Verdict == nil || *outcome.Verdict != "clean" || len(outcome.BatchPageCounts) != 1 {
		t.Fatalf("unexpected outcome %+v", outcome)
	}
}
