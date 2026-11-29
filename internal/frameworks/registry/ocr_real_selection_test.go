package registry

import (
	"os"
	"strings"
	"testing"
)

func TestOCRSelection_ApprovedTCVN2025(t *testing.T) {
	data, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := Parse(strings.NewReader(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	for _, framework := range reg.Frameworks {
		if framework.Code != "tcvn14423" || framework.Version != "2025" {
			continue
		}
		if framework.Parser != "" || framework.OCR == nil {
			t.Fatalf("expected OCR preparation without parser: parser=%q OCR=%+v", framework.Parser, framework.OCR)
		}
		want := OCR{1, "tcvn/tcvn-14423-2025.pdf", "vision-ocr/builtin-latest/framework-ocr-vision-1", "claude-opus-5-5/high/framework-ocr-check-1", "google-vision-2026-11-28", "claude-commercial-2026-11-28"}
		if *framework.OCR != want {
			t.Fatalf("OCR=%+v, want %+v", *framework.OCR, want)
		}
		for id, provider := range map[string]string{framework.OCR.VisionTerms: "google-vision", framework.OCR.CheckerTerms: "claude"} {
			if term, ok := reg.OCRProviderTerms[id]; !ok || term.Provider != provider {
				t.Errorf("terms %q: got %+v, want provider %q", id, term, provider)
			}
		}
		for _, file := range framework.Files {
			if file.Path != framework.OCR.Source {
				continue
			}
			if file.Role != "guide" || file.Format != "pdf" {
				t.Fatalf("unexpected OCR source: %+v", file)
			}
			cap, err := reg.OCRCapFor(framework.Code, framework.Version, file.SHA256)
			if err != nil || cap.VisionRequests != 48 || cap.ClaudeUSD != "4.64" {
				t.Fatalf("OCR cap=%+v error=%v", cap, err)
			}
			return
		}
		t.Fatal("OCR source is not registered")
	}
	t.Fatal("TCVN 14423 edition 2025 is not registered")
}
