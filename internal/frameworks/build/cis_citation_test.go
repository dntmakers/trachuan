package build

import (
	"context"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
	"github.com/stretchr/testify/require"
)

func cisAcceptanceTable(data []byte) parse.Table {
	return parse.Table{"invented-pdf": {Revision: "1", SourceSHA: digest(data), Role: "text", Format: "pdf", Layout: true, Parse: func(parse.PDFInputs, string, *int) (*parse.Result, error) {
		return &parse.Result{Nodes: []parse.Node{{Citation: "1", Kind: "section", Parent: -1}, {Citation: "1.1", Kind: "section", Parent: 0}, {Citation: "1.1.1", Kind: "recommendation", Parent: 1}}}, nil
	}}}
}

func TestCISBenchmark_NonFirstAmendmentBinding(t *testing.T) {
	table := cisAcceptanceTable([]byte("invented"))
	entry := table["invented-pdf"]
	entry.CitationScheme, entry.EditionCode, entry.EditionVersion = "cis-benchmark", "invented", "v2"
	entry.AmendsCode, entry.AmendsVersion = "invented", "v1"
	table["invented-pdf"] = entry
	v := registry.Framework{Code: "invented", Version: "v2", Parser: "invented-pdf", CitationScheme: "cis-benchmark", Access: "licensed", Ordinal: 2, Amends: "v1"}
	_, err := pdfParseRecipe(&registry.Registry{Frameworks: []registry.Framework{v}}, strings.Repeat("a", 64), table)
	require.NoError(t, err)
	for _, amends := range []string{"", "v9"} {
		v.Amends = amends
		_, err = pdfParseRecipe(&registry.Registry{Frameworks: []registry.Framework{v}}, strings.Repeat("a", 64), table)
		require.Error(t, err)
	}
}

func TestCISBenchmark_WholeTreeCount(t *testing.T) {
	for _, edition := range []struct{ code, version string }{{"invented-first", "v1"}, {"invented-second", "v2"}} {
		t.Run(edition.code, func(t *testing.T) {
			data := []byte("invented")
			table := cisAcceptanceTable(data)
			entry := table["invented-pdf"]
			entry.CitationScheme, entry.EditionCode, entry.EditionVersion, entry.FirstEdition = "cis-benchmark", edition.code, edition.version, true
			table["invented-pdf"] = entry
			for _, count := range []int{0, 2, 3, 4} {
				v := testPDFVersion("invented-pdf", data, count)
				v.Code, v.Version, v.CitationScheme, v.Access, v.Ordinal = edition.code, edition.version, "cis-benchmark", "licensed", 1
				result, err := ParseSourceWithTable(context.Background(), v, data, &recordingExtractor{}, table)
				if count == 3 {
					require.NoError(t, err)
					require.Len(t, result.Nodes, 3)
				} else {
					require.Error(t, err)
				}
			}
			v := testPDFVersion("invented-pdf", data, 3)
			v.Code, v.Version, v.CitationScheme, v.Access, v.Ordinal = edition.code, edition.version, "cis-benchmark", "licensed", 1
			v.ExpectedControls = nil
			extractor := &recordingExtractor{}
			_, err := ParseSourceWithTable(context.Background(), v, data, extractor, table)
			require.Error(t, err)
			require.Zero(t, extractor.calls)
		})
	}
}

func TestCISBenchmark_LegacyParserBypass(t *testing.T) {
	data := []byte(`{"catalog":{"groups":[{"id":"a","title":"Invented","controls":[]}]}}`)
	count := 1
	v := registry.Framework{Code: "cisbenchgcpfoundation", Version: "v5.0.1", Parser: "nist-oscal-800-53", Access: "licensed", Ordinal: 1, CitationScheme: "oscal-catalog", ExpectedControls: &count, Files: []registry.File{{Path: "invented.json", Role: "catalog", Format: "oscal-json", SHA256: digest(data), Size: int64(len(data))}}}
	t.Run("direct source", func(t *testing.T) {
		_, err := ParseSourceWithTable(context.Background(), v, data, nil, parse.Default())
		require.Error(t, err)
	})
	t.Run("parse recipe", func(t *testing.T) {
		_, err := pdfParseRecipe(&registry.Registry{Frameworks: []registry.Framework{v}}, "", parse.Default())
		require.Error(t, err)
	})
}

func TestCISBenchmark_FreeSourceBinding(t *testing.T) {
	data := []byte("invented")
	table := cisAcceptanceTable(data)
	entry := table["invented-pdf"]
	entry.CitationScheme, entry.EditionCode, entry.EditionVersion, entry.FirstEdition = "cis-benchmark", "invented", "v1", true
	table["invented-pdf"] = entry
	v := testPDFVersion("invented-pdf", data, 3)
	v.Code, v.Version, v.CitationScheme, v.Access, v.Ordinal = "invented", "v1", "cis-benchmark", "free", 1
	t.Run("direct source", func(t *testing.T) {
		extractor := &recordingExtractor{}
		_, err := ParseSourceWithTable(context.Background(), v, data, extractor, table)
		require.Error(t, err)
		require.Zero(t, extractor.calls)
	})
	t.Run("unpinned edition", func(t *testing.T) {
		unpinned := table.Clone()
		parser := unpinned["invented-pdf"]
		parser.EditionCode, parser.EditionVersion = "", ""
		unpinned["invented-pdf"] = parser
		candidate := v
		candidate.Access = "licensed"
		extractor := &recordingExtractor{}
		_, err := ParseSourceWithTable(context.Background(), candidate, data, extractor, unpinned)
		require.Error(t, err)
		require.Zero(t, extractor.calls)
	})
	t.Run("parse recipe", func(t *testing.T) {
		_, err := pdfParseRecipe(&registry.Registry{Frameworks: []registry.Framework{v}}, strings.Repeat("a", 64), table)
		require.Error(t, err)
	})
}

