package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/retrieval"
	"danny.vn/trachuan/internal/retrieval/lexical"
)

func TestReleaseRecipeHashInputs_RejectsInadmissibleChunk(t *testing.T) {
	lex, _ := lexical.Recipe1().JSON()
	recipe, _ := retrieval.Recipe2().JSON()
	dense, _ := json.Marshal(retrieval.DenseRecipe{})
	row := map[string]json.RawMessage{"dense_recipe": dense, "chunk_recipe": []byte(`{"n":` + strings.Repeat("9", 401) + `}`), "lexical_recipe": lex, "retrieval_recipe": recipe}
	if _, err := releaseRecipeHashInputs(row); err == nil {
		t.Fatal("accepted inadmissible chunk")
	}
}

func TestReleaseRecipeHashInputs_RejectsInexactNumbers(t *testing.T) {
	lex, err := lexical.Recipe1().JSON()
	if err != nil {
		t.Fatal(err)
	}
	recipe, err := retrieval.Recipe2().JSON()
	if err != nil {
		t.Fatal(err)
	}
	dense, err := json.Marshal(retrieval.DenseRecipe{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		field                 string
		raw, old, replacement []byte
	}{
		{"lexical_recipe", lex, []byte(`"k1":1.2`), []byte(`"k1":1.20000000000000001`)},
		{"retrieval_recipe", recipe, []byte(`"lexical_weight":0.5`), []byte(`"lexical_weight":0.50000000000000001`)},
	} {
		t.Run(tc.field, func(t *testing.T) {
			bad := bytes.Replace(tc.raw, tc.old, tc.replacement, 1)
			if bytes.Equal(bad, tc.raw) {
				t.Fatal("missing field")
			}
			row := map[string]json.RawMessage{"dense_recipe": dense, "chunk_recipe": []byte(`{}`), "lexical_recipe": lex, "retrieval_recipe": recipe}
			row[tc.field] = bad
			if _, err := releaseRecipeHashInputs(row); err == nil {
				t.Fatal("accepted inexact recipe")
			}
		})
	}
}
