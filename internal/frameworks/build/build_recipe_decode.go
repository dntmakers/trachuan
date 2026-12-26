package build

import (
	"encoding/json"
	"fmt"

	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
)

type buildRecipeWire struct {
	Name       string `json:"name"`
	Version    int    `json:"version"`
	Parameters struct {
		SchemaVersion    int                           `json:"schema_version"`
		SchemaSHA256     string                        `json:"schema_sha256"`
		DenseRecipe      json.RawMessage               `json:"dense_recipe"`
		LexicalRecipe    json.RawMessage               `json:"lexical_recipe"`
		GapKinds         map[string]steprecipe.GapRule `json:"gap_kinds"`
		LoaderVersion    int                           `json:"loader_version"`
		SourceProvenance string                        `json:"source_provenance"`
		LexicalRuntime   map[string]string             `json:"lexical_runtime"`
		RetrievalRecipe  json.RawMessage               `json:"retrieval_recipe"`
		Calibration      string                        `json:"calibration"`
		QueryRecipeHash  string                        `json:"query_recipe_hash"`
	} `json:"parameters"`
}

func decodeBuildRecipe(raw []byte) (buildRecipeWire, steprecipe.Index, error) {
	var recipe buildRecipeWire
	if !exactjson.ValidRecipe(raw) || json.Unmarshal(raw, &recipe) != nil || !exactjson.MatchesJSON(raw, recipe) {
		return buildRecipeWire{}, steprecipe.Index{}, fmt.Errorf("invalid build recipe")
	}
	index, err := steprecipe.DecodeIndex(recipe.Parameters.DenseRecipe, recipe.Parameters.LexicalRecipe, recipe.Parameters.RetrievalRecipe)
	if err != nil {
		return buildRecipeWire{}, steprecipe.Index{}, fmt.Errorf("invalid build index recipes: %w", err)
	}
	if recipe.Name != "build" || recipe.Version != index.Retrieval.Version {
		return buildRecipeWire{}, steprecipe.Index{}, fmt.Errorf("invalid build recipe version")
	}
	if recipe.Parameters.QueryRecipeHash != index.Dense.QueryHash {
		return buildRecipeWire{}, steprecipe.Index{}, fmt.Errorf("build recipe names another query recipe")
	}
	return recipe, index, nil
}
