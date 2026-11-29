package command

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
	"github.com/xuri/excelize/v2"
)

func TestLocalOCRBlockedDiagnostic(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("FRAMEWORKS_SOURCE_DIR", dir)
	if err := os.Mkdir("sources", 0700); err != nil {
		t.Fatal(err)
	}
	data := []byte("synthetic PDF")
	if err := os.WriteFile("source.pdf", data, 0600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	//nolint:misspell // Registry fields follow the design.
	reg := fmt.Sprintf(`frameworks:
  - code: alpha
    version: '1'
    name: Invented
    publisher: Invented
    language: en
    access: free
    licence_kind: public-domain
    licence_url: https://example.invalid/license
    ordinal: 1
    citation_scheme: invented
    parser: invented
    parse_source: source.pdf
    expected_controls: 1
    ocr:
      schema_version: 1
      source: source.pdf
      vision_recipe: vision-ocr/builtin-latest/framework-ocr-vision-1
      checker_recipe: claude-opus-5-5/high/framework-ocr-check-1
      vision_terms: invented-vision
      checker_terms: invented-checker
    files:
      - path: source.pdf
        sha256: %x
        size: %d
        role: text
        format: pdf
`, sum, len(data))
	if err := os.WriteFile("sources/frameworks.yaml", []byte(reg), 0600); err != nil {
		t.Fatal(err)
	}
	table := parse.Table{"invented": {Revision: "1", SourceSHA: fmt.Sprintf("%x", sum), Role: "text", Format: "pdf", OCRPages: true, Parse: func(parse.PDFInputs, string, *int) (*parse.Result, error) {
		t.Fatal("blocked parser called")
		return nil, nil
	}}}
	if _, err := registry.ParseWithTable(bytes.NewReader([]byte(reg)), table); err != nil {
		t.Fatal(err)
	}
	gate := func(context.Context, *registry.Registry) (map[build.OCREditionKey]build.OCRGateDecision, error) {
		return map[build.OCREditionKey]build.OCRGateDecision{}, nil
	}
	var out bytes.Buffer
	if err := RunWithLocalGate(context.Background(), []string{"alpha", "1"}, &out, nil, table, gate); err != nil {
		t.Fatal(err)
	}
	if out.String() != "ocr_blocked\n" {
		t.Fatalf("output %q", out.String())
	}
	out.Reset()
	if err := RunWithLocalGate(context.Background(), []string{"edges"}, &out, nil, table, gate); err != nil {
		t.Fatal(err)
	}
}

func TestLocalOCREdgesRemainUnresolved(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("FRAMEWORKS_SOURCE_DIR", dir)
	workbook := excelize.NewFile()
	if err := workbook.SetSheetName("Sheet1", "Relationships-AC"); err != nil {
		t.Fatal(err)
	}
	for cell, value := range map[string]string{"A1": "Focal Document Element", "B1": "Reference Document Element", "C1": "Comments (optional)", "A2": "AC-1", "B2": "5.2"} {
		if err := workbook.SetCellStr("Relationships-AC", cell, value); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	if err := workbook.Write(&buf); err != nil {
		t.Fatal(err)
	}
	if err := workbook.Close(); err != nil {
		t.Fatal(err)
	}
	file := func(name, role, format, parser string, data []byte) registry.File {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(data)
		return registry.File{Path: name, Role: role, Format: format, Parser: parser, SHA256: fmt.Sprintf("%x", sum), Size: int64(len(data))}
	}
	catalog := file("catalog.json", "catalog", "json", "", []byte(`{"catalog":{"groups":[{"id":"ac","title":"group","controls":[{"id":"ac-1","title":"invented"}]}]}}`))
	mapping := file("mapping.xlsx", "mapping workbook", "xlsx", "nist-olir", buf.Bytes())
	pdf := file("source.pdf", "text", "pdf", "", []byte("synthetic PDF"))
	count := 1
	catalogCount := 2
	reg := &registry.Registry{Frameworks: []registry.Framework{
		{Code: "nist80053", Version: "r5", Parser: "nist-oscal-800-53", ExpectedControls: &catalogCount, Files: []registry.File{catalog, mapping}},
		{Code: "iso27001", Version: "2022", Parser: "invented", ParseSource: pdf.Path, ExpectedControls: &count, Files: []registry.File{pdf}},
	}}
	table := parse.Default()
	table["invented"] = parse.PDFParser{Revision: "1", SourceSHA: pdf.SHA256, Role: "text", Format: "pdf", OCRPages: true, Parse: func(parse.PDFInputs, string, *int) (*parse.Result, error) {
		t.Fatal("blocked parser called")
		return nil, nil
	}}
	var out bytes.Buffer
	if err := edgeStatsWithGate(context.Background(), reg, &out, nil, table, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "unresolved: 1\n") || !strings.Contains(out.String(), "resolved: 0\n") {
		t.Fatalf("report %q", out.String())
	}
}
