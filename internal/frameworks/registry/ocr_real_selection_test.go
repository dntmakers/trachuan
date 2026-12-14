package registry

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
)

func TestOCRSelection_ApprovedTCVN2025(t *testing.T) {
	data, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := ParseWithTable(strings.NewReader(string(data)), parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	for _, framework := range reg.Frameworks {
		if framework.Code != "tcvn14423" || framework.Version != "2025" {
			continue
		}
		if framework.Parser != "tcvn14423-2025-ocr" || framework.OCR == nil {
			t.Fatalf("expected enabled OCR parser: parser=%q OCR=%+v", framework.Parser, framework.OCR)
		}
		if framework.ParseSource != framework.OCR.Source || framework.ExpectedControls == nil || *framework.ExpectedControls != 249 {
			t.Fatalf("parse source %q expected controls %v", framework.ParseSource, framework.ExpectedControls)
		}
		if len(framework.Files) != 1 {
			t.Fatalf("got %d files, want only the PDF", len(framework.Files))
		}
		want := OCR{SchemaVersion: 3, Source: "tcvn/tcvn-14423-2025.pdf", VisionRecipe: "vision-ocr/builtin-latest/framework-ocr-vision-1", VisionTerms: "google-vision-2026-11-28", Checkers: []OCRChecker{{"claude-opus-5-5/high/framework-ocr-check-1", "claude-commercial-2026-11-28"}, {"gpt-6-astra/high/framework-ocr-check-2", "openai-api-standard-2026-11-29"}, {"agent-sol/framework-ocr-check-agent-1", "coding-agents-2026-11-30"}}, Correction: &OCRCorrection{Recipe: "agent-sol/framework-ocr-correct-1", Terms: "coding-agents-2026-12-01", Checkers: []OCRChecker{{"agent-sol/framework-ocr-check-corrected-1", "coding-agents-2026-12-01"}}}}
		if !reflect.DeepEqual(*framework.OCR, want) {
			t.Fatalf("OCR=%+v, want %+v", *framework.OCR, want)
		}
		for id, provider := range map[string]string{framework.OCR.VisionTerms: "google-vision", framework.OCR.Checkers[0].CheckerTerms: "claude", framework.OCR.Correction.Terms: "coding-agents"} {
			if term, ok := reg.OCRProviderTerms[id]; !ok || term.Provider != provider {
				t.Errorf("terms %q: got %+v, want provider %q", id, term, provider)
			}
		}
		for _, file := range framework.Files {
			if file.Path != framework.OCR.Source {
				continue
			}
			if file.Role != "text" || file.Format != "pdf" {
				t.Fatalf("unexpected OCR source: %+v", file)
			}
			cap, err := reg.OCRCapFor(framework.Code, framework.Version, file.SHA256, parse.Default())
			if err != nil || cap.VisionRequests != 48 || cap.CheckerUSD != "4.64" || cap.ClaudeUSD != "" || cap.ApprovedOn != "2026-11-28" {
				t.Fatalf("OCR cap=%+v error=%v", cap, err)
			}
			return
		}
		t.Fatal("OCR source is not registered")
	}
	t.Fatal("TCVN 14423 edition 2025 is not registered")
}
