package build

import (
	"encoding/json"
	"testing"

	"danny.vn/trachuan/internal/corpusdb"
	"danny.vn/trachuan/internal/embedding"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/internal/retrieval"
)

func TestBuildRecipe_Schema8HistoricalGoldens(t *testing.T) {
	snapshot := stage.Snapshot{SourceList: []byte(`{}`)}
	for _, tc := range []struct {
		policy retrieval.Recipe
		want   string
	}{
		{retrieval.Recipe2(), "ce3ec5d987260fcdfe6308a00cb5193658fafec08084416d4313a2a3c46c7c8c"},
		{retrieval.Recipe3(), "4c5a1b68b03e133c29dda4a6d6895e562aee8f8b15de97e0668897cd9db6fecf"},
	} {
		if got := New(Config{}).recipeForSchema(snapshot, tc.policy, 8); got != tc.want {
			t.Fatalf("version %d: got %s want %s", tc.policy.Version, got, tc.want)
		}
	}
}

func TestBuildRecipe_CurrentSchemaRecipe3Golden(t *testing.T) {
	snapshot := stage.Snapshot{SourceList: []byte(`{}`)}
	got := New(Config{}).recipeForRetrieval(snapshot, retrieval.Recipe3())
	if want := "04e700a86c3a50b3acb7c51fc3652e4f25eab02cf3a685c9440436439a59949c"; got != want {
		t.Fatalf("recipe 3 build hash: got %s want %s", got, want)
	}
}

func TestBuildRecipe_Schema9Validity4Golden(t *testing.T) {
	schema, err := corpusdb.SchemaSHA256(embedding.DocumentRecipe1().Dimensions)
	if err != nil {
		t.Fatal(err)
	}
	got := New(Config{}).recipeForSchemaInputs(stage.Snapshot{SourceList: []byte(`{}`)}, retrieval.Recipe3(), 9, schema, "validity/4")
	if want := "f3268e9e98885d37a96d8e1f682dbfd6676547c30b551ce30c30d6c1ef7573d7"; got != want {
		t.Fatalf("validity/4 recipe 3 build hash: got %s want %s", got, want)
	}
}

func TestBuildRecipe_FrozenSchema9(t *testing.T) {
	schema, err := corpusdb.SchemaSHA256(embedding.DocumentRecipe1().Dimensions)
	if err != nil || schema != "f719664266c01b01a4dad1c4fe16993fedf93463c47a66116c5fa72e754118f8" {
		t.Fatalf("schema hash=%q err=%v", schema, err)
	}
	s := New(Config{})
	snapshot := stage.Snapshot{SourceList: []byte(`{}`)}
	raw, err := json.Marshal(retrieval.Recipe3())
	if err != nil {
		t.Fatal(err)
	}
	old := "f3268e9e98885d37a96d8e1f682dbfd6676547c30b551ce30c30d6c1ef7573d7"
	current := s.recipeForRetrieval(snapshot, retrieval.Recipe3())
	if current == old {
		t.Fatal("validity rules did not change the build recipe")
	}
	for _, hash := range []string{old, current} {
		got, matchErr := s.recordRecipeHash(snapshot, raw, 9, "knowledge/1", hash)
		if matchErr != nil || got != hash {
			t.Fatalf("recipe %s: got %q err=%v", hash, got, matchErr)
		}
	}
	candidates := frozenRecipes()
	if _, err = s.matchRecordRecipe(snapshot, raw, 9, "knowledge/2", old, candidates); err == nil {
		t.Fatal("accepted wrong knowledge rules")
	}
	candidates = append(candidates, candidates[1])
	if _, err = s.matchRecordRecipe(snapshot, raw, 9, "knowledge/1", old, candidates); err == nil {
		t.Fatal("accepted ambiguous recipes")
	}
	for _, version := range []int{10, 11} {
		if _, err = s.recordRecipeHash(snapshot, raw, version, "knowledge/2", old); err == nil {
			t.Fatalf("accepted schema %d without template", version)
		}
	}
}

func TestBuildRecipe_SupportsRetrievalRecipe2(t *testing.T) {
	s := New(Config{})
	snapshot := stage.Snapshot{SourceList: []byte(`{}`)}
	old := s.recipeForRetrieval(snapshot, retrieval.Recipe2())
	if old != "cae66bf40b5446b0efaea261e738460073cdda50410d85fd58cea2cffdacdcaf" {
		t.Fatalf("recipe 2 build hash %s", old)
	}
	if !s.acceptsRecipeHash(snapshot, old) || !s.acceptsRecipeHash(snapshot, s.Recipe(snapshot)) || s.acceptsRecipeHash(snapshot, "other") {
		t.Fatal("build acceptance")
	}
}

func TestVerifyBuildArtifact_RejectsUnsupportedRetrievalRecipe(t *testing.T) {
	paired2 := retrieval.Recipe2()
	paired2.SiblingMerge = "article-clauses/1"
	paired3 := retrieval.Recipe3()
	paired3.SiblingMerge = ""
	changed := retrieval.Recipe3()
	changed.DocumentCap++
	for _, tc := range []struct {
		name   string
		recipe retrieval.Recipe
	}{{"recipe 2 with merge", paired2}, {"recipe 3 without merge", paired3}, {"changed value", changed}} {
		t.Run(tc.name, func(t *testing.T) {
			binding := "current-fixture"
			artifacts, art, run, cfg, _ := bindingArtifact(t, &binding, false, bindingOptions{recipe2: tc.recipe.Version == 2, recipe: &tc.recipe})
			if _, _, err := verifyBuildArtifact(artifacts, art, run, cfg); err == nil {
				t.Fatal("accepted unsupported retrieval recipe")
			}
		})
	}
}
