//go:build frameworksproof

package evaluate

import (
	"context"
	"errors"
	"testing"

	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/stretchr/testify/require"
)

type proofReplayKey struct{}

type proofReplaySearch struct {
	calls  []string
	marked []string
	fail   map[string]error
	after  func()
}

func (s *proofReplaySearch) Search(ctx context.Context, r serve.Request, c serve.Caller) (serve.Response, error) {
	key := r.Query
	if len(r.Filters) > 0 {
		key += " filtered"
	}
	if c.Readable("fw-alpha", "licensed") {
		key += " full"
	}
	s.calls = append(s.calls, key)
	marked, _ := ctx.Value(proofReplayKey{}).(string)
	s.marked = append(s.marked, marked)
	if s.after != nil {
		s.after()
	}
	if err := s.fail[key]; err != nil {
		return serve.Response{}, err
	}
	return invariantFixture{}.Search(ctx, r, c)
}

func proofReplayCases() []GoldenCase {
	return []GoldenCase{
		{ID: "a", Question: "one", Code: "fw-alpha", Version: "1", Target: "fw:fw-alpha:1#A", Access: "free", Adjudication: "accepted"},
		{ID: "r", Question: "rejected", Code: "fw-alpha", Version: "1", Adjudication: "rejected"},
		{ID: "u", Question: "two", Code: "fw-alpha", Version: "1", Target: "fw:fw-alpha:1#A", Access: "licensed", Adjudication: "unverified"},
		{ID: "n", Question: "three", Negative: true, Adjudication: "accepted"},
	}
}

func proofReplayMark(ctx context.Context, c GoldenCase) context.Context {
	return context.WithValue(ctx, proofReplayKey{}, c.ID)
}

func TestScoreProofCases_ScoresLikeTheEvaluation(t *testing.T) {
	cases, controls := proofReplayCases(), []Control{{Code: "fw-alpha", Version: "1", Citation: "A"}}
	search := &proofReplaySearch{fail: map[string]error{"two": serve.ErrInvalidRequest}}
	want := scoreCases(t.Context(), invariantFixture{}, EvaluationRequest{Cases: cases, Controls: controls})
	failed := caseOutcome(cases[2], serve.Response{}, serve.ErrInvalidRequest, nil)
	want[2].Results["free-only"]["open"] = failed

	got, err := ScoreProofCases(t.Context(), search, cases, controls, proofReplayMark)
	require.NoError(t, err)
	require.Equal(t, want, got)
	require.Equal(t, []string{"one", "one filtered", "one full", "one filtered full", "two", "two filtered", "two full", "two filtered full", "three", "three full"}, search.calls)
	require.Equal(t, []string{"a", "a", "a", "a", "u", "u", "u", "u", "n", "n"}, search.marked)
}

func TestScoreProofCases_StopsAtTheFirstHardError(t *testing.T) {
	other := errors.New("invented")
	for name, cause := range map[string]error{
		"serve time limit": serve.ErrUnavailable,
		"recorded cause":   &engineCause{original: serve.ErrInvalidRequest, cause: other},
		"deadline":         context.DeadlineExceeded,
		"other":            other,
	} {
		t.Run(name, func(t *testing.T) {
			search := &proofReplaySearch{fail: map[string]error{"one filtered": cause}}
			got, err := ScoreProofCases(t.Context(), search, proofReplayCases(), nil, proofReplayMark)
			require.ErrorIs(t, err, cause)
			require.Nil(t, got)
			require.Equal(t, []string{"one", "one filtered"}, search.calls)
		})
	}
}

func TestScoreProofCases_ReportsACancelledRun(t *testing.T) {
	for name, fail := range map[string]map[string]error{
		"answered search": nil,
		"refused search":  {"three full": serve.ErrInvalidRequest},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			search := &proofReplaySearch{fail: fail}
			search.after = func() {
				if len(search.calls) == 10 {
					cancel()
				}
			}
			got, err := ScoreProofCases(ctx, search, proofReplayCases(), nil, proofReplayMark)
			require.ErrorIs(t, err, context.Canceled)
			require.Nil(t, got)
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	search := &proofReplaySearch{}
	_, err := ScoreProofCases(ctx, search, proofReplayCases(), nil, proofReplayMark)
	require.ErrorIs(t, err, context.Canceled)
	require.Empty(t, search.calls)
}

func TestProofFreeRequests_FollowTheScoredGrid(t *testing.T) {
	cases := proofReplayCases()
	want := map[string][]serve.Request{
		"a": {{Query: "one", Limit: 8}, {Query: "one", Limit: 8, Filters: map[string][]string{"frameworks": {"fw-alpha"}}}},
		"r": nil,
		"u": {{Query: "two", Limit: 8}, {Query: "two", Limit: 8, Filters: map[string][]string{"frameworks": {"fw-alpha"}}}},
		"n": {{Query: "three", Limit: 8}},
	}
	for _, c := range cases {
		var requests []serve.Request
		for _, item := range ProofFreeRequests(c) {
			require.True(t, item.Caller.Readable("fw-alpha", "free"))
			require.False(t, item.Caller.Readable("fw-alpha", "licensed"))
			requests = append(requests, item.Request)
		}
		require.Equal(t, want[c.ID], requests, c.ID)
	}
}

func TestProofCaseResult_AcceptsOnlyTheScoredGrid(t *testing.T) {
	cases := proofReplayCases()
	scored := scoreCases(t.Context(), invariantFixture{}, EvaluationRequest{Cases: cases, Controls: []Control{{Code: "fw-alpha", Version: "1", Citation: "A"}}})
	for i, c := range cases {
		result, ok := ProofCaseResult(c, scored[i].Results)
		require.True(t, ok, c.ID)
		require.Equal(t, scored[i], result)
	}
	_, ok := ProofCaseResult(cases[1], scored[0].Results)
	require.False(t, ok)
	_, ok = ProofCaseResult(cases[0], scored[1].Results)
	require.False(t, ok)
	_, ok = ProofCaseResult(cases[0], scored[3].Results)
	require.False(t, ok)
	_, ok = ProofCaseResult(cases[0], map[string]map[string]CaseOutcome{"free-only": scored[0].Results["free-only"]})
	require.False(t, ok)
}
