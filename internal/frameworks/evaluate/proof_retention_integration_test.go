//go:build integration && frameworksproof

package evaluate

import (
	"context"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/stretchr/testify/require"
)

type filteredLoss struct {
	Engine
	caller string
}

func (e filteredLoss) Search(ctx context.Context, req serve.Request, c serve.Caller) (serve.Response, error) {
	alpha, gamma := c.Readable("fw-alpha", "licensed"), c.Readable("fw-gamma", "licensed")
	if e.caller == "free-only" && !alpha && !gamma && len(req.Filters) > 0 {
		return serve.Response{}, serve.ErrInvalidRequest
	}
	loses := e.caller == RetentionFullCaller && alpha && gamma || e.caller == "fw-alpha" && alpha && !gamma
	if loses && len(req.Filters) > 0 {
		return serve.Response{}, nil
	}
	return e.Engine.Search(ctx, req, c)
}

func TestProofRetention_AgreesWithTheInvariant(t *testing.T) {
	ctx := t.Context()
	conn, req := typedLinksEvaluationFixture(t)
	req.RetrievalRecipe["version"] = 4
	req.RetrievalRecipe["families"] = [][2]string{{"fw-alpha", "fw-alpha"}, {"fw-beta", "fw-beta"}, {"fw-gamma", "fw-gamma"}}
	req.RetrievalRecipe["abstention"].(map[string]any)["entitled_threshold"] = .5
	_, err := conn.Exec(ctx, `UPDATE release SET retrieval_recipe=$1`, req.RetrievalRecipe)
	require.NoError(t, err)
	base, closeBase, err := fixtureOpener(ctx, conn, []byte(strings.Repeat("k", 32)))
	require.NoError(t, err)
	defer closeBase()
	mixed := []string{"fw-alpha", "fw-gamma"}
	for _, tc := range []struct {
		name   string
		engine Engine
		lost   []string
	}{
		{"retained", base, nil},
		{"full filtered loss", filteredLoss{base, RetentionFullCaller}, []string{RetentionFullCaller}},
		{"free filtered error", filteredLoss{base, "free-only"}, []string{RetentionFullCaller, "fw-alpha", "fw-gamma"}},
		{"mixed filtered loss", filteredLoss{base, "fw-alpha"}, []string{"fw-alpha"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scored := scoreCases(ctx, tc.engine, req)
			rows, err := ProofRetention(ctx, tc.engine, req.Cases, scored, mixed)
			require.NoError(t, err)
			require.Len(t, rows, 6)
			failed := map[string]bool{}
			var lost []string
			for _, row := range rows {
				require.Equal(t, tc.name == "free filtered error" && row.Mode == "filtered", row.FreeError)
				require.Equal(t, row.FreeError, row.FreeRank == 0)
				if !row.Pass {
					failed[row.Caller+" "+row.CaseID+" "+row.Mode] = true
					lost = append(lost, row.Caller)
					require.Equal(t, "filtered", row.Mode)
				}
			}
			require.Equal(t, tc.lost, lost)

			result := InvariantResult{Pass: true}
			for _, caller := range append([]string{"free-only"}, mixed...) {
				result.Callers = append(result.Callers, InvariantCaller{Caller: caller, Pass: true, Classes: map[string]InvariantClass{}})
			}
			checkRetention(ctx, tc.engine, req, scored, &result)
			require.Equal(t, len(lost) == 0, result.Pass)
			for _, caller := range result.Callers {
				invariant := map[string]bool{}
				for _, failure := range caller.Failures {
					invariant[failure.CaseID+" "+failure.Mode] = true
				}
				for _, mode := range retentionModes() {
					want := failed["full p "+mode] || failed[caller.Caller+" p "+mode]
					require.Equal(t, want, invariant["p "+mode], "%s %s", caller.Caller, mode)
				}
			}
		})
	}
}
