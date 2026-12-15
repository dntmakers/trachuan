package build

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"danny.vn/trachuan/internal/frameworks/steprecipe"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/retrieval/lexical"
)

func stepInputHash(inputs map[string]*string) string {
	if inputs == nil {
		inputs = map[string]*string{}
	}
	data, _ := json.Marshal(inputs)
	return digest(data)
}

func writableRecipePair(steps map[string]stepProvenance) error {
	if !steprecipe.ValidPair(steps["snapshot"].Recipe.Version, steps["parse"].Recipe.Version) {
		return fmt.Errorf("unsupported release recipe pair")
	}
	return nil
}

func initializeRelease(ctx context.Context, db schema.DB, rel string, steps map[string]stepProvenance, version int) error {
	if !steprecipe.SupportsRetrieval(version) {
		return fmt.Errorf("unsupported frameworks retrieval recipe")
	}
	if err := writableRecipePair(steps); err != nil {
		return err
	}
	_, err := db.Exec(ctx, `INSERT INTO release(
 singleton,kind,rel,schema_version,dense_recipe,chunk_recipe,lexical_recipe,retrieval_recipe,
 snapshot_recipe,parse_recipe,relate_recipe,embed_recipe,
 snapshot_input_hash,parse_input_hash,relate_input_hash,chunk_input_hash,embed_input_hash,
 framework_count,version_count,control_count,built_at)
 VALUES(true,'frameworks',$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,0,0,0,$16)`,
		rel, buildSchemaVersion, denseRecipe(), steps["chunk"].Recipe, lexical.Recipe1(), bootstrapRetrievalRecipe(version),
		steps["snapshot"].Recipe, steps["parse"].Recipe, steps["relate"].Recipe, steps["embed"].Recipe,
		steps["snapshot"].InputHash, steps["parse"].InputHash, steps["relate"].InputHash, steps["chunk"].InputHash, steps["embed"].InputHash,
		time.Now().UTC())
	if err != nil {
		return hide("initialize frameworks release", err)
	}
	return nil
}
