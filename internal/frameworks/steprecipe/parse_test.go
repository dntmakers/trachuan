package steprecipe

import (
	"encoding/json"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"github.com/stretchr/testify/require"
)

func TestCISBenchmark_V5ExtractionBinding(t *testing.T) {
	id := "cisbenchocifoundations-v3-1-2-pdf"
	entry, ok := parse.Default().Requirements(id)
	require.True(t, ok)
	for _, tc := range []struct {
		name   string
		change func(*Binding)
	}{
		{"layout", func(b *Binding) { b.Layout = false }},
		{"bbox", func(b *Binding) { b.BBox = false }},
		{"replacement", func(b *Binding) { b.Replacement, b.ReplacementCount = 7, 1 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			binding := BindingFor(id, entry)
			tc.change(&binding)
			raw, err := json.Marshal(NewParseRecipe([]Binding{binding}, strings.Repeat("a", 64)))
			require.NoError(t, err)
			require.Error(t, ValidateParseRecipeWithTable(raw, parse.Default()))
		})
	}
	valid, err := json.Marshal(NewParseRecipe([]Binding{BindingFor(id, entry)}, strings.Repeat("a", 64)))
	require.NoError(t, err)
	require.NoError(t, ValidateParseRecipeWithTable(valid, parse.Default()))
}

func TestParseRecipe_ExtractorVersions(t *testing.T) {
	for _, tc := range []struct {
		version string
		valid   bool
	}{
		{"26.11.0", true},
		{"26.12.0", true},
		{"26.12.0-extra", false},
		{"26.12.1", false},
		{"26.10.0", false},
	} {
		t.Run(tc.version, func(t *testing.T) {
			recipe := NewParseRecipe([]Binding{{ID: "nist-oscal-800-53", Revision: "1"}}, "")
			recipe.Parameters.ExtractorVersion = tc.version
			raw, err := json.Marshal(recipe)
			require.NoError(t, err)
			require.Equal(t, tc.valid, ValidateParseRecipeWithTable(raw, parse.Default()) == nil)
		})
	}
}

func TestParseParameters_MapMatchesTypedJSON(t *testing.T) {
	for _, p := range []ParseParameters{
		NewParseParameters([]Binding{{ID: "nist-oscal-800-53", Revision: "1"}}, ""),
		NewParseParameters([]Binding{{ID: "cobit-2019-pdf", Revision: "1", BBox: true, SourceSHA: parse.Default()["cobit-2019-pdf"].SourceSHA, Replacement: 7, ReplacementCount: 1994}}, strings.Repeat("b", 64)),
	} {
		typed, err := json.Marshal(p)
		require.NoError(t, err)
		mapped, err := json.Marshal(p.Map())
		require.NoError(t, err)
		require.JSONEq(t, string(typed), string(mapped))
		require.NoError(t, ValidateParseParameters(typed, parse.Default()))
	}
}

func TestValidateParseParameters_RejectsNoncanonical(t *testing.T) {
	p := NewParseParameters([]Binding{{ID: "nist-oscal-800-53", Revision: "1"}}, "")
	canonical, err := json.Marshal(p.Map())
	require.NoError(t, err)
	require.NoError(t, ValidateParseParameters(canonical, parse.Default()))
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
	tests["duplicate binding"] = []byte(strings.Replace(string(canonical), `"id":"nist-oscal-800-53"`, `"id":"nist-oscal-800-53","id":"nist-oscal-800-53"`, 1))
	for name, raw := range tests {
		t.Run(name, func(t *testing.T) { require.Error(t, ValidateParseParameters(raw, parse.Default())) })
	}
}

func TestValidateParseParameters_AcceptsJSONBObjectOrder(t *testing.T) {
	p := NewParseParameters([]Binding{{ID: "nist-oscal-800-53", Revision: "1"}}, "")
	raw, err := json.Marshal(p.Map())
	require.NoError(t, err)
	reordered := strings.Replace(string(raw), `"bbox":false,"id":"nist-oscal-800-53"`, `"id":"nist-oscal-800-53", "bbox":false`, 1)
	require.NotEqual(t, string(raw), reordered)
	require.NoError(t, ValidateParseParameters([]byte(reordered), parse.Default()))
}

