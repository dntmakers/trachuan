package serve

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"github.com/stretchr/testify/require"
)

func TestRecipe_InvalidParametersFailClosed(t *testing.T) {
	require.NoError(t, rankRecipe().validate())
	for _, change := range []func(*recipe){
		func(r *recipe) { r.Version = 0 }, func(r *recipe) { r.DenseDepth = 0 },
		func(r *recipe) { r.Status = "" },
		func(r *recipe) { r.LexicalDepth = -1 }, func(r *recipe) { r.RRF.K = 0 },
		func(r *recipe) { r.RRF.DenseWeight = math.NaN() },
		func(r *recipe) { r.RRF.LexicalWeight = -1 },
		func(r *recipe) { r.Abstention.Threshold = nil },
		func(r *recipe) { v := math.Inf(1); r.Abstention.Threshold = &v },
		func(r *recipe) { r.Abstention.Statistic = "first-group-best-member-cosine" },
		func(r *recipe) { r.Abstention.Status = "" },
		func(r *recipe) { r.Source.Release = "" },
		func(r *recipe) { r.Source.CalibrationSHA256 = "bad" },
	} {
		r := rankRecipe()
		change(&r)
		require.ErrorIs(t, r.validate(), ErrUnavailable)
	}
	var r recipe
	require.Error(t, decodeRecipe([]byte(`{"version":1,"unexpected":true}`), &r))
	encoded, err := json.Marshal(rankRecipe())
	require.NoError(t, err)
	require.NoError(t, decodeRecipe(encoded, &r))
	require.NoError(t, r.validate())
}

func TestRecipe_RequiresFixedRankingParameters(t *testing.T) {
	for _, version := range []int{2, 3} {
		for name, mutate := range map[string]func(*recipe){
			"overflow":       func(r *recipe) { r.RRF.K = math.MaxInt },
			"k":              func(r *recipe) { r.RRF.K++ },
			"dense depth":    func(r *recipe) { r.DenseDepth-- },
			"lexical depth":  func(r *recipe) { r.LexicalDepth++ },
			"dense weight":   func(r *recipe) { r.RRF.DenseWeight = math.MaxFloat64 },
			"lexical weight": func(r *recipe) { r.RRF.LexicalWeight = 1 },
			"routed weight":  func(r *recipe) { r.RRF.RoutedLexicalWeight = .5 },
		} {
			t.Run(name, func(t *testing.T) {
				r := rankRecipe()
				r.Version = version
				require.NoError(t, r.validate())
				mutate(&r)
				require.ErrorIs(t, r.validate(), ErrUnavailable, "version %d", version)
			})
		}
	}
}

func TestRecipe_RefusesPreFusionFilters(t *testing.T) {
	r := rankRecipe()
	r.Version = 1
	require.ErrorIs(t, r.validate(), ErrUnavailable)
	r.Version = 2
	require.NoError(t, r.validate())
}

func TestOpen_MissingDependenciesAreUnavailable(t *testing.T) {
	_, err := Open(context.Background(), nil, nil, Options{})
	require.ErrorIs(t, err, ErrUnavailable)
	require.Equal(t, "unavailable", err.Error())
}

func TestRelease_RejectsWrongKindSchemaAndUnsealed(t *testing.T) {
	require.NoError(t, validateIdentity("frameworks", "20990101", 2, true))
	for _, tc := range []struct {
		kind, rel string
		schema    int
		sealed    bool
	}{
		{"law", "20990101", 2, true}, {"frameworks", "", 2, true},
		{"frameworks", "../20990101", 2, true}, {"frameworks", "20990101", 1, true},
		{"frameworks", "20990101", 3, true}, {"frameworks", "20990101", 0, true},
		{"frameworks", "20990101", 2, false},
	} {
		require.ErrorIs(t, validateIdentity(tc.kind, tc.rel, tc.schema, tc.sealed), ErrUnavailable)
	}
}

func TestStep_RequiresSupportedChunkRepresentation(t *testing.T) {
	require.True(t, validStep([]byte(`{"name":"chunk","version":1,"parameters":{"schema":"chunks/1","limit":512,"prefix_format_version":1}}`), "chunk", parse.Default()))
	for _, raw := range []string{
		`{}`, `null`, `{"name":"chunk","version":1,"parameters":{}}`,
		`{"name":"chunk","version":2,"parameters":{"schema":"chunks/1","limit":512,"prefix_format_version":1}}`,
		`{"name":"chunk","version":1,"parameters":{"schema":"chunks/2","limit":512,"prefix_format_version":1}}`,
	} {
		require.False(t, validStep([]byte(raw), "chunk", parse.Default()))
	}
}

