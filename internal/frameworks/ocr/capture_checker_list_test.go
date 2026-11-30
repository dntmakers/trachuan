package ocr

import (
	"context"
	"testing"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestCaptureSelection_CheckerListWithoutVisionIsMissing(t *testing.T) {
	edition := registry.Framework{Code: "example", Version: "2025", Parser: "parser", OCR: &registry.OCR{SchemaVersion: 2, Checkers: []registry.OCRChecker{{CheckerRecipe: "gpt-6-astra/high/framework-ocr-check-2", CheckerTerms: openAITermsID}}}}
	row, err := captureEditionSelection(context.Background(), nil, captureEdition{edition: edition}, nil, nil, nil, nil)
	if err != nil || row.Checker.Status != "missing" {
		t.Fatalf("checker status %q: %v", row.Checker.Status, err)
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
