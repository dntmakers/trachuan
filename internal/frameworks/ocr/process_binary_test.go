package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

type sharedProcessBinary struct {
	once   sync.Once
	dir    string
	binary string
	err    error
}

var processBinary sharedProcessBinary

func (s *sharedProcessBinary) path() (string, error) {
	s.once.Do(func() {
		if s.dir, s.err = os.MkdirTemp("", "framework-ocr-process-"); s.err == nil {
			s.binary, s.err = buildAgentProcessBinary(s.dir)
		}
	})
	return s.binary, s.err
}

func (s *sharedProcessBinary) remove() error {
	if s.dir == "" {
		return nil
	}
	return os.RemoveAll(s.dir)
}

func buildAgentProcessBinary(dir string) (string, error) {
	root, err := filepath.Abs("../../..")
	if err != nil {
		return "", err
	}
	accountPath := filepath.Join(root, "internal/frameworks/ocr/ledger_account.go")
	account, err := os.ReadFile(accountPath)
	if err != nil {
		return "", err
	}
	original := "if err != nil || home != account.HomeDir {"
	if !bytes.Contains(account, []byte(original)) {
		return "", errors.New("account home check changed")
	}
	account = bytes.Replace(account, []byte(original), []byte("if err != nil {"), 1)
	account = bytes.Replace(account, []byte("return account.HomeDir, nil"), []byte("return home, nil"), 1)
	accountOverlay := filepath.Join(dir, "account.go")
	if err = os.WriteFile(accountOverlay, account, 0600); err != nil {
		return "", err
	}
	cliPath := filepath.Join(root, "apps/corpus/internal/cli/frameworks_ocr_agent.go")
	cli, err := os.ReadFile(cliPath)
	if err != nil {
		return "", err
	}
	old := "\treturn options\n}"
	newText := `	options.Renderer = processFixtureRenderer{}
	return options
}

type processFixtureRenderer struct{}
func (processFixtureRenderer) Preflight(context.Context) error { return nil }
func (processFixtureRenderer) Versions(context.Context) (string, string, error) { return "26.12.0", "26.12.0", nil }
func (processFixtureRenderer) RenderJPEG(context.Context, []byte, int) ([]string, func(), error) { return []string{os.Getenv("TEST_AGENT_IMAGE")}, func(){}, nil }`
	newText = strings.ReplaceAll(newText, `\t`, "\t")
	newText = strings.ReplaceAll(newText, `\"`, `"`)
	if !bytes.Contains(cli, []byte(old)) {
		return "", errors.New("agent options changed")
	}
	cli = bytes.Replace(cli, []byte(old), []byte(newText), 1)
	cliOverlay := filepath.Join(dir, "agent.go")
	if err = os.WriteFile(cliOverlay, cli, 0600); err != nil {
		return "", err
	}
	exportPath := filepath.Join(root, "internal/frameworks/ocr/agent_export.go")
	exportSource, err := os.ReadFile(exportPath)
	if err != nil {
		return "", err
	}
	if !bytes.Contains(exportSource, []byte("options.Renderer, time.Now())")) {
		return "", errors.New("agent export clock changed")
	}
	exportSource = bytes.Replace(exportSource, []byte("options.Renderer, time.Now())"), []byte("options.Renderer, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))"), 1)
	exportOverlay := filepath.Join(dir, "export.go")
	if err = os.WriteFile(exportOverlay, exportSource, 0600); err != nil {
		return "", err
	}
	correctionPath := filepath.Join(root, "internal/frameworks/ocr/correction_import.go")
	correctionSource, err := os.ReadFile(correctionPath)
	if err != nil {
		return "", err
	}
	if !bytes.Contains(correctionSource, []byte("time.Now")) {
		return "", errors.New("correction import clock changed")
	}
	correctionSource = bytes.ReplaceAll(correctionSource, []byte("time.Now"), []byte("func() time.Time { return time.Date(2026, 12, 1, 2, 0, 0, 0, time.UTC) }"))
	correctionOverlay := filepath.Join(dir, "correction.go")
	if err = os.WriteFile(correctionOverlay, correctionSource, 0600); err != nil {
		return "", err
	}
	correctedPath := filepath.Join(root, "internal/frameworks/ocr/corrected_check_export.go")
	correctedSource, err := os.ReadFile(correctedPath)
	if err != nil {
		return "", err
	}
	if !bytes.Contains(correctedSource, []byte("options, time.Now())")) {
		return "", errors.New("corrected check export clock changed")
	}
	correctedSource = bytes.Replace(correctedSource, []byte("options, time.Now())"), []byte("options, time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC))"), 1)
	correctedOverlay := filepath.Join(dir, "corrected.go")
	if err = os.WriteFile(correctedOverlay, correctedSource, 0600); err != nil {
		return "", err
	}
	importPath := filepath.Join(root, "internal/frameworks/ocr/agent_import.go")
	importSource, err := os.ReadFile(importPath)
	if err != nil {
		return "", err
	}
	if !bytes.Contains(importSource, []byte("options, time.Now)")) {
		return "", errors.New("agent import clock changed")
	}
	importSource = bytes.Replace(importSource, []byte("options, time.Now)"), []byte("options, func() time.Time { return time.Date(2026, 12, 1, 4, 0, 0, 0, time.UTC) })"), 1)
	importOverlay := filepath.Join(dir, "import.go")
	if err = os.WriteFile(importOverlay, importSource, 0600); err != nil {
		return "", err
	}
	tracePath := filepath.Join(root, "apps/corpus/internal/cli/frameworks_gctrace_fixture.go")
	traceOverlay := filepath.Join(dir, "trace.go")
	if err = os.WriteFile(traceOverlay, []byte("package cli\nimport \"os\"\nfunc init() { _ = os.Setenv(\"GODEBUG\", \"gctrace=1\") }\n"), 0600); err != nil {
		return "", err
	}
	overlay, err := json.Marshal(map[string]any{"Replace": map[string]string{accountPath: accountOverlay, cliPath: cliOverlay, exportPath: exportOverlay, correctionPath: correctionOverlay, correctedPath: correctedOverlay, importPath: importOverlay, tracePath: traceOverlay}})
	if err != nil {
		return "", err
	}
	overlayPath := filepath.Join(dir, "overlay.json")
	if err = os.WriteFile(overlayPath, overlay, 0600); err != nil {
		return "", err
	}
	binary := filepath.Join(dir, "corpus")
	build := exec.Command("go", "build", "-overlay", overlayPath, "-o", binary, "./apps/corpus/cmd/corpus")
	build.Dir = root
	build.Env = append(os.Environ(), "GOPROXY=off")
	if data, buildErr := build.CombinedOutput(); buildErr != nil {
		return "", fmt.Errorf("build CLI: %w %s", buildErr, data)
	}
	return binary, nil
}
