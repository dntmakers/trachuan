package build

import (
	"encoding/json"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/evaluation"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/internal/retrieval"
)

func TestRecipe4_RetainedRecipe3Artifact(t *testing.T) {
	binding := "current-fixture"
	policy := retrieval.Recipe3()
	cfg := Config{Suite: evaluation.Suite{Hashes: evaluation.FixtureHashes{IdentityMap: "map", Development: binding}}}
	snapshot := stage.Snapshot{SourceList: []byte(`{"country":"vn","status_codes":{}}`)}
	hash := New(cfg).recipeForRetrieval(snapshot, policy)
	artifacts, art, run, config, _ := bindingArtifact(t, &binding, false, bindingOptions{recipe: &policy, buildRecipeHash: hash})
	if _, _, err := verifyBuildArtifact(artifacts, art, run, config); err != nil {
		t.Fatal(err)
	}
}

func TestRecipe4_NewAndRetainedBuilds(t *testing.T) {
	s := New(Config{})
	snapshot := stage.Snapshot{SourceList: []byte(`{}`)}
	if got, want := s.Recipe(snapshot), s.recipeForRetrieval(snapshot, retrieval.Recipe4()); got != want {
		t.Fatalf("new build recipe = %s, want %s", got, want)
	}
	for _, recipe := range []retrieval.Recipe{retrieval.Recipe2(), retrieval.Recipe3(), retrieval.Recipe4()} {
		raw, err := json.Marshal(recipe)
		if err != nil {
			t.Fatal(err)
		}
		got, err := s.recordRecipeHash(snapshot, raw, 9, "knowledge/1", s.recipeForSchema(snapshot, recipe, 9))
		if err != nil {
			t.Fatalf("recipe %d: %v", recipe.Version, err)
		}
		if want := s.recipeForSchema(snapshot, recipe, 9); got != want {
			t.Fatalf("recipe %d: got %s want %s", recipe.Version, got, want)
		}
	}
}

func TestRecipe4_CalibratedStatusRecordMatchesItsOwnHash(t *testing.T) {
	s := New(Config{})
	snapshot := stage.Snapshot{SourceList: []byte(`{}`)}
	for _, base := range []retrieval.Recipe{retrieval.Recipe2(), retrieval.Recipe3(), retrieval.Recipe4()} {
		policy := base
		policy.Abstention.Status = "old-product+development"
		served := policy
		threshold := 0.5
		served.Abstention.Threshold = &threshold
		served.Abstention.CalibrationSHA256 = "0000000000000000000000000000000000000000000000000000000000000000"
		raw, err := json.Marshal(served)
		if err != nil {
			t.Fatal(err)
		}
		want := s.recipeForSchema(snapshot, policy, 9)
		if want == s.recipeForSchema(snapshot, base, 9) {
			t.Fatalf("recipe %d: status does not change the build recipe hash", base.Version)
		}
		got, err := s.recordRecipeHash(snapshot, raw, 9, "knowledge/1", want)
		if err != nil || got != want {
			t.Fatalf("recipe %d: got %q err %v, want %q", base.Version, got, err, want)
		}
		if _, err = s.recordRecipeHash(snapshot, raw, 9, "knowledge/1", s.recipeForSchema(snapshot, base, 9)); err == nil {
			t.Fatalf("recipe %d: accepted a provisional build hash for a calibrated status record", base.Version)
		}
	}
}
