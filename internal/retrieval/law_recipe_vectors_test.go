package retrieval

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/retrieval/lexical"
)

type lawNumberVector struct {
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Recipe     string `json:"recipe"`
	Valid      bool   `json:"valid"`
	ShapeValid *bool  `json:"shape_valid,omitempty"`
}

func TestLawRecipeVectors(t *testing.T) {
	lex, err := lexical.Recipe1().JSON()
	if err != nil {
		t.Fatal(err)
	}
	retrieval, err := Recipe2().JSON()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct{ name, kind, old, value string }{
		{"lexical-valid", "lexical", "", ""},
		{"lexical-rounding", "lexical", `"k1":1.2`, `"k1":1.20000000000000001`},
		{"lexical-equivalent", "lexical", `"k1":1.2`, `"k1":1.20`},
		{"lexical-exponent", "lexical", `"k1":1.2`, `"k1":12e-1`},
		{"lexical-int-decimal", "lexical", `"dimensions":1048576`, `"dimensions":1048576.0`},
		{"lexical-exponent-bound", "lexical", `"k1":1.2`, `"k1":12e-401`},
		{"lexical-mantissa-bound", "lexical", `"k1":1.2`, `"k1":1.` + strings.Repeat("0", 400)},
		{"retrieval-valid", "retrieval", "", ""},
		{"retrieval-weight-rounding", "retrieval", `"lexical_weight":0.5`, `"lexical_weight":0.50000000000000001`},
		{"retrieval-weight-equivalent", "retrieval", `"lexical_weight":0.5`, `"lexical_weight":0.50`},
		{"retrieval-int-decimal", "retrieval", `"dense_depth":50`, `"dense_depth":50.0`},
		{"retrieval-threshold-rounding", "retrieval", `"status":"provisional-old-product"`, `"threshold":0.75000000000000001,"status":"provisional-old-product"`},
		{"retrieval-threshold-valid", "retrieval", `"status":"provisional-old-product"`, `"threshold":0.75,"status":"provisional-old-product"`},
	}
	vectors := make([]lawNumberVector, 0, len(cases))
	for _, tc := range cases {
		raw := string(lex)
		if tc.kind == "retrieval" {
			raw = string(retrieval)
		}
		if tc.old != "" {
			if !strings.Contains(raw, tc.old) {
				t.Fatalf("missing %s", tc.old)
			}
			raw = strings.Replace(raw, tc.old, tc.value, 1)
		}
		valid := false
		shapeValid := false
		if tc.kind == "lexical" {
			r, decodeErr := lexical.Decode([]byte(raw))
			shapeValid = decodeErr == nil
			valid = shapeValid && r.Supported()
		} else {
			r, decodeErr := DecodeRecipe([]byte(raw))
			shapeValid = decodeErr == nil
			valid = shapeValid && r.Supported()
		}
		vectors = append(vectors, lawNumberVector{tc.name, tc.kind, raw, valid, &shapeValid})
	}
	vectors = append(vectors, lawBoundaryVectors(t)...)
	vectors = append(vectors, denseLawVectors(t)...)
	vectors = append(vectors, lexicalLawVectors(t)...)
	vectors = append(vectors, retrievalLawVectors(t)...)
	want, err := json.MarshalIndent(vectors, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, '\n')
	path := filepath.Join("..", "..", "deploy", "github", "testdata", "law-recipe-vectors.json")
	if os.Getenv("UPDATE_LAW_RECIPE_VECTORS") == "1" {
		if err = os.WriteFile(path, want, 0644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("law recipe vectors differ from Go decoders")
	}
}
