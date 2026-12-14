package registry

import (
	"bytes"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func TestCISBenchmark_SyntheticTableIdentity(t *testing.T) {
	table := parse.Default()
	entry := parse.PDFParser{CitationScheme: "cis-benchmark", FirstEdition: true, Revision: "1", EditionCode: "invented", EditionVersion: "v3", SourceSHA: strings.Repeat("a", 64), Role: "text", Format: "pdf", Layout: true, Parse: func(parse.PDFInputs, string, *int) (*parse.Result, error) { return &parse.Result{}, nil }}
	table["invented-benchmark"] = entry
	count := 3
	base := Framework{Code: "invented", Version: "v3", Name: "Invented", Publisher: "Invented", Language: "en", Access: "licensed", Ordinal: 1, CitationScheme: "cis-benchmark", Parser: "invented-benchmark", ParseSource: "invented.pdf", ExpectedControls: &count, Files: []File{{Path: "invented.pdf", SHA256: entry.SourceSHA, Size: 1, Role: "text", Format: "pdf"}}}
	require.NoError(t, (&Registry{Version: 1, Frameworks: []Framework{base}}).ValidateWithTable(table))
	t.Run("disabled free", func(t *testing.T) {
		f := base
		f.Parser, f.ParseSource, f.Access, f.LicenceKind, f.LicenceURL = "", "", "free", "CC BY", "https://example.invalid/license"
		require.Error(t, (&Registry{Version: 1, Frameworks: []Framework{f}}).ValidateWithTable(table))
	})
	t.Run("legacy parser", func(t *testing.T) {
		f := base
		f.Parser, f.ParseSource, f.CitationScheme = "nist-oscal-800-53", "", "other"
		f.Files = []File{{Path: "invented.json", SHA256: strings.Repeat("b", 64), Size: 1, Role: "catalog", Format: "oscal-json"}}
		require.Error(t, (&Registry{Version: 1, Frameworks: []Framework{f}}).ValidateWithTable(table))
	})
}

func TestCISBenchmark_DisabledSchemeRequiresLicense(t *testing.T) {
	count := 1
	f := Framework{Code: "invented", Version: "v1", Name: "Invented", Publisher: "Invented", Language: "en", Access: "free", LicenceKind: "CC BY", LicenceURL: "https://example.invalid/license", Ordinal: 1, CitationScheme: "cis-benchmark", ExpectedControls: &count}
	require.Error(t, (&Registry{Version: 2, Frameworks: []Framework{f}}).ValidateWithTable(parse.Default()))
}

func TestCISBenchmark_RegistryCollisions(t *testing.T) {
	table := parse.Default()
	ids := []string{"cisbenchgcpfoundation-v5-0-1-pdf", "cisbenchawsfoundations-v7-1-0-pdf"}
	codes := []string{"cisbenchgcpfoundation", "cisbenchawsfoundations"}
	versions := []string{"v5.0.1", "v7.1.0"}
	reg := &Registry{Version: 2}
	for i, id := range ids {
		entry := table[id]
		count := 3
		path := []string{"invented/one.pdf", "invented/two.pdf"}[i]
		reg.Frameworks = append(reg.Frameworks, Framework{Code: codes[i], Version: versions[i], Name: "Invented", Publisher: "Invented", Language: "en", Access: "licensed", Ordinal: 1, CitationScheme: "cis-benchmark", Aliases: []string{[]string{"Alpha Standard", "Beta Standard"}[i]}, Parser: id, ParseSource: path, ExpectedControls: &count, Files: []File{{Path: path, Role: "text", Format: "pdf", SHA256: entry.SourceSHA, Size: 1}}})
	}
	require.NoError(t, reg.ValidateWithTable(table))
	t.Run("swapped registered paths", func(t *testing.T) {
		changed := *reg
		changed.Frameworks = append([]Framework(nil), reg.Frameworks...)
		changed.Frameworks[0].ParseSource, changed.Frameworks[1].ParseSource = changed.Frameworks[1].ParseSource, changed.Frameworks[0].ParseSource
		require.Error(t, changed.ValidateWithTable(table))
	})
	t.Run("alias collision", func(t *testing.T) {
		changed := *reg
		changed.Frameworks = append([]Framework(nil), reg.Frameworks...)
		changed.Frameworks[1].Aliases = []string{" alpha   STANDARD "}
		require.Error(t, changed.ValidateWithTable(table))
	})
}

func TestCISBenchmark_RegistryAcceptance(t *testing.T) {
	for _, tc := range []struct {
		name, parser, code, version, digest string
	}{
		{"first", "cisbenchgcpfoundation-v5-0-1-pdf", "cisbenchgcpfoundation", "v5.0.1", strings.Repeat("a", 64)},
		{"second", "cisbenchawsfoundations-v7-1-0-pdf", "cisbenchawsfoundations", "v7.1.0", strings.Repeat("b", 64)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			table := parse.Default()
			entry, ok := table.Requirements(tc.parser)
			require.True(t, ok)
			tc.digest = entry.SourceSHA
			count := 3
			base := Framework{Code: tc.code, Version: tc.version, Name: "Invented Benchmark", Publisher: "Invented", Language: "en", Access: "licensed", Ordinal: 1, CitationScheme: "cis-benchmark", Aliases: []string{"Invented Standard"}, Parser: tc.parser, ParseSource: "invented/first.pdf", ExpectedControls: &count, Files: []File{{Path: "invented/first.pdf", SHA256: tc.digest, Size: 10, Role: "text", Format: "pdf"}}}
			reg := Registry{Version: 2, Frameworks: []Framework{base}}
			require.NoError(t, reg.ValidateWithTable(table))
			encoded, err := yaml.Marshal(reg)
			require.NoError(t, err)
			decoded, err := ParseWithTable(bytes.NewReader(encoded), table)
			require.NoError(t, err)
			require.Len(t, decoded.Frameworks, 1)
			selected, err := decoded.Frameworks[0].SelectedSourceWithTable(table)
			require.NoError(t, err)
			require.Equal(t, base.Files[0], selected)
			require.Equal(t, "licensed", decoded.Frameworks[0].Access)
			require.Equal(t, 1, decoded.Frameworks[0].Ordinal)
			require.Equal(t, 3, *decoded.Frameworks[0].ExpectedControls)
			require.Empty(t, decoded.Frameworks[0].Files[0].DirectMapping)
			t.Run("direct mapping in registry versions", func(t *testing.T) {
				for _, version := range []int{1, 2} {
					f := base
					f.Files = append([]File(nil), base.Files...)
					f.Files[0].DirectMapping = "reviewed"
					require.Error(t, (&Registry{Version: version, Frameworks: []Framework{f}}).ValidateWithTable(table))
				}
			})
			t.Run("duplicate parser identity", func(t *testing.T) {
				ambiguous := table.Clone()
				ambiguous["invented-duplicate"] = entry
				require.Error(t, reg.ValidateWithTable(ambiguous))
			})
			t.Run("disabled edition", func(t *testing.T) {
				f := base
				f.Parser, f.ParseSource = "", ""
				require.NoError(t, (&Registry{Version: 2, Frameworks: []Framework{f}}).ValidateWithTable(table))
			})
			for _, mutation := range []struct {
				name string
				edit func(*Framework)
			}{
				{"free", func(f *Framework) {
					f.Access, f.LicenceKind, f.LicenceURL = "free", "CC BY", "https://example.invalid/license"
				}},
				{"scheme", func(f *Framework) { f.CitationScheme = "other" }},
				{"ordinal", func(f *Framework) { f.Ordinal = 2 }},
				{"amends", func(f *Framework) { date := "2099-01-01"; f.Released, f.Amends = &date, "v1" }},
			} {
				t.Run("disabled "+mutation.name, func(t *testing.T) {
					f := base
					f.Parser, f.ParseSource = "", ""
					mutation.edit(&f)
					require.Error(t, (&Registry{Version: 2, Frameworks: []Framework{f}}).ValidateWithTable(table))
				})
			}
			t.Run("legacy parser bypass", func(t *testing.T) {
				f := base
				f.Parser, f.ParseSource, f.CitationScheme = "nist-oscal-800-53", "", "oscal-catalog"
				f.Files = []File{{Path: "invented/catalog.json", SHA256: strings.Repeat("d", 64), Size: 1, Role: "catalog", Format: "oscal-json"}}
				require.Error(t, (&Registry{Version: 1, Frameworks: []Framework{f}}).ValidateWithTable(table))
			})
			for _, mutation := range []struct {
				name string
				edit func(*Framework)
			}{
				{"free", func(f *Framework) { f.Access = "free" }},
				{"wrong scheme", func(f *Framework) { f.CitationScheme = "other" }},
			} {
				t.Run("selection "+mutation.name, func(t *testing.T) {
					f := base
					mutation.edit(&f)
					_, err := f.SelectedSourceWithTable(table)
					require.Error(t, err)
				})
			}
			for _, mutation := range []struct {
				name string
				edit func(*Framework)
			}{
				{"wrong path", func(f *Framework) { f.ParseSource = "invented/other.pdf" }},
				{"wrong role", func(f *Framework) { f.Files[0].Role = "catalog" }},
				{"wrong format", func(f *Framework) { f.Files[0].Format = "xlsx" }},
				{"wrong edition", func(f *Framework) { f.Version = "v9.0.0" }},
				{"wrong scheme", func(f *Framework) { f.CitationScheme = "other" }},
				{"unknown parser", func(f *Framework) { f.Parser = "invented-unknown" }},
				{"wrong digest", func(f *Framework) { f.Files[0].SHA256 = strings.Repeat("c", 64) }},
				{"invalid count", func(f *Framework) { f.ExpectedControls = new(int) }},
				{"invalid access", func(f *Framework) { f.Access = "other" }},
				{"free access", func(f *Framework) {
					f.Access = "free"
					f.LicenceKind = "CC BY"
					f.LicenceURL = "https://example.invalid/license"
				}},
				{"direct mapping", func(f *Framework) { f.Files[0].DirectMapping = "reviewed" }},
			} {
				t.Run(mutation.name, func(t *testing.T) {
					f := base
					f.Files = append([]File(nil), base.Files...)
					mutation.edit(&f)
					changed := Registry{Version: 2, Frameworks: []Framework{f}}
					require.Error(t, changed.ValidateWithTable(table))
				})
			}
		})
	}
}
