package releasecheck

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/retrieval/lexical"
)

func TestLegacyLexicalRecipe_MatchesTheSharedLegacyProbeCases(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "deploy", "testdata", "recipes", "lexical.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name        string `json:"name"`
		Recipe      string `json:"recipe"`
		Accept      bool   `json:"accept"`
		LegacyProbe bool   `json:"legacy_probe"`
	}
	if err = json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	served := 0
	for _, tc := range cases {
		recipe, decodeErr := lexical.Decode([]byte(tc.Recipe))
		got := decodeErr == nil && recipe == legacyLexicalRecipe()
		if got != tc.LegacyProbe || (tc.LegacyProbe && !tc.Accept) {
			t.Errorf("%s: legacy response serves %t, shared case says %t (accept %t)", tc.Name, got, tc.LegacyProbe, tc.Accept)
		}
		if got {
			served++
		}
	}
	if served == 0 {
		t.Fatal("no shared case is served by the legacy response")
	}
}
