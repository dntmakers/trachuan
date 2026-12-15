package testfixture

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	rowfixture "danny.vn/trachuan/internal/frameworks/releaserow/testfixture"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/retrieval"
	"danny.vn/trachuan/internal/retrieval/lexical"
)

type RecipeSet map[string]json.RawMessage

func (r RecipeSet) Columns() []any {
	return []any{r["snapshot"], r["parse"], r["relate"], r["chunk"], r["embed"], r["dense"], r["lexical"], r["retrieval"]}
}

const UpdateRecipes = rowfixture.UpdateRecipes

func encodeRecipe(t *testing.T, v any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func RecipeFixture(t *testing.T, step string, version int) RecipeSet {
	t.Helper()
	s, p := Recipes(parse.Default())
	pv := p.Version
	rv := 4
	ranking := 2
	switch step {
	case "snapshot":
		pv = version + 3
	case "parse":
		pv = version
	case "relate":
		rv = version
	case "retrieval":
		ranking = version
	}
	s.Version = pv - 3
	params := p.Parameters.Map()
	if pv > 5 {
		s.Parameters["ocr_selection"] = pv - 5
		params["ocr_gate"], params["ocr_waivers"] = pv-5, 1
		binding := p.Parameters.Parsers[0].Map()
		binding["ocr_pages"] = false
		params["parsers"] = []any{binding}
	}
	law := retrieval.Recipe3()
	a := map[string]any{"status": "measured", "statistic": "first-hit-best-permitted-cosine", "threshold": 0.25, "calibration_sha256": strings.Repeat("a", 64)}
	r := map[string]any{"version": ranking, "status": "measured", "dense_depth": law.DenseDepth, "lexical_depth": law.LexicalDepth, "rrf": law.RRF, "abstention": a, "source": map[string]any{"release": "vn/20261115_3", "recipe_version": 3, "calibration_sha256": "9264612fa2d933e3f0b1ee451e7707598192f9c66ed52224d48a9a327ca65113"}}
	if ranking == 4 {
		r["families"] = [][2]string{{"fw-alpha", "fw-alpha"}}
		a["entitled_threshold"] = 0.75
	}
	return RecipeSet{"snapshot": encodeRecipe(t, s), "parse": encodeRecipe(t, steprecipe.Step{Name: "parse", Version: pv, Parameters: params}), "relate": encodeRecipe(t, steprecipe.Relate(rv)), "chunk": encodeRecipe(t, steprecipe.Chunk()), "embed": encodeRecipe(t, steprecipe.Embed()), "dense": encodeRecipe(t, steprecipe.Dense()), "lexical": encodeRecipe(t, lexical.Recipe1()), "retrieval": encodeRecipe(t, r)}
}

func CheckRecipeReader(t *testing.T, manifest bool, read func(*testing.T, RecipeSet, string, int) error) {
	t.Helper()
	for _, spec := range []struct {
		name     string
		versions []int
		path     string
		bad      any
	}{
		{"snapshot", []int{2, 3, 4}, "parameters.public_floors", "changed"},
		{"parse", []int{5, 6, 7}, "parameters.schema", "changed"},
		{"parse", []int{5, 6, 7}, "parameters.parsers.revision", "changed"},
		{"relate", []int{4, 5, 6}, "parameters.business_key_forms.citation_max_bytes", json.Number("64.00000000000000001")},
		{"chunk", []int{1}, "parameters.limit", json.Number("512.00000000000000001")},
		{"embed", []int{1}, "parameters.embedding_recipe_hash", strings.Repeat("f", 64)},
		{"embed", []int{1}, "parameters.law_stage_recipe_hash", strings.Repeat("f", 64)},
		{"dense", []int{1}, "document.token_cap", json.Number("512.00000000000000001")},
		{"lexical", []int{1}, "k1", json.Number("1.20000000000000001")},
		{"retrieval", []int{2, 4}, "rrf.lexical_weight", json.Number("0.50000000000000001")},
	} {
		if manifest && spec.name != "chunk" && spec.name != "dense" && spec.name != "lexical" && spec.name != "retrieval" {
			continue
		}
		for _, v := range spec.versions {
			t.Run(fmt.Sprintf("%s/%d/%s", spec.name, v, spec.path), func(t *testing.T) {
				set := RecipeFixture(t, spec.name, v)
				if err := read(t, set, spec.name, v); err != nil {
					t.Fatalf("valid recipe: %v", err)
				}
				raw := set[spec.name]
				for _, mutation := range []string{"unknown", "missing", "changed", "version"} {
					t.Run(mutation, func(t *testing.T) {
						var root map[string]any
						dec := json.NewDecoder(bytes.NewReader(raw))
						dec.UseNumber()
						if err := dec.Decode(&root); err != nil {
							t.Fatal(err)
						}
						path := strings.Split(spec.path, ".")
						node := root
						for _, part := range path[:len(path)-1] {
							child := node[part]
							if values, ok := child.([]any); ok {
								child = values[0]
							}
							node = child.(map[string]any)
						}
						key := path[len(path)-1]
						if _, ok := node[key]; !ok {
							t.Fatal("unknown fixture path")
						}
						switch mutation {
						case "unknown":
							node["unexpected"] = true
						case "missing":
							delete(node, key)
						case "changed":
							node[key] = spec.bad
						case "version":
							root["version"] = 99
						}
						set[spec.name] = encodeRecipe(t, root)
						if err := read(t, set, spec.name, v); err == nil {
							t.Fatal("accepted invalid recipe")
						}
					})
				}
			})
		}
	}
}
