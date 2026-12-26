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

func writerPin() PinnedPair { return PinWriter(testfixture.EmbeddedRegistry()) }

func TestOpen_EmbeddingPairsStayExact(t *testing.T) {
	engine, _ := buildFixture(t, false)
	reference, candidate := testfixture.ListedPairs(t)
	services := map[string]embedding.Pair{"reference": reference, "candidate": candidate}
	pins := map[string]PinnedPair{}
	for i, name := range []string{"reference", "candidate"} {
		pins[name] = PinService(testfixture.RegistryOf(t, i, i, reference.Hashes(), candidate.Hashes()))
	}
	for _, tc := range testfixture.PairCases(t) {
		t.Run(tc.Name, func(t *testing.T) {
			_, err := engine.db.Exec(t.Context(), `UPDATE release SET dense_recipe=$1::jsonb,embed_recipe=$2::jsonb WHERE singleton`, tc.Dense, tc.Embed)
			require.NoError(t, err)
			for running, service := range services {
				for pinned, pin := range pins {
					opened, err := Open(t.Context(), engine.db, pairedQuery{service.Query}, Options{Pair: pin, ParserTable: parse.Default(), CursorKey: engine.key})
					if tc.Name != running || tc.Name != pinned {
						require.ErrorIs(t, err, ErrUnavailable, "%s service, %s pin", running, pinned)
						require.Nil(t, opened)
						continue
					}
					require.NoError(t, err)
					var stored retrieval.DenseRecipe
					require.NoError(t, json.Unmarshal([]byte(tc.Dense), &stored))
					require.Equal(t, stored, opened.dense)
				}
			}
		})
	}
}

func TestOpen_RequiresThePinnedPair(t *testing.T) {
	engine, _ := buildFixture(t, false)
	reference, candidate := testfixture.ListedPairs(t)
	document, query := reference.Hashes().Document, reference.Hashes().Query
	stored := map[string]embedding.Pair{
		"reference":                     reference,
		"shared query, other document":  {Document: candidate.Document, Query: reference.Query},
		"shared document, other query":  {Document: reference.Document, Query: candidate.Query},
		"candidate, both hashes differ": candidate,
	}
	registry := testfixture.RegistryOf(t, 0, 0, reference.Hashes(),
		embedding.PairHashes{Document: candidate.Hashes().Document, Query: query},
		embedding.PairHashes{Document: document, Query: candidate.Hashes().Query}, candidate.Hashes())
	other := testfixture.RegistryOf(t, 1, 1, reference.Hashes(), embedding.PairHashes{Document: candidate.Hashes().Document, Query: query})
	for name, pair := range stored {
		t.Run(name, func(t *testing.T) {
			dense, err := json.Marshal(testfixture.DenseFor(pair.Document, pair.Query))
			require.NoError(t, err)
			embed, err := json.Marshal(testfixture.EmbedStepFor(pair.Document))
			require.NoError(t, err)
			_, err = engine.db.Exec(t.Context(), `UPDATE release SET dense_recipe=$1::jsonb,embed_recipe=$2::jsonb WHERE singleton`, dense, embed)
			require.NoError(t, err)
			for pin, tc := range map[string]struct {
				pinned PinnedPair
				opens  bool
			}{
				"service":               {PinService(registry), name == "reference"},
				"writer":                {PinWriter(registry), name == "reference"},
				"service of other pair": {PinService(other), name == "shared query, other document"},
				"unset":                 {PinnedPair{}, false},
			} {
				opened, err := Open(t.Context(), engine.db, pairedQuery{pair.Query}, Options{Pair: tc.pinned, ParserTable: parse.Default(), CursorKey: engine.key})
				if tc.opens {
					require.NoError(t, err, pin)
					continue
				}
				require.ErrorIs(t, err, ErrUnavailable, pin)
				require.Nil(t, opened, pin)
			}
		})
	}
}
