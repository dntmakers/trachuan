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
	"danny.vn/trachuan/internal/frameworks/ocr"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestLocalCommands_RealGateRefusesMalformedApprovals(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	source, work := filepath.Join(root, "source"), filepath.Join(root, "work")
	for _, dir := range []string{filepath.Join(source, "trachuan"), work, "sources"} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TMPDIR", root)
	t.Setenv("FRAMEWORKS_SOURCE_DIR", source)
	t.Setenv("FRAMEWORKS_WORK_DIR", work)
	data := []byte("synthetic PDF")
	if err := os.WriteFile(filepath.Join(source, "source.pdf"), data, 0600); err != nil {
		t.Fatal(err)
	}
	sum := fmt.Sprintf("%x", sha256.Sum256(data))
	edition := func(code, parser, path, digest string) string {
		//nolint:misspell // Registry fields follow the design.
		return fmt.Sprintf("  - code: %s\n    version: '1'\n    name: Invented\n    publisher: Invented\n    language: en\n    access: free\n    licence_kind: public-domain\n    licence_url: https://example.invalid/license\n    ordinal: 1\n    citation_scheme: invented\n    parser: %s\n    parse_source: %s\n    expected_controls: 1\n    ocr:\n      schema_version: 1\n      source: %s\n      vision_recipe: vision-ocr/builtin-latest/framework-ocr-vision-1\n      checker_recipe: claude-opus-5-5/high/framework-ocr-check-1\n      vision_terms: invented-vision\n      checker_terms: invented-checker\n    files:\n      - path: %s\n        sha256: %s\n        size: 13\n        role: text\n        format: pdf\n", code, parser, path, path, path, digest)
	}
	reg := "frameworks:\n" + edition("alpha", "invented", "source.pdf", sum) + edition("beta", "invented-two", "other.pdf", strings.Repeat("a", 64))
	if err := os.WriteFile("sources/frameworks.yaml", []byte(reg), 0600); err != nil {
		t.Fatal(err)
	}
	refuse := func(parse.PDFInputs, string, *int) (*parse.Result, error) {
		t.Fatal("parser ran with a malformed approval file")
		return nil, nil
	}
	table := parse.Table{
		"invented":     {Revision: "1", SourceSHA: sum, Role: "text", Format: "pdf", OCRPages: true, Parse: refuse},
		"invented-two": {Revision: "1", SourceSHA: strings.Repeat("a", 64), Role: "text", Format: "pdf", OCRPages: true, Parse: refuse},
	}
	if _, err := registry.ParseForCapture(strings.NewReader(reg), table); err != nil {
		t.Fatal(err)
	}
	var gateErr error
	gate := func(ctx context.Context, selected *registry.Registry) (map[build.OCREditionKey]build.OCRGateDecision, error) {
		cfg, cfgErr := build.ConfigFromEnv()
		if cfgErr != nil {
			gateErr = cfgErr
			return nil, cfgErr
		}
		decisions, err := ocr.CaptureService{}.LocalGate(ctx, cfg, selected, nil, nil)
		gateErr = err
		return decisions, err
	}
	input := filepath.Join(root, "titles.csv")
	if err := os.WriteFile(input, []byte("framework_code,version_label,citation_norm,title\nalpha,1,A,Title\n"), 0600); err != nil {
		t.Fatal(err)
	}
	commands := map[string]func() error{
		"edition": func() error {
			return RunWithLocalGate(context.Background(), testConfig(t), []string{"alpha", "1"}, &bytes.Buffer{}, nil, table, gate)
		},
		"edges": func() error {
			return RunWithLocalGate(context.Background(), testConfig(t), []string{"edges"}, &bytes.Buffer{}, nil, table, gate)
		},
		"import-titles": func() error {
			cfg, err := build.ConfigFromEnv()
			if err != nil {
				return err
			}
			return build.ImportTitlesWithConfig(context.Background(), cfg, input, nil, table, gate)
		},
		"check-titles": func() error {
			cfg, err := build.ConfigFromEnv()
			if err != nil {
				return err
			}
			return build.CheckTitlesWithConfig(context.Background(), cfg, nil, table, gate)
		},
	}
	malformed := "schema_version: 1\napprovals:\n  - code: beta\n    version: '1'\n    pdf_sha256: x\n    pages_sha256: " + strings.Repeat("b", 64) + "\n"
	if err := os.WriteFile(filepath.Join(source, "trachuan", "ocr-approvals.yaml"), []byte(malformed), 0600); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		for name, run := range commands {
			gateErr = nil
			if err := run(); err == nil || gateErr == nil || !strings.Contains(gateErr.Error(), want) {
				t.Fatalf("%s: command error %v, gate error %v, want %q", name, err, gateErr, want)
			}
		}
	}
	check("parse OCR approvals")
	t.Setenv("HOME", root)
	check("account home override refused")
}
