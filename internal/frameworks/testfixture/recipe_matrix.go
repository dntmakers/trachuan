package testfixture

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/exactjson"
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

func StoreRecipes(t *testing.T, db rowfixture.Database, set RecipeSet, step string, version int) {
	t.Helper()
	if err := rowfixture.UseSchema(t.Context(), db, combination(t, step, version).Schema); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(t.Context(), UpdateRecipes, set.Columns()...); err != nil {
		t.Fatal(err)
	}
}

func combination(t *testing.T, step string, version int) steprecipe.Combination {
	t.Helper()
	for _, c := range steprecipe.Combinations() {
		switch {
		case step == "snapshot" && c.Snapshot == version, step == "parse" && c.Parse == version:
			return c
		case step != "snapshot" && step != "parse" && c.Parse == steprecipe.ParseVersion:
			return c
		}
	}
	t.Fatalf("no combination holds %s %d", step, version)
	return steprecipe.Combination{}
}

func versionsOf(version func(steprecipe.Combination) int) []int {
	var versions []int
	for _, c := range steprecipe.Combinations() {
		versions = append(versions, version(c))
	}
	return slices.Compact(versions)
}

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
	c := combination(t, step, version)
	rv := 4
	ranking := 2
	switch step {
	case "relate":
		rv = version
	case "retrieval":
		ranking = version
	}
	s.Version = c.Snapshot
	params := p.Parameters.Map()
	params["schema"] = c.Record
	if selection := steprecipe.OCRSelection(c.Snapshot); selection != 0 {
		s.Parameters["ocr_selection"] = selection
		params["ocr_gate"], params["ocr_waivers"] = steprecipe.OCRGate(c.Parse), 1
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
	return RecipeSet{"snapshot": encodeRecipe(t, s), "parse": encodeRecipe(t, steprecipe.Step{Name: "parse", Version: c.Parse, Parameters: params}), "relate": encodeRecipe(t, steprecipe.Relate(rv)), "chunk": encodeRecipe(t, steprecipe.Chunk()), "embed": encodeRecipe(t, steprecipe.Embed()), "dense": encodeRecipe(t, steprecipe.Dense()), "lexical": encodeRecipe(t, lexical.Recipe1()), "retrieval": encodeRecipe(t, r)}
}

type recipeSpec struct {
	name     string
	versions []int
	path     string
	bad      any
}

func recipeSpecs() []recipeSpec {
	snapshots := versionsOf(func(c steprecipe.Combination) int { return c.Snapshot })
	parses := versionsOf(func(c steprecipe.Combination) int { return c.Parse })
	return []recipeSpec{
		{"snapshot", snapshots, "parameters.public_floors", "changed"},
		{"parse", parses, "parameters.schema", "changed"},
		{"parse", parses, "parameters.parsers.revision", "changed"},
		{"relate", []int{4, 5, 6}, "parameters.business_key_forms.citation_max_bytes", json.Number("64.00000000000000001")},
		{"chunk", []int{1}, "parameters.limit", json.Number("512.00000000000000001")},
		{"embed", []int{1}, "parameters.embedding_recipe_hash", strings.Repeat("f", 64)},
		{"embed", []int{1}, "parameters.law_stage_recipe_hash", strings.Repeat("f", 64)},
		{"dense", []int{1}, "document.token_cap", json.Number("512.00000000000000001")},
		{"lexical", []int{1}, "k1", json.Number("1.20000000000000001")},
		{"retrieval", []int{2, 4}, "rrf.lexical_weight", json.Number("0.50000000000000001")},
	}
}

func recipeMutations() []string { return []string{"unknown", "missing", "changed", "version"} }

func mutateRecipe(t *testing.T, raw json.RawMessage, spec recipeSpec, mutation string) json.RawMessage {
	t.Helper()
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
	return encodeRecipe(t, root)
}

type MatrixCase struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Version int    `json:"version"`
	Recipe  string `json:"recipe"`
	Valid   bool   `json:"valid"`
}

