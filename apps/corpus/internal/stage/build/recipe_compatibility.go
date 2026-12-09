package build

import (
	"encoding/json"
	"fmt"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/internal/corpuscompat"
	"danny.vn/trachuan/internal/retrieval"
)

type frozenRecipe struct {
	schema     int
	schemaHash string
	validity   string
}

func frozenRecipes() []frozenRecipe {
	return []frozenRecipe{
		{8, "46fd4c494fb4774456d05dadad3c3da03c5df4deadaee59674b4e22725ade66c", "validity/4"},
		{9, "f719664266c01b01a4dad1c4fe16993fedf93463c47a66116c5fa72e754118f8", "validity/4"},
		{9, "f719664266c01b01a4dad1c4fe16993fedf93463c47a66116c5fa72e754118f8", "validity/5"},
	}
}

func (s *Stage) acceptsRecipeHash(snapshot stage.Snapshot, hash string) bool {
	return hash == s.Recipe(snapshot) || hash == s.recipeForRetrieval(snapshot, retrieval.Recipe3()) || (snapshot.ClassificationSetSHA256 == "" && hash == s.recipeForRetrieval(snapshot, retrieval.Recipe2()))
}

func (s *Stage) recordRecipeHash(snapshot stage.Snapshot, raw json.RawMessage, schemaVersion int, rules, expected string) (string, error) {
	return s.matchRecordRecipe(snapshot, raw, schemaVersion, rules, expected, frozenRecipes())
}

func (s *Stage) matchRecordRecipe(snapshot stage.Snapshot, raw json.RawMessage, schemaVersion int, rules, expected string, candidates []frozenRecipe) (string, error) {
	compat, err := corpuscompat.LookupLaw(schemaVersion)
	if err != nil {
		return "", err
	}
	if rules != compat.KnowledgeRules {
		return "", fmt.Errorf("knowledge rules do not match schema %d", schemaVersion)
	}
	var recipe retrieval.Recipe
	if err = json.Unmarshal(raw, &recipe); err != nil {
		return "", fmt.Errorf("decode retrieval recipe: %w", err)
	}
	if !recipe.Supported() || (recipe.Version != 2 && recipe.Version != 3 && recipe.Version != 4) {
		return "", fmt.Errorf("unsupported retrieval recipe")
	}
	if recipe.Version == 2 && snapshot.ClassificationSetSHA256 != "" {
		return "", fmt.Errorf("classification requires retrieval recipe 3")
	}
	var policy retrieval.Recipe
	switch recipe.Version {
	case 2:
		policy = retrieval.Recipe2()
	case 3:
		policy = retrieval.Recipe3()
	case 4:
		policy = retrieval.Recipe4()
	}
	policy.Abstention.Status = recipe.Abstention.Status
	matches := 0
	for _, candidate := range candidates {
		if candidate.schema == schemaVersion && s.recipeForSchemaInputs(snapshot, policy, schemaVersion, candidate.schemaHash, candidate.validity) == expected && expected != "" {
			matches++
		}
	}
	if matches != 1 {
		return "", fmt.Errorf("build artifact identity mismatch: build recipe has %d matching supported recipes", matches)
	}
	return expected, nil
}
