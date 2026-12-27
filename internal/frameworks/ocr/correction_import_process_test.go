package ocr

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestCorrectionImport_ProcessOutput(t *testing.T) {
	t.Parallel()
	f := newCorrectionFixture(t, correctionTexts(1), []int{1})
	run, _ := f.validRun(t)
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
	fixture := filepath.Join(dir, "fixture")
	source := filepath.Join(dir, "source")
	for _, path := range []string{fixture, filepath.Join(fixture, "sources"), source} {
		if err = os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := yaml.Marshal(f.reg)
	if err != nil {
		t.Fatal(err)
	}
	for path, data := range map[string][]byte{
		filepath.Join(fixture, "sources", "frameworks.yaml"): raw,
		filepath.Join(source, "source.pdf"):                  f.pdf,
		filepath.Join(dir, "page.jpg"):                       f.jpegs[0],
	} {
		if err = os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	handoffPath := filepath.Join(f.work, "ocr", "correction", run, "handoff.json")
	handoff, err := os.ReadFile(handoffPath)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(handoffPath, []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	bad := exec.Command(binary, "frameworks", "ocr", "correction-import", f.code, f.version, "--run-id", run)
	bad.Dir = fixture
	bad.Env = append(os.Environ(), "HOME="+home, "FRAMEWORKS_WORK_DIR="+f.work, "FRAMEWORKS_SOURCE_DIR="+source, "TEST_AGENT_IMAGE="+filepath.Join(dir, "page.jpg"))
	var badOut, badErr bytes.Buffer
	bad.Stdout, bad.Stderr = &badOut, &badErr
	if err = bad.Run(); err == nil || badOut.Len() != 0 || badErr.Len() != 0 {
		t.Fatalf("broken handoff: %v stdout %q stderr %q", err, badOut.String(), badErr.String())
	}
	logs, err := filepath.Glob(filepath.Join(f.work, "diagnostics", "*.log"))
	if err != nil || len(logs) != 1 {
		t.Fatalf("missing private diagnostic: %v %v", logs, err)
	}
	diagnostic, err := os.ReadFile(logs[0])
	if err != nil || !bytes.Contains(diagnostic, []byte("phase=handoff")) {
		t.Fatalf("missing handoff phase: %q %v", diagnostic, err)
	}
	if err = os.WriteFile(handoffPath, handoff, 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binary, "frameworks", "ocr", "correction-import", f.code, f.version, "--run-id", run)
	cmd.Dir = fixture
	cmd.Env = append(os.Environ(), "HOME="+home, "FRAMEWORKS_WORK_DIR="+f.work, "FRAMEWORKS_SOURCE_DIR="+source, "TEST_AGENT_IMAGE="+filepath.Join(dir, "page.jpg"))
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err = cmd.Run(); err != nil || stdout.Len() != 0 || stderr.Len() != 0 {
		t.Fatalf("CLI import: %v stdout %q stderr %q", err, stdout.String(), stderr.String())
	}
	if outcome := f.outcome(t, run); outcome.OutputKey == nil {
		t.Fatalf("missing output key: %+v", outcome)
	}
}
