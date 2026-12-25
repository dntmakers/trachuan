//go:build frameworksproof

package evaluate

import (
	"context"
	"testing"

	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/stretchr/testify/require"
)

const (
	retainedTarget = "fw:free:1#A"
	secondTarget   = "fw:free:1#B"
)

type retentionSearch struct {
	invariantFixture
	calls  *[]string
	answer func(caller, question, mode string) (serve.Response, error)
}

func (s retentionSearch) Search(_ context.Context, req serve.Request, c serve.Caller) (serve.Response, error) {
	caller := "free-only"
	alpha, beta := c.Readable("alpha", "licensed"), c.Readable("beta", "licensed")
	switch {
	case alpha && beta:
		caller = "full"
	case alpha:
		caller = "alpha"
	case beta:
		caller = "beta"
	}
	mode := "open"
	if len(req.Filters) > 0 {
		mode = "filtered"
	}
	if s.calls != nil {
		*s.calls = append(*s.calls, caller+" "+req.Query+" "+mode)
	}
	if s.answer != nil {
		return s.answer(caller, req.Query, mode)
	}
	return retentionHits(), nil
}

func retentionHits() serve.Response {
	return serve.Response{Hits: []serve.Hit{{Handle: "fw:other:1#A"}, {Handle: retainedTarget}, {Handle: secondTarget}}}
}

func retentionCases() []GoldenCase {
	return []GoldenCase{
		{ID: "licensed", Question: "licensed", Target: "fw:alpha:1#A", Code: "alpha", Version: "1", Adjudication: "accepted", Access: "licensed"},
		{ID: "first", Question: "first", Target: retainedTarget, Code: "free", Version: "1", Adjudication: "accepted", Access: "free"},
		{ID: "negative", Question: "negative", Negative: true, Adjudication: "accepted"},
		{ID: "unverified", Question: "unverified", Target: retainedTarget, Code: "free", Version: "1", Adjudication: "unverified", Access: "free"},
		{ID: "second", Question: "second", Target: secondTarget, Code: "free", Version: "1", Adjudication: "accepted", Access: "free"},
	}
}

func TestProofRetention_CoversEveryFreePositive(t *testing.T) {
	calls := []string{}
	search := retentionSearch{calls: &calls}
	cases := retentionCases()
	scored := scoreCases(t.Context(), search, EvaluationRequest{Cases: cases})
	calls = calls[:0]
	rows, err := ProofRetention(t.Context(), search, cases, scored, []string{"alpha", "beta"})
	require.NoError(t, err)
	want := []RetentionResult{}
	searched := []string{}
	for _, c := range []struct {
		id, target string
		rank       int
	}{{"first", retainedTarget, 2}, {"second", secondTarget, 3}} {
		for _, mode := range []string{"open", "filtered"} {
			for _, caller := range []string{"full", "alpha", "beta"} {
				want = append(want, RetentionResult{CaseID: c.id, Target: c.target, Mode: mode, Caller: caller, FreeRank: c.rank, Rank: c.rank, Pass: true})
				if caller != "full" {
					searched = append(searched, caller+" "+c.id+" "+mode)
				}
			}
		}
	}
	require.Equal(t, want, rows)
	require.Equal(t, searched, calls)

	calls = calls[:0]
	rows, err = ProofRetention(t.Context(), search, cases, scored, nil)
	require.NoError(t, err)
	require.Len(t, rows, 4)
	require.Empty(t, calls)
}

