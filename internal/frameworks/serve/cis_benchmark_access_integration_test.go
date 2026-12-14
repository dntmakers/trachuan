//go:build integration

package serve

import (
	"context"
	"strings"
	"testing"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/frameworks/testfixture"
	"danny.vn/trachuan/internal/retrieval"
	"danny.vn/trachuan/internal/retrieval/lexical"
	"danny.vn/trachuan/internal/testpg"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

func TestCISBenchmark_RestoredEditionAccess(t *testing.T) {
	for _, id := range []string{"cisbenchgcpfoundation-v5-0-1-pdf", "cisbenchawsfoundations-v7-1-0-pdf"} {
		for _, tc := range []struct {
			name, access                        string
			ordinal                             int
			missingBinding, extraBinding, valid bool
		}{
			{"licensed", "licensed", 1, false, false, true},
			{"free", "free", 1, false, false, false},
			{"wrong ordinal", "licensed", 2, false, false, false},
			{"missing binding", "licensed", 1, true, false, false},
			{"extra binding", "licensed", 1, false, true, false},
		} {
			t.Run(id+"/"+tc.name, func(t *testing.T) {
				ctx := context.Background()
				pool, err := pgxpool.New(ctx, testpg.NewDatabase(t, "vector"))
				require.NoError(t, err)
				t.Cleanup(pool.Close)
				require.NoError(t, schema.Apply(ctx, pool, 1024))
				entry, ok := parse.Default().Requirements(id)
				require.True(t, ok)
				snapshot, otherRecipe := testfixture.Recipes(parse.Default())
				parseRecipe := steprecipe.NewParseRecipe([]steprecipe.Binding{steprecipe.BindingFor(id, entry)}, strings.Repeat("a", 64))
				if tc.missingBinding {
					parseRecipe = otherRecipe
				}
				code, version := entry.EditionCode, entry.EditionVersion
				if tc.extraBinding {
					code, version = "invented", "v1"
				}
				doc, query := embedding.DocumentRecipe1(), embedding.QueryRecipe1()
				dense := retrieval.DenseRecipe{Version: 1, Model: doc.Model, Dimensions: doc.Dimensions, Document: doc, DocumentHash: doc.Hash(), Query: query, QueryHash: query.Hash()}
				chunk := map[string]any{"name": "chunk", "version": 1, "parameters": map[string]any{"schema": "chunks/1", "limit": 512, "prefix_format_version": 1}}
				relate := map[string]any{"name": "relate", "version": 4, "parameters": map[string]any{}}
				embed := map[string]any{"name": "embed", "version": 1, "parameters": map[string]any{}}
				hash := strings.Repeat("a", 64)
				ranking := rankRecipe()
				ranking.Source.Release, ranking.Source.CalibrationSHA256 = "vn/20990101", hash
				_, err = pool.Exec(ctx, `INSERT INTO release(singleton,kind,rel,schema_version,dense_recipe,chunk_recipe,lexical_recipe,retrieval_recipe,snapshot_recipe,parse_recipe,relate_recipe,embed_recipe,snapshot_input_hash,parse_input_hash,relate_input_hash,chunk_input_hash,embed_input_hash,framework_count,version_count,control_count,built_at) VALUES(true,'frameworks','20990101',$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$10,$10,$10,$10,1,1,0,now())`, schema.SchemaVersion, dense, chunk, lexical.Recipe1(), ranking, snapshot, parseRecipe, relate, embed, hash)
				require.NoError(t, err)
				_, err = pool.Exec(ctx, `INSERT INTO framework(id,code,name,publisher,aliases) VALUES(1,$1,'Invented','Invented','{}')`, code)
				require.NoError(t, err)
				_, err = pool.Exec(ctx, `INSERT INTO framework_version(id,framework_code,version,language,access,licence_kind,released,ordinal) VALUES(1,$1,$2,'en',$3,'invented','2099-01-01',$4)`, code, version, tc.access, tc.ordinal) //nolint:misspell // Database column name.
				require.NoError(t, err)
				_, err = pool.Exec(ctx, `UPDATE release SET versions_sealed=true`)
				require.NoError(t, err)
				_, err = Open(ctx, pool, syntheticQuery{}, Options{ParserTable: parse.Default(), CursorKey: []byte(strings.Repeat("k", 32))})
				if tc.valid {
					require.NoError(t, err)
				} else {
					require.ErrorIs(t, err, ErrUnavailable)
				}
			})
		}
	}
}