func RecipeMatrix(t *testing.T) []MatrixCase {
	t.Helper()
	var cases []MatrixCase
	for _, spec := range recipeSpecs() {
		if spec.name != "dense" && spec.name != "lexical" && spec.name != "retrieval" {
			continue
		}
		for _, version := range spec.versions {
			raw := RecipeFixture(t, spec.name, version)[spec.name]
			name := fmt.Sprintf("%s/%d", spec.name, version)
			cases = append(cases, MatrixCase{name + "/valid", spec.name, version, string(raw), true})
			for _, mutation := range recipeMutations() {
				bad := mutateRecipe(t, raw, spec, mutation)
				cases = append(cases, MatrixCase{name + "/" + mutation, spec.name, version, string(bad), false})
			}
			bad := mutateRecipe(t, raw, spec, "changed")
			cases = append(cases, MatrixCase{name + "/matched-pair", spec.name + "_pair", version, string(bad), false})
		}
	}
	raw := RecipeFixture(t, "retrieval", 4)["retrieval"]
	var draft map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&draft); err != nil {
		t.Fatal(err)
	}
	draft["status"] = "placeholder"
	abstention := draft["abstention"].(map[string]any)
	abstention["status"] = "bootstrap-from-law"
	delete(abstention, "calibration_sha256")
	abstention["threshold"] = json.Number("0.5297041131124263")
	abstention["entitled_threshold"] = json.Number("0.5297041131124263")
	cases = append(cases, MatrixCase{"draft/valid", "draft", 4, string(encodeRecipe(t, draft)), true})
	for _, field := range []string{"threshold", "entitled_threshold"} {
		copyRaw := encodeRecipe(t, draft)
		spec := recipeSpec{path: "abstention." + field, bad: json.Number("0.75")}
		bad := mutateRecipe(t, copyRaw, spec, "changed")
		cases = append(cases, MatrixCase{"draft/" + field, "draft", 4, string(bad), exactjson.MatchesJSON(bad, draft)})
	}
	for _, spec := range []recipeSpec{
		{path: "source.release", bad: "vn/20990102"},
		{path: "source.recipe_version", bad: 4},
		{path: "source.calibration_sha256", bad: strings.Repeat("b", 64)},
	} {
		bad := mutateRecipe(t, encodeRecipe(t, draft), spec, "changed")
		cases = append(cases, MatrixCase{"draft/" + spec.path, "draft", 4, string(bad), exactjson.MatchesJSON(bad, draft)})
	}
	return cases
}

type NumberCase struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Left  string `json:"left"`
	Right string `json:"right"`
	Valid bool   `json:"valid"`
}

func NumberVerdict(t *testing.T, tc NumberCase) bool {
	t.Helper()
	switch tc.Kind {
	case "integer":
		var value int
		return json.Unmarshal([]byte(tc.Left), &value) == nil
	case "float":
		var value float64
		return json.Unmarshal([]byte(tc.Left), &value) == nil && exactjson.MatchesJSON([]byte(tc.Left), value)
	case "equal":
		return exactjson.EqualJSON([]byte(tc.Left), []byte(tc.Right))
	case "dense":
		_, err := steprecipe.DecodeDense([]byte(tc.Left))
		return err == nil
	case "retrieval":
		_, err := steprecipe.DecodeRetrieval([]byte(tc.Left))
		return err == nil
	case "index_pair":
		_, leftErr := steprecipe.DecodeDense([]byte(tc.Left))
		_, rightErr := steprecipe.DecodeDense([]byte(tc.Right))
		return leftErr == nil && rightErr == nil && exactjson.EqualJSON([]byte(tc.Left), []byte(tc.Right))
	default:
		t.Fatalf("unknown number case kind %s", tc.Kind)
		return false
	}
}

