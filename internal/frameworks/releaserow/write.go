package releaserow

import (
	"context"
	"time"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/retrieval/lexical"
)

type Provenance struct {
	Recipe    steprecipe.Step
	InputHash string
}

func Initialize(ctx context.Context, db schema.DB, rel string, buildSchemaVersion int, steps map[string]Provenance, bootstrap map[string]any) error {
	_, err := db.Exec(ctx, `INSERT INTO public.release(
 singleton,kind,rel,schema_version,dense_recipe,chunk_recipe,lexical_recipe,retrieval_recipe,
 snapshot_recipe,parse_recipe,relate_recipe,embed_recipe,
 snapshot_input_hash,parse_input_hash,relate_input_hash,chunk_input_hash,embed_input_hash,
 framework_count,version_count,control_count,built_at)
 VALUES(true,'frameworks',$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,0,0,0,$16)`,
		rel, buildSchemaVersion, steprecipe.Dense(), steps["chunk"].Recipe, lexical.Recipe1(), bootstrap,
		steps["snapshot"].Recipe, steps["parse"].Recipe, steps["relate"].Recipe, steps["embed"].Recipe,
		steps["snapshot"].InputHash, steps["parse"].InputHash, steps["relate"].InputHash, steps["chunk"].InputHash, steps["embed"].InputHash,
		time.Now().UTC())
	return err
}

func SealVersions(ctx context.Context, db schema.DB) error {
	_, err := db.Exec(ctx, `UPDATE public.release SET versions_sealed=true`)
	return err
}

func SetCounts(ctx context.Context, db schema.DB, frameworks, versions, controls int) error {
	_, err := db.Exec(ctx, `UPDATE public.release SET framework_count=$1,version_count=$2,control_count=$3`, frameworks, versions, controls)
	return err
}

func SetRetrieval(ctx context.Context, db schema.DB, recipe map[string]any) error {
	_, err := db.Exec(ctx, `UPDATE public.release SET retrieval_recipe=$1`, recipe)
	return err
}
