package build

import (
	"context"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/registry"
	"github.com/stretchr/testify/require"
)

func TestCISBenchmark_DirectSourceBinding(t *testing.T) {
	data := []byte("invented")
	table := inventedTable()
	entry := table["invented-pdf"]
	entry.CitationScheme, entry.EditionCode, entry.EditionVersion = "cis-benchmark", "invented", "v1"
	table["invented-pdf"] = entry
	for _, tc := range []struct{ code, version, scheme string }{
		{"invented", "v1", "other"},
		{"invented", "v2", "cis-benchmark"},
		{"other", "v1", "cis-benchmark"},
	} {
		v := testPDFVersion("invented-pdf", data, 3)
		v.Code, v.Version, v.CitationScheme = tc.code, tc.version, tc.scheme
		extractor := &recordingExtractor{}
		_, err := ParseSourceWithTable(context.Background(), v, data, extractor, table)
		require.Error(t, err)
		require.Zero(t, extractor.calls)
	}
	entry.CitationScheme = ""
	table["invented-pdf"] = entry
	v := testPDFVersion("invented-pdf", data, 3)
	v.Code, v.Version, v.CitationScheme = "invented", "v1", "cis-benchmark"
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
	reg := &registry.Registry{Frameworks: []registry.Framework{{Code: "cisbenchgcpfoundation", Version: "v5.0.1", Parser: "cisbenchgcpfoundation-v5-0-1-pdf", CitationScheme: "other"}}}
	_, err := pdfParseRecipe(reg, strings.Repeat("a", 64))
	require.Error(t, err)
	reg.Frameworks[0] = registry.Framework{Code: "invented", Version: "v1", Parser: "nist-oscal-800-53", CitationScheme: "cis-benchmark"}
	_, err = pdfParseRecipe(reg, "")
	require.Error(t, err)
	reg.Frameworks[0] = registry.Framework{Code: "cisbenchgcpfoundation", Version: "v9", Parser: "cisbenchgcpfoundation-v5-0-1-pdf", CitationScheme: "cis-benchmark"}
	_, err = pdfParseRecipe(reg, strings.Repeat("a", 64))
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