func TestStep_OnlyKnownVersions(t *testing.T) {
	for _, tc := range []struct {
		name    string
		version int
		want    bool
	}{
		{"chunk", 1, true}, {"chunk", 2, false},
		{"snapshot", 2, true}, {"snapshot", 3, true}, {"snapshot", 4, true}, {"snapshot", 1, false}, {"snapshot", 5, false},
		{"parse", 5, true}, {"parse", 6, true}, {"parse", 7, true}, {"parse", 8, false},
		{"relate", 4, true}, {"relate", 5, true}, {"relate", 6, true}, {"relate", 3, false}, {"relate", 7, false},
		{"embed", 1, true}, {"embed", 2, false},
		{"unknown", 1, false},
	} {
		require.Equal(t, tc.want, SupportsStepVersion(tc.name, tc.version), "%s/%d", tc.name, tc.version)
	}
}

func TestStep_ParseRecipeVersions(t *testing.T) {
	v4 := `{"name":"parse","version":4,"parameters":{"schema":"controls/1","csa_normalization":"trim-replace-linebreaks/1","pdf_extractor_version":"26.11.0","pdf_layout_flags":["-layout","-enc","UTF-8","-eol","unix","-","-"],"pdf_bbox_flags":["-bbox-layout","-enc","UTF-8","-eol","unix","-","-"],"parsers":[{"id":"nist-oscal-800-53","revision":"1","layout":false,"bbox":false}]}}`
	v5 := `{"name":"parse","version":5,"parameters":{"schema":"controls/1","csa_normalization":"trim-replace-linebreaks/1","pdf_extractor_version":"26.11.0","pdf_layout_flags":["-layout","-enc","UTF-8","-eol","unix","-","-"],"pdf_bbox_flags":["-bbox-layout","-enc","UTF-8","-eol","unix","-","-"],"parsers":[{"id":"nist-oscal-800-53","revision":"1","layout":false,"bbox":false,"source_sha256":"","replacement":0,"replacement_count":0}]}}`
	require.True(t, validStep([]byte(v5), "parse", parse.Default()))
	require.False(t, validStep([]byte(v4), "parse", parse.Default()))
	require.False(t, validStep([]byte(strings.Replace(v4, `"version":4`, `"version":5`, 1)), "parse", parse.Default()))
	require.False(t, validStep([]byte(`{"name":"parse","version":5,"parameters":{}}`), "parse", parse.Default()))
	require.False(t, validStep([]byte(strings.Replace(v5, `,"replacement_count":0`, "", 1)), "parse", parse.Default()))
	require.False(t, SupportsStepVersion("parse", 4))
}

func TestStep_ParseRecipeRejectsNullRuntimeOnCatalogOnly(t *testing.T) {
	raw := `{"name":"parse","version":5,"parameters":{"schema":"controls/1","csa_normalization":"trim-replace-linebreaks/1","pdf_extractor_version":"26.11.0","pdf_layout_flags":["-layout","-enc","UTF-8","-eol","unix","-","-"],"pdf_bbox_flags":["-bbox-layout","-enc","UTF-8","-eol","unix","-","-"],"parsers":[{"id":"nist-oscal-800-53","revision":"1","layout":false,"bbox":false,"source_sha256":"","replacement":0,"replacement_count":0}],"pdf_runtime_sha256":null}}`
	require.False(t, validStep([]byte(raw), "parse", parse.Default()))
}

func TestStep_ParseRecipePDFRequiresCompleteBinding(t *testing.T) {
	raw := `{"name":"parse","version":5,"parameters":{"schema":"controls/1","csa_normalization":"trim-replace-linebreaks/1","pdf_extractor_version":"26.11.0","pdf_layout_flags":["-layout","-enc","UTF-8","-eol","unix","-","-"],"pdf_bbox_flags":["-bbox-layout","-enc","UTF-8","-eol","unix","-","-"],"parsers":[{"id":"cobit-2019-pdf","revision":"1","layout":true,"bbox":true,"source_sha256":"` + parse.Default()["cobit-2019-pdf"].SourceSHA + `","replacement":7,"replacement_count":1994}],"pdf_runtime_sha256":"` + strings.Repeat("b", 64) + `"}}`
	require.True(t, validStep([]byte(raw), "parse", parse.Default()))
	for _, tc := range []struct{ old, replacement string }{
		{`"replacement_count":1994`, `"replacement_count":0`},
		{`"replacement":7,`, ""},
		{`"source_sha256":"` + parse.Default()["cobit-2019-pdf"].SourceSHA + `"`, `"source_sha256":""`},
		{`,"pdf_runtime_sha256":"` + strings.Repeat("b", 64) + `"`, ""},
		{`"layout":true`, `"layout":null`},
		{`"schema":"controls/1"`, `"schema":"controls/2"`},
		{`"replacement_count":1994`, `"replacement_count":1994,"extra":true`},
	} {
		require.False(t, validStep([]byte(strings.Replace(raw, tc.old, tc.replacement, 1)), "parse", parse.Default()))
	}
}

