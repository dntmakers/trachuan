//go:build frameworksproof

package proof

import (
	"context"
	"errors"
	"slices"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/stretchr/testify/require"
)

type parityEngine struct {
	calls []string
	cases []string
	trace func(question, mode string) (serve.SearchTrace, error)
}

func (e *parityEngine) TraceSearch(ctx context.Context, req serve.Request, caller serve.Caller) (serve.SearchTrace, error) {
	mode := "open"
	if len(req.Filters) > 0 {
		mode = "filtered"
	}
	if req.Limit != 8 || caller.Readable("fw-a", "licensed") || !caller.Readable("fw-a", "free") {
		mode = "unexpected"
	}
	e.calls = append(e.calls, req.Query+" "+mode)
	if use, ok := ctx.Value(vectorUseKey{}).(*vectorUse); ok {
		e.cases = append(e.cases, use.log.release+" "+use.id)
	}
	return e.trace(req.Query, mode)
}

func parityTrace(string, string) (serve.SearchTrace, error) {
	score, cosine, threshold, ordinal := .5, .4, .3, 1
	return serve.SearchTrace{
		Response: serve.Response{Release: "20990111"}, Recipe: serve.TraceRecipe{Version: 2},
		Request: serve.TraceRequest{Path: "retrieval_2", Route: "ranked", ReleaseBodyVersions: []string{"fw:fw-a:1"}}, Decision: "answer",
		Order:       []serve.TracedRank{{Handle: "fw:fw-a:1#A", Score: &score, Cosine: &cosine, ChunkOrdinal: &ordinal, FillSource: "global"}, {Handle: "fw:fw-a:1#B", FillSource: "global"}},
		FirstCosine: &cosine, Threshold: &threshold,
	}, nil
}

func paritySides() (ParitySide, ParitySide) {
	side := func(rel string, version int) ParitySide {
		engine := &parityEngine{trace: func(question, mode string) (serve.SearchTrace, error) {
			trace, err := parityTrace(question, mode)
			trace.Response.Release, trace.Recipe.Version = rel, version
			return trace, err
		}}
		return ParitySide{Engine: engine, Vectors: NewVectorLog(rel), Public: build.CalibrationRecord{Version: 1, Threshold: .3, EngineRecipeSHA256: rel, CaseFileSHA256: "cases", Scores: []build.CalibrationObservation{{}}}}
	}
	return side("20990111", 2), side("20990112", 4)
}

func TestFreeOnlyParity_ComparesEveryScoredCase(t *testing.T) {
	two, four := paritySides()
	gate, err := FreeOnlyParity(t.Context(), "base", outcomeCases(), two, four)
	require.NoError(t, err)
	require.Equal(t, GateResult{Gate: "free_only_parity", Key: "base", Pass: true}, gate)
	want := []string{
		"private-free-a open", "private-free-a filtered", "private-free-b open", "private-free-b filtered", "private-licensed-a open", "private-licensed-a filtered",
		"private-negative-a open", "private-negative-b open", "private-unverified-a open", "private-unverified-a filtered",
	}
	for rel, side := range map[string]ParitySide{"20990111": two, "20990112": four} {
		engine := side.Engine.(*parityEngine)
		require.Equal(t, want, engine.calls)
		require.Len(t, engine.cases, len(want))
		require.Equal(t, rel+" free-a", engine.cases[0])
	}
}

