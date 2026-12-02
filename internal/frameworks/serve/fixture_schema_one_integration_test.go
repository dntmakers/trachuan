//go:build integration

package serve

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/testfixture"
	"danny.vn/trachuan/internal/retrieval"
	"danny.vn/trachuan/internal/retrieval/lexical"
	"danny.vn/trachuan/internal/testpg"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

func buildSchemaOneFixture(t *testing.T, extended bool) (*Engine, *queryTrace) {
	t.Helper()
	ctx := context.Background()
	raw := testpg.NewDatabase(t, "vector")
	conn, err := pgx.Connect(ctx, raw)
	require.NoError(t, err)
	require.NoError(t, schema.ApplyVersion(ctx, conn, 1, 1024))
	marshal := func(v any) []byte {
		data, marshalErr := json.Marshal(v)
		require.NoError(t, marshalErr)
		return data
	}
	query, document := embedding.QueryRecipe1(), embedding.DocumentRecipe1()
	dense := retrieval.DenseRecipe{Version: 1, Model: query.Model, Dimensions: query.Dimensions, Query: query, QueryHash: query.Hash(), Document: document, DocumentHash: document.Hash()}
	recipe := map[string]any{
		"version": 2, "status": "placeholder", "dense_depth": 10, "lexical_depth": 10, "rrf": retrieval.Recipe3().RRF,
		"abstention": map[string]any{"statistic": "first-hit-best-permitted-cosine", "threshold": 0.1, "status": "bootstrap-from-law"},
		"source":     map[string]any{"release": "invented", "recipe_version": 3, "calibration_sha256": strings.Repeat("a", 64)},
	}
	snapshotRecipe, parseRecipe := testfixture.Recipes()
	_, err = conn.Exec(ctx, `INSERT INTO release(singleton,kind,rel,schema_version,dense_recipe,chunk_recipe,lexical_recipe,retrieval_recipe,
 snapshot_recipe,parse_recipe,relate_recipe,embed_recipe,snapshot_input_hash,parse_input_hash,relate_input_hash,chunk_input_hash,embed_input_hash,
 framework_count,version_count,control_count,built_at)
 VALUES(true,'frameworks','20990101',1,$1,'{"name":"chunk","version":1,"parameters":{"schema":"chunks/1","limit":512,"prefix_format_version":1}}',$2,$3,
 $4,$5,'{"name":"relate","version":4,"parameters":{}}','{"name":"embed","version":1,"parameters":{}}',
 repeat('a',64),repeat('a',64),repeat('a',64),repeat('a',64),repeat('a',64),3,4,4,now())`,
		marshal(dense), marshal(lexical.Recipe1()), marshal(recipe), marshal(snapshotRecipe), marshal(parseRecipe))
	require.NoError(t, err)
	_, err = conn.Exec(ctx, `INSERT INTO framework(id,code,name,publisher,aliases) VALUES
 (1,'fw-alpha','Invented fw-alpha','Invented','{"fw-alpha standard"}'),
 (2,'fw-beta','Invented fw-beta','Invented','{"fw-beta standard"}'),
 (3,'fw-gamma','Invented fw-gamma','Invented','{"fw-gamma standard"}')`)
	require.NoError(t, err)
	versions := []struct {
		id                    int
		code, version, access string
	}{
		{1, "fw-alpha", "1", "licensed"},
		{2, "fw-alpha", "2", "licensed"},
		{3, "fw-beta", "1", "free"},
		{4, "fw-gamma", "1", "licensed"},
	}
	for _, v := range versions {
		//nolint:misspell // Database column name.
		_, err = conn.Exec(ctx, `INSERT INTO framework_version(id,framework_code,version,language,access,licence_kind,licence_url,released,ordinal)
 VALUES($1,$2,$3,'en',$4,'public-domain','https://example.invalid/license',$5::date,$6)`,
			v.id, v.code, v.version, v.access, fmt.Sprintf("2099-01-%02d", v.id), v.id)
		require.NoError(t, err)
		_, err = conn.Exec(ctx, `INSERT INTO control(id,version_id,ordinal,citation,citation_norm,kind,title,status)
 VALUES($1,$1,1,'A-1','A-1','control','Invented quartz safeguard','active')`, v.id)
		require.NoError(t, err)
		_, err = conn.Exec(ctx, `INSERT INTO control_text(control_id,title_original,body,notes,tables)
 VALUES($1,'Invented quartz publisher title','Invented quartz assurance.','{}','{}')`, v.id)
		require.NoError(t, err)
		_, err = conn.Exec(ctx, `INSERT INTO body_chunk(id,version_id,control_id,ordinal,content,input_sha256,token_count,embedding)
 VALUES($1,$1,$1,0,'Invented quartz assurance.',repeat('a',64),3,(ARRAY[1::real]||array_fill(0::real,ARRAY[1023]))::vector)`, v.id)
		require.NoError(t, err)
		_, err = conn.Exec(ctx, `INSERT INTO public_chunk(id,version_id,control_id,content,input_sha256,token_count,embedding)
 VALUES($1,$1,$1,'A-1 Invented quartz safeguard',repeat('b',64),4,(ARRAY[1::real]||array_fill(0::real,ARRAY[1023]))::vector)`, v.id)
		require.NoError(t, err)
		_, err = conn.Exec(ctx, `INSERT INTO body_posting(version_id,chunk_id,token,tf) VALUES($1,$1,'invented',1),($1,$1,'quartz',1),($1,$1,'assurance',1)`, v.id)
		require.NoError(t, err)
		_, err = conn.Exec(ctx, `INSERT INTO public_posting(version_id,chunk_id,token,tf) VALUES($1,$1,'a',1),($1,$1,'invented',1),($1,$1,'quartz',1),($1,$1,'safeguard',1)`, v.id)
		require.NoError(t, err)
		//nolint:misspell // Database column name.
		_, err = conn.Exec(ctx, `INSERT INTO source_file(id,version_id,name,role,sha256,size,licence_kind,text_source,text_complete)
 VALUES($1,$1,$2,'catalog',repeat('a',64),16,'public-domain','structured',true)`, v.id, v.code+"-"+v.version+".json")
		require.NoError(t, err)
	}
	_, err = conn.Exec(ctx, `UPDATE release SET versions_sealed=true`)
	require.NoError(t, err)
	if extended {
		for i := 1; i <= 5; i++ {
			_, err = conn.Exec(ctx, `INSERT INTO control_mapping(id,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved)
 VALUES($1,'fw-alpha','2','A-1','fw-beta','1','A-1','related',$2,2,3,true)`, i, fmt.Sprintf("invented-%03d", i))
			require.NoError(t, err)
		}
		_, err = conn.Exec(ctx, `INSERT INTO mapping_evidence(mapping_id,evidence,licensed_version_ids) VALUES(1,'Invented quartz evidence.',ARRAY[2]::bigint[])`)
		require.NoError(t, err)
	}
	classes := readRelationClasses(t, conn)
	require.NoError(t, conn.Close(ctx))
	config, err := pgxpool.ParseConfig(raw)
	require.NoError(t, err)
	trace := &queryTrace{classes: classes}
	config.ConnConfig.Tracer = trace
	pool, err := pgxpool.NewWithConfig(ctx, config)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	engine, err := Open(context.WithValue(ctx, openingTraceKey{}, true), pool, syntheticQuery{}, Options{CursorKey: []byte(strings.Repeat("s", 32))})
	require.NoError(t, err)
	trace.assertProjection(t, nil)
	trace.reset()
	return engine, trace
}
