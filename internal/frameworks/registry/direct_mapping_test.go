package registry

import (
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
)

func TestParseWithTable_RejectsNil(t *testing.T) {
	if _, err := ParseWithTable(strings.NewReader(validRegistry()), nil); err == nil {
		t.Fatal("registry accepted a nil table")
	}
}

func TestDirectMappingSources_UsesCallerTable(t *testing.T) {
	reg := &Registry{Version: 2, Frameworks: []Framework{{
		Code: "nist80053", Version: "r5", Access: "free", Parser: "nist-oscal-800-53",
		Files: []File{{Path: "catalog.json", SHA256: strings.Repeat("a", 64), Role: "catalog", Format: "oscal-json", DirectMapping: "approved"}},
	}}}
	if _, err := reg.DirectMappingSources(parse.Table{}); err == nil {
		t.Fatal("selected a catalog absent from the caller table")
	}
}

func TestParse_RegistryVersionPaths(t *testing.T) {
	base := validRegistry()
	for _, tc := range []struct {
		name  string
		input string
		ok    bool
	}{
		{name: "historical omitted", input: base, ok: true},
		{name: "explicit historical", input: "version: 1\n" + base, ok: true},
		{name: "version two", input: strings.Replace(base, "frameworks:\n", "version: 2\nframeworks:\n", 1), ok: true},
		{name: "unknown", input: "version: 3\n" + base, ok: false},
		{name: "null", input: "version: null\n" + base, ok: false},
		{name: "string", input: "version: \"2\"\n" + base, ok: false},
		{name: "decimal", input: "version: 2.0\n" + base, ok: false},
		{name: "duplicate", input: "version: 2\nversion: 1\n" + base, ok: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseWithTable(strings.NewReader(tc.input), parse.Default())
			if (err == nil) != tc.ok {
				t.Fatalf("Parse error = %v, want success %v", err, tc.ok)
			}
		})
	}
}

func TestParse_VersionTwoDirectMappingDispositions(t *testing.T) {
	base := strings.NewReplacer(
		"frameworks:\n", "version: 2\nframeworks:\n",
		"code: alpha", "code: nist80053",
		`version: "1.0"`, `version: "r5"`,
		"role: text", "role: catalog",
		"format: txt", "format: oscal-json",
		"parser: \"\"", "parser: nist-oscal-800-53",
	).Replace(validRegistry())
	base = strings.Replace(base, "        format: oscal-json\n", "        format: oscal-json\n        direct_mapping: approved\n", 1)
	for _, tc := range []struct {
		name  string
		input string
		ok    bool
	}{
		{name: "approved", input: base, ok: true},
		{name: "historical disposition", input: strings.Replace(base, "version: 2", "version: 1", 1), ok: false},
		{name: "missing", input: strings.Replace(base, "        direct_mapping: approved\n", "", 1), ok: false},
		{name: "null", input: strings.Replace(base, "direct_mapping: approved", "direct_mapping: null", 1)},
		{name: "wrong type", input: strings.Replace(base, "direct_mapping: approved", "direct_mapping: 3", 1)},
		{name: "unknown", input: strings.Replace(base, "direct_mapping: approved", "direct_mapping: pending", 1)},
		{name: "licensed approval", input: strings.Replace(base, "access: free", "access: licensed", 1)},
		{name: "duplicate disposition", input: strings.Replace(base, "        direct_mapping: approved\n", "        direct_mapping: approved\n        direct_mapping: reviewed\n", 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseWithTable(strings.NewReader(tc.input), parse.Default())
			if (err == nil) != tc.ok {
				t.Fatalf("Parse error = %v, want success %v", err, tc.ok)
			}
		})
	}
}

