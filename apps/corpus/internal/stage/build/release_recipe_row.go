package build

import (
	"context"
	"fmt"

	"danny.vn/trachuan/internal/retrieval"
)

type releaseRecipes struct{ dense, chunk, lexical, retrieval []byte }

func readReleaseRecipes(ctx context.Context, db detectorDatabaseQueryer, record BuildRecord, initialEvaluation bool) (releaseRecipes, bool, error) {
	const query = `SELECT country=$1 AND rel=$2 AND schema_version=$3 AND taxonomy_version=$4 AND lexical_stats=$5::jsonb AND source_manifest_hash=$6 AND build_input_hash=$7 AND build_recipe_hash=$8 AND built_at=$9 AND (NOT $10::boolean OR evaluation_summary=$11::jsonb), dense_recipe::text, chunk_recipe::text, lexical_recipe::text, retrieval_recipe::text FROM release WHERE singleton`
	var matched bool
	var recipes releaseRecipes
	err := db.QueryRow(ctx, query, record.Country, record.Rel, record.SchemaVersion, record.TaxonomyVersion,
		record.LexicalStats, record.SourceManifestHash, record.BuildInputHash, record.BuildRecipeHash,
		record.BuiltAt, initialEvaluation, initialEvaluationSummary()).Scan(&matched, &recipes.dense, &recipes.chunk, &recipes.lexical, &recipes.retrieval)
	if err != nil {
		return releaseRecipes{}, false, err
	}
	if _, err = retrieval.DecodeLawRecipeSet(recipes.dense, recipes.chunk, recipes.lexical, recipes.retrieval); err != nil {
		return releaseRecipes{}, false, fmt.Errorf("invalid release recipes: %w: %w", errInvalidDatabase, err)
	}
	return recipes, matched, nil
}
