package retrieval

import (
	"cmp"
	"slices"
	"strings"
	"testing"
)

func TestRecipe5_IsRecipe4WithNumberRouting2(t *testing.T) {
	want := Recipe4()
	want.Version, want.Routing = 5, "vn-number/2"
	if Recipe5() != want {
		t.Fatalf("recipe 5 %+v", Recipe5())
	}
	four, err := Recipe4().JSON()
	if err != nil {
		t.Fatal(err)
	}
	five, err := Recipe5().JSON()
	if err != nil {
		t.Fatal(err)
	}
	if expected := strings.Replace(strings.Replace(string(four), `"version":4`, `"version":5`, 1), `"routing":"vn-number/1"`, `"routing":"vn-number/2"`, 1); string(five) != expected {
		t.Fatalf("recipe 5 JSON %s, want %s", five, expected)
	}
}

func TestSupportedRecipes_EveryVersionAndStatusInOrder(t *testing.T) {
	recipes := SupportedRecipes()
	if len(recipes) != 8 {
		t.Fatalf("%d supported policies, want 8", len(recipes))
	}
	if !slices.IsSortedFunc(recipes, func(a, b Recipe) int {
		return cmp.Or(cmp.Compare(a.Version, b.Version), cmp.Compare(a.Abstention.Status, b.Abstention.Status))
	}) {
		t.Fatal("supported policies are not ordered by version then status")
	}
	seen := map[string]bool{}
	for i, recipe := range recipes {
		base := []Recipe{Recipe2(), Recipe3(), Recipe4(), Recipe5()}[i/2]
		base.Abstention.Status = recipe.Abstention.Status
		if recipe != base || !recipe.Supported() || recipe.Abstention.Threshold != nil || recipe.Abstention.CalibrationSHA256 != "" || seen[recipe.Hash()] {
			t.Errorf("policy %d: %+v", i, recipe)
		}
		seen[recipe.Hash()] = true
	}
}

func TestRecipeSupported_Recipe5NeedsItsExactFields(t *testing.T) {
	routed4 := Recipe4()
	routed4.Routing = "vn-number/2"
	unrouted5 := Recipe5()
	unrouted5.Routing = "vn-number/1"
	marks5 := Recipe5()
	marks5.QueryGate = "vn-marks/1"
	flat5 := Recipe5()
	flat5.SiblingMerge = ""
	six := Recipe5()
	six.Version = 6
	unknown := Recipe5()
	unknown.Routing = "vn-number/3"
	for name, recipe := range map[string]Recipe{"recipe 4 with routing 2": routed4, "recipe 5 with routing 1": unrouted5, "recipe 5 with the marks gate": marks5, "recipe 5 without sibling merge": flat5, "version 6": six, "unknown routing": unknown} {
		if recipe.Supported() {
			t.Errorf("%s: supported", name)
		}
	}
}

func TestRecipeNumberNormalizer_FollowsRouting(t *testing.T) {
	input := "50/2024/TT  NHNN"
	if NormalizeNumberV2(input) == NormalizeNumberV3(input) {
		t.Fatal("input does not separate the number rules")
	}
	for _, recipe := range SupportedRecipes() {
		want := NormalizeNumberV2(input)
		if recipe.Version == 5 {
			want = NormalizeNumberV3(input)
		}
		e := &Engine{release: Release{RetrievalRecipe: recipe}}
		if got := e.NormalizeNumber(input); got != want {
			t.Errorf("recipe %d: %q, want %q", recipe.Version, got, want)
		}
	}
}
