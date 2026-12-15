//go:build integration

package evaluate

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func TestRestored_RetrievalFourBothPathsAndMixedCallers(t *testing.T) {
	ctx := t.Context()
	conn, req := typedLinksEvaluationFixture(t)
	req.RetrievalRecipe["version"] = 4
	req.RetrievalRecipe["families"] = [][2]string{{"fw-alpha", "fw-alpha"}, {"fw-beta", "fw-beta"}, {"fw-gamma", "fw-gamma"}}
	a := req.RetrievalRecipe["abstention"].(map[string]any)
	a["entitled_threshold"] = .5
	write := func(c *pgx.Conn) error {
		_, err := c.Exec(ctx, `UPDATE release SET retrieval_recipe=$1`, req.RetrievalRecipe)
		return err
	}
	require.NoError(t, write(conn))
	engine, closeEngine, err := fixtureOpener(ctx, conn, []byte(strings.Repeat("k", 32)))
	require.NoError(t, err)
	public, err := build.CalibrateCases(ctx, engine, req.Cases, req.CaseFileSHA256)
	require.NoError(t, err)
	entitled, err := build.CalibrateCases(ctx, entitledPath{engine.(entitledEngine)}, req.Cases, req.CaseFileSHA256)
	require.NoError(t, err)
	closeEngine()
	require.NotEqual(t, public.EngineRecipeSHA256, entitled.EngineRecipeSHA256)
	req.Calibration, req.EntitledCalibration = &public, &entitled
	raw, err := json.Marshal(map[string]any{"version": 2, "public": public, "entitled": entitled})
	require.NoError(t, err)
	req.CalibrationSHA256 = fmt.Sprintf("%x", sha256.Sum256(raw))
	a["calibration_sha256"] = req.CalibrationSHA256
	a["threshold"], a["entitled_threshold"] = public.Threshold, entitled.Threshold
	require.NoError(t, write(conn))
	var copies atomic.Int32
	restore := func(ctx context.Context, _ build.DatabaseRequest, _ string, temporary bool, use func(context.Context, *pgx.Conn) error) error {
		if !temporary {
			return use(ctx, conn)
		}
		copies.Add(1)
		c, _ := typedLinksEvaluationFixture(t)
		if writeErr := write(c); writeErr != nil {
			return writeErr
		}
		return use(ctx, c)
	}
	result, err := Restored(ctx, req, restore, fixtureOpener)
	require.NoError(t, err)
	require.True(t, result.Invariant.Pass, "%+v", result.Invariant.Callers)
	require.Equal(t, "evaluated", result.Invariant.MixedCoverage)
	require.EqualValues(t, 3, copies.Load())
	for _, c := range result.Invariant.Callers {
		require.Equal(t, "pass", c.Calibration)
	}
	entitled.Threshold += .1
	require.ErrorContains(t, verifyRestored(ctx, conn, req), "calibration mismatch")
}
