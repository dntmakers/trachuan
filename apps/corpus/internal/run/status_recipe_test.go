package run

import (
	"encoding/json"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/retrieval"
)

func TestQualityFields_RejectsInexactRecipe(t *testing.T) {
	recipe, err := retrieval.Recipe3().JSON()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{"status": "complete", "quality_pass": true, "release_eligible": false, "retrieval_recipe": json.RawMessage(recipe)})
	if err != nil {
		t.Fatal(err)
	}
	bad := strings.Replace(string(raw), `"lexical_weight":0.5`, `"lexical_weight":0.50000000000000001`, 1)
	if bad == string(raw) {
		t.Fatal("missing weight")
	}
	if _, _, err = qualityFields([]byte(bad)); err == nil {
		t.Fatal("accepted inexact recipe")
	}
}