func TestCISBenchmark_DirectSourceBinding(t *testing.T) {
	data := []byte("invented")
	table := inventedTable()
	entry := table["invented-pdf"]
	entry.CitationScheme, entry.EditionCode, entry.EditionVersion, entry.FirstEdition = "cis-benchmark", "invented", "v1", true
	table["invented-pdf"] = entry
	for _, tc := range []struct{ code, version, scheme string }{
		{"invented", "v1", "other"},
		{"invented", "v2", "cis-benchmark"},
		{"other", "v1", "cis-benchmark"},
	} {
		v := testPDFVersion("invented-pdf", data, 3)
		v.Code, v.Version, v.CitationScheme, v.Access, v.Ordinal = tc.code, tc.version, tc.scheme, "licensed", 1
		extractor := &recordingExtractor{}
		_, err := ParseSourceWithTable(context.Background(), v, data, extractor, table)
		require.Error(t, err)
		require.Zero(t, extractor.calls)
	}
	entry.CitationScheme = ""
	table["invented-pdf"] = entry
	v := testPDFVersion("invented-pdf", data, 3)
	v.Code, v.Version, v.CitationScheme, v.Access, v.Ordinal = "invented", "v1", "cis-benchmark", "licensed", 1
	extractor := &recordingExtractor{}
	_, err := ParseSourceWithTable(context.Background(), v, data, extractor, table)
	require.Error(t, err)
	require.Zero(t, extractor.calls)
}

func TestCISBenchmark_GoldenMalformedStoredTarget(t *testing.T) {
	reg := &registry.Registry{Frameworks: []registry.Framework{{Code: "invented", Version: "v1", Access: "licensed", Parser: "invented", CitationScheme: "cis-benchmark"}}}
	header := "id,question,framework_code,version_label,citation_norm,expect_abstain,expect_fail,notes,adjudication,reason\n"
	for _, c := range []Control{{Code: "invented", Version: "v1", Citation: "01.1", CitationNorm: "01.1"}, {Code: "invented", Version: "v1", Citation: "0 1.1", CitationNorm: "01.1"}} {
		_, err := MapGoldenCases(strings.NewReader(header+"a,query,invented,v1,01.1,false,false,,unverified,reviewed\n"), reg, []Control{c})
		require.Error(t, err)
	}
}

func TestCISBenchmark_CitationSchemeBinding(t *testing.T) {
	reg := &registry.Registry{Frameworks: []registry.Framework{{Code: "cisbenchgcpfoundation", Version: "v5.0.1", Parser: "cisbenchgcpfoundation-v5-0-1-pdf", Access: "licensed", Ordinal: 1, CitationScheme: "other"}}}
	_, err := pdfParseRecipe(reg, strings.Repeat("a", 64), parse.Default())
	require.Error(t, err)
	reg.Frameworks[0] = registry.Framework{Code: "invented", Version: "v1", Parser: "nist-oscal-800-53", Access: "licensed", CitationScheme: "cis-benchmark"}
	_, err = pdfParseRecipe(reg, "", parse.Default())
	require.Error(t, err)
	reg.Frameworks[0] = registry.Framework{Code: "cisbenchgcpfoundation", Version: "v9", Parser: "cisbenchgcpfoundation-v5-0-1-pdf", Access: "licensed", CitationScheme: "cis-benchmark"}
	_, err = pdfParseRecipe(reg, strings.Repeat("a", 64), parse.Default())
	require.Error(t, err)
}

func TestCISBenchmark_Citation(t *testing.T) {
	reg := &registry.Registry{Frameworks: []registry.Framework{
		{Code: "invented", Version: "v1", Access: "licensed", Parser: "invented", CitationScheme: "cis-benchmark"},
	}}
	controls := []Control{{Code: "invented", Version: "v1", Citation: "1.1", CitationNorm: "1.1"}}
	header := "id,question,framework_code,version_label,citation_norm,expect_abstain,expect_fail,notes,adjudication,reason\n"
	t.Run("spaced", func(t *testing.T) {
		cases, err := MapGoldenCases(strings.NewReader(header+"a,query,invented,v1,1 . 1,false,false,,unverified,reviewed\n"), reg, controls)
		require.NoError(t, err)
		require.Equal(t, "fw:invented:v1#1.1", cases[0].Target)
	})
	for _, value := range []string{"01.1", "1.", "1.0", "1..1", "label 1.1", strings.Repeat("1", 65)} {
		t.Run(value, func(t *testing.T) {
			_, err := MapGoldenCases(strings.NewReader(header+"a,query,invented,v1,"+value+",false,false,,unverified,reviewed\n"), reg, controls)
			require.Error(t, err)
		})
	}
	t.Run("collision", func(t *testing.T) {
		_, err := MapGoldenCases(strings.NewReader(header), reg, append(controls, controls[0]))
		require.ErrorContains(t, err, "duplicate golden target")
	})
	t.Run("wrong version", func(t *testing.T) {
		cases, err := MapGoldenCases(strings.NewReader(header+"a,query,invented,v1.9,1.1,false,false,,unverified,reviewed\n"), reg, controls)
		require.NoError(t, err)
		require.Equal(t, "out_of_release", cases[0].Adjudication)
		require.Empty(t, cases[0].Target)
	})
}
