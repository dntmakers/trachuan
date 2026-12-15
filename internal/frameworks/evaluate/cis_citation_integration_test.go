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

func cisCitationFixture(t *testing.T) (*pgx.Conn, EvaluationRequest) {
	t.Helper()
	return cisCitationFixtureWithSetup(t, nil)
}

func cisCitationFixtureWithSetup(t *testing.T, setup func(*pgx.Conn, *EvaluationRequest)) (*pgx.Conn, EvaluationRequest) {
	t.Helper()
	ctx := context.Background()
	const id = "cisbenchgcpfoundation-v5-0-1-pdf"
	entry, ok := parse.Default().Requirements(id)
	require.True(t, ok)
	catalog, ok := parse.Default().Requirements("nist-oscal-800-53")
	require.True(t, ok)
	recipe := steprecipe.NewParseRecipe([]steprecipe.Binding{steprecipe.BindingFor(id, entry), steprecipe.BindingFor("nist-oscal-800-53", catalog)}, strings.Repeat("a", 64))
	conn, req := evaluationFixtureWithSetup(t, func(conn *pgx.Conn, req *EvaluationRequest) {
		rawStep, marshalErr := json.Marshal(recipe)
		require.NoError(t, marshalErr)
		req.StepRecipes["parse"] = rawStep
		req.RecipeHashes["parse"] = build.RecipeSHA256(recipe)
		_, err := conn.Exec(ctx, `INSERT INTO framework(id,code,name,publisher,aliases) VALUES(5,'cisbenchgcpfoundation','Invented Benchmark','Invented',ARRAY['Invented Benchmark'])`)
		require.NoError(t, err)
		_, err = conn.Exec(ctx, `INSERT INTO framework_version(id,framework_code,version,language,access,licence_kind,released,ordinal) VALUES(5,'cisbenchgcpfoundation','v5.0.1','en','licensed','invented','2099-01-01',1)`) //nolint:misspell // Database column name.
		require.NoError(t, err)
		_, err = conn.Exec(ctx, `
 INSERT INTO control(id,version_id,ordinal,citation,citation_norm,kind,title,status) VALUES(5,5,1,'1.1','1.1','recommendation','Invented title','active');
 INSERT INTO control_text(control_id,title_original,body,notes,tables) VALUES(5,'Invented title','Invented body','{}','{}');`)
		require.NoError(t, err)
		_, err = conn.Exec(ctx, `INSERT INTO source_file(id,version_id,name,role,sha256,size,licence_kind,text_source,text_complete) SELECT 5,5,name,role,sha256,size,licence_kind,text_source,text_complete FROM source_file WHERE id=1`) //nolint:misspell // Database column name.
		require.NoError(t, err)
		_, err = conn.Exec(ctx, `
 INSERT INTO body_chunk(id,version_id,control_id,ordinal,content,input_sha256,token_count,embedding) SELECT 5,5,5,ordinal,content,input_sha256,token_count,embedding FROM body_chunk WHERE id=1;
 INSERT INTO public_chunk(id,version_id,control_id,content,input_sha256,token_count,embedding) SELECT 5,5,5,content,input_sha256,token_count,embedding FROM public_chunk WHERE id=1;
 INSERT INTO body_posting(version_id,chunk_id,token,tf) VALUES(5,5,'needle',1);
 INSERT INTO public_posting(version_id,chunk_id,token,tf) VALUES(5,5,'public',1);`)
		require.NoError(t, err)
		_, err = conn.Exec(ctx, `UPDATE release SET framework_count=4,version_count=5,control_count=5,parse_recipe=$1 WHERE singleton`, recipe)
		require.NoError(t, err)
		req.Controls = append(req.Controls, Control{Code: entry.EditionCode, Version: entry.EditionVersion, Citation: "1.1"})
		if setup != nil {
			setup(conn, req)
		}
	})
	req.Cases = []GoldenCase{{ID: "cis", Question: "Invented Benchmark 1 . 1", Code: entry.EditionCode, Version: entry.EditionVersion, Target: "fw:cisbenchgcpfoundation:v5.0.1#1.1", Access: "licensed", Adjudication: "unverified"}}
	return conn, req
}

func TestCISBenchmark_RestoredRejectsMalformedControls(t *testing.T) {
	for _, tc := range []struct{ citation, norm string }{{"01.1", "01.1"}, {"1 . 1", "1.1"}, {"1.1", "1 . 1"}} {
		t.Run(tc.citation+"/"+tc.norm, func(t *testing.T) {
			ctx := context.Background()
			conn, _ := cisCitationFixture(t)
			if tc.citation == "1.1" {
				_, err := conn.Exec(ctx, `ALTER TABLE control DROP CONSTRAINT control_citation_norm_check`)
				require.NoError(t, err)
			}
			_, err := conn.Exec(ctx, `UPDATE control SET citation=$1,citation_norm=$2 WHERE id=5`, tc.citation, tc.norm)
			require.NoError(t, err)
			_, closeEngine, err := fixtureOpener(ctx, conn, []byte(strings.Repeat("k", 32)))
			if closeEngine != nil {
				closeEngine()
			}
			require.Error(t, err)
		})
	}
}

func TestCISBenchmark_CitationRestored(t *testing.T) {
	ctx := context.Background()
	conn, req := cisCitationFixture(t)
	restore := func(ctx context.Context, _ build.DatabaseRequest, _ string, temporary bool, use func(context.Context, *pgx.Conn) error) error {
		if temporary {
			copyConn, _ := cisCitationFixture(t)
			return use(ctx, copyConn)
		}
		return use(ctx, conn)
	}
	req.InspectRestored = func(ctx context.Context, conn *pgx.Conn) error {
		engine, closeEngine, err := fixtureOpener(ctx, conn, []byte(strings.Repeat("k", 32)))
		if err != nil {
			return err
		}
		defer closeEngine()
		read, readErr := engine.Read(ctx, serve.ReadRequest{Items: []serve.ReadItem{{Handle: "fw:cisbenchgcpfoundation:v5.0.1#1.1"}, {Handle: "fw:cisbenchgcpfoundation:v5.0.1#1%20.%201"}}}, fullCaller())
		require.NoError(t, readErr)
		require.Len(t, read.Items, 2)
		require.Empty(t, read.Items[0].Error)
		require.Equal(t, "invalid_handle", read.Items[1].Error)
		for _, caller := range []serve.Caller{freeCaller(), fullCaller()} {
			for _, mode := range []string{"open", "filtered"} {
				response, searchErr := engine.Search(ctx, caseRequest(req.Cases[0], mode), caller)
				require.NoError(t, searchErr)
				require.Len(t, response.Hits, 1)
				require.Equal(t, "fw:cisbenchgcpfoundation:v5.0.1#1.1", response.Hits[0].Handle)
				require.NotNil(t, response.Hits[0].Lookup)
				require.True(t, *response.Hits[0].Lookup)
				require.Nil(t, response.Hits[0].Score)
			}
		}
		return nil
	}
	result, err := Restored(ctx, req, restore, fixtureOpener)
	require.NoError(t, err)
	require.True(t, result.Restored)
	require.Len(t, result.Cases, 1)
	for _, caller := range []string{"free-only", "full"} {
		for _, mode := range []string{"open", "filtered"} {
			require.Equal(t, 1, result.Cases[0].Results[caller][mode].Rank)
		}
	}
}
