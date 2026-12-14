package parse

import (
	"strings"
	"testing"
)

func TestTable_RejectsNil(t *testing.T) {
	var table Table
	if table.Clone() != nil || table.Validate() == nil {
		t.Error("nil table became usable")
	}
	if _, ok := table.Requirements("nist-oscal-800-53"); ok {
		t.Error("nil table resolved a default parser")
	}
	if _, _, _, err := table.CISBenchmarkEdition("invented", "1"); err == nil {
		t.Error("nil table accepted an edition lookup")
	}
	if err := table.ValidateCISRegistryBinding("", "invented", "1", nil); err == nil {
		t.Error("nil table accepted a source lookup")
	}
}

func TestTable_NeedsPDF(t *testing.T) {
	entry := PDFParser{Revision: "1", SourceSHA: strings.Repeat("a", 64), Role: "text", Format: "pdf", Parse: func(PDFInputs, string, *int) (*Result, error) { return nil, nil }}
	layout := entry
	layout.Layout = true
	bbox := entry
	bbox.BBox = true
	ocr := entry
	ocr.OCRPages = true
	if err := ocr.Validate(); err != nil {
		t.Fatalf("OCR parser invalid: %v", err)
	}
	catalog := PDFParser{Revision: "1", Legacy: true, Role: "catalog", Catalog: func([]byte, string, string, *int) (*Result, error) { return nil, nil }}
	table := Table{"layout": layout, "bbox": bbox, "ocr": ocr, "catalog": catalog}
	for _, tc := range []struct {
		name string
		want bool
	}{
		{"layout", true},
		{"bbox", true},
		{"ocr", false},
		{"catalog", false},
		{"unknown", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := table.NeedsPDF(tc.name); got != tc.want {
				t.Fatalf("NeedsPDF(%q) = %v, want %v", tc.name, got, tc.want)
			}
		})
	}
}

func TestPDFParser_RejectsInvalidOCRCapabilities(t *testing.T) {
	base := PDFParser{Revision: "1", SourceSHA: strings.Repeat("a", 64), Role: "text", Format: "pdf", OCRPages: true, Parse: func(PDFInputs, string, *int) (*Result, error) { return nil, nil }}
	for _, tc := range []struct {
		name   string
		mutate func(*PDFParser)
	}{
		{"bbox", func(p *PDFParser) { p.BBox = true }},
		{"layout", func(p *PDFParser) { p.Layout = true }},
		{"no parse", func(p *PDFParser) { p.Parse = nil }},
		{"role", func(p *PDFParser) { p.Role = "catalog" }},
		{"format", func(p *PDFParser) { p.Format = "xlsx" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := base
			tc.mutate(&entry)
			if err := entry.Validate(); err == nil {
				t.Fatal("invalid OCR parser accepted")
			}
		})
	}
	catalog := PDFParser{Revision: "1", Legacy: true, Role: "catalog", Catalog: func([]byte, string, string, *int) (*Result, error) { return nil, nil }}
	if err := catalog.Validate(); err != nil {
		t.Fatalf("catalog parser invalid: %v", err)
	}
	catalog.OCRPages = true
	if err := catalog.Validate(); err == nil {
		t.Fatal("catalog parser with OCR capability accepted")
	}
}

func TestTable_TCVN14423OCR(t *testing.T) {
	table := Default()
	entry, ok := table.Requirements(tcvn14423TestName)
	if !ok {
		t.Fatal("TCVN 14423 OCR parser missing")
	}
	if entry.SourceSHA != tcvn14423TestSHA || entry.Revision != "1" || entry.Role != "text" || entry.Format != "pdf" || !entry.OCRPages || entry.Layout || entry.BBox || table.NeedsPDF(tcvn14423TestName) {
		t.Fatal("invalid TCVN 14423 OCR parser capabilities")
	}
}
