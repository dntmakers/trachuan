//go:build integration

package serve

import (
	"context"
	"encoding/json"
	"testing"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/testfixture"
	"danny.vn/trachuan/internal/retrieval"
	"github.com/stretchr/testify/require"
)

type pairedQuery struct{ recipe embedding.Recipe }

func (q pairedQuery) Recipe(context.Context) (embedding.Recipe, error) { return q.recipe, nil }

func (q pairedQuery) Embed(_ context.Context, text string) (embedding.Vector, error) {
	return embedding.Vector{Values: syntheticVector(text), TokenCount: 4, RecipeHash: q.recipe.Hash()}, nil
}

func TestOpen_EmbeddingPairsStayExact(t *testing.T) {
	engine, _ := buildFixture(t, false)
	reference, candidate := testfixture.ListedPairs(t)
	services := map[string]embedding.Recipe{"reference service": reference.Query, "candidate service": candidate.Query}
	for _, tc := range testfixture.PairCases(t) {
		t.Run(tc.Name, func(t *testing.T) {
			_, err := engine.db.Exec(t.Context(), `UPDATE release SET dense_recipe=$1::jsonb,embed_recipe=$2::jsonb WHERE singleton`, tc.Dense, tc.Embed)
			require.NoError(t, err)
			for name, running := range services {
				opened, err := Open(t.Context(), engine.db, pairedQuery{running}, Options{ParserTable: parse.Default(), CursorKey: engine.key})
				if tc.Name+" service" != name {
					require.ErrorIs(t, err, ErrUnavailable, name)
					require.Nil(t, opened, name)
					continue
				}
				require.NoError(t, err, name)
				var stored retrieval.DenseRecipe
				require.NoError(t, json.Unmarshal([]byte(tc.Dense), &stored))
				require.Equal(t, stored, opened.dense)
			}
		})
	}
}
