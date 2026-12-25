package registry

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
)

func TestCISBenchmark_BindingMatrix(t *testing.T) {
	cisCheckBindingMatrix(t, "cisbenchocifoundations-v3-1-2-pdf", "cisbenchocifoundations", "v3.1.2")
}

func TestCISBenchmark_DatabaseBindingMatrix(t *testing.T) {
	cisCheckBindingMatrix(t, "cisbenchazuredatabase-v2-0-1-pdf", "cisbenchazuredatabase", "v2.0.1")
}

func TestCISBenchmark_StorageBindingMatrix(t *testing.T) {
	cisCheckBindingMatrix(t, "cisbenchazurestorage-v2-0-1-pdf", "cisbenchazurestorage", "v2.0.1")
}

func cisCheckBindingMatrix(t *testing.T, id, code, version string) {
	t.Helper()
	entry := parse.Default()[id]
	syntheticSHA := strings.Repeat("a", 64)
	genericPDF := func() parse.PDFParser {
		return parse.PDFParser{Revision: "1", SourceSHA: syntheticSHA, Role: "text", Format: "pdf", Layout: true, Parse: func(parse.PDFInputs, string, *int) (*parse.Result, error) { return &parse.Result{}, nil }}
	}
	ocrFramework := func() Framework {
		return Framework{Code: code, Version: version, Name: "Invented", Publisher: "Invented", Language: "en", Access: "licensed", Ordinal: 1, CitationScheme: "cis-benchmark", Files: []File{{Path: "invented.pdf", SHA256: syntheticSHA, Size: 1, Role: "text", Format: "pdf"}}, OCR: &OCR{SchemaVersion: 1, Source: "invented.pdf", VisionRecipe: VisionRecipeV1, CheckerRecipe: "claude-opus-5-5/high/framework-ocr-check-1", VisionTerms: "invented-vision", CheckerTerms: "invented-checker"}}
	}
	pages := []string{"5   Index ........ 1\n", "5   Root\n\n5.1   Branch\n\n5.1.1   Leaf\nText.\n\n" + strings.Repeat(" ", 60) + "Annex A\nPreface.\n\nCLD.1.1 Root\n\nCLD.1.1.1 Child\nControl\nStatement.\n\n" + strings.Repeat(" ", 59) + "Annex B\n"}
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"invented control", func(t *testing.T) {
			called := false
			p := genericPDF()
			p.Parse = func(parse.PDFInputs, string, *int) (*parse.Result, error) { called = true; return &parse.Result{}, nil }
			table := parse.Table{"invented": p}
			if err := table.Validate(); err != nil {
				t.Errorf("invented table rejected: %v", err)
			}
			if meta, ok := table.Requirements("invented"); !ok || meta.Parse != nil || meta.Catalog != nil {
				t.Error("invented lookup exposed a callback")
			}
			if result, err := table.ParsePDF("invented", parse.PDFInputs{}, syntheticSHA, nil); err != nil || result == nil || !called {
				t.Errorf("invented callback rejected: %v", err)
			}
			count := 5
			if result, err := parse.Default().ParsePages("iso27017-2015-pdf", pages, "invented", "v1", parse.Default()["iso27017-2015-pdf"].SourceSHA, &count); err != nil || result == nil {
				t.Errorf("invented page fixture rejected: %v", err)
			}
			f := ocrFramework()
			f.Code, f.Version, f.CitationScheme = "invented", "v1", "invented"
			if err := f.validateOCR(parse.Default()); err != nil {
				t.Errorf("invented OCR rejected: %v", err)
			}
			if err := (&Registry{Frameworks: []Framework{f}}).ValidateWithTable(parse.Default()); err != nil {
				t.Errorf("invented registry rejected: %v", err)
			}
		}},
		{"lookup returns metadata only", func(t *testing.T) {
			for _, parserID := range []string{"nist-oscal-800-53", "iso27017-2015-pdf", id} {
				stored := parse.Default()[parserID]
				if stored.Parse != nil || stored.Catalog != nil {
					t.Errorf("default table exposed an executable callback for %s", parserID)
				}
				p, ok := parse.Default().Requirements(parserID)
				if !ok || p.Parse != nil || p.Catalog != nil {
					t.Errorf("lookup exposed an executable callback for %s", parserID)
				}
			}
		}},
		{"invalid input digests", func(t *testing.T) {
			for _, sha := range []string{"", "bad", strings.ToUpper(entry.SourceSHA), strings.Repeat("g", 64), " " + syntheticSHA} {
				called := false
				p := genericPDF()
				p.Parse = func(parse.PDFInputs, string, *int) (*parse.Result, error) { called = true; return &parse.Result{}, nil }
				if result, err := (parse.Table{"invented": p}).ParsePDF("invented", parse.PDFInputs{}, sha, nil); err == nil || result != nil || called {
					t.Errorf("invalid digest reached a parser: %q", sha)
				}
			}
		}},
		{"known ID foreign digest", func(t *testing.T) {
			table := parse.Table{id: genericPDF()}
			if err := table.Validate(); err == nil {
				t.Error("table accepted mismatched ID")
			}
			if _, ok := table.Requirements(id); ok {
				t.Error("requirements accepted mismatched ID")
			}
			if _, err := table.ParsePDF(id, parse.PDFInputs{}, syntheticSHA, nil); err == nil {
				t.Error("PDF accepted mismatched ID")
			}
		}},
		{"foreign ID known digest", func(t *testing.T) {
			f := genericPDF()
			f.SourceSHA = entry.SourceSHA
			table := parse.Table{"invented": f}
			if err := table.Validate(); err == nil {
				t.Error("table accepted foreign ID")
			}
			if _, ok := table.Requirements("invented"); ok {
				t.Error("requirements accepted foreign ID")
			}
			if _, err := table.ParsePDF("invented", parse.PDFInputs{}, entry.SourceSHA, nil); err == nil {
				t.Error("PDF accepted foreign ID")
			}
		}},
		{"foreign ID and digest known edition", func(t *testing.T) {
			f := genericPDF()
			f.EditionCode, f.EditionVersion = code, version
			table := parse.Table{"invented": f}
			if err := table.Validate(); err == nil {
				t.Error("table accepted mismatched edition")
			}
			if _, ok := table.Requirements("invented"); ok {
				t.Error("requirements accepted mismatched edition")
			}
			if _, err := table.ParsePDF("invented", parse.PDFInputs{}, syntheticSHA, nil); err == nil {
				t.Error("PDF accepted mismatched edition")
			}
			if genericPDF().MatchesEdition(code, version, "") {
				t.Error("edition predicate accepted a known benchmark")
			}
			framework := Framework{Code: code, Version: version, Parser: "invented", ParseSource: "invented.pdf", Files: []File{{Path: "invented.pdf", SHA256: syntheticSHA, Role: "text", Format: "pdf"}}}
			if _, err := framework.SelectedSourceWithTable(parse.Table{"invented": genericPDF()}); err == nil {
				t.Error("source selection accepted mismatched edition")
			}
			count := 5
			if _, err := parse.Default().ParsePages("iso27017-2015-pdf", pages, code, version, parse.Default()["iso27017-2015-pdf"].SourceSHA, &count); err == nil {
				t.Error("pages accepted mismatched edition")
			}
			data := []byte(`{"catalog":{"groups":[{"id":"a","title":"Invented","controls":[]}]}}`)
			count = 1
			if _, err := parse.Default().ParseCatalog("nist-oscal-800-53", data, code, version, &count); err == nil {
				t.Error("catalog accepted mismatched edition")
			}
		}},
		{"unselected foreign source", func(t *testing.T) {
			f := Framework{Code: code, Version: version, Name: "Invented", Publisher: "Invented", Language: "en", Access: "licensed", Ordinal: 1, CitationScheme: "cis-benchmark", Parser: id, ParseSource: "selected.pdf", Files: []File{{Path: "selected.pdf", SHA256: entry.SourceSHA, Size: 1, Role: "text", Format: "pdf"}, {Path: "other.pdf", SHA256: syntheticSHA, Size: 1, Role: "guide", Format: "pdf"}}}
			if _, err := f.SelectedSourceWithTable(parse.Default()); err == nil {
				t.Error("source selection ignored a foreign source")
			}
			if err := f.validateOCR(parse.Default()); err == nil {
				t.Error("OCR selection ignored a foreign source")
			}
			if err := (&Registry{Frameworks: []Framework{f}}).ValidateWithTable(parse.Default()); err == nil {
				t.Error("registry ignored a foreign source")
			}
		}},
		{"known binding cannot use OCR", func(t *testing.T) {
			f := ocrFramework()
			f.Parser, f.ParseSource, f.Files[0].SHA256 = id, f.OCR.Source, entry.SourceSHA
			if _, err := f.SelectedOCRSource(parse.Default()); err == nil {
				t.Error("OCR selector accepted a non-OCR benchmark binding")
			}
		}},
		{"OCR source shape", func(t *testing.T) {
			f := ocrFramework()
			f.Code, f.Version, f.CitationScheme = "invented", "v1", "invented"
			for _, change := range []string{"format", "role", "duplicate"} {
				candidate := f
				candidate.Files = append([]File(nil), f.Files...)
				switch change {
				case "format":
					candidate.Files[0].Format = "txt"
				case "role":
					candidate.Files[0].Role = "catalog"
				case "duplicate":
					candidate.Files = append(candidate.Files, candidate.Files[0])
				}
				if _, err := candidate.SelectedOCRSource(parse.Default()); err == nil {
					t.Errorf("OCR selector accepted invalid %s", change)
				}
			}
		}},
		{"OCR selector", func(t *testing.T) {
			f := ocrFramework()
			if _, err := f.SelectedOCRSource(parse.Default()); err == nil {
				t.Error("OCR selector accepted a mismatched benchmark")
			}
			f.Code, f.Version, f.CitationScheme = "invented", "v1", "invented"
			if file, err := f.SelectedOCRSource(parse.Default()); err != nil || file.Path != "invented.pdf" {
				t.Errorf("valid invented OCR source rejected: %v", err)
			}
		}},
		{"uppercase OCR digest", func(t *testing.T) {
			f := ocrFramework()
			f.Code, f.Version, f.CitationScheme, f.Files[0].SHA256 = "invented", "v1", "invented", strings.ToUpper(entry.SourceSHA)
			if err := f.validateOCR(parse.Default()); err == nil {
				t.Error("OCR selection accepted an uppercase digest")
			}
		}},
		{"unvalidated registry read", func(t *testing.T) {
			dir := t.TempDir()
			data := []byte("invented")
			if err := os.WriteFile(filepath.Join(dir, "invented.pdf"), data, 0600); err != nil {
				t.Fatal(err)
			}
			f := ocrFramework()
			f.Files[0].SHA256, f.Files[0].Size = fmt.Sprintf("%x", sha256.Sum256(data)), int64(len(data))
			if _, err := (&Registry{Frameworks: []Framework{f}}).ReadAt(dir, "invented.pdf", parse.Default()); err == nil {
				t.Error("registry read bypassed benchmark binding")
			}
		}},
		{"direct mapping enumeration", func(t *testing.T) {
			f := ocrFramework()
			if _, err := (&Registry{Frameworks: []Framework{f}}).DirectMappingSources(parse.Default()); err == nil {
				t.Error("direct mapping enumeration accepted a mismatched benchmark")
			}
		}},
		{"OCR cap identity", func(t *testing.T) {
			f := ocrFramework()
			cap := OCRCap{Code: code, Version: version, SourceSHA256: syntheticSHA, ApprovedOn: "2099-01-01", VisionRequests: 1, CheckerUSD: "1.00"}
			reg := &Registry{Frameworks: []Framework{f}, OCRCaps: []OCRCap{cap}}
			if _, err := reg.OCRCapFor(code, version, syntheticSHA, parse.Default()); err == nil {
				t.Error("OCR cap accepted a mismatched benchmark edition")
			}
		}},
		{"empty parser OCR source", func(t *testing.T) {
			f := ocrFramework()
			if err := f.validateOCR(parse.Default()); err == nil {
				t.Error("OCR selection accepted mismatched edition")
			}
			if err := (&Registry{Frameworks: []Framework{f}}).ValidateWithTable(parse.Default()); err == nil {
				t.Error("registry accepted mismatched OCR edition")
			}
		}},
		{"known digest in disabled OCR", func(t *testing.T) {
			f := ocrFramework()
			f.Code, f.Version, f.Files[0].SHA256 = "invented", "v1", entry.SourceSHA
			if err := f.validateOCR(parse.Default()); err == nil {
				t.Error("OCR selection accepted known digest")
			}
			if err := (&Registry{Frameworks: []Framework{f}}).ValidateWithTable(parse.Default()); err == nil {
				t.Error("registry accepted known digest")
			}
		}},
		{"replacement callback", func(t *testing.T) {
			f := entry
			f.Parse = genericPDF().Parse
			table := parse.Table{id: f}
			if err := table.Validate(); err == nil {
				t.Error("table accepted replaced callback")
			}
			if _, ok := table.Requirements(id); ok {
				t.Error("requirements accepted replaced callback")
			}
			if _, err := table.ParsePDF(id, parse.PDFInputs{}, entry.SourceSHA, nil); err == nil || err.Error() != "unknown parser" {
				t.Error("PDF accepted replaced callback")
			}
		}},
		{"stored callback", func(t *testing.T) {
			if entry.Parse != nil || entry.Catalog != nil {
				t.Error("known binding exposes a stored callback")
			}
			f, ok := parse.Default().Requirements(id)
			if !ok || f.Parse != nil || f.Catalog != nil {
				t.Error("requirements exposed a stored callback")
			}
		}},
	} {
		t.Run(tc.name, tc.run)
	}
}

func TestCISBenchmark_EveryBindingMatrix(t *testing.T) {
	bindings := 0
	for id, entry := range parse.Default() {
		if entry.CitationScheme != "cis-benchmark" {
			continue
		}
		bindings++
		t.Run(id, func(t *testing.T) {
			cisCheckBindingMatrix(t, id, entry.EditionCode, entry.EditionVersion)
		})
	}
	if bindings < 8 {
		t.Fatalf("benchmark bindings: %d", bindings)
	}
}
