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
	binary, err := processBinary.path()
	if err != nil {
		t.Fatal(err)
	}
	return binary, t.TempDir()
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
