//go:build integration

package evaluate

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/testfixture"
	"github.com/stretchr/testify/require"
)

func TestRestored_ExactStepNumbers(t *testing.T) {
	ctx := t.Context()
	conn, req := evaluationFixture(t)
	require.NoError(t, verifyRestored(ctx, conn, req))
	for _, column := range []string{"snapshot_recipe", "parse_recipe", "relate_recipe", "chunk_recipe", "embed_recipe", "lexical_recipe", "dense_recipe"} {
		t.Run(column, func(t *testing.T) {
			var raw []byte
			require.NoError(t, conn.QueryRow(ctx, `SELECT `+column+` FROM release`).Scan(&raw))
			_, err := conn.Exec(ctx, `UPDATE release SET `+column+`=jsonb_set(`+column+`,'{version}',to_jsonb((`+column+`->>'version')::numeric + 0.00000000000000001))`)
			require.NoError(t, err)
			rejected := verifyRestored(ctx, conn, req)
			_, err = conn.Exec(ctx, `UPDATE release SET `+column+`=$1`, raw)
			require.NoError(t, err)
			require.Error(t, rejected)
		})
	}
	_, err := conn.Exec(ctx, `UPDATE release SET relate_recipe=jsonb_set(relate_recipe,'{parameters,business_key_forms,citation_max_bytes}','64.00000000000000001')`)
	require.NoError(t, err)
	require.ErrorContains(t, verifyRestored(ctx, conn, req), "restored provenance mismatch")
}

func TestEvaluateRecipeReader(t *testing.T) {
	conn, req := evaluationFixture(t)
	testfixture.CheckRecipeReader(t, false, func(t *testing.T, set testfixture.RecipeSet, name string, v int) error {
		_, err := conn.Exec(t.Context(), testfixture.UpdateRecipes, set.Columns()...)
		require.NoError(t, err)
		for step := range req.StepRecipes {
			req.StepRecipes[step] = set[step]
			req.RecipeHashes[step] = build.RecipeSHA256(set[step])
		}
		req.RetrievalRecipe = nil
		dec := json.NewDecoder(bytes.NewReader(set["retrieval"]))
		dec.UseNumber()
		require.NoError(t, dec.Decode(&req.RetrievalRecipe))
		req.CalibrationSHA256 = strings.Repeat("a", 64)
		req.Calibration = &build.CalibrationRecord{Threshold: 0.25}
		req.EntitledCalibration = nil
		if name == "retrieval" && v == 4 {
			req.EntitledCalibration = &build.CalibrationRecord{Threshold: 0.75}
		}
		return verifyRestored(t.Context(), conn, req)
	})
}
