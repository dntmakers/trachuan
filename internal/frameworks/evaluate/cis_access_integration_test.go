//go:build integration

package evaluate

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/serve"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func cisAccessFixture(t *testing.T) (*pgx.Conn, EvaluationRequest) {
	t.Helper()
	ctx := context.Background()
	conn, req := cisCitationFixtureWithSetup(t, func(conn *pgx.Conn, req *EvaluationRequest) {
		bindings := make([]steprecipe.Binding, 0, 3)
		for _, id := range []string{"cisbenchawsfoundations-v7-1-0-pdf", "cisbenchgcpfoundation-v5-0-1-pdf", "nist-oscal-800-53"} {
			entry, ok := parse.Default().Requirements(id)
			require.True(t, ok)
			bindings = append(bindings, steprecipe.BindingFor(id, entry))
		}
		recipe := steprecipe.NewParseRecipe(bindings, strings.Repeat("a", 64))
		rawStep, marshalErr := json.Marshal(recipe)
		require.NoError(t, marshalErr)
		req.StepRecipes["parse"] = rawStep
		req.RecipeHashes["parse"] = build.RecipeSHA256(recipe)
		_, err := conn.Exec(ctx, `INSERT INTO framework(id,code,name,publisher,aliases) VALUES(6,'cisbenchawsfoundations','Invented Other Benchmark','Invented',ARRAY['Invented Other Benchmark'])`)
		require.NoError(t, err)
		_, err = conn.Exec(ctx, `INSERT INTO framework_version(id,framework_code,version,language,access,licence_kind,released,ordinal) VALUES(6,'cisbenchawsfoundations','v7.1.0','en','licensed','invented','2099-01-01',1)`) //nolint:misspell // Database column name.
		require.NoError(t, err)
		_, err = conn.Exec(ctx, `INSERT INTO source_file(id,version_id,name,role,sha256,size,licence_kind,text_source,text_complete) SELECT 6,6,name,role,sha256,size,licence_kind,text_source,text_complete FROM source_file WHERE id=5`) //nolint:misspell // Database column name.
		require.NoError(t, err)
		_, err = conn.Exec(ctx, `
 INSERT INTO control(id,version_id,ordinal,citation,citation_norm,kind,title,status) VALUES(6,6,1,'1.1','1.1','recommendation','Invented other title','active');
 INSERT INTO control_text(control_id,title_original,body,notes,tables) VALUES(6,'Invented other original','Invented other body','{}','{}');
 INSERT INTO body_chunk(id,version_id,control_id,ordinal,content,input_sha256,token_count,embedding) SELECT 6,6,6,ordinal,content,input_sha256,token_count,embedding FROM body_chunk WHERE id=5;
 INSERT INTO public_chunk(id,version_id,control_id,content,input_sha256,token_count,embedding) SELECT 6,6,6,content,input_sha256,token_count,embedding FROM public_chunk WHERE id=5;
 INSERT INTO body_posting(version_id,chunk_id,token,tf) VALUES(6,6,'needle',1);
 INSERT INTO public_posting(version_id,chunk_id,token,tf) VALUES(6,6,'public',1)`)
		require.NoError(t, err)
		_, err = conn.Exec(ctx, `UPDATE release SET framework_count=5,version_count=6,control_count=6,parse_recipe=$1 WHERE singleton`, recipe)
		require.NoError(t, err)
		req.Controls = append(req.Controls, Control{Code: "cisbenchawsfoundations", Version: "v7.1.0", Citation: "1.1"})
	})
	_, err := conn.Exec(ctx, `
 INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved)
 VALUES(10,'cross_version','cisbenchgcpfoundation','v5.0.1','1.1','cisbenchawsfoundations','v7.1.0','1.1','related','invented',5,6,true);
 INSERT INTO mapping_evidence(mapping_id,kind,evidence,licensed_version_ids) VALUES(10,'cross_version','Invented shared evidence',ARRAY[5,6]::bigint[])`)
	require.NoError(t, err)
	return conn, req
}

func TestCISBenchmark_FilteredCitationAccess(t *testing.T) {
	ctx := context.Background()
	conn, _ := cisAccessFixture(t)
	engine, closeEngine, err := fixtureOpener(ctx, conn, []byte(strings.Repeat("k", 32)))
	require.NoError(t, err)
	defer closeEngine()
	awsCaller := serve.Caller{Readable: func(code, access string) bool { return access == "free" || code == "cisbenchawsfoundations" }}
	for _, tc := range []struct {
		caller                   serve.Caller
		gcpReadable, awsReadable bool
	}{
		{freeCaller(), false, false},
		{awsCaller, false, true},
		{fullCaller(), true, true},
	} {
		caller := tc.caller
		for _, lookup := range []struct {
			query, handle string
			readable      bool
		}{
			{"Invented Benchmark 1 . 1", "fw:cisbenchgcpfoundation:v5.0.1#1.1", tc.gcpReadable},
			{"Invented Other Benchmark 1 . 1", "fw:cisbenchawsfoundations:v7.1.0#1.1", tc.awsReadable},
		} {
			response, searchErr := engine.Search(ctx, serve.Request{Query: lookup.query}, caller)
			require.NoError(t, searchErr)
			require.Len(t, response.Hits, 1)
			hit := response.Hits[0]
			require.Equal(t, lookup.handle, hit.Handle)
			require.NotNil(t, hit.Lookup)
			require.True(t, *hit.Lookup)
			require.Nil(t, hit.Score)
			require.Equal(t, !lookup.readable, hit.TextWithheld)
			if !lookup.readable {
				require.Empty(t, hit.TitleOriginal)
				require.Empty(t, hit.Snippet)
			}
		}
		mapping, mappingErr := engine.Mappings(ctx, serve.MappingsRequest{Handle: "fw:cisbenchgcpfoundation:v5.0.1#1.1"}, caller)
		require.NoError(t, mappingErr)
		require.Len(t, mapping.Edges, 1)
		require.Equal(t, "fw:cisbenchawsfoundations:v7.1.0#1.1", mapping.Edges[0].To.Handle)
		require.True(t, mapping.Edges[0].Resolved)
		if tc.gcpReadable && tc.awsReadable {
			require.Equal(t, "Invented shared evidence", mapping.Edges[0].Evidence)
		} else {
			require.Empty(t, mapping.Edges[0].Evidence)
		}
		request := serve.Request{Query: "Invented Benchmark 1 . 1", Filters: map[string][]string{"versions": {"fw:cisbenchawsfoundations:v7.1.0"}}}
		response, searchErr := engine.Search(ctx, request, caller)
		require.NoError(t, searchErr)
		for _, hit := range response.Hits {
			require.NotEqual(t, "fw:cisbenchgcpfoundation:v5.0.1#1.1", hit.Handle)
			require.Nil(t, hit.Lookup)
		}
		request.Filters["versions"] = []string{"fw:cisbenchgcpfoundation:v4.0.0"}
		_, searchErr = engine.Search(ctx, request, caller)
		require.ErrorIs(t, searchErr, serve.ErrInvalidRequest)
	}
	for _, callers := range [][2]serve.Caller{{freeCaller(), awsCaller}, {awsCaller, freeCaller()}} {
		request := serve.Request{Query: "needle", Limit: 1}
		first, searchErr := engine.Search(ctx, request, callers[0])
		require.NoError(t, searchErr)
		require.NotEmpty(t, first.NextCursor)
		request.Cursor = first.NextCursor
		_, searchErr = engine.Search(ctx, request, callers[1])
		require.ErrorIs(t, searchErr, serve.ErrCursorExpired)
	}
}
