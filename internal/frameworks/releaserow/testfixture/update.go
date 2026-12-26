package testfixture

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
)

type Database interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

const UpdateRecipes = `UPDATE release SET snapshot_recipe=$1,parse_recipe=$2,relate_recipe=$3,chunk_recipe=$4,embed_recipe=$5,dense_recipe=$6,lexical_recipe=$7,retrieval_recipe=$8 WHERE singleton`

const SchemaThree = `ALTER TABLE IF EXISTS control_text ADD COLUMN body_blocks jsonb CONSTRAINT control_text_body_blocks_check CHECK (jsonb_typeof(body_blocks) = 'array');
 ALTER TABLE release DROP CONSTRAINT release_schema_version_check;
 UPDATE release SET schema_version=3;
 ALTER TABLE release ADD CONSTRAINT release_schema_version_check CHECK (schema_version = 3)`

const schemaTwo = `ALTER TABLE IF EXISTS control_text DROP COLUMN IF EXISTS body_blocks;
 ALTER TABLE release DROP CONSTRAINT IF EXISTS release_schema_version_check;
 UPDATE release SET schema_version=2;
 ALTER TABLE release ADD CONSTRAINT release_schema_version_check CHECK (schema_version = 2)`

func UseSchema(ctx context.Context, db Database, version int) error {
	if _, err := db.Exec(ctx, schemaTwo); err != nil {
		return err
	}
	switch version {
	case 2:
		return nil
	case 3:
		_, err := db.Exec(ctx, SchemaThree)
		return err
	default:
		return fmt.Errorf("no fixture for schema %d", version)
	}
}