func TestFreeOnlyParity_FailsOnAnyDifference(t *testing.T) {
	other := .1
	failed := GateResult{Gate: "free_only_parity", Key: "base", Reason: CodeFreeOnlyParity}
	for name, edit := range map[string]func(*serve.SearchTrace){
		"handle":         func(s *serve.SearchTrace) { s.Order[1].Handle = "fw:fw-a:1#C" },
		"order":          func(s *serve.SearchTrace) { s.Order[0], s.Order[1] = s.Order[1], s.Order[0] },
		"length":         func(s *serve.SearchTrace) { s.Order = s.Order[:1] },
		"score":          func(s *serve.SearchTrace) { s.Order[0].Score = &other },
		"cosine":         func(s *serve.SearchTrace) { s.Order[0].Cosine = &other },
		"chunk":          func(s *serve.SearchTrace) { chunk := 2; s.Order[0].ChunkOrdinal = &chunk },
		"fill":           func(s *serve.SearchTrace) { s.Order[0].FillSource = "restricted" },
		"first cosine":   func(s *serve.SearchTrace) { s.FirstCosine = &other },
		"threshold":      func(s *serve.SearchTrace) { s.Threshold = &other },
		"decision":       func(s *serve.SearchTrace) { s.Decision = "abstain" },
		"lookup":         func(s *serve.SearchTrace) { s.Lookup = true },
		"path":           func(s *serve.SearchTrace) { s.Request.Path = "licensed" },
		"refused search": func(s *serve.SearchTrace) { *s = serve.SearchTrace{Err: serve.ErrInvalidRequest} },
	} {
		t.Run(name, func(t *testing.T) {
			two, four := paritySides()
			engine := four.Engine.(*parityEngine)
			base := engine.trace
			engine.trace = func(question, mode string) (serve.SearchTrace, error) {
				trace, err := base(question, mode)
				if question == "private-free-b" && mode == "filtered" {
					edit(&trace)
				}
				return trace, err
			}
			gate, err := FreeOnlyParity(t.Context(), "base", outcomeCases(), two, four)
			require.NoError(t, err)
			require.Equal(t, failed, gate)
			require.Len(t, engine.calls, 10)
		})
	}
	for name, edit := range map[string]func(*build.CalibrationRecord){
		"calibrated threshold":   func(r *build.CalibrationRecord) { r.Threshold = other },
		"calibration case file":  func(r *build.CalibrationRecord) { r.CaseFileSHA256 = "other" },
		"calibration scores":     func(r *build.CalibrationRecord) { r.Scores = nil },
		"calibration query hash": func(r *build.CalibrationRecord) { r.QueryEmbedderRecipeSHA256 = "other" },
	} {
		t.Run(name, func(t *testing.T) {
			two, four := paritySides()
			edit(&four.Public)
			gate, err := FreeOnlyParity(t.Context(), "base", outcomeCases(), two, four)
			require.NoError(t, err)
			require.Equal(t, failed, gate)
		})
	}
}

func TestFreeOnlyParity_RefusesAnEmptyComparison(t *testing.T) {
	for name, cases := range map[string][]build.GoldenCase{"no case": nil, "no scored case": slices.DeleteFunc(outcomeCases(), func(c build.GoldenCase) bool { return c.Adjudication != "rejected" })} {
		t.Run(name, func(t *testing.T) {
			two, four := paritySides()
			gate, err := FreeOnlyParity(t.Context(), "base", cases, two, four)
			require.Equal(t, CodeEvidence, Code(err))
			require.Zero(t, gate)
			require.Empty(t, two.Engine.(*parityEngine).calls)
		})
	}
}

func TestFreeOnlyParity_SeparatesSearchFailures(t *testing.T) {
	other := errors.New("invented")
	for name, tc := range map[string]struct {
		traced, returned error
		code             string
	}{
		"refused on both sides": {serve.ErrInvalidRequest, nil, ""},
		"serve time limit":      {serve.ErrUnavailable, nil, CodeRestore},
		"other search error":    {other, nil, CodeRestore},
		"trace disagreement":    {nil, serve.ErrTraceDisagreement, CodeEvidence},
		"other trace error":     {nil, other, CodeRestore},
	} {
		t.Run(name, func(t *testing.T) {
			two, four := paritySides()
			for _, side := range []ParitySide{two, four} {
				side.Engine.(*parityEngine).trace = func(string, string) (serve.SearchTrace, error) {
					return serve.SearchTrace{Err: tc.traced}, tc.returned
				}
			}
			gate, err := FreeOnlyParity(t.Context(), "base", outcomeCases(), two, four)
			require.Equal(t, tc.code, Code(err))
			require.Equal(t, tc.code == "", gate.Pass)
			if tc.code != "" {
				require.Zero(t, gate)
			}
		})
	}
	t.Run("cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		two, four := paritySides()
		engine := four.Engine.(*parityEngine)
		engine.trace = func(question, mode string) (serve.SearchTrace, error) {
			if len(engine.calls) == 10 {
				cancel()
			}
			return parityTrace(question, mode)
		}
		gate, err := FreeOnlyParity(ctx, "base", outcomeCases(), two, four)
		require.Equal(t, CodeCancelled, Code(err))
		require.Zero(t, gate)
	})
}