func TestValidateParseParameters_CatalogPins(t *testing.T) {
	for _, tc := range []struct {
		id  string
		sha string
		ok  bool
	}{
		{"csa-ccm-4-1-xlsx", parse.Default()["csa-ccm-4-1-xlsx"].SourceSHA, true},
		{"csa-ccm-4-1-xlsx", "", false},
		{"cis-controls-8-xlsx", parse.Default()["cis-controls-8-xlsx"].SourceSHA, true},
		{"cis-controls-8-xlsx", "", false},
		{"nist-oscal-800-53", "", true},
		{"nist-oscal-800-53", strings.Repeat("a", 64), false},
	} {
		p := NewParseParameters([]Binding{{ID: tc.id, Revision: "1", SourceSHA: tc.sha}}, "")
		raw, err := json.Marshal(p.Map())
		require.NoError(t, err)
		require.Equal(t, tc.ok, ValidateParseParameters(raw, parse.Default()) == nil)
	}
}

func TestValidateParseParameters_RejectsDuplicatePDFSource(t *testing.T) {
	source := parse.Default()["csa-ccm-4-1-xlsx"].SourceSHA
	p := NewParseParameters([]Binding{
		{ID: "csa-ccm-4-1-xlsx", Revision: "2", SourceSHA: source},
		{ID: "iso27002-2022-pdf", Revision: "1", Layout: true, SourceSHA: source},
	}, strings.Repeat("b", 64))
	table := parse.Default()
	entry := table["iso27002-2022-pdf"]
	entry.SourceSHA = source
	table["iso27002-2022-pdf"] = entry
	raw, err := json.Marshal(p.Map())
	require.NoError(t, err)
	require.Error(t, ValidateParseParameters(raw, table))
	p.Parsers[1].SourceSHA = strings.Repeat("c", 64)
	entry.SourceSHA = p.Parsers[1].SourceSHA
	table["iso27002-2022-pdf"] = entry
	raw, err = json.Marshal(p.Map())
	require.NoError(t, err)
	require.NoError(t, ValidateParseParameters(raw, table))
}

func TestValidateParseParameters_AmendmentEditionPins(t *testing.T) {
	entry := parse.Default()["iso27001-2022-amd1-pdf"]
	binding := BindingFor("iso27001-2022-amd1-pdf", entry)
	check := func(b Binding) error {
		raw, err := json.Marshal(NewParseParameters([]Binding{b}, strings.Repeat("b", 64)).Map())
		require.NoError(t, err)
		return ValidateParseParameters(raw, parse.Default())
	}
	require.NoError(t, check(binding))
	for _, edit := range []func(*Binding){
		func(b *Binding) { b.EditionCode = "other" },
		func(b *Binding) { b.EditionVersion = "other" },
		func(b *Binding) { b.AmendsCode = "other" },
		func(b *Binding) { b.AmendsVersion = "other" },
		func(b *Binding) { b.AmendsVersion = "" },
	} {
		changed := binding
		edit(&changed)
		require.Error(t, check(changed))
	}
}

func TestValidateParseRecipeVersionSix(t *testing.T) {
	p := NewParseRecipe([]Binding{{ID: "nist-oscal-800-53", Revision: "1"}}, "")
	raw, err := json.Marshal(p)
	require.NoError(t, err)
	var recipe map[string]any
	require.NoError(t, json.Unmarshal(raw, &recipe))
	recipe["version"] = 6
	params := recipe["parameters"].(map[string]any)
	params["ocr_gate"] = 1
	params["ocr_waivers"] = 1
	params["parsers"].([]any)[0].(map[string]any)["ocr_pages"] = false
	raw, err = json.Marshal(recipe)
	require.NoError(t, err)
	require.NoError(t, ValidateParseRecipeWithTable(raw, parse.Default()))
	for _, tc := range []struct{ old, replacement string }{
		{`"ocr_gate":1`, `"ocr_gate":2`},
		{`"ocr_waivers":1,`, ``},
		{`"ocr_pages":false,`, ``},
		{`"ocr_pages":false`, `"ocr_pages":true`},
		{`"version":6`, `"version":5`},
	} {
		changed := strings.Replace(string(raw), tc.old, tc.replacement, 1)
		require.NotEqual(t, string(raw), changed)
		require.Error(t, ValidateParseRecipeWithTable([]byte(changed), parse.Default()))
	}
}