func TestParse_MappingWorkbookRequiresXLSX(t *testing.T) {
	base := strings.NewReplacer("role: text", "role: mapping workbook", "format: txt", "format: xlsx", "parser: \"\"", "parser: nist-oscal-800-53").Replace(validRegistry())
	base = strings.Replace(base, "        format: xlsx\n", "        format: xlsx\n        parser: nist-olir\n", 1)
	if _, err := ParseWithTable(strings.NewReader(base), parse.Default()); err != nil {
		t.Fatalf("Parse valid workbook: %v", err)
	}
	invalid := strings.Replace(base, "format: xlsx", "format: pdf", 1)
	if _, err := ParseWithTable(strings.NewReader(invalid), parse.Default()); err == nil {
		t.Fatal("PDF mapping workbook accepted")
	}
}

func TestDirectMappingSources_Profiles(t *testing.T) {
	entrySHA := strings.Repeat("a", 64)
	csfSHA := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	olirSHA := "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	reg := &Registry{Version: 2, Frameworks: []Framework{
		{Code: "nist80053", Version: "r5", Name: "NIST", Publisher: "NIST", Language: "en", Access: "free", LicenceKind: "CC BY", LicenceURL: "https://example.test/license", Ordinal: 1, CitationScheme: "oscal-catalog", Parser: "nist-oscal-800-53", Files: []File{{Path: "catalog.json", SHA256: entrySHA, Size: 1, Role: "catalog", Format: "oscal-json", DirectMapping: "approved"}, {Path: "olir.xlsx", SHA256: olirSHA, Size: 1, Role: "mapping workbook", Format: "xlsx", Parser: "nist-olir", DirectMapping: "reviewed"}}},
		{Code: "nistcsf", Version: "2", Name: "CSF", Publisher: "NIST", Language: "en", Access: "free", LicenceKind: "CC BY", LicenceURL: "https://example.test/license", Ordinal: 1, CitationScheme: "shared", Parser: "nist-csf-2-xlsx", Files: []File{{Path: "csf.xlsx", SHA256: csfSHA, Size: 1, Role: "catalog", Format: "xlsx", DirectMapping: "reviewed"}}},
	}}
	got, err := reg.DirectMappingSources(parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("got %d sources, want four", len(got))
	}
	wantNames := []string{"nist-oscal", "nist-olir", "nist-csf-withdrawals", "nist-csf-references"}
	for i, name := range wantNames {
		if got[i].Name != name {
			t.Errorf("source %d name = %q, want %q", i, got[i].Name, name)
		}
	}
	if got[0].Disposition != "approved" || got[1].Disposition != "reviewed" || got[2].File != got[3].File {
		t.Fatalf("unexpected source mapping: %#v", got[:3])
	}
}

func TestMappingWorkbook_RequiresRegisteredOwnerParser(t *testing.T) {
	base := Registry{Version: 2, Frameworks: []Framework{{
		Code: "nist80053", Version: "r5", Name: "NIST", Publisher: "NIST", Language: "en", Access: "free", LicenceKind: "CC BY", LicenceURL: "https://example.test/license", Ordinal: 1, CitationScheme: "oscal-catalog", Parser: "nist-oscal-800-53",
		Files: []File{
			{Path: "catalog.json", SHA256: strings.Repeat("a", 64), Size: 1, Role: "catalog", Format: "oscal-json", DirectMapping: "reviewed"},
			{Path: "olir.xlsx", SHA256: strings.Repeat("b", 64), Size: 1, Role: "mapping workbook", Format: "xlsx", Parser: "nist-olir", DirectMapping: "reviewed"},
		},
	}}}
	if err := base.ValidateWithTable(parse.Default()); err != nil {
		t.Fatalf("valid registry: %v", err)
	}
	for _, parser := range []string{"", "unknown"} {
		t.Run("parser="+parser, func(t *testing.T) {
			reg := base
			reg.Frameworks = append([]Framework(nil), base.Frameworks...)
			reg.Frameworks[0].Parser = parser
			reg.Frameworks[0].Files = append([]File(nil), base.Frameworks[0].Files...)
			reg.Frameworks[0].Files[0].DirectMapping = ""
			if err := reg.ValidateWithTable(parse.Default()); err == nil {
				t.Error("validation accepted workbook with unregistered owner parser")
			}
			if _, err := reg.DirectMappingSources(parse.Default()); err == nil {
				t.Error("enumeration accepted workbook with unregistered owner parser")
			}
		})
	}
}

