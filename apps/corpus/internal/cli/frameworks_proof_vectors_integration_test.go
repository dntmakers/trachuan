//go:build integration && frameworksproof

package cli

import (
	"context"
	"encoding/json"
	"testing"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/proof"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"github.com/stretchr/testify/require"
)

type proofQueryFixture struct{ calls int }

func (*proofQueryFixture) Recipe(context.Context) (embedding.Recipe, error) {
	return embedding.QueryRecipe1(), nil
}
func (q *proofQueryFixture) Embed(context.Context, string) (embedding.Vector, error) {
	q.calls++
	r := embedding.QueryRecipe1()
	v := make([]float32, r.Dimensions)
	v[0] = 1
	return embedding.Vector{Values: v, TokenCount: 1, RecipeHash: r.Hash()}, nil
}

func TestFrameworkProofOpeners_ShareQueryCache(t *testing.T) {
	ctx := t.Context()
	conn, _, _, _ := frameworksRecipeDatabase(t)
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
	require.Equal(t, a, b)
	require.Equal(t, lookupA, lookupB)
	require.Equal(t, 1, src.calls)
}
