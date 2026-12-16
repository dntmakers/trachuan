package build

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/retrieval/lexical"
	"github.com/stretchr/testify/require"
)

type fourEngine struct {
	hash string
	low  float64
}

func (e fourEngine) CalibrationRecipeHash() string { return e.hash }
func (e fourEngine) CalibrationSearch(_ context.Context, q string) (*float64, bool, error) {
	v := e.low
	if q == "p" {
		v += .2
	}
	return &v, false, nil
}

func fourArtifact(t *testing.T) (buildManifest, map[string]any, string) {
	t.Helper()
	m := buildManifest{Recipe: buildRecipe()}
	m.Recipe.Version = 4
	draft := m.Recipe.Parameters["retrieval_recipe"].(map[string]any)
	draft["version"] = 4
	draft["families"] = [][2]string{{"cisbenchubuntu-demo", "cis:linux"}, {"fw-alpha", "fw-alpha"}}
	a := draft["abstention"].(map[string]any)
	a["entitled_threshold"] = a["threshold"]
	raw, err := json.Marshal(draft)
	require.NoError(t, err)
	r, err := steprecipe.DecodeRetrieval(raw)
	require.NoError(t, err)
	hash := digest([]byte("fixture"))
	cases := []GoldenCase{{ID: "one", Question: "p", Adjudication: "accepted", Access: "free"}, {ID: "two", Question: "n", Adjudication: "accepted", Negative: true}}
	public, err := CalibrateCases(t.Context(), fourEngine{steprecipe.CalibrationHash(r, denseRecipe(), lexical.Recipe1()), .15}, cases, hash)
	require.NoError(t, err)
	entitled, err := CalibrateCases(t.Context(), fourEngine{steprecipe.EntitledCalibrationHash(r, denseRecipe(), lexical.Recipe1()), .5}, cases, hash)
	require.NoError(t, err)
	records := map[string]any{"version": 2, "public": public, "entitled": entitled}
	m.RetrievalRecipe = measuredRetrievalRecipe(public.Threshold, "")
	m.RetrievalRecipe["version"] = 4
	m.RetrievalRecipe["families"] = draft["families"]
	m.RetrievalRecipe["abstention"].(map[string]any)["entitled_threshold"] = entitled.Threshold
	return m, records, hash
}
func TestRetrievalFour_Calibration(t *testing.T) {
	for _, name := range []string{"valid", "swapped", "threshold", "entitled", "families", "extra", "case", "engine", "query", "version", "digest", "score", "missing", "null", "nested"} {
		t.Run(name, func(t *testing.T) {
			m, records, hash := fourArtifact(t)
			a := m.RetrievalRecipe["abstention"].(map[string]any)
			r := records["entitled"].(CalibrationRecord)
			switch name {
			case "case":
				r.CaseFileSHA256 = digest(nil)
			case "engine":
				r.EngineRecipeSHA256 = digest(nil)
			case "query":
				r.QueryEmbedderRecipeSHA256 = digest(nil)
			case "score":
				r.Scores[0].Negative = true
			}
			records["entitled"] = r
			switch name {
			case "swapped":
				records["public"], records["entitled"] = records["entitled"], records["public"]
			case "threshold":
				a["threshold"] = r.Threshold
			case "entitled":
				a["entitled_threshold"] = a["threshold"]
			case "extra":
				records["extra"] = true
			case "families":
				m.RetrievalRecipe["families"] = [][2]string{{"other", "other"}}
			case "version":
				records["version"] = 1
			case "missing":
				delete(records, "public")
			case "null":
				records["entitled"] = nil
			case "nested":
				raw, err := json.Marshal(r)
				require.NoError(t, err)
				var x map[string]any
				require.NoError(t, json.Unmarshal(raw, &x))
				x["other"] = 42
				records["entitled"] = x
			}
			raw, err := json.Marshal(records)
			require.NoError(t, err)
			m.CalibrationSHA256 = digest(raw)
			a["calibration_sha256"] = m.CalibrationSHA256
			if name == "digest" {
				raw = append(raw, ' ')
			}
			err = validateCalibration(raw, m, hash)
			if name == "valid" {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
		})
	}
}
func TestRetrievalFour_BuildManifest(t *testing.T) {
	raw, err := os.ReadFile("../../../deploy/github/testdata/frameworks-recipe-vectors.json")
	require.NoError(t, err)
	var fixtures struct {
		Four struct {
			Version  int               `json:"build_version"`
			Draft    string            `json:"draft_json"`
			Measured map[string]string `json:"measured_json"`
		} `json:"retrieval_four"`
	}
	require.NoError(t, json.Unmarshal(raw, &fixtures))
	require.NotEmpty(t, fixtures.Four.Measured["valid"])
	m, _, _ := fourArtifact(t)
	require.Equal(t, m.Recipe.Version, fixtures.Four.Version)
	require.True(t, exactjson.MatchesJSON([]byte(fixtures.Four.Draft), m.Recipe.Parameters["retrieval_recipe"]))
	a := strings.Repeat("a", 64)
	for name, recipeJSON := range fixtures.Four.Measured {
		t.Run(name, func(t *testing.T) {
			root := map[string]any{"dump": map[string]any{"sha256": a, "size": 5}, "recipe": m.Recipe, "retrieval_recipe": json.RawMessage(recipeJSON), "calibration_sha256": a, "case_counts": []any{}, "downstream": map[string]any{"version": 1, "identity_sha256": a, "changes_sha256": a, "previous": nil}}
			for _, v := range []int{2, 3, 4, 5} {
				r := m.Recipe
				r.Version = v
				root["recipe"] = r
				encoded, err := json.Marshal(root)
				require.NoError(t, err)
				_, err = decodeBuildManifest(encoded)
				require.Equal(t, name == "valid" && v == 4, err == nil, "version %d: %v", v, err)
			}
		})
	}
	require.Equal(t, 2, buildRecipe().Version)
}
