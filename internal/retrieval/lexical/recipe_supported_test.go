package lexical

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type sharedRecipeCase struct {
	Name   string `json:"name"`
	Recipe string `json:"recipe"`
	Accept bool   `json:"accept"`
	Decode bool   `json:"decode"`
}

func sharedRecipeCases(t *testing.T) []sharedRecipeCase {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "deploy", "testdata", "recipes", "lexical.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []sharedRecipeCase
	if err = json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("no shared lexical recipe cases")
	}
	return cases
}

func TestDecode_SharedCasesAcceptExactlyRecipesOneAndTwo(t *testing.T) {
	for _, tc := range sharedRecipeCases(t) {
		t.Run(tc.Name, func(t *testing.T) {
			recipe, err := Decode([]byte(tc.Recipe))
			if got := err == nil && recipe.Supported(); got != tc.Accept {
				t.Fatalf("accepted %t (decode error %v), want %t", got, err, tc.Accept)
			}
			if (err == nil) != tc.Decode {
				t.Fatalf("decoded %t (%v), shared case says %t", err == nil, err, tc.Decode)
			}
		})
	}
}

func TestDecode_SharedCasesPinTheCompiledRecipes(t *testing.T) {
	want := map[string]Recipe{"recipe 1": Recipe1(), "recipe 2": Recipe2()}
	for _, tc := range sharedRecipeCases(t) {
		recipe, ok := want[tc.Name]
		if !ok {
			continue
		}
		raw, err := recipe.JSON()
		if err != nil || string(raw) != tc.Recipe {
			t.Fatalf("%s: compiled JSON %s, shared case %s", tc.Name, raw, tc.Recipe)
		}
		delete(want, tc.Name)
	}
	if len(want) != 0 {
		t.Fatalf("shared cases miss %v", want)
	}
}

func TestRecipe2_PinnedHash(t *testing.T) {
	if got := Recipe2().Hash(); got != "9eb43d057b29049d4c96d931b73eced77eaac48714798459e9490e19ef9adbe6" {
		t.Fatalf("Recipe2().Hash() = %s", got)
	}
}

func TestStatsSummary_VersionFollowsTheRecipe(t *testing.T) {
	for _, recipe := range []Recipe{Recipe1(), Recipe2()} {
		stats, err := Train(context.Background(), &textIterator{texts: []string{"giữ lại", ""}}, recipe)
		if err != nil {
			t.Fatal(err)
		}
		if got := stats.Summary(recipe, nil).Version; got != recipe.Version {
			t.Fatalf("recipe %d: statistics version %d", recipe.Version, got)
		}
	}
}

func TestRecipe_UnsupportedVersionRefusedByEncoders(t *testing.T) {
	recipe := Recipe2()
	recipe.Version = 3
	if recipe.Supported() {
		t.Fatal("supported recipe 3")
	}
	if _, err := Tokenize("a", recipe); err == nil {
		t.Fatal("tokenized with recipe 3")
	}
	if _, err := Query("a", recipe); err == nil {
		t.Fatal("encoded a query with recipe 3")
	}
	if _, err := Train(context.Background(), &textIterator{}, recipe); err == nil {
		t.Fatal("trained recipe 3")
	}
}

func TestDecode_RefusesDuplicateKeys(t *testing.T) {
	recipe2, err := Recipe2().JSON()
	if err != nil {
		t.Fatal(err)
	}
	body := strings.TrimPrefix(string(recipe2), "{")
	for _, raw := range []string{
		`{"version":1,` + body,
		`{"version":2,` + body,
		`{"input":"content-space-prefix",` + body,
	} {
		if recipe, decodeErr := Decode([]byte(raw)); decodeErr == nil {
			t.Fatalf("decoded %+v from %s", recipe, raw)
		}
	}
	if _, err = Decode(append(recipe2, ` {}`...)); err == nil {
		t.Fatal("decoded trailing data")
	}
}

func TestSupportedRecipes_IsTheOneListSupportedReads(t *testing.T) {
	if got := SupportedRecipes(); len(got) != 2 || got[0] != Recipe1() || got[1] != Recipe2() {
		t.Fatalf("supported recipes %+v, want recipes 1 and 2 in order", got)
	}
	for _, tc := range sharedRecipeCases(t) {
		recipe, err := Decode([]byte(tc.Recipe))
		if err != nil {
			continue
		}
		listed := false
		for _, supported := range SupportedRecipes() {
			listed = listed || supported == recipe
		}
		if listed != recipe.Supported() {
			t.Errorf("%s: listed %t, supported %t", tc.Name, listed, recipe.Supported())
		}
	}
}