func TestStep_ParseRecipeRequiresEveryBindingField(t *testing.T) {
	binding := map[string]any{"id": "nist-oscal-800-53", "revision": "1", "layout": false, "bbox": false, "source_sha256": "", "replacement": 0, "replacement_count": 0}
	params := map[string]any{"schema": "controls/1", "csa_normalization": "trim-replace-linebreaks/1", "pdf_extractor_version": "26.11.0", "pdf_layout_flags": []string{"-layout", "-enc", "UTF-8", "-eol", "unix", "-", "-"}, "pdf_bbox_flags": []string{"-bbox-layout", "-enc", "UTF-8", "-eol", "unix", "-", "-"}, "parsers": []any{binding}}
	encode := func() []byte {
		data, err := json.Marshal(map[string]any{"name": "parse", "version": 5, "parameters": params})
		require.NoError(t, err)
		return data
	}
	require.True(t, validStep(encode(), "parse", parse.Default()))
	for key, value := range binding {
		delete(binding, key)
		require.False(t, validStep(encode(), "parse", parse.Default()), key)
		binding[key] = value
	}
	for key, value := range params {
		delete(params, key)
		require.False(t, validStep(encode(), "parse", parse.Default()), key)
		params[key] = value
	}
}

func TestStep_ParseRecipeRejectsDuplicateEnvelopeKey(t *testing.T) {
	raw := `{"name":"parse","name":"parse","version":5,"parameters":{"schema":"controls/1","csa_normalization":"trim-replace-linebreaks/1","pdf_extractor_version":"26.11.0","pdf_layout_flags":["-layout","-enc","UTF-8","-eol","unix","-","-"],"pdf_bbox_flags":["-bbox-layout","-enc","UTF-8","-eol","unix","-","-"],"parsers":[{"id":"nist-oscal-800-53","revision":"1","layout":false,"bbox":false,"source_sha256":"","replacement":0,"replacement_count":0}]}}`
	require.False(t, validStep([]byte(raw), "parse", parse.Default()))
}

func TestStep_RejectsNonObjectParameters(t *testing.T) {
	for _, raw := range []string{`{"name":"snapshot","version":2,"parameters":[]}`, `{"name":"snapshot","version":2,"parameters":"x"}`} {
		require.False(t, validStep([]byte(raw), "snapshot", parse.Default()))
	}
}

func TestStep_ParseRecipeRejectsCaseVariantEnvelope(t *testing.T) {
	raw := `{"NAME":"parse","version":5,"parameters":{"schema":"controls/1","csa_normalization":"trim-replace-linebreaks/1","pdf_extractor_version":"26.11.0","pdf_layout_flags":["-layout","-enc","UTF-8","-eol","unix","-","-"],"pdf_bbox_flags":["-bbox-layout","-enc","UTF-8","-eol","unix","-","-"],"parsers":[{"id":"nist-oscal-800-53","revision":"1","layout":false,"bbox":false,"source_sha256":"","replacement":0,"replacement_count":0}]}}`
	require.False(t, validStep([]byte(raw), "parse", parse.Default()))
}

func TestSnapshotVersionThree(t *testing.T) {
	value := map[string]any{"name": "snapshot", "version": 3, "parameters": map[string]any{"gap_kinds": steprecipe.GapKinds(), "public_floors": "sources/frameworks-floors.yaml", "previous_report": "trachuan/previous-report.json", "ocr_selection": 1}}
	raw, err := json.Marshal(value)
	require.NoError(t, err)
	require.True(t, validStep(raw, "snapshot", parse.Default()))
	require.False(t, validStep([]byte(strings.Replace(string(raw), `"ocr_selection":1`, `"ocr_selection":2`, 1)), "snapshot", parse.Default()))
	require.False(t, validStep([]byte(strings.Replace(string(raw), `,"ocr_selection":1`, ``, 1)), "snapshot", parse.Default()))
	params := value["parameters"].(map[string]any)
	params["gap_kinds"] = map[string]any{}
	raw, err = json.Marshal(value)
	require.NoError(t, err)
	require.False(t, validStep(raw, "snapshot", parse.Default()))
}

func TestSharedRecipePairs(t *testing.T) {
	data, err := os.ReadFile("../steprecipe/testdata/recipe-pairs.json")
	require.NoError(t, err)
	var cases []struct {
		Snapshot json.RawMessage `json:"snapshot"`
		Parse    json.RawMessage `json:"parse"`
		Valid    bool            `json:"valid"`
	}
	require.NoError(t, json.Unmarshal(data, &cases))
	for _, tc := range cases {
		require.True(t, validStep(tc.Snapshot, "snapshot", parse.Default()))
		require.True(t, validStep(tc.Parse, "parse", parse.Default()))
		var s, p struct {
			Version int `json:"version"`
		}
		require.NoError(t, json.Unmarshal(tc.Snapshot, &s))
		require.NoError(t, json.Unmarshal(tc.Parse, &p))
		require.Equal(t, tc.Valid, steprecipe.ValidPair(s.Version, p.Version))
	}
}
