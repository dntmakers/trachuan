package retrieval

import (
	"encoding/json"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/retrieval/lexical"
)

func lawBoundaryVectors(t *testing.T) []lawNumberVector {
	t.Helper()
	doc, query := embedding.DocumentRecipe1(), embedding.QueryRecipe1()
	dense, err := json.Marshal(DenseRecipe{Version: 1, Model: doc.Model, Dimensions: doc.Dimensions, Document: doc, DocumentHash: doc.Hash(), Query: query, QueryHash: query.Hash()})
	if err != nil {
		t.Fatal(err)
	}
	lex, err := lexical.Recipe1().JSON()
	if err != nil {
		t.Fatal(err)
	}
	retrieval, err := Recipe3().JSON()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct{ name, kind, raw string }{
		{"chunk-valid", "chunk", `{"version":1,"nested":{"x":1}}`},
		{"chunk-mantissa-400", "chunk", `{"version":` + strings.Repeat("9", 400) + `}`},
		{"chunk-mantissa-bound", "chunk", `{"version":1,"n":` + strings.Repeat("9", 401) + `}`},
		{"chunk-depth-64", "chunk", `{"version":` + strings.Repeat("[", 63) + `1` + strings.Repeat("]", 63) + `}`},
		{"chunk-depth-65", "chunk", `{"version":` + strings.Repeat("[", 64) + `1` + strings.Repeat("]", 64) + `}`},
		{"chunk-exponent-bound", "chunk", `{"version":1,"n":1e401}`},
		{"chunk-duplicate-top", "chunk", `{"version":1,"version":1}`},
		{"chunk-duplicate-nested", "chunk", `{"nested":{"x":1,"x":1}}`},
		{"dense-duplicate-top", "dense", strings.Replace(string(dense), `"version":1`, `"version":1,"version":1`, 1)},
		{"dense-duplicate-nested", "dense", strings.Replace(string(dense), `"document":{`, `"document":{"model":"x",`, 1)},
		{"lexical-duplicate-top", "lexical", strings.Replace(string(lex), `"version":1`, `"version":1,"version":1`, 1)},
		{"lexical-duplicate-nested", "lexical", strings.Replace(string(lex), `"version":1`, `"extra":{"x":1,"x":1},"version":1`, 1)},
		{"retrieval-duplicate-top", "retrieval", strings.Replace(string(retrieval), `"version":3`, `"version":3,"version":3`, 1)},
		{"retrieval-duplicate-nested", "retrieval", strings.Replace(string(retrieval), `"ann":{`, `"ann":{"pool_min":1,`, 1)},
	}
	for _, recipe := range []struct{ kind, raw string }{{"chunk", `{"version":1}`}, {"dense", string(dense)}, {"lexical", string(lex)}, {"retrieval", string(retrieval)}} {
		for _, key := range []struct{ name, raw string }{{"unicode-upper", `"É"`}, {"unicode-lower", `"é"`}, {"kelvin-single", `"K"`}, {"long-s-single", `"ſ"`}, {"control", `"\u0001"`}} {
			cases = append(cases, struct{ name, kind, raw string }{recipe.kind + "-key-" + key.name, recipe.kind, strings.Replace(recipe.raw, "{", "{"+key.raw+":1,", 1)})
		}
		for _, alias := range []struct{ name, keys string }{{"ascii", `"a":1,"A":2`}, {"kelvin", `"k":1,"K":2`}, {"long-s", `"s":1,"ſ":2`}} {
			cases = append(cases, struct{ name, kind, raw string }{recipe.kind + "-alias-" + alias.name + "-top", recipe.kind, strings.Replace(recipe.raw, "{", "{"+alias.keys+",", 1)})
			cases = append(cases, struct{ name, kind, raw string }{recipe.kind + "-alias-" + alias.name + "-nested", recipe.kind, strings.Replace(recipe.raw, "{", `{"alias":{`+alias.keys+`},`, 1)})
		}
	}
	for _, kind := range []string{"chunk", "dense", "lexical", "retrieval"} {
		for _, tc := range []struct{ name, raw string }{{"null", `null`}, {"array", `[]`}, {"string", `"recipe"`}, {"number", `42`}} {
			cases = append(cases, struct{ name, kind, raw string }{kind + "-non-object-" + tc.name, kind, tc.raw})
		}
	}
	vectors := make([]lawNumberVector, 0, len(cases))
	for _, tc := range cases {
		var valid bool
		var shape *bool
		switch tc.kind {
		case "chunk":
			valid = exactjson.ValidRecipe([]byte(tc.raw))
		case "dense":
			r, e := DecodeDenseRecipe([]byte(tc.raw))
			shape = new(e == nil)
			valid = *shape && ValidateDenseRecipe(r, query, query.Dimensions) == nil
		case "lexical":
			r, e := lexical.Decode([]byte(tc.raw))
			shape = new(e == nil)
			valid = *shape && r.Supported()
		case "retrieval":
			r, e := DecodeRecipe([]byte(tc.raw))
			shape = new(e == nil)
			valid = *shape && r.Supported()
		}
		vectors = append(vectors, lawNumberVector{tc.name, tc.kind, tc.raw, valid, shape})
	}
	return vectors
}
