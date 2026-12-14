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

func TestReadAt_DirectorySymlinkCollision(t *testing.T) {
	dir := t.TempDir()
	data := []byte("invented")
	if err := os.Mkdir(filepath.Join(dir, "edition-b"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "edition-b", "source.pdf"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("edition-b", filepath.Join(dir, "alias")); err != nil {
		t.Fatal(err)
	}
	file := File{Path: "alias/source.pdf", SHA256: fmt.Sprintf("%x", sha256.Sum256(data)), Size: int64(len(data)), Role: "text", Format: "pdf"}
	table := parse.Table{"invented-pdf": {CitationScheme: "cis-benchmark", FirstEdition: true, EditionCode: "invented", EditionVersion: "v1", Revision: "1", SourceSHA: file.SHA256, Role: "text", Format: "pdf", Layout: true, Parse: func(parse.PDFInputs, string, *int) (*parse.Result, error) { return nil, nil }}}
	reg := &Registry{Frameworks: []Framework{{Code: "invented", Version: "v1", Parser: "invented-pdf", CitationScheme: "cis-benchmark", Access: "licensed", Ordinal: 1, Files: []File{file}}}}
	if got, err := reg.ReadAt(dir, file.Path, table); err != nil || string(got) != string(data) {
		t.Fatalf("unclaimed target: %q, %v", got, err)
	}
	other := file
	other.Path, other.SHA256 = "edition-b/source.pdf", strings.Repeat("b", 64)
	reg.Frameworks = append(reg.Frameworks, Framework{Code: "other", Version: "v1", Files: []File{other}})
	if _, err := reg.ReadAt(dir, file.Path, table); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Errorf("ReadAt accepted another edition's target: %v", err)
	}
	if _, err := reg.ReadResolvedAt(dir, file, file.Path, table); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Errorf("ReadResolvedAt accepted another edition's target: %v", err)
	}
}

func TestReadResolvedAt_CustomTableAndCrossEdition(t *testing.T) {
	dir := t.TempDir()
	data := []byte("invented")
	if err := os.WriteFile(filepath.Join(dir, "target.pdf"), data, 0600); err != nil {
		t.Fatal(err)
	}
	file := File{Path: "link.pdf", SHA256: fmt.Sprintf("%x", sha256.Sum256(data)), Size: int64(len(data)), Role: "text", Format: "pdf"}
	parser := parse.PDFParser{CitationScheme: "cis-benchmark", FirstEdition: true, EditionCode: "invented", EditionVersion: "v1", Revision: "1", SourceSHA: file.SHA256, Role: "text", Format: "pdf", Layout: true, Parse: func(parse.PDFInputs, string, *int) (*parse.Result, error) { return nil, nil }}
	table := parse.Table{"invented-pdf": parser}
	framework := Framework{Code: "invented", Version: "v1", Parser: "invented-pdf", CitationScheme: "cis-benchmark", Access: "licensed", Ordinal: 1, Files: []File{file}}
	reg := &Registry{Frameworks: []Framework{framework}}
	call := func() ([]byte, error) {
		return reg.ReadResolvedAt(dir, file, "target.pdf", table)
	}
	got, err := call()
	if err != nil || string(got) != string(data) {
		t.Errorf("custom table rejected: %v", err)
	}
	if _, err = reg.ReadResolvedAt(dir, file, "target.pdf", parse.Table{}); err == nil {
		t.Error("empty custom table was replaced with default")
	}
	other := file
	other.Path = "target.pdf"
	reg.Frameworks = append(reg.Frameworks, Framework{Code: "other", Version: "v1", Files: []File{other}})
	if _, err = call(); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Errorf("cross-edition path collision accepted: %v", err)
	}
	other.Path, other.Size = file.Path, file.Size+1
	reg.Frameworks[1].Files[0] = other
	if _, err = call(); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Errorf("cross-edition original path collision accepted: %v", err)
	}
}

