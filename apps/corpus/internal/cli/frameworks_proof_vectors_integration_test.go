//go:build integration && frameworksproof

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"danny.vn/trachuan/internal/builderurl"
	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/proof"
	"danny.vn/trachuan/internal/frameworks/serve"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/frameworks/testfixture"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

type proofQueryFixture struct {
	calls   int
	failure error
}

func (*proofQueryFixture) Recipe(context.Context) (embedding.Recipe, error) {
	return embedding.QueryRecipe1(), nil
}
func (q *proofQueryFixture) Embed(context.Context, string) (embedding.Vector, error) {
	q.calls++
	if q.failure != nil {
		return embedding.Vector{}, q.failure
	}
	r := embedding.QueryRecipe1()
	v := make([]float32, r.Dimensions)
	v[0] = 1
	return embedding.Vector{Values: v, TokenCount: 1, RecipeHash: r.Hash()}, nil
}

func TestFrameworkCalibration_OrdinaryEvidence(t *testing.T) {
	ctx := t.Context()
	conn, _, _, _ := frameworksRecipeDatabase(t)
	require.NoError(t, schema.ApplyIndexes(ctx, conn))
	r := embedding.QueryRecipe1()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/v1/recipe" {
			_ = json.NewEncoder(w).Encode(embedding.Report{ProtocolVersion: 1, RecipeHash: r.Hash(), Recipe: r})
			return
		}
		calls.Add(1)
		values := make([]float32, r.Dimensions)
		values[0] = 1
		_ = json.NewEncoder(w).Encode(map[string]any{"recipe_hash": r.Hash(), "dimensions": r.Dimensions, "data": []any{map[string]any{"index": 0, "token_count": 1, "embedding": values}}})
	}))
	defer server.Close()
	ordinary, closeOrdinary, err := openFrameworkCalibration(ctx, conn, parse.Default(), server.URL)
	require.NoError(t, err)
	defer closeOrdinary()
	config, err := builderurl.PoolConfigFromConn(conn.Config())
	require.NoError(t, err)
	config.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(ctx, config)
	require.NoError(t, err)
	defer pool.Close()
	query, err := newFrameworkQueryEmbedderWithURL(server.URL)
	require.NoError(t, err)
	reference, err := serve.Open(ctx, pool, query, serve.Options{CursorKey: make([]byte, 32), ParserTable: parse.Default(), Pair: serve.PinWriter(testfixture.EmbeddedRegistry())})
	require.NoError(t, err)
	cases := []build.GoldenCase{
		{ID: "positive", Question: "invented query", Adjudication: "accepted", Access: "free"},
		{ID: "negative", Question: "invented query", Adjudication: "accepted", Negative: true},
	}
	measure := func(engine build.CalibrationEngine) []byte {
		record, err := build.CalibrateCases(ctx, engine, cases, "invented")
		require.NoError(t, err)
		data, err := json.Marshal(record)
		require.NoError(t, err)
		return data
	}
	a := measure(ordinary)
	require.EqualValues(t, 2, calls.Load())
	b := measure(reference)
	require.EqualValues(t, 4, calls.Load())
	require.Equal(t, b, a)
}

func TestFrameworkProofOpeners_PreserveFailure(t *testing.T) {
	ctx := t.Context()
	conn, _, _, _ := frameworksRecipeDatabase(t)
	require.NoError(t, schema.ApplyIndexes(ctx, conn))
	failure := errors.New("source failed")
	src := &proofQueryFixture{failure: failure}
	dense, err := json.Marshal(steprecipe.Dense())
	require.NoError(t, err)
	cache, err := proof.NewPinnedQueryCache(ctx, dense, src)
	require.NoError(t, err)
	evaluation, closeEval, err := openFrameworkEvaluation(ctx, conn, make([]byte, 32), cache, parse.Default())
	require.NoError(t, err)
	defer closeEval()
	calibration, closeCalibration, err := openFrameworkCalibrationWithQuery(ctx, conn, parse.Default(), cache)
	require.NoError(t, err)
	defer closeCalibration()
	for _, tc := range []struct {
		query  string
		search func(context.Context, string) (*float64, bool, error)
	}{{"evaluation query", evaluation.CalibrationSearch}, {"calibration query", calibration.CalibrationSearch}} {
		for range 2 {
			_, _, err := tc.search(ctx, tc.query)
			require.ErrorIs(t, err, proof.ErrProofRuntime)
			require.ErrorIs(t, err, failure)
		}
	}
	require.Equal(t, 2, src.calls)
}

func TestFrameworkProofOpeners_ShareQueryCache(t *testing.T) {
	ctx := t.Context()
	conn, _, _, _ := frameworksRecipeDatabase(t)
	//nolint:misspell // Match the database column name.
	_, err := conn.Exec(ctx, `
INSERT INTO framework(id,code,name,publisher,aliases) VALUES(1,'fw-beta','Invented','Invented','{}');
ALTER TABLE framework_version DISABLE TRIGGER framework_version_insert;
INSERT INTO framework_version(id,framework_code,version,language,access,licence_kind,released,ordinal)
 VALUES(1,'fw-beta','1','en','free','public-domain','2099-01-01',1);
ALTER TABLE framework_version ENABLE TRIGGER framework_version_insert;
INSERT INTO control(id,version_id,ordinal,citation,citation_norm,kind,title,status)
 VALUES(1,1,1,'B.1','B.1','control','Invented title','active');
INSERT INTO control_text(control_id,title_original,body,notes,tables) VALUES(1,'Invented title','Invented text','{}','{}');
INSERT INTO public_chunk(id,version_id,control_id,content,input_sha256,token_count,embedding)
 VALUES(1,1,1,'Invented text',repeat('a',64),2,(ARRAY[1::real] || array_fill(0::real,ARRAY[1023]))::vector);
INSERT INTO body_chunk(id,version_id,control_id,ordinal,content,input_sha256,token_count,embedding)
 VALUES(1,1,1,0,'Invented text',repeat('a',64),2,(ARRAY[1::real] || array_fill(0::real,ARRAY[1023]))::vector);
INSERT INTO public_posting(version_id,chunk_id,token,tf) VALUES(1,1,'invented',1),(1,1,'text',1);
INSERT INTO body_posting(version_id,chunk_id,token,tf) VALUES(1,1,'invented',1),(1,1,'text',1)`)
	require.NoError(t, err)
	require.NoError(t, schema.ApplyIndexes(ctx, conn))
	src := &proofQueryFixture{}
	dense, err := json.Marshal(steprecipe.Dense())
	require.NoError(t, err)
	cache, err := proof.NewPinnedQueryCache(ctx, dense, src)
	require.NoError(t, err)
	evaluation, closeEval, err := openFrameworkEvaluation(ctx, conn, make([]byte, 32), cache, parse.Default())
	require.NoError(t, err)
	defer closeEval()
	calibration, closeCalibration, err := openFrameworkCalibrationWithQuery(ctx, conn, parse.Default(), cache)
	require.NoError(t, err)
	defer closeCalibration()
	a, lookupA, err := evaluation.CalibrationSearch(ctx, "invented query")
	require.NoError(t, err)
	b, lookupB, err := calibration.CalibrationSearch(ctx, "invented query")
	require.NoError(t, err)
	require.NotNil(t, a)
	require.False(t, lookupA)
	require.InDelta(t, 1, *a, 0.00001)
	require.Equal(t, a, b)
	require.Equal(t, lookupA, lookupB)
	require.Equal(t, 1, src.calls)
}
