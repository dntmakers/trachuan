package build

import (
	"danny.vn/trachuan/internal/frameworks/steprecipe"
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
		params["schema"] = steprecipe.RecordSchema(version)
	case "relate":
		return steprecipe.Relate(6)
	case "embed":
		return steprecipe.Embed()
	case "chunk":
		return steprecipe.Chunk()
	}
	return recipe{Name: step, Version: version, Parameters: params}
}
