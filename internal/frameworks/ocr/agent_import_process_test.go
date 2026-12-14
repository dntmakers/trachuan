package ocr

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/registry"
	"gopkg.in/yaml.v3"
)

func agentImportProcessBinary(t *testing.T) (string, string) {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is unavailable on PATH")
	}
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	accountPath := filepath.Join(root, "internal/frameworks/ocr/ledger_account.go")
	account, err := os.ReadFile(accountPath)
	if err != nil {
		t.Fatal(err)
	}
	original := "if err != nil || home != account.HomeDir {"
	if !bytes.Contains(account, []byte(original)) {
		t.Fatal("account home check changed")
	}
	account = bytes.Replace(account, []byte(original), []byte("if err != nil {"), 1)
	account = bytes.Replace(account, []byte("return account.HomeDir, nil"), []byte("return home, nil"), 1)
	accountOverlay := filepath.Join(dir, "account.go")
	if err = os.WriteFile(accountOverlay, account, 0600); err != nil {
		t.Fatal(err)
	}
	cliPath := filepath.Join(root, "apps/corpus/internal/cli/frameworks_ocr_agent.go")
	cli, err := os.ReadFile(cliPath)
	if err != nil {
		t.Fatal(err)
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
		t.Fatal("agent options changed")
	}
	cli = bytes.Replace(cli, []byte(old), []byte(newText), 1)
	cliOverlay := filepath.Join(dir, "agent.go")
	if err = os.WriteFile(cliOverlay, cli, 0600); err != nil {
		t.Fatal(err)
	}
	exportPath := filepath.Join(root, "internal/frameworks/ocr/agent_export.go")
	exportSource, err := os.ReadFile(exportPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(exportSource, []byte("options.Renderer, time.Now())")) {
		t.Fatal("agent export clock changed")
	}
	exportSource = bytes.Replace(exportSource, []byte("options.Renderer, time.Now())"), []byte("options.Renderer, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))"), 1)
	exportOverlay := filepath.Join(dir, "export.go")
	if err = os.WriteFile(exportOverlay, exportSource, 0600); err != nil {
		t.Fatal(err)
	}
	correctionPath := filepath.Join(root, "internal/frameworks/ocr/correction_import.go")
	correctionSource, err := os.ReadFile(correctionPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(correctionSource, []byte("time.Now")) {
		t.Fatal("correction import clock changed")
	}
	correctionSource = bytes.ReplaceAll(correctionSource, []byte("time.Now"), []byte("func() time.Time { return time.Date(2026, 12, 1, 2, 0, 0, 0, time.UTC) }"))
	correctionOverlay := filepath.Join(dir, "correction.go")
	if err = os.WriteFile(correctionOverlay, correctionSource, 0600); err != nil {
		t.Fatal(err)
	}
	correctedPath := filepath.Join(root, "internal/frameworks/ocr/corrected_check_export.go")
	correctedSource, err := os.ReadFile(correctedPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(correctedSource, []byte("options, time.Now())")) {
		t.Fatal("corrected check export clock changed")
	}
	correctedSource = bytes.Replace(correctedSource, []byte("options, time.Now())"), []byte("options, time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC))"), 1)
	correctedOverlay := filepath.Join(dir, "corrected.go")
	if err = os.WriteFile(correctedOverlay, correctedSource, 0600); err != nil {
		t.Fatal(err)
	}
	importPath := filepath.Join(root, "internal/frameworks/ocr/agent_import.go")
	importSource, err := os.ReadFile(importPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(importSource, []byte("options, time.Now)")) {
		t.Fatal("agent import clock changed")
	}
	importSource = bytes.Replace(importSource, []byte("options, time.Now)"), []byte("options, func() time.Time { return time.Date(2026, 12, 1, 4, 0, 0, 0, time.UTC) })"), 1)
	importOverlay := filepath.Join(dir, "import.go")
	if err = os.WriteFile(importOverlay, importSource, 0600); err != nil {
		t.Fatal(err)
	}
	tracePath := filepath.Join(root, "apps/corpus/internal/cli/frameworks_gctrace_fixture.go")
	traceOverlay := filepath.Join(dir, "trace.go")
	if err = os.WriteFile(traceOverlay, []byte("package cli\nimport \"os\"\nfunc init() { _ = os.Setenv(\"GODEBUG\", \"gctrace=1\") }\n"), 0600); err != nil {
		t.Fatal(err)
	}
	overlay, err := json.Marshal(map[string]any{"Replace": map[string]string{accountPath: accountOverlay, cliPath: cliOverlay, exportPath: exportOverlay, correctionPath: correctionOverlay, correctedPath: correctedOverlay, importPath: importOverlay, tracePath: traceOverlay}})
	if err != nil {
		t.Fatal(err)
	}
	overlayPath := filepath.Join(dir, "overlay.json")
	if err = os.WriteFile(overlayPath, overlay, 0600); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(dir, "corpus")
	build := exec.Command("go", "build", "-overlay", overlayPath, "-o", binary, "./apps/corpus/cmd/corpus")
	build.Dir = root
	build.Env = append(os.Environ(), "GOPROXY=off")
	if data, buildErr := build.CombinedOutput(); buildErr != nil {
		t.Fatalf("build CLI: %v %s", buildErr, data)
	}
	return binary, dir
}

func agentImportProcess(t *testing.T, home, work string, reg *registry.Registry, pdf, image []byte) func(string, string, string, int) {
	t.Helper()
	binary, dir := agentImportProcessBinary(t)
	var err error
	fixture := filepath.Join(dir, "fixture")
	sources := filepath.Join(fixture, "sources")
	source := filepath.Join(dir, "source")
	for _, path := range []string{fixture, sources, source} {
		if err = os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err = os.WriteFile(filepath.Join(source, "source.pdf"), pdf, 0600); err != nil {
		t.Fatal(err)
	}
	imagePath := filepath.Join(dir, "page.jpg")
	if err = os.WriteFile(imagePath, image, 0600); err != nil {
		t.Fatal(err)
	}
	f := reg.Frameworks[0]
	f.Name, f.Publisher, f.Language, f.Access = "Synthetic", "Example", "en", "licensed"
	f.Ordinal, f.CitationScheme, f.Aliases = 1, "shared", []string{"Synthetic Standard"}
	f.Parser = ""
	f.Files = slices.Clone(f.Files)
	f.Files[0].Role = "guide"
	f.OCR.VisionRecipe = "vision-ocr/builtin-latest/framework-ocr-vision-1"
	fixtureReg := registry.Registry{ParserTable: parse.Default(), Frameworks: []registry.Framework{f}, OCRProviderTerms: reg.OCRProviderTerms}
	raw, err := yaml.Marshal(fixtureReg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = registry.ParseWithTable(bytes.NewReader(raw), parse.Default()); err != nil {
		t.Fatalf("synthetic registry: %v\n%s", err, raw)
	}
	if err = os.WriteFile(filepath.Join(sources, "frameworks.yaml"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	env := append(os.Environ(), "HOME="+home, "FRAMEWORKS_WORK_DIR="+work, "FRAMEWORKS_SOURCE_DIR="+source, "TEST_AGENT_IMAGE="+imagePath)
	exportCmd := exec.Command(binary, "frameworks", "ocr", "agent-export", f.Code, f.Version)
	exportCmd.Dir, exportCmd.Env = fixture, env
	var exportOut, exportErr bytes.Buffer
	exportCmd.Stdout, exportCmd.Stderr = &exportOut, &exportErr
	if err = exportCmd.Run(); err != nil || exportErr.Len() != 0 {
		t.Fatalf("CLI export: %v stdout %q stderr %q", err, exportOut.String(), exportErr.String())
	}
	exportID := strings.TrimSuffix(exportOut.String(), "\n")
	if !validHex(exportID, 32) || exportOut.String() != exportID+"\n" {
		t.Fatalf("invalid export output %q", exportOut.String())
	}
	handoffPath := filepath.Join(work, "ocr", "agent", exportID, "handoff.json")
	data, err := os.ReadFile(handoffPath)
	if err != nil {
		t.Fatal(err)
	}
	var handoff agentHandoff
	if json.Unmarshal(data, &handoff) != nil || handoff.RunID != exportID || handoff.Operation != "vision_check" || len(handoff.BatchPageCounts) != 1 || handoff.BatchPageCounts[0] != 1 {
		t.Fatalf("invalid export handoff: %s", data)
	}
	if _, err = readOCRPrivateFile(handoffPath, 1024*1024); err != nil {
		t.Fatalf("unsafe export handoff: %v", err)
	}
	return func(code, version, run string, status int) {
		t.Helper()
		cmd := exec.Command(binary, "frameworks", "ocr", "agent-import", code, version, "--run-id", run)
		cmd.Dir = fixture
		cmd.Env = env
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		runErr := cmd.Run()
		got := 0
		if runErr != nil {
			if exit, ok := runErr.(*exec.ExitError); ok {
				got = exit.ExitCode()
			} else {
				t.Fatal(runErr)
			}
		}
		if got != status || stdout.Len() != 0 || stderr.Len() != 0 {
			t.Fatalf("CLI status %d, stdout %q, stderr %q", got, stdout.String(), stderr.String())
		}
	}
}

func agentSyntheticPDF() []byte {
	var data bytes.Buffer
	data.WriteString("%PDF-1.7\n")
	offsets := []int{0}
	for i, obj := range []string{"<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R] /Count 1 >>", "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 72 72] /Resources << >> >>"} {
		offsets = append(offsets, data.Len())
		_, _ = fmt.Fprintf(&data, "%d 0 obj\n%s\nendobj\n", i+1, obj)
	}
	xref := data.Len()
	data.WriteString("xref\n0 4\n0000000000 65535 f \n")
	for _, offset := range offsets[1:] {
		_, _ = fmt.Fprintf(&data, "%010d 00000 n \n", offset)
	}
	_, _ = fmt.Fprintf(&data, "trailer\n<< /Size 4 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", xref)
	return data.Bytes()
}
