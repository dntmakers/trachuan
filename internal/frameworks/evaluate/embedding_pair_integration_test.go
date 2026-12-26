//go:build integration

package evaluate

import (
	"encoding/json"
	"testing"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/testfixture"
	"github.com/stretchr/testify/require"
)

func TestRestored_RefusesOtherEmbeddingPairs(t *testing.T) {
	conn, req := evaluationFixture(t)
	reference, candidate := testfixture.ListedPairs(t)
	for _, tc := range []struct {
		name            string
		document, query embedding.Recipe
		want            string
	}{
		{"writer pair", reference.Document, reference.Query, ""},
		{"listed pair", candidate.Document, candidate.Query, "restored provenance mismatch"},
		{"unlisted pair with the writer query", candidate.Document, reference.Query, "restored embedding pair is not listed"},
		{"unlisted pair with the writer document", reference.Document, candidate.Query, "restored embedding pair is not listed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dense, err := json.Marshal(testfixture.DenseFor(tc.document, tc.query))
			require.NoError(t, err)
			embed, err := json.Marshal(testfixture.EmbedStepFor(tc.document))
			require.NoError(t, err)
			_, err = conn.Exec(t.Context(), `UPDATE release SET dense_recipe=$1::jsonb,embed_recipe=$2::jsonb`, dense, embed)
			require.NoError(t, err)
			err = verifyRestored(t.Context(), conn, req)
			if tc.want == "" {
				require.NoError(t, err)
				return
			}
			require.EqualError(t, err, tc.want)
		})
	}
}
