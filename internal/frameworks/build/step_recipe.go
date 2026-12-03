package build

import (
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/businesskey"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/knowledge"
)

func PublishedStepVersions() map[string]int {
	versions := make(map[string]int, 5)
	for _, name := range []string{"chunk", "snapshot", "parse", "relate", "embed"} {
		versions[name] = stepRecipe(name).Version
	}
	return versions
}
func stepRecipe(step string) recipe {
	params := map[string]any{}
	version := 1
	switch step {
	case "snapshot":
		snapshot := steprecipe.NewSnapshotRecipe()
		version, params = newRunRecipePair().snapshot, snapshot.Parameters
	case "evaluate":
		version = 2
		params = map[string]any{"limit": 8, "metrics": 1, "invariant": 5, "restored_edges": 1, "downstream": 1, "floors": 1, "previous_report": "paired-cases/2"}
	case "parse":
		version = newRunRecipePair().parse
		params = steprecipe.NewParseParameters(nil, "").BaseMap()
	case "relate":
		version = 6
		params["schema"] = "edges/3"
		params["mapping_scope"] = "typed/1"
		params["gap_counts"] = "kind-version-subject-detail/1"
		params["business_key_forms"] = businesskey.Forms()
		params["knowledge_rules_version"] = knowledge.RulesVersion
	case "embed":
		params["embedding_recipe_hash"] = embedding.DocumentRecipe1().Hash()
	case "chunk":
		params["schema"] = "chunks/1"
		params["limit"] = 512
		params["prefix_format_version"] = 1
	}
	return recipe{Name: step, Version: version, Parameters: params}
}
