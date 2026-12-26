package testfixture

const UpdateRecipes = `UPDATE release SET snapshot_recipe=$1,parse_recipe=$2,relate_recipe=$3,chunk_recipe=$4,embed_recipe=$5,dense_recipe=$6,lexical_recipe=$7,retrieval_recipe=$8 WHERE singleton`

const SchemaThree = `ALTER TABLE control_text ADD COLUMN body_blocks jsonb CONSTRAINT control_text_body_blocks_check CHECK (jsonb_typeof(body_blocks) = 'array');
 ALTER TABLE release DROP CONSTRAINT release_schema_version_check;
 UPDATE release SET schema_version=3;
 ALTER TABLE release ADD CONSTRAINT release_schema_version_check CHECK (schema_version = 3)`
