package ocr

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestCorrectionExport_RequiresVersionThree(t *testing.T) {
	s, _, _, _ := testBundleStore(t)
	reg := &registry.Registry{ParserTable: parse.Default(), Frameworks: []registry.Framework{{Code: "example", Version: "1", OCR: &registry.OCR{SchemaVersion: 2}}}}
	_, _, err := exportCorrectionLocked(context.Background(), s.ledger, reg, "example", "1", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", AgentExportOptions{}, time.Now())
	if err == nil {
		t.Fatal("accepted version 2")
	}
}

func TestCorrectionHandoff_IncompleteRequestDoesNotBlockLedger(t *testing.T) {
	_, work, _, _ := testBundleStore(t)
	path := filepath.Join(work, "ocr", "handoff")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, strings.Repeat("a", 32)+".json"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := inspectOCRRoot(work); err != nil {
		t.Fatal(err)
	}
}

func TestRegistryCheckers_VersionThree(t *testing.T) {
	want := []registry.OCRChecker{{CheckerRecipe: "test", CheckerTerms: "terms"}}
	got, err := registryCheckers(&registry.OCR{SchemaVersion: 3, Checkers: want})
	if err != nil || len(got) != 1 || got[0] != want[0] {
		t.Fatalf("got %v: %v", got, err)
	}
}
