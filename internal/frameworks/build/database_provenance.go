package build

import (
	"context"
	"encoding/json"
	"fmt"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/frameworks/releaserow"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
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

func initializeRelease(ctx context.Context, db schema.DB, rel string, steps map[string]stepProvenance) error {
	if err := writableRecipePair(steps); err != nil {
		return err
	}
	err := releaserow.Initialize(ctx, db, rel, buildSchemaVersion, steps, bootstrapRetrievalRecipe())
	if err != nil {
		return hide("initialize frameworks release", err)
	}
	return nil
}
