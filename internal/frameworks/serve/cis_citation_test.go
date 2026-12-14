package serve

import (
	"encoding/json"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/steprecipe"

	"github.com/stretchr/testify/require"
)

func TestBindCitationSchemes_CustomCISBinding(t *testing.T) {
	entry := parse.PDFParser{CitationScheme: "cis-benchmark", FirstEdition: true, EditionCode: "alpha", EditionVersion: "1.0", Revision: "1", SourceSHA: strings.Repeat("b", 64), Role: "text", Format: "pdf", Layout: true, Parse: func(parse.PDFInputs, string, *int) (*parse.Result, error) { return nil, nil }}
	raw, err := json.Marshal(steprecipe.NewParseRecipe([]steprecipe.Binding{steprecipe.BindingFor("invented-pdf", entry)}, strings.Repeat("a", 64)))
	require.NoError(t, err)
	e := &Engine{versions: []version{{ordinal: 1, info: Framework{Code: "alpha", Version: "1.0", Access: "licensed"}}}}
	table := parse.Table{"invented-pdf": entry}
	require.True(t, validStep(raw, "parse", table))
	require.NoError(t, e.bindCitationSchemes(raw, table))
	require.True(t, e.versions[0].cisBenchmark)
}

func TestCISBenchmark_HandleCanonical(t *testing.T) {
	e := testEngine()
	e.versions[0].cisBenchmark = true
	for _, fragment := range []string{"01.1", "1%20.%201", "1.", "1.0"} {
		raw := "fw:fw-alpha:2#" + fragment
		_, code := e.readCursor(ReadItem{Handle: raw}, "", projection{})
		require.Equal(t, "invalid_handle", code)
		_, err := e.validateMappings(MappingsRequest{Handle: raw})
		require.ErrorIs(t, err, ErrInvalidHandle)
		_, err = e.Read(t.Context(), ReadRequest{Items: []ReadItem{{Handle: raw}}, ExpectedHandle: raw}, Caller{})
		require.ErrorIs(t, err, ErrInvalidHandle)
	}
	_, code := e.readCursor(ReadItem{Handle: "fw:fw-alpha:2#1.1"}, "", projection{})
	require.Empty(t, code)
	_, code = e.readCursor(ReadItem{Handle: "fw:fw-alpha:1#01.1"}, "", projection{})
	require.Empty(t, code)
}

func TestCISBenchmark_RestoredBindingCorrespondence(t *testing.T) {
	for _, id := range []string{"cisbenchgcpfoundation-v5-0-1-pdf", "cisbenchawsfoundations-v7-1-0-pdf"} {
		t.Run(id, func(t *testing.T) {
			entry, ok := parse.Default().Requirements(id)
			require.True(t, ok)
			nist, ok := parse.Default().Requirements("nist-oscal-800-53")
			require.True(t, ok)
			cisRaw, err := json.Marshal(steprecipe.NewParseRecipe([]steprecipe.Binding{steprecipe.BindingFor(id, entry)}, strings.Repeat("a", 64)))
			require.NoError(t, err)
			otherRaw, err := json.Marshal(steprecipe.NewParseRecipe([]steprecipe.Binding{steprecipe.BindingFor("nist-oscal-800-53", nist)}, ""))
			require.NoError(t, err)
			v := version{ordinal: 1, info: Framework{Code: entry.EditionCode, Version: entry.EditionVersion, Access: "licensed"}}
			t.Run("missing binding", func(t *testing.T) {
				require.ErrorIs(t, (&Engine{versions: []version{v}}).bindCitationSchemes(otherRaw, parse.Default()), ErrUnavailable)
			})
			t.Run("extra binding", func(t *testing.T) {
				require.ErrorIs(t, (&Engine{}).bindCitationSchemes(cisRaw, parse.Default()), ErrUnavailable)
			})
			t.Run("ordinal", func(t *testing.T) {
				bad := v
				bad.ordinal = 2
				require.ErrorIs(t, (&Engine{versions: []version{bad}}).bindCitationSchemes(cisRaw, parse.Default()), ErrUnavailable)
			})
			t.Run("supersedes", func(t *testing.T) {
				v.info.Lineage.Supersedes = "fw:" + entry.EditionCode + ":v1"
				require.ErrorIs(t, (&Engine{versions: []version{v}}).bindCitationSchemes(cisRaw, parse.Default()), ErrUnavailable)
			})
		})
	}
}