func NumberCases(t *testing.T) []NumberCase {
	t.Helper()
	cases := []NumberCase{
		{Name: "integer/normal", Kind: "integer", Left: "1024"},
		{Name: "integer/fraction", Kind: "integer", Left: "1024.0"},
		{Name: "integer/exponent", Kind: "integer", Left: "1e3"},
		{Name: "integer/negative-zero", Kind: "integer", Left: "-0"},
		{Name: "integer/max", Kind: "integer", Left: "9223372036854775807"},
		{Name: "integer/min", Kind: "integer", Left: "-9223372036854775808"},
		{Name: "integer/overflow", Kind: "integer", Left: "9223372036854775808"},
		{Name: "integer/underflow", Kind: "integer", Left: "-9223372036854775809"},
		{Name: "float/integer", Kind: "float", Left: "1"},
		{Name: "float/decimal", Kind: "float", Left: "1.0"},
		{Name: "float/negative-zero", Kind: "float", Left: "-0.0"},
		{Name: "float/exponent-400", Kind: "float", Left: "0e400"},
		{Name: "float/exponent-401", Kind: "float", Left: "0e401"},
		{Name: "float/huge-zero", Kind: "float", Left: "0e999999999999999999"},
		{Name: "float/huge-zero-overflow", Kind: "float", Left: "0e9999999999999999999"},
		{Name: "float/overflow", Kind: "float", Left: "1e400"},
		{Name: "float/max", Kind: "float", Left: "1.7976931348623157e308"},
		{Name: "float/subnormal", Kind: "float", Left: "5e-324"},
		{Name: "float/underflow", Kind: "float", Left: "1e-324"},
		{Name: "float/precision", Kind: "float", Left: "0.25000000000000001"},
		{Name: "equal/integer-decimal", Kind: "equal", Left: "1", Right: "1.0"},
		{Name: "equal/signed-zero", Kind: "equal", Left: "-0", Right: "-0.0"},
		{Name: "equal/zero", Kind: "equal", Left: "-0.0", Right: "0.0"},
		{Name: "equal/exponent-400", Kind: "equal", Left: "0e400", Right: "0"},
		{Name: "equal/exponent-401", Kind: "equal", Left: "0e401", Right: "0e401"},
		{Name: "equal/huge-zero", Kind: "equal", Left: "0e999999999999999999", Right: "0"},
		{Name: "equal/huge-exponent", Kind: "equal", Left: "1e1000001", Right: "1e1000001"},
		{Name: "equal/float-overflow", Kind: "equal", Left: "1e400", Right: "1e400"},
		{Name: "equal/precision", Kind: "equal", Left: "0.25000000000000001", Right: "0.25"},
	}
	for _, count := range []int{400, 401, 4301} {
		token := strings.Repeat("9", count)
		cases = append(cases, NumberCase{Name: fmt.Sprintf("equal/mantissa-%d", count), Kind: "equal", Left: token, Right: token})
	}
	for _, count := range []int{399, 400} {
		token := "0." + strings.Repeat("0", count)
		cases = append(cases, NumberCase{Name: fmt.Sprintf("float/mantissa-%d", count+1), Kind: "float", Left: token})
	}
	row := string(RecipeFixture(t, "dense", 1)["dense"])
	build := strings.Replace(row, `"dimensions":1024`, `"dimensions":1024.0`, 1)
	if build == row {
		t.Fatal("dense dimensions not found")
	}
	for _, token := range []string{"1024", "1024.0", "1e3", "-0"} {
		mutated := strings.Replace(row, `"dimensions":1024`, `"dimensions":`+token, 1)
		if mutated == row && token != "1024" {
			t.Fatal("dense number replacement failed")
		}
		cases = append(cases, NumberCase{Name: "dense/" + token, Kind: "dense", Left: mutated})
	}
	retrieval := string(RecipeFixture(t, "retrieval", 4)["retrieval"])
	for _, token := range []string{"1", "1.0", "-0", "-0.0", "0.0", "0e400", "0e401", "0e999999999999999999", "1e400", "0.25000000000000001"} {
		mutated := strings.Replace(retrieval, `"threshold":0.25`, `"threshold":`+token, 1)
		if mutated == retrieval {
			t.Fatal("retrieval number replacement failed")
		}
		cases = append(cases, NumberCase{Name: "retrieval/" + token, Kind: "retrieval", Left: mutated})
	}
	for _, count := range []int{399, 400, 4300} {
		token := "0." + strings.Repeat("0", count)
		mutated := strings.Replace(retrieval, `"threshold":0.25`, `"threshold":`+token, 1)
		cases = append(cases, NumberCase{Name: fmt.Sprintf("retrieval/mantissa-%d", count+1), Kind: "retrieval", Left: mutated})
	}
	cases = append(cases, NumberCase{Name: "index/build-integer-spelling", Kind: "index_pair", Left: row, Right: build})
	for i := range cases {
		cases[i].Valid = NumberVerdict(t, cases[i])
	}
	return cases
}

func CheckRecipeReader(t *testing.T, manifest bool, read func(*testing.T, RecipeSet, string, int) error) {
	t.Helper()
	for _, spec := range recipeSpecs() {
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
				for _, mutation := range recipeMutations() {
					t.Run(mutation, func(t *testing.T) {
						set[spec.name] = mutateRecipe(t, raw, spec, mutation)
						if err := read(t, set, spec.name, v); err == nil {
							t.Fatal("accepted invalid recipe")
						}
					})
				}
			})
		}
	}
}
