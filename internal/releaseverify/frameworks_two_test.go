package releaseverify

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"danny.vn/trachuan/internal/frameworks/testfixture"
)

func TestFrameworksManifest_TwoFixedValues(t *testing.T) {
	raw, err := os.ReadFile("../../deploy/testdata/release-manifests/frameworks/valid.json")
	if err != nil {
		t.Fatal(err)
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var m map[string]any
	if err = d.Decode(&m); err != nil {
		t.Fatal(err)
	}
	r := m["recipes"].(map[string]any)["retrieval"].(map[string]any)
	r["dense_depth"] = json.Number("51")
	data, err := canonical(m)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = parseManifest(data, Frameworks, "", "20990101"); err == nil {
		t.Fatal("accepted incorrect depth")
	}
}

func TestFrameworksManifest_ExactLexical(t *testing.T) {
	raw, err := os.ReadFile("testdata/frameworks-valid.json")
	if err != nil {
		t.Fatal(err)
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var manifest map[string]any
	if err = d.Decode(&manifest); err != nil {
		t.Fatal(err)
	}
	recipes := manifest["recipes"].(map[string]any)
	recipes["lexical"].(map[string]any)["k1"] = json.Number("1.20000000000000001")
	if frameworkRecipes(recipes) {
		t.Fatal("accepted rounded lexical weight")
	}
}

func TestSignedRecipeReader(t *testing.T) {
	testfixture.CheckRecipeReader(t, true, func(t *testing.T, set testfixture.RecipeSet, _ string, _ int) error {
		recipes := map[string]any{}
		for _, name := range []string{"dense", "chunk", "lexical", "retrieval"} {
			recipes[name] = set[name]
		}
		if !frameworkRecipes(recipes) {
			return fmt.Errorf("invalid signed recipes")
		}
		return nil
	})
}