func TestCISBenchmark_RestoredFreeEdition(t *testing.T) {
	for _, id := range []string{"cisbenchgcpfoundation-v5-0-1-pdf", "cisbenchawsfoundations-v7-1-0-pdf"} {
		t.Run(id, func(t *testing.T) {
			entry, ok := parse.Default().Requirements(id)
			require.True(t, ok)
			raw, err := json.Marshal(steprecipe.NewParseRecipe([]steprecipe.Binding{steprecipe.BindingFor(id, entry)}, strings.Repeat("a", 64)))
			require.NoError(t, err)
			e := &Engine{versions: []version{{ordinal: 1, info: Framework{Code: entry.EditionCode, Version: entry.EditionVersion, Access: "free"}}}}
			require.ErrorIs(t, e.bindCitationSchemes(raw, parse.Default()), ErrUnavailable)
			e.versions[0].info.Access = "licensed"
			e.versions[0].info.Lineage.Amends = "fw:" + entry.EditionCode + ":v1"
			require.ErrorIs(t, e.bindCitationSchemes(raw, parse.Default()), ErrUnavailable)
			e.versions[0].info.Lineage.Amends = ""
			require.NoError(t, e.bindCitationSchemes(raw, parse.Default()))
			require.True(t, e.versions[0].cisBenchmark)
		})
	}
}

func TestCISBenchmark_CitationRecipe(t *testing.T) {
	const parserID = "cisbenchgcpfoundation-v5-0-1-pdf"
	entry, ok := parse.Default().Requirements(parserID)
	require.True(t, ok)
	raw, err := json.Marshal(steprecipe.NewParseRecipe([]steprecipe.Binding{steprecipe.BindingFor(parserID, entry)}, strings.Repeat("a", 64)))
	require.NoError(t, err)
	var wire map[string]any
	require.NoError(t, json.Unmarshal(raw, &wire))
	for _, recipeVersion := range []int{5, 6, 7} {
		wire["version"] = recipeVersion
		params := wire["parameters"].(map[string]any)
		if recipeVersion > 5 {
			params["ocr_gate"], params["ocr_waivers"] = recipeVersion-5, 1
			params["parsers"].([]any)[0].(map[string]any)["ocr_pages"] = false
		}
		encoded, marshalErr := json.Marshal(wire)
		require.NoError(t, marshalErr)
		e := &Engine{versions: []version{{ordinal: 1, info: Framework{Code: entry.EditionCode, Version: entry.EditionVersion, Access: "licensed"}}, {info: Framework{Code: entry.EditionCode, Version: "v9", Access: "free"}}}}
		require.NoError(t, e.bindCitationSchemes(encoded, parse.Default()))
		require.True(t, e.versions[0].cisBenchmark)
		require.False(t, e.versions[1].cisBenchmark)
	}
	require.Error(t, (&Engine{}).bindCitationSchemes([]byte(`{}`), parse.Default()))
}

func TestCISBenchmark_CitationMixedSchemes(t *testing.T) {
	e := testEngine()
	e.versions[0].cisBenchmark = true
	controls := map[int64]*control{
		10: {id: 10, versionID: e.versions[0].id, citation: "1.1", norm: "1.1"},
		20: {id: 20, versionID: e.versions[1].id, citation: "1.1", norm: "1.1"},
	}
	got := e.lookup("fw-alpha 1.1", controls)
	require.Len(t, got, 2)
}

func TestCISBenchmark_Citation(t *testing.T) {
	e := testEngine()
	e.versions[0].aliases = []string{"Invented Benchmark"}
	e.versions[0].cisBenchmark = true
	citation := strings.Repeat("1", 64)
	controls := map[int64]*control{10: {id: 10, versionID: e.versions[0].id, citation: citation, norm: citation}}
	got := e.lookup("invented benchmark "+strings.Repeat("1 ", 63)+"1", controls)
	require.Len(t, got, 1)
	require.Equal(t, int64(10), got[0].controlID)
	for _, query := range []string{"invented benchmark 01.1", "invented benchmark 1.", "invented benchmark 1.0", "invented benchmark " + strings.Repeat("1", 65), "invented benchmark " + citation + " "} {
		require.Empty(t, e.lookup(query, controls))
	}
	_, err := e.validate(Request{Query: "invented benchmark " + strings.Repeat(" ", 2001)})
	require.ErrorIs(t, err, ErrInvalidRequest)
}