func TestRecipePairVersions(t *testing.T) {
	for _, tc := range []struct {
		snapshot, parse int
		valid           bool
	}{{2, 5, true}, {3, 6, true}, {4, 7, true}, {2, 6, false}, {3, 5, false}, {1, 5, false}, {3, 7, false}, {4, 6, false}, {2, 7, false}} {
		require.Equal(t, tc.valid, ValidPair(tc.snapshot, tc.parse))
	}
}

func TestCanonicalJSONRejectsInvalidUnicode(t *testing.T) {
	for _, raw := range [][]byte{
		{'"', 0xff, '"'},
		[]byte(`"\ud800"`),
		[]byte(`"\udc00"`),
		[]byte(`"\ud800A"`),
	} {
		_, err := CanonicalJSON(raw)
		require.Error(t, err)
	}
	_, err := CanonicalJSON([]byte(`"😀"`))
	require.NoError(t, err)
}

func TestParseSixRejectsBindingDifferentFromParser(t *testing.T) {
	p := NewParseRecipe([]Binding{{ID: "nist-oscal-800-53", Revision: "1"}}, "")
	raw, err := json.Marshal(p)
	require.NoError(t, err)
	var recipe map[string]any
	require.NoError(t, json.Unmarshal(raw, &recipe))
	recipe["version"] = 6
	params := recipe["parameters"].(map[string]any)
	params["ocr_gate"], params["ocr_waivers"] = 1, 1
	binding := params["parsers"].([]any)[0].(map[string]any)
	binding["ocr_pages"] = false
	for _, tc := range []struct {
		field   string
		value   any
		runtime bool
	}{{"layout", true, true}, {"bbox", true, true}, {"revision", "different", false}} {
		t.Run(tc.field, func(t *testing.T) {
			original := binding[tc.field]
			binding[tc.field] = tc.value
			if tc.runtime {
				params["pdf_runtime_sha256"] = strings.Repeat("a", 64)
			}
			data, marshalErr := json.Marshal(recipe)
			require.NoError(t, marshalErr)
			require.Error(t, ValidateParseRecipeWithTable(data, parse.Default()))
			binding[tc.field] = original
			delete(params, "pdf_runtime_sha256")
		})
	}
}

func TestValidateParseRecipeVersionSeven(t *testing.T) {
	p := NewParseRecipe([]Binding{{ID: "nist-oscal-800-53", Revision: "1"}}, "")
	raw, err := json.Marshal(p)
	require.NoError(t, err)
	var recipe map[string]any
	require.NoError(t, json.Unmarshal(raw, &recipe))
	recipe["version"] = 7
	params := recipe["parameters"].(map[string]any)
	params["ocr_gate"], params["ocr_waivers"] = 2, 1
	params["parsers"].([]any)[0].(map[string]any)["ocr_pages"] = false
	raw, err = json.Marshal(recipe)
	require.NoError(t, err)
	require.NoError(t, ValidateParseRecipeWithTable(raw, parse.Default()))
	for _, tc := range []struct{ old, replacement string }{
		{`"ocr_gate":2`, `"ocr_gate":1`},
		{`"ocr_waivers":1,`, ``},
		{`"ocr_pages":false,`, ``},
		{`"version":7`, `"version":6`},
		{`"version":7`, `"version":8`},
	} {
		changed := strings.Replace(string(raw), tc.old, tc.replacement, 1)
		require.NotEqual(t, string(raw), changed)
		require.Error(t, ValidateParseRecipeWithTable([]byte(changed), parse.Default()))
	}
}

func TestValidateSnapshotRecipeVersionFour(t *testing.T) {
	recipe := NewSnapshotRecipe()
	recipe.Version = 4
	recipe.Parameters["ocr_selection"] = 2
	raw, err := json.Marshal(recipe)
	require.NoError(t, err)
	require.NoError(t, ValidateSnapshotRecipe(raw))
	for _, tc := range []struct{ old, replacement string }{
		{`"ocr_selection":2`, `"ocr_selection":1`},
		{`"version":4`, `"version":3`},
		{`"version":4`, `"version":5`},
		{`,"ocr_selection":2`, ``},
	} {
		changed := strings.Replace(string(raw), tc.old, tc.replacement, 1)
		require.NotEqual(t, string(raw), changed)
		require.Error(t, ValidateSnapshotRecipe([]byte(changed)))
	}
	recipe.Version = 3
	raw, err = json.Marshal(recipe)
	require.NoError(t, err)
	require.Error(t, ValidateSnapshotRecipe(raw))
}
