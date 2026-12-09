package releasecheck

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/retrieval"
	"danny.vn/trachuan/internal/retrieval/lexical"
)

func TestAdvertisedRecipes_AreTheSerializedLists(t *testing.T) {
	recipe := embedding.QueryRecipe1()
	running := embedding.Report{ProtocolVersion: 1, RecipeHash: recipe.Hash(), Recipe: recipe}
	legacy, err := Describe(t.Context(), embedding.NewClient("http://embedder", &http.Client{Transport: recipeTransport{running}}))
	if err != nil {
		t.Fatal(err)
	}
	if want := legacyResponse(); !slices.Equal(want.lexical, []lexical.Recipe{legacy.LexicalRecipe}) || !slices.Equal(want.retrieval, legacy.RetrievalRecipes) {
		t.Fatal("legacy database check differs from the legacy response")
	}
	supported := describeSupported(t)
	if want := supportedResponse(); !slices.Equal(want.lexical, supported.LexicalRecipes) || !slices.Equal(want.retrieval, supported.RetrievalRecipes) {
		t.Fatal("version-2 database check differs from the version-2 response")
	}
}

func TestAdvertisedRecipes_AdmitOnlyTheirOwnPolicies(t *testing.T) {
	threshold := 0.5
	calibrated := func(r retrieval.Recipe) retrieval.Recipe {
		r.Abstention.Threshold, r.Abstention.CalibrationSHA256 = &threshold, strings.Repeat("a", 64)
		return r
	}
	unknown := lexical.Recipe2()
	unknown.Version = 3
	for _, policy := range retrieval.SupportedRecipes() {
		legacy := policy.Version <= 4 && policy.Abstention.Status == retrieval.StatusProvisionalOldProduct
		for _, lexicalRecipe := range []lexical.Recipe{lexical.Recipe1(), lexical.Recipe2(), unknown} {
			release := retrieval.Release{LexicalRecipe: lexicalRecipe, RetrievalRecipe: calibrated(policy)}
			if got := legacyResponse().admit(release) == nil; got != (legacy && lexicalRecipe == lexical.Recipe1()) {
				t.Errorf("legacy admits version %d %s lexical %d: %t", policy.Version, policy.Abstention.Status, lexicalRecipe.Version, got)
			}
			if got := supportedResponse().admit(release) == nil; got != (lexicalRecipe != unknown) {
				t.Errorf("version 2 admits version %d %s lexical %d: %t", policy.Version, policy.Abstention.Status, lexicalRecipe.Version, got)
			}
		}
	}
	six := retrieval.Recipe5()
	six.Version = 6
	if supportedResponse().admit(retrieval.Release{LexicalRecipe: lexical.Recipe1(), RetrievalRecipe: calibrated(six)}) == nil {
		t.Fatal("version 2 admitted retrieval version 6")
	}
}
