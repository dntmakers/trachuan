package serve

import (
	"context"
	"errors"
	"testing"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

const schemaTwoFactsSQL = `SELECT r.relname||' column '||a.attname||' '||pg_catalog.format_type(a.atttypid,a.atttypmod)
 ||CASE WHEN a.attcollation=t.typcollation THEN '' ELSE ' COLLATE '||a.attcollation::regcollation END||' '||a.attnotnull
 FROM pg_catalog.pg_attribute a JOIN pg_catalog.pg_class r ON r.oid=a.attrelid JOIN pg_catalog.pg_type t ON t.oid='text'::regtype
 WHERE r.relnamespace='public'::regnamespace AND r.relname IN ('source_file','mapping_evidence')
 AND a.attname='text_source' AND a.attnum>0 AND NOT a.attisdropped
 UNION ALL SELECT r.relname||' constraint '||c.conname||' '||pg_catalog.pg_get_constraintdef(c.oid)||' '||c.convalidated
 FROM pg_catalog.pg_constraint c JOIN pg_catalog.pg_class r ON r.oid=c.conrelid
 WHERE r.relnamespace='public'::regnamespace AND c.contype='c'
 AND c.conname IN ('source_file_text_source_check','mapping_evidence_text_source_check','release_schema_version_check')`

const schemaThreeFactsSQL = `
 UNION ALL SELECT r.relname||' column '||a.attname||' '||pg_catalog.format_type(a.atttypid,a.atttypmod)||' '||a.attnotnull
 FROM pg_catalog.pg_attribute a JOIN pg_catalog.pg_class r ON r.oid=a.attrelid
 WHERE r.relnamespace='public'::regnamespace AND r.relname='control_text' AND a.attname='body_blocks' AND a.attnum>0 AND NOT a.attisdropped
 UNION ALL SELECT r.relname||' constraint '||c.conname||' '||pg_catalog.pg_get_constraintdef(c.oid)||' '||c.convalidated
 FROM pg_catalog.pg_constraint c JOIN pg_catalog.pg_class r ON r.oid=c.conrelid
 WHERE r.relnamespace='public'::regnamespace AND c.contype='c' AND c.conname='control_text_body_blocks_check'`

func openingProjectionRules() map[string]statementRule {
	rules := []statementRule{
		{"release", `SELECT singleton,kind,rel,schema_version,versions_sealed,
 snapshot_recipe,parse_recipe,relate_recipe,chunk_recipe,embed_recipe,
 dense_recipe,lexical_recipe,retrieval_recipe FROM public.release r`},
		{"catalog", `SELECT atttypmod FROM pg_attribute WHERE attrelid=$1::regclass AND attname='embedding' AND NOT attisdropped`},
		{"catalog", schemaTwoFactsSQL},
		{"catalog", schemaTwoFactsSQL + schemaThreeFactsSQL},
		{"public", `SELECT v.id,v.framework_code,v.version,f.name,f.publisher,v.access,f.aliases,v.ordinal,
 coalesce('fw:'||s.framework_code||':'||s.version,''),coalesce('fw:'||a.framework_code||':'||a.version,''),
 CASE WHEN isfinite(v.released) THEN to_char(v.released,'YYYY-MM-DD') ELSE v.released::text END
 FROM framework_version v JOIN framework f ON f.code=v.framework_code
 LEFT JOIN framework_version s ON s.id=v.supersedes_id LEFT JOIN framework_version a ON a.id=v.amends_id
 ORDER BY v.framework_code COLLATE "C",v.released DESC,v.ordinal DESC`},
		{"public", `SELECT id,version_id,parent_id,ordinal,citation,citation_norm,kind,title,status,supersedes_id,amends_id FROM control`},
		{"public", `SELECT ends.code,ends.version,ends.citation,count(*) FILTER (WHERE ends.version_id IS NOT NULL),
 count(*) FILTER (WHERE ends.outgoing AND m.resolved),count(*) FILTER (WHERE ends.outgoing AND NOT m.resolved)
 FROM control_mapping m CROSS JOIN LATERAL (VALUES
 (m.from_code,m.from_version,m.from_citation,m.from_version_id,true),(m.to_code,m.to_version,m.to_citation,m.to_version_id,false))
 AS ends(code,version,citation,version_id,outgoing) WHERE ends.code IS NOT NULL GROUP BY ends.code,ends.version,ends.citation`},
		{"openIndex", `SELECT id,version_id,control_id,ordinal,token_count FROM body_chunk`},
		{"public", `SELECT id,version_id,control_id,0,token_count FROM public_chunk`},
		{"openIndex", `SELECT version_id,chunk_id,token,tf FROM body_posting ORDER BY version_id`},
		{"public", `SELECT p.version_id,p.chunk_id,p.token,p.tf,f.df FROM public_posting p
 JOIN (SELECT token,count(*) AS df FROM public_posting GROUP BY token) f USING (token)
 ORDER BY p.version_id`},
	}
	indexed := map[string]statementRule{}
	for _, rule := range rules {
		indexed[normalizeSQL(rule.sql)] = rule
	}
	return indexed
}

func TestProjectionGuard_SeparatesOpenAndRequest(t *testing.T) {
	classes := map[string]relationClass{
		"body_posting": textRelation, "public_posting": publicRelation,
		"body_chunk": textRelation, "public_chunk": publicRelation,
	}
	for _, sql := range []string{bodyPostingsSQL, publicPostingsSQL, bodyChunksSQL, publicChunksSQL} {
		read := queryRead{sql: sql, opening: true}
		require.NoError(t, checkProjection([]queryRead{read}, classes, nil))
		read.opening = false
		require.Error(t, checkProjection([]queryRead{read}, classes, []int64{1, 2, 3}))
	}
	for _, sql := range []string{
		`SELECT body FROM control_text`, `SELECT title_original FROM control_text`,
		`SELECT notes,tables FROM control_text`, `SELECT evidence FROM mapping_evidence`,
		`SELECT * FROM quality_gap`, readTextSQL, bodyDenseSQL,
		`SELECT id,version_id,control_id,ordinal,token_count,content FROM body_chunk`,
	} {
		require.Error(t, checkProjection([]queryRead{{sql: sql, opening: true}}, classes, []int64{1, 2, 3}))
	}
}

type statementRecorder struct{ sql string }

func (r *statementRecorder) Query(_ context.Context, sql string, _ ...any) (pgx.Rows, error) {
	r.sql = sql
	return nil, errors.New("recorded")
}

func TestOpeningProjectionRules_HoldTheFactsOfEachSchema(t *testing.T) {
	seen := map[string]bool{}
	for _, version := range schema.SupportedSchemaVersions() {
		recorder := &statementRecorder{}
		require.Error(t, schema.CheckSchema(t.Context(), recorder, version))
		statement := normalizeSQL(recorder.sql)
		require.Equal(t, "catalog", openingProjectionRules()[statement].kind, "schema %d", version)
		seen[statement] = true
	}
	require.Len(t, seen, 2)
}
