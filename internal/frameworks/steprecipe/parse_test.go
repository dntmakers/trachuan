package steprecipe

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseParameters_MapMatchesTypedJSON(t *testing.T) {
	for _, p := range []ParseParameters{
		NewParseParameters([]Binding{{ID: "catalog", Revision: "1"}}, ""),
		NewParseParameters([]Binding{{ID: "pdf", Revision: "1", BBox: true, SourceSHA: strings.Repeat("a", 64), Replacement: 7, ReplacementCount: 1994}}, strings.Repeat("b", 64)),
	} {
		typed, err := json.Marshal(p)
		require.NoError(t, err)
		mapped, err := json.Marshal(p.Map())
		require.NoError(t, err)
		require.JSONEq(t, string(typed), string(mapped))
		require.NoError(t, ValidateParseParameters(typed))
	}
}

func TestValidateParseParameters_RejectsNoncanonical(t *testing.T) {
	p := NewParseParameters([]Binding{{ID: "catalog", Revision: "1"}}, "")
	canonical, err := json.Marshal(p.Map())
	require.NoError(t, err)
	require.NoError(t, ValidateParseParameters(canonical))
	tests := map[string][]byte{}
	empty := p
	empty.Parsers = []Binding{}
	tests["empty parsers"], err = json.Marshal(empty.Map())
	require.NoError(t, err)
	var values map[string]any
	require.NoError(t, json.Unmarshal(canonical, &values))
	values["PDF_RUNTIME_SHA256"] = strings.Repeat("a", 64)
	tests["case variant"], err = json.Marshal(values)
	require.NoError(t, err)
	delete(values, "PDF_RUNTIME_SHA256")
	values["extra"] = true
	tests["extra field"], err = json.Marshal(values)
	require.NoError(t, err)
	tests["duplicate top-level"] = []byte(strings.Replace(string(canonical), `"schema":"controls/1"`, `"schema":"controls/1","schema":"controls/1"`, 1))
	tests["duplicate binding"] = []byte(strings.Replace(string(canonical), `"id":"catalog"`, `"id":"catalog","id":"catalog"`, 1))
	for name, raw := range tests {
		t.Run(name, func(t *testing.T) { require.Error(t, ValidateParseParameters(raw)) })
	}
}

func TestValidateParseParameters_AcceptsJSONBObjectOrder(t *testing.T) {
	p := NewParseParameters([]Binding{{ID: "catalog", Revision: "1"}}, "")
	raw, err := json.Marshal(p.Map())
	require.NoError(t, err)
	reordered := strings.Replace(string(raw), `"bbox":false,"id":"catalog"`, `"id":"catalog", "bbox":false`, 1)
	require.NotEqual(t, string(raw), reordered)
	require.NoError(t, ValidateParseParameters([]byte(reordered)))
}

func TestValidateParseParameters_RejectsDuplicatePDFSource(t *testing.T) {
	source := strings.Repeat("a", 64)
	p := NewParseParameters([]Binding{
		{ID: "first", Revision: "1", Layout: true, SourceSHA: source},
		{ID: "second", Revision: "1", BBox: true, SourceSHA: source},
	}, strings.Repeat("b", 64))
	raw, err := json.Marshal(p.Map())
	require.NoError(t, err)
	require.Error(t, ValidateParseParameters(raw))
	p.Parsers[1].SourceSHA = strings.Repeat("c", 64)
	raw, err = json.Marshal(p.Map())
	require.NoError(t, err)
	require.NoError(t, ValidateParseParameters(raw))
}
