package evaluate

import (
	"context"
	"encoding/json"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/stretchr/testify/require"
)

type twoPathEngine struct {
	invariantFixture
	calls *int
}

func (e twoPathEngine) EntitledCalibrationRecipeHash() string { return "entitled" }
func (e twoPathEngine) EntitledCalibrationSearch(ctx context.Context, q string) (*float64, bool, error) {
	*e.calls++
	return e.CalibrationSearch(ctx, q)
}
func TestInvariant_RequiresBothCompleteRecords(t *testing.T) {
	calls := 0
	e := twoPathEngine{calls: &calls}
	req := EvaluationRequest{RetrievalRecipe: map[string]any{"version": 4}, Cases: []GoldenCase{{ID: "p", Adjudication: "accepted", Question: "p", Access: "free"}, {ID: "n", Adjudication: "accepted", Question: "n", Negative: true}, {ID: "l", Adjudication: "accepted", Question: "l", Access: "licensed"}}}
	record, err := build.CalibrateCases(t.Context(), e, req.Cases, req.CaseFileSHA256)
	require.NoError(t, err)
	req.Calibration = &record
	for _, version := range []any{4, json.Number("4")} {
		req.RetrievalRecipe["version"] = version
		require.False(t, recalibrate(t.Context(), e, req, &InvariantCaller{}, "all"))
	}
	entitled := record
	entitled.EngineRecipeSHA256 = "entitled"
	req.EntitledCalibration = &entitled
	calls = 0
	require.True(t, recalibrate(t.Context(), e, req, &InvariantCaller{}, "all"))
	require.Equal(t, 2, calls)
	entitled.LookupCount++
	require.False(t, recalibrate(t.Context(), e, req, &InvariantCaller{}, "body_index"))
	entitled.LookupCount--
	record.EngineRecipeSHA256 = "different"
	require.False(t, recalibrate(t.Context(), e, req, &InvariantCaller{}, "all"))
}

type mixedLoss struct{ invariantFixture }

func (mixedLoss) Search(_ context.Context, req serve.Request, c serve.Caller) (serve.Response, error) {
	var result serve.Response
	if c.Readable("alpha", "licensed") && !c.Readable("beta", "licensed") && len(req.Filters) > 0 {
		return result, nil
	}
	result.Hits = append(result.Hits, serve.Hit{Handle: "fw:free:1#A"})
	return result, nil
}
func TestInvariant_FreeHitRetention(t *testing.T) {
	cases := []GoldenCase{{ID: "p", Target: "fw:free:1#A", Code: "free", Adjudication: "accepted", Access: "free"}}
	req := EvaluationRequest{Cases: cases}
	scored := scoreCases(t.Context(), mixedLoss{}, req)
	caller := serve.Caller{Readable: func(code, access string) bool { return code == "alpha" || access == "free" }}
	require.Len(t, retentionFailures(t.Context(), mixedLoss{}, cases, scored, caller), 1)
	require.Empty(t, retentionFailures(t.Context(), mixedLoss{}, cases, scored, fullCaller()))
}
