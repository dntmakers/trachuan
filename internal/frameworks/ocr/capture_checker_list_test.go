package ocr

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestCaptureSelection_InvalidCheckerTermsWithoutVision(t *testing.T) {
	for _, version := range []int{1, 2} {
		edition := registry.Framework{OCR: &registry.OCR{SchemaVersion: version, VisionRecipe: registry.VisionRecipeV1, CheckerTerms: "absent", Checkers: []registry.OCRChecker{{CheckerRecipe: "gpt-6-astra/high/framework-ocr-check-2", CheckerTerms: openAITermsID}}}}
		row, err := captureEditionSelection(context.Background(), nil, captureEdition{row: captureRow{SchemaVersion: 1, Code: "example", Version: "2025", PDFSHA256: strings.Repeat("a", 64)}, edition: edition}, nil, nil, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(row)
		if err != nil {
			t.Fatal(err)
		}
		data = append(data, '\n')
		want := `{"schema_version":1,"code":"example","version":"2025","pdf_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","vision":{"status":"invalid","manifest_sha256":null},"checker":{"status":"invalid","manifest_sha256":null}}` + "\n"
		if string(data) != want {
			t.Fatalf("version %d: got %s, want %s", version, data, want)
		}
	}
}

func TestSelectChecker_OrderAndStatus(t *testing.T) {
	for _, tc := range []struct {
		name     string
		statuses []string
		want     string
		index    int
	}{
		{"first verified", []string{"verified", "verified"}, "verified", 0},
		{"invalid then verified", []string{"invalid", "verified"}, "verified", 1},
		{"both missing", []string{"missing", "missing"}, "missing", -1},
		{"openai only", []string{"verified"}, "verified", 0},
		{"invalid and missing", []string{"invalid", "missing"}, "invalid", -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			index, status, err := selectChecker(len(tc.statuses), func(i int) (string, error) { return tc.statuses[i], nil })
			if err != nil || index != tc.index || status != tc.want {
				t.Fatalf("index=%d status=%s error=%v", index, status, err)
			}
		})
	}
}
