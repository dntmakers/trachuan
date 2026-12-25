package evaluate

import (
	"context"
	"testing"

	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/stretchr/testify/require"
)

type mixedAnswer struct {
	invariantFixture
	calls *int
	rank  int
	err   error
}

func (e mixedAnswer) Search(_ context.Context, _ serve.Request, c serve.Caller) (serve.Response, error) {
	*e.calls++
	if !c.Readable("free", "free") || !c.Readable("alpha", "licensed") || c.Readable("beta", "licensed") {
		return serve.Response{}, serve.ErrUnavailable
	}
	response := serve.Response{Hits: make([]serve.Hit, e.rank)}
	if e.rank > 0 {
		response.Hits[e.rank-1].Handle = "fw:free:1#A"
	}
	return response, e.err
}

func TestInvariant_RetentionJudgesEveryOutcome(t *testing.T) {
	hit, miss, failed := CaseOutcome{Rank: 1}, CaseOutcome{Miss: true}, CaseOutcome{Miss: true, Error: true}
	for _, tc := range []struct {
		name       string
		free, full CaseOutcome
		rank       int
		err        error
		lost       []string
		calls      int
	}{
		{"kept", hit, hit, 8, nil, nil, 1},
		{"mixed miss", hit, hit, 0, nil, []string{"alpha"}, 1},
		{"mixed rank past eight", hit, hit, 9, nil, []string{"alpha"}, 1},
		{"mixed error", hit, hit, 1, serve.ErrUnavailable, []string{"alpha"}, 1},
		{"full miss", hit, miss, 1, nil, []string{"free-only", "alpha"}, 1},
		{"full error", hit, failed, 1, nil, []string{"free-only", "alpha"}, 1},
		{"free error", failed, hit, 1, nil, []string{"free-only", "alpha"}, 1},
		{"free miss", miss, miss, 0, nil, nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := GoldenCase{ID: "p", Target: "fw:free:1#A", Code: "free", Adjudication: "accepted", Access: "free"}
			negative, unverified, licensed := c, c, c
			negative.Negative, unverified.Adjudication, licensed.Access = true, "unverified", "licensed"
			req := EvaluationRequest{Cases: []GoldenCase{negative, unverified, licensed, c}}
			var scored []CaseResult
			for range req.Cases {
				scored = append(scored, CaseResult{CaseSets: map[string]map[string]CaseOutcome{"public": {"open": tc.free}, "licensed": {"open": tc.full}}})
			}
			calls := 0
			class := InvariantClass{Status: "evaluated", Pass: true}
			result := InvariantResult{Pass: true, Callers: []InvariantCaller{
				{Caller: "free-only", Pass: true, Classes: map[string]InvariantClass{"body_index": class}},
				{Caller: "alpha", Pass: true, Classes: map[string]InvariantClass{"body_index": class}},
			}}
			checkRetention(t.Context(), mixedAnswer{calls: &calls, rank: tc.rank, err: tc.err}, req, scored, &result)
			var lost []string
			for _, caller := range result.Callers {
				require.Equal(t, caller.Pass, caller.Classes["body_index"].Pass)
				if !caller.Pass {
					lost = append(lost, caller.Caller)
					require.Equal(t, []InvariantFailure{{Operation: "free_hit_retention", Class: "body_index", CaseID: "p", Mode: "open"}}, caller.Failures)
				}
			}
			require.Equal(t, tc.lost, lost)
			require.Equal(t, len(tc.lost) == 0, result.Pass)
			require.Equal(t, tc.calls, calls)
		})
	}
}
