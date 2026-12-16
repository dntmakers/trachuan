package build

import (
	"encoding/json"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/retrieval"
	"danny.vn/trachuan/internal/retrieval/lexical"
)

func TestDecodeBuildRecord_RecipeDepthFromRecipeRoot(t *testing.T) {
	for _, tc := range []struct {
		arrays int
		accept bool
	}{{63, true}, {64, false}} {
		recipe := `{"v":` + strings.Repeat("[", tc.arrays) + `0` + strings.Repeat("]", tc.arrays) + `}`
		raw := []byte(`{"schema_version":8,"chunk_recipe":` + recipe + `}`)
		_, err := DecodeBuildRecord(raw)
		if (err == nil) != tc.accept {
			t.Errorf("arrays=%d error=%v", tc.arrays, err)
		}
	}
}

func TestDecodeBuildRecord_AcceptsOmittedRecipes(t *testing.T) {
	doc, query := embedding.DocumentRecipe1(), embedding.QueryRecipe1()
	dense, err := json.Marshal(retrieval.DenseRecipe{Version: 1, Model: doc.Model, Dimensions: doc.Dimensions, Document: doc, DocumentHash: doc.Hash(), Query: query, QueryHash: query.Hash()})
	if err != nil {
		t.Fatal(err)
	}
	lex, err := lexical.Recipe1().JSON()
	if err != nil {
		t.Fatal(err)
	}
	recipe, err := retrieval.Recipe3().JSON()
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"dense_recipe", "chunk_recipe", "lexical_recipe", "retrieval_recipe"}
	values := []json.RawMessage{dense, json.RawMessage(`{"version":2}`), lex, recipe}
	for schema := 4; schema <= 11; schema++ {
		for mask := 0; mask < 16; mask++ {
			fields := map[string]any{"schema_version": schema}
			for i, name := range names {
				if mask&(1<<i) != 0 {
					fields[name] = values[i]
				}
			}
			raw, err := json.Marshal(fields)
			if err != nil {
				t.Fatal(err)
			}
			var mainRecord BuildRecord
			if err = json.Unmarshal(raw, &mainRecord); err != nil {
				t.Fatal(err)
			}
			if _, err = DecodeBuildRecord(raw); err != nil {
				t.Errorf("schema %d mask %d: %v", schema, mask, err)
			}
		}
	}
}

func TestDecodeBuildRecord_RejectsPresentInvalidRecipes(t *testing.T) {
	for _, name := range []string{"dense_recipe", "chunk_recipe", "lexical_recipe", "retrieval_recipe"} {
		raw := []byte(`{"schema_version":8,"` + name + `":[]}`)
		if _, err := DecodeBuildRecord(raw); err == nil {
			t.Errorf("accepted invalid %s", name)
		}
	}
}

func TestDecodeBuildRecord_AcceptsNullRecipes(t *testing.T) {
	for schema := 4; schema <= 11; schema++ {
		for _, name := range []string{"dense_recipe", "chunk_recipe", "lexical_recipe", "retrieval_recipe"} {
			raw, err := json.Marshal(map[string]any{"schema_version": schema, name: nil})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = DecodeBuildRecord(raw); err != nil {
				t.Errorf("schema %d refused null %s: %v", schema, name, err)
			}
		}
	}
}
