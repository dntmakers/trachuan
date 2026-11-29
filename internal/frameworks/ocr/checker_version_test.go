package ocr

import (
	"context"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestCheckerList_UnsupportedByConsumers(t *testing.T) {
	edition := registry.Framework{Code: "example", Version: "2025", Parser: "parser", OCR: &registry.OCR{SchemaVersion: 2}}
	reg := &registry.Registry{Frameworks: []registry.Framework{edition}}
	cap := registry.OCRCap{Code: "example", Version: "2025"}
	cases := []struct {
		name string
		run  func() error
	}{
		{"capture", func() error {
			_, err := captureEditionSelection(context.Background(), nil, captureEdition{edition: edition}, nil, nil, nil, nil)
			return err
		}},
		{"replay", func() error { _, err := VerifyReplay("", reg, nil); return err }},
		{"prepare", func() error {
			return prepareVisionSource(context.Background(), "", "", reg, cap, googleTermsID, nil, 0, 0, false, time.Now, nil)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.run(); err == nil || !strings.Contains(err.Error(), "checker list not supported yet") {
				t.Fatalf("error=%v", err)
			}
		})
	}
}

func TestCapture_RejectsCheckerListBeforeLedger(t *testing.T) {
	entry := parse.PDFParser{Revision: "1", SourceSHA: strings.Repeat("a", 64), Role: "text", Format: "pdf", OCRPages: true, Parse: func(parse.PDFInputs, string, *int) (*parse.Result, error) { return nil, nil }}
	table := parse.Table{"invented": entry}
	raw := strings.NewReplacer("alpha.txt", "alpha.pdf", "format: txt", "format: pdf", "parser: \"\"", "parser: invented\n    parse_source: alpha.pdf").Replace(captureRegistry())
	raw += "    ocr:\n      schema_version: 2\n      source: alpha.pdf\n      vision_recipe: vision-ocr/builtin-latest/framework-ocr-vision-1\n      vision_terms: google-vision-2026-11-28\n      checkers:\n        - checker_recipe: claude-opus-5-5/high/framework-ocr-check-1\n          checker_terms: claude-commercial-2026-11-28\n"
	t.Setenv("HOME", t.TempDir())
	_, err := Capture(context.Background(), []byte(raw), table, "missing-work", "missing-output", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "checker list not supported yet") {
		t.Fatalf("capture error: %v", err)
	}
}
