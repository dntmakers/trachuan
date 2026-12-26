//go:build integration

package cli

import (
	"context"
	"encoding/json"
	"testing"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/serve"
	"danny.vn/trachuan/internal/frameworks/testfixture"
	"github.com/stretchr/testify/require"
)

type pairedFrameworkQuery struct{ recipe embedding.Recipe }

func (q pairedFrameworkQuery) Recipe(context.Context) (embedding.Recipe, error) {
	return q.recipe, nil
}

func (q pairedFrameworkQuery) Embed(context.Context, string) (embedding.Vector, error) {
	return embedding.Vector{Values: make([]float32, q.recipe.Dimensions), TokenCount: 1, RecipeHash: q.recipe.Hash()}, nil
}

func TestFrameworkEngines_OpenOnlyTheWriterPair(t *testing.T) {
	conn, _, _, _ := frameworksRecipeDatabase(t)
	require.NoError(t, schema.ApplyIndexes(t.Context(), conn))
	reference, candidate := testfixture.ListedPairs(t)
	for name, pair := range map[string]embedding.Pair{"writer": reference, "listed candidate": candidate} {
		t.Run(name, func(t *testing.T) {
			dense, err := json.Marshal(testfixture.DenseFor(pair.Document, pair.Query))
			require.NoError(t, err)
			embed, err := json.Marshal(testfixture.EmbedStepFor(pair.Document))
			require.NoError(t, err)
			_, err = conn.Exec(t.Context(), `UPDATE release SET dense_recipe=$1::jsonb,embed_recipe=$2::jsonb`, dense, embed)
			require.NoError(t, err)
			query := pairedFrameworkQuery{pair.Query}
			_, closeEvaluation, evaluationErr := openFrameworkEvaluation(t.Context(), conn, make([]byte, 32), query, parse.Default())
			_, closeCalibration, calibrationErr := openFrameworkCalibrationWithQuery(t.Context(), conn, parse.Default(), query)
			if name == "writer" {
				require.NoError(t, evaluationErr)
				closeEvaluation()
				require.NoError(t, calibrationErr)
				closeCalibration()
				return
			}
			require.ErrorIs(t, evaluationErr, serve.ErrUnavailable)
			require.ErrorIs(t, calibrationErr, serve.ErrUnavailable)
		})
	}
}