func TestProofRetention_FailsLostHitsAndErrors(t *testing.T) {
	lost := func(caller, mode string, response serve.Response, err error) func(string, string, string) (serve.Response, error) {
		return func(gotCaller, question, gotMode string) (serve.Response, error) {
			if question == "first" && gotCaller == caller && (mode == "" || gotMode == mode) {
				return response, err
			}
			return retentionHits(), nil
		}
	}
	for _, tc := range []struct {
		name   string
		answer func(string, string, string) (serve.Response, error)
		want   []RetentionResult
	}{
		{"full in one mode", lost("full", "open", serve.Response{}, nil), []RetentionResult{{Mode: "open", Caller: "full", FreeRank: 2}}},
		{"mixed in one mode", lost("beta", "filtered", serve.Response{}, nil), []RetentionResult{{Mode: "filtered", Caller: "beta", FreeRank: 2}}},
		{"mixed in both modes", lost("alpha", "", serve.Response{}, nil), []RetentionResult{{Mode: "open", Caller: "alpha", FreeRank: 2}, {Mode: "filtered", Caller: "alpha", FreeRank: 2}}},
		{"invalid mixed request", lost("alpha", "open", retentionHits(), serve.ErrInvalidRequest), []RetentionResult{{Mode: "open", Caller: "alpha", FreeRank: 2, Error: true}}},
		{"invalid full request", lost("full", "open", retentionHits(), serve.ErrInvalidRequest), []RetentionResult{{Mode: "open", Caller: "full", FreeRank: 2, Error: true}}},
		{"free error in one mode", lost("free-only", "open", serve.Response{}, serve.ErrInvalidRequest), []RetentionResult{
			{Mode: "open", Caller: "full", FreeError: true, Rank: 2}, {Mode: "open", Caller: "alpha", FreeError: true, Rank: 2}, {Mode: "open", Caller: "beta", FreeError: true, Rank: 2},
		}},
		{"free miss", lost("free-only", "", serve.Response{}, nil), nil},
		{"miss for every caller", func(_, question, _ string) (serve.Response, error) {
			if question == "first" {
				return serve.Response{}, nil
			}
			return retentionHits(), nil
		}, nil},
		{"invalid request after a free miss", func(caller, question, mode string) (serve.Response, error) {
			switch {
			case question != "first" || mode != "open":
				return retentionHits(), nil
			case caller == "beta":
				return serve.Response{}, serve.ErrInvalidRequest
			}
			return serve.Response{}, nil
		}, []RetentionResult{{Mode: "open", Caller: "beta", Error: true}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			search := retentionSearch{answer: tc.answer}
			cases := retentionCases()
			scored := scoreCases(t.Context(), search, EvaluationRequest{Cases: cases})
			rows, err := ProofRetention(t.Context(), search, cases, scored, []string{"alpha", "beta"})
			require.NoError(t, err)
			require.Len(t, rows, 12)
			var failed []RetentionResult
			for _, row := range rows {
				if !row.Pass {
					failed = append(failed, row)
				}
			}
			for i := range tc.want {
				tc.want[i].CaseID, tc.want[i].Target = "first", retainedTarget
			}
			require.Equal(t, tc.want, failed)
		})
	}
}

func TestProofRetention_StopsWithoutRows(t *testing.T) {
	cases := retentionCases()
	scored := scoreCases(t.Context(), retentionSearch{}, EvaluationRequest{Cases: cases})
	t.Run("unavailable", func(t *testing.T) {
		calls := []string{}
		search := retentionSearch{calls: &calls, answer: func(string, string, string) (serve.Response, error) {
			return serve.Response{}, serve.ErrUnavailable
		}}
		rows, err := ProofRetention(t.Context(), search, cases, scored, []string{"alpha", "beta"})
		require.ErrorIs(t, err, serve.ErrUnavailable)
		require.Nil(t, rows)
		require.Len(t, calls, 1)
	})
	t.Run("cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		search := retentionSearch{answer: func(string, string, string) (serve.Response, error) {
			cancel()
			return serve.Response{}, serve.ErrInvalidRequest
		}}
		rows, err := ProofRetention(ctx, search, cases, scored, []string{"alpha", "beta"})
		require.Error(t, err)
		require.Nil(t, rows)
	})
}

