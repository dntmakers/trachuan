package steprecipe

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"github.com/stretchr/testify/require"
)

type combinationCase struct {
	Name string `json:"name"`
	Combination
	Valid bool `json:"valid"`
}

func combinationCases(t *testing.T) []combinationCase {
	t.Helper()
	data, err := os.ReadFile("testdata/release-combinations.json")
	require.NoError(t, err)
	var cases []combinationCase
	require.NoError(t, json.Unmarshal(data, &cases))
	return cases
}

func TestCombination_MatchesSharedCases(t *testing.T) {
	for _, tc := range combinationCases(t) {
		t.Run(tc.Name, func(t *testing.T) {
			require.Equal(t, tc.Valid, tc.Combination.Valid())
		})
	}
}

func TestCombination_SharedCasesHoldEachRowAndEachChangedValue(t *testing.T) {
	cases := combinationCases(t)
	var rows []Combination
	for _, tc := range cases {
		if tc.Valid {
			rows = append(rows, tc.Combination)
		}
	}
	require.Equal(t, []Combination{
		{Schema: 2, Snapshot: 2, Parse: 5, Record: "controls/1"},
		{Schema: 2, Snapshot: 3, Parse: 6, Record: "controls/1"},
		{Schema: 2, Snapshot: 4, Parse: 7, Record: "controls/1"},
		{Schema: 3, Snapshot: 4, Parse: 8, Record: "controls/2"},
	}, rows)
	require.Equal(t, rows, Combinations())
	for _, row := range rows {
		changed := map[string]bool{}
		for _, tc := range cases {
			if tc.Valid {
				continue
			}
			for name, other := range map[string]Combination{
				"schema":   {tc.Schema, row.Snapshot, row.Parse, row.Record},
				"snapshot": {row.Schema, tc.Snapshot, row.Parse, row.Record},
				"parse":    {row.Schema, row.Snapshot, tc.Parse, row.Record},
				"record":   {row.Schema, row.Snapshot, row.Parse, tc.Record},
			} {
				if tc.Combination == other {
					changed[name] = true
				}
			}
		}
		require.Len(t, changed, 4, "parse %d", row.Parse)
	}
}

func TestCombination_DerivesSchemaAndRecordFromParse(t *testing.T) {
	for _, tc := range combinationCases(t) {
		if !tc.Valid {
			continue
		}
		require.Equal(t, tc.Schema, ReleaseSchema(tc.Parse))
		require.Equal(t, tc.Record, RecordSchema(tc.Parse))
		require.Equal(t, OCRSelection(tc.Snapshot), OCRGate(tc.Parse))
	}
	require.Zero(t, ReleaseSchema(9))
	require.Empty(t, RecordSchema(9))
	require.Zero(t, OCRGate(9))
}

func parseRecipeFixture(t *testing.T, version, gate int, schema string) string {
	t.Helper()
	params := NewParseParameters([]Binding{{ID: "nist-oscal-800-53", Revision: "1"}}, "")
	params.Schema = schema
	values := params.Map()
	if version > 5 {
		values["ocr_gate"], values["ocr_waivers"] = gate, 1
		values["parsers"].([]map[string]any)[0]["ocr_pages"] = false
	}
	raw, err := json.Marshal(Step{Name: "parse", Version: version, Parameters: values})
	require.NoError(t, err)
	return string(raw)
}

func TestValidateParseRecipe_VersionEight(t *testing.T) {
	raw := parseRecipeFixture(t, 8, 2, "controls/2")
	require.NoError(t, ValidateParseRecipeWithTable([]byte(raw), parse.Default()))
	step, err := DecodeStep("parse", []byte(raw), parse.Default())
	require.NoError(t, err)
	require.Equal(t, 8, step.Version)
	require.Equal(t, "controls/2", step.Parameters["schema"])
	seven := parseRecipeFixture(t, 7, 2, "controls/1")
	require.NoError(t, ValidateParseRecipeWithTable([]byte(seven), parse.Default()))
	require.Equal(t, seven, strings.NewReplacer(`"version":8`, `"version":7`, "controls/2", "controls/1").Replace(raw))
	for _, tc := range []struct{ old, replacement string }{
		{`"ocr_gate":2`, `"ocr_gate":3`},
		{`"ocr_gate":2`, `"ocr_gate":1`},
		{`"ocr_gate":2,`, ``},
		{`"ocr_waivers":1,`, ``},
		{`"ocr_pages":false,`, ``},
		{`"schema":"controls/2"`, `"schema":"controls/1"`},
		{`"schema":"controls/2"`, `"schema":"controls/3"`},
		{`"version":8`, `"version":7`},
		{`"version":8`, `"version":6`},
		{`"version":8`, `"version":9`},
		{`"name":"parse"`, `"body_blocks":true,"name":"parse"`},
	} {
		changed := strings.Replace(raw, tc.old, tc.replacement, 1)
		require.NotEqual(t, raw, changed)
		require.Error(t, ValidateParseRecipeWithTable([]byte(changed), parse.Default()), tc.replacement)
	}
	for version, gate := range map[int]int{5: 0, 6: 1, 7: 2} {
		require.NoError(t, ValidateParseRecipeWithTable([]byte(parseRecipeFixture(t, version, gate, "controls/1")), parse.Default()))
		require.Error(t, ValidateParseRecipeWithTable([]byte(parseRecipeFixture(t, version, gate, "controls/2")), parse.Default()))
	}
}