func TestReadResolvedAt_RegisteredIdentity(t *testing.T) {
	dir := t.TempDir()
	data := []byte("synthetic")
	if err := os.WriteFile(filepath.Join(dir, "target.pdf"), data, 0600); err != nil {
		t.Fatal(err)
	}
	file := File{Path: "link.pdf", SHA256: fmt.Sprintf("%x", sha256.Sum256(data)), Size: int64(len(data)), Role: "text", Format: "pdf"}
	framework := Framework{Code: "invented", Version: "v1", Files: []File{file}}
	reg := &Registry{Frameworks: []Framework{framework}}
	got, err := reg.ReadResolvedAt(dir, file, "target.pdf", parse.Default())
	if err != nil || string(got) != string(data) || reg.Frameworks[0].Files[0].Path != "link.pdf" {
		t.Fatalf("resolved read: %q %v", got, err)
	}
	changed := file
	changed.SHA256 = strings.Repeat("a", 64)
	if _, err = reg.ReadResolvedAt(dir, changed, "target.pdf", parse.Default()); err == nil {
		t.Error("unregistered file accepted")
	}
	conflict := file
	conflict.Path = "target.pdf"
	reg.Frameworks[0].Files = append(reg.Frameworks[0].Files, conflict)
	if _, err = reg.ReadResolvedAt(dir, file, "target.pdf", parse.Default()); err == nil {
		t.Error("resolved path colliding with another registered source accepted")
	}
	reg.Frameworks[0].Files = []File{file}
	reg.Frameworks = append(reg.Frameworks, framework)
	if _, err = reg.ReadResolvedAt(dir, file, "target.pdf", parse.Default()); err == nil {
		t.Error("ambiguous source accepted")
	}
}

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
			_, err := ParseWithTable(strings.NewReader(input), parse.Default())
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
	if _, err := v.SelectedSourceWithTable(parse.Default()); err != nil {
		t.Fatal(err)
	}
	v.Files[0].SHA256 = strings.Repeat("a", 64)
	if _, err := v.SelectedSourceWithTable(parse.Default()); err == nil {
		t.Fatal("unmatched source fingerprint accepted")
	}
}

func TestCISSourceSelectionRequiresPinnedSHA(t *testing.T) {
	entry := parse.Default()["cis-controls-8-xlsx"]
	if len(entry.SourceSHA) != 64 {
		t.Fatal("CIS source fingerprint is not pinned")
	}
	v := Framework{Parser: "cis-controls-8-xlsx", Files: []File{{Path: "chosen.xlsx", Role: "catalog", SHA256: entry.SourceSHA}}}
	if _, err := v.SelectedSourceWithTable(parse.Default()); err != nil {
		t.Fatal(err)
	}
	v.Files[0].SHA256 = strings.Repeat("a", 64)
	if _, err := v.SelectedSourceWithTable(parse.Default()); err == nil {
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
			_, err := v.SelectedSourceWithTable(parse.Default())
			if (err == nil) != tc.ok {
				t.Fatalf("SelectedSource error = %v, want success %v", err, tc.ok)
			}
		})
	}
}

func TestPDFSourceSelectionRejectsDuplicatePaths(t *testing.T) {
	f := Framework{Parser: "iso27002-2022-pdf", ParseSource: "same.pdf", Files: []File{{Path: "same.pdf", Role: "text", Format: "pdf"}, {Path: "same.pdf", Role: "text", Format: "pdf"}}}
	if _, err := f.SelectedSourceWithTable(parse.Default()); err == nil {
		t.Fatal("duplicate path accepted")
	}
}

func TestPDFSourceSelection_RequiresEditionPins(t *testing.T) {
	entry := parse.Default()["iso27001-2022-amd1-pdf"]
	base := Framework{Code: "iso27001", Version: "2022-amd1-2024", Amends: "2022", Parser: "iso27001-2022-amd1-pdf", ParseSource: "chosen.pdf", Files: []File{{Path: "chosen.pdf", Role: "text", Format: "pdf", SHA256: entry.SourceSHA}}}
	if _, err := base.SelectedSourceWithTable(parse.Default()); err != nil {
		t.Fatal(err)
	}
	for _, edit := range []func(*Framework){func(f *Framework) { f.Code = "invented" }, func(f *Framework) { f.Version = "other" }, func(f *Framework) { f.Amends = "other" }, func(f *Framework) { f.Amends = "" }} {
		changed := base
		edit(&changed)
		if _, err := changed.SelectedSourceWithTable(parse.Default()); err == nil {
			t.Fatal("unmatched edition accepted")
		}
	}
}