func TestDirectMappingSources_RejectsInvalidProfiles(t *testing.T) {
	entrySHA := strings.Repeat("a", 64)
	base := Framework{Code: "nist80053", Version: "r5", Name: "NIST", Publisher: "NIST", Language: "en", Access: "free", LicenceKind: "CC BY", LicenceURL: "https://example.test/license", Ordinal: 1, CitationScheme: "oscal-catalog", Parser: "nist-oscal-800-53", Files: []File{{Path: "catalog.json", SHA256: entrySHA, Size: 1, Role: "catalog", Format: "oscal-json", DirectMapping: "approved"}}}
	for _, tc := range []struct {
		name string
		edit func(*Registry)
	}{
		{name: "licensed approval", edit: func(reg *Registry) { reg.Frameworks[0].Access = "licensed" }},
		{name: "unselected catalog", edit: func(reg *Registry) { reg.Frameworks[0].ParseSource = "missing.json" }},
		{name: "wrong catalog format", edit: func(reg *Registry) { reg.Frameworks[0].Files[0].Format = "xlsx" }},
		{name: "missing disposition", edit: func(reg *Registry) { reg.Frameworks[0].Files[0].DirectMapping = "" }},
		{name: "unknown disposition", edit: func(reg *Registry) { reg.Frameworks[0].Files[0].DirectMapping = "pending" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			framework := base
			framework.Files = append([]File(nil), base.Files...)
			reg := &Registry{Version: 2, Frameworks: []Framework{framework}}
			tc.edit(reg)
			if _, err := reg.DirectMappingSources(parse.Default()); err == nil {
				t.Fatal("invalid direct profile accepted")
			}
		})
	}
}

func TestDirectMappingSources_RejectsUnselectedCatalog(t *testing.T) {
	entry := parse.Default()["csa-ccm-4-1-xlsx"]
	reg := &Registry{Version: 2, Frameworks: []Framework{{
		Code: "csa", Version: "4-1", Parser: "csa-ccm-4-1-xlsx", ParseSource: "selected.xlsx",
		Files: []File{
			{Path: "selected.xlsx", SHA256: entry.SourceSHA, Size: 1, Role: "catalog", Format: "xlsx"},
			{Path: "unselected.json", SHA256: strings.Repeat("b", 64), Size: 1, Role: "catalog", Format: "oscal-json", DirectMapping: "reviewed"},
		},
	}}}
	if _, err := reg.DirectMappingSources(parse.Default()); err == nil {
		t.Fatal("unselected catalog disposition accepted")
	}
}

func TestDirectMappingSources_RejectsDuplicateProfiles(t *testing.T) {
	reg := &Registry{Version: 2, Frameworks: []Framework{{
		Code: "nist80053", Version: "r5", Parser: "cis-controls-8-xlsx",
		Files: []File{
			{Path: "first.xlsx", SHA256: strings.Repeat("a", 64), Size: 1, Role: "mapping workbook", Format: "xlsx", Parser: "nist-olir", DirectMapping: "reviewed"},
			{Path: "second.xlsx", SHA256: strings.Repeat("b", 64), Size: 1, Role: "mapping workbook", Format: "xlsx", Parser: "nist-olir", DirectMapping: "reviewed"},
		},
	}}}
	if _, err := reg.DirectMappingSources(parse.Default()); err == nil {
		t.Fatal("duplicate owner/source profile accepted")
	}
}

func TestDirectMappingSources_HistoricalRegistryHasNoDispositions(t *testing.T) {
	reg := &Registry{Frameworks: []Framework{{Code: "nist80053", Version: "r5", Access: "free", Parser: "nist-oscal-800-53", Files: []File{{Path: "catalog.json", SHA256: strings.Repeat("a", 64), Role: "catalog", Format: "oscal-json"}}}}}
	got, err := reg.DirectMappingSources(parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("got %d historical direct sources, want none", len(got))
	}
}