func TestProofRetention_RefusesAnotherRoster(t *testing.T) {
	outcome := func(scored []CaseResult, set, mode string, value CaseOutcome) {
		modes := map[string]CaseOutcome{}
		for name, existing := range scored[1].CaseSets[set] {
			modes[name] = existing
		}
		modes[mode] = value
		scored[1].CaseSets[set] = modes
	}
	for name, edit := range map[string]func(*[]GoldenCase, *[]CaseResult){
		"missing outcome":    func(_ *[]GoldenCase, scored *[]CaseResult) { *scored = (*scored)[:4] },
		"extra outcome":      func(_ *[]GoldenCase, scored *[]CaseResult) { *scored = append(*scored, (*scored)[0]) },
		"other order":        func(_ *[]GoldenCase, scored *[]CaseResult) { (*scored)[0], (*scored)[1] = (*scored)[1], (*scored)[0] },
		"id":                 func(_ *[]GoldenCase, scored *[]CaseResult) { (*scored)[1].ID = "other" },
		"target":             func(_ *[]GoldenCase, scored *[]CaseResult) { (*scored)[1].Target = secondTarget },
		"code":               func(_ *[]GoldenCase, scored *[]CaseResult) { (*scored)[1].Code = "other" },
		"version":            func(_ *[]GoldenCase, scored *[]CaseResult) { (*scored)[1].Version = "2" },
		"adjudication":       func(_ *[]GoldenCase, scored *[]CaseResult) { (*scored)[3].Adjudication = "accepted" },
		"access":             func(_ *[]GoldenCase, scored *[]CaseResult) { (*scored)[0].Access = "free" },
		"negative":           func(_ *[]GoldenCase, scored *[]CaseResult) { (*scored)[2].Negative = false },
		"no free outcomes":   func(_ *[]GoldenCase, scored *[]CaseResult) { delete((*scored)[1].CaseSets, "public") },
		"no full outcomes":   func(_ *[]GoldenCase, scored *[]CaseResult) { delete((*scored)[1].CaseSets, "licensed") },
		"no filtered free":   func(_ *[]GoldenCase, scored *[]CaseResult) { delete((*scored)[1].CaseSets["public"], "filtered") },
		"no filtered full":   func(_ *[]GoldenCase, scored *[]CaseResult) { delete((*scored)[1].CaseSets["licensed"], "filtered") },
		"free rank too high": func(_ *[]GoldenCase, scored *[]CaseResult) { outcome(*scored, "public", "open", CaseOutcome{Rank: 9}) },
		"negative free rank": func(_ *[]GoldenCase, scored *[]CaseResult) { outcome(*scored, "public", "open", CaseOutcome{Rank: -1}) },
		"full rank too high": func(_ *[]GoldenCase, scored *[]CaseResult) {
			outcome(*scored, "licensed", "open", CaseOutcome{Rank: 9})
		},
		"ranked full error": func(_ *[]GoldenCase, scored *[]CaseResult) {
			outcome(*scored, "licensed", "open", CaseOutcome{Rank: 1, Error: true})
		},
		"ranked free error": func(_ *[]GoldenCase, scored *[]CaseResult) {
			outcome(*scored, "public", "open", CaseOutcome{Rank: 1, Error: true})
		},
		"no accepted free": func(cases *[]GoldenCase, scored *[]CaseResult) { *cases, *scored = (*cases)[:1], (*scored)[:1] },
	} {
		t.Run(name, func(t *testing.T) {
			calls := []string{}
			search := retentionSearch{calls: &calls}
			cases := retentionCases()
			scored := scoreCases(t.Context(), search, EvaluationRequest{Cases: cases})
			calls = calls[:0]
			edit(&cases, &scored)
			rows, err := ProofRetention(t.Context(), search, cases, scored, []string{"alpha", "beta"})
			require.ErrorIs(t, err, ErrRetentionRoster)
			require.Nil(t, rows)
			require.Empty(t, calls)
		})
	}
}
