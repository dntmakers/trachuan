package registry

import (
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
)

func TestCISBenchmark_SourceBinding(t *testing.T) {
	sha := strings.Repeat("a", 64)
	table := parse.Table{"invented": {Revision: "1", SourceSHA: sha, Role: "text", Format: "pdf", Layout: true, Parse: func(parse.PDFInputs, string, *int) (*parse.Result, error) { return nil, nil }}}
	f := Framework{Code: "cisbenchocifoundations", Version: "v3.1.2", Parser: "invented", ParseSource: "invented.pdf", Files: []File{{Path: "invented.pdf", Role: "text", Format: "pdf", SHA256: sha}}}
	if _, err := f.SelectedSourceWithTable(table); err == nil {
		t.Fatal("generic parser selected for a known benchmark edition")
	}
}

func TestParseSourceSelection(t *testing.T) {
	base := strings.NewReplacer("role: text", "role: catalog", "format: txt", "format: xlsx", "parser: \"\"", "parser: csa-ccm-4-1-xlsx", strings.Repeat("a", 64), parse.Default()["csa-ccm-4-1-xlsx"].SourceSHA).Replace(validRegistry())
	for _, tc := range []struct {
		name, source string
		ok           bool
	}{
		{"matching", "alpha.txt", true},
		{"missing", "", false},
		{"unknown", "other.xlsx", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := strings.Replace(base, "    expected_controls:", "    parse_source: \""+tc.source+"\"\n    expected_controls:", 1)
			_, err := Parse(strings.NewReader(input))
			if (err == nil) != tc.ok {
				t.Fatalf("Parse success = %v, want %v", err == nil, tc.ok)
			}
		})
	}
}

func TestCSASourceSelectionRequiresPinnedSHA(t *testing.T) {
	entry := parse.Default()["csa-ccm-4-1-xlsx"]
	if len(entry.SourceSHA) != 64 {
		t.Fatal("CSA source fingerprint is not pinned")
	}
	v := Framework{Parser: "csa-ccm-4-1-xlsx", ParseSource: "chosen.xlsx", Files: []File{{Path: "chosen.xlsx", Role: "catalog", Format: "xlsx", SHA256: entry.SourceSHA}}}
	if _, err := v.SelectedSource(); err != nil {
		t.Fatal(err)
	}
	v.Files[0].SHA256 = strings.Repeat("a", 64)
	if _, err := v.SelectedSource(); err == nil {
		t.Fatal("unmatched source fingerprint accepted")
	}
}

func TestCISSourceSelectionRequiresPinnedSHA(t *testing.T) {
	entry := parse.Default()["cis-controls-8-xlsx"]
	if len(entry.SourceSHA) != 64 {
		t.Fatal("CIS source fingerprint is not pinned")
	}
	v := Framework{Parser: "cis-controls-8-xlsx", Files: []File{{Path: "chosen.xlsx", Role: "catalog", SHA256: entry.SourceSHA}}}
	if _, err := v.SelectedSource(); err != nil {
		t.Fatal(err)
	}
	v.Files[0].SHA256 = strings.Repeat("a", 64)
	if _, err := v.SelectedSource(); err == nil {
		t.Fatal("unmatched source fingerprint accepted")
	}
}

func TestPDFSourceSelection(t *testing.T) {
	for _, tc := range []struct {
		name, source, role, format string
		ok                         bool
	}{
		{"matching", "chosen.pdf", "text", "pdf", true},
		{"wrong role", "chosen.pdf", "catalog", "pdf", false},
		{"wrong format", "chosen.pdf", "text", "xlsx", false},
		{"other version", "other.pdf", "text", "pdf", false},
		{"missing path", "absent.pdf", "text", "pdf", false},
		{"no selector", "", "text", "pdf", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := Framework{Parser: "iso27002-2022-pdf", ParseSource: tc.source, Files: []File{{Path: "chosen.pdf", Role: tc.role, Format: tc.format, SHA256: parse.Default()["iso27002-2022-pdf"].SourceSHA}}}
			_, err := v.SelectedSource()
			if (err == nil) != tc.ok {
				t.Fatalf("SelectedSource error = %v, want success %v", err, tc.ok)
			}
		})
	}
}

func TestPDFSourceSelectionRejectsDuplicatePaths(t *testing.T) {
	f := Framework{Parser: "iso27002-2022-pdf", ParseSource: "same.pdf", Files: []File{{Path: "same.pdf", Role: "text", Format: "pdf"}, {Path: "same.pdf", Role: "text", Format: "pdf"}}}
	if _, err := f.SelectedSource(); err == nil {
		t.Fatal("duplicate path accepted")
	}
}

func TestPDFSourceSelection_RequiresEditionPins(t *testing.T) {
	entry := parse.Default()["iso27001-2022-amd1-pdf"]
	base := Framework{Code: "iso27001", Version: "2022-amd1-2024", Amends: "2022", Parser: "iso27001-2022-amd1-pdf", ParseSource: "chosen.pdf", Files: []File{{Path: "chosen.pdf", Role: "text", Format: "pdf", SHA256: entry.SourceSHA}}}
	if _, err := base.SelectedSource(); err != nil {
		t.Fatal(err)
	}
	for _, edit := range []func(*Framework){func(f *Framework) { f.Code = "invented" }, func(f *Framework) { f.Version = "other" }, func(f *Framework) { f.Amends = "other" }, func(f *Framework) { f.Amends = "" }} {
		changed := base
		edit(&changed)
		if _, err := changed.SelectedSource(); err == nil {
			t.Fatal("unmatched edition accepted")
		}
	}
}
