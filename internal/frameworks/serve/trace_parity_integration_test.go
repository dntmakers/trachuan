//go:build integration && frameworksproof

package serve

import (
	"context"
	"slices"
	"testing"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/retrieval"
	"github.com/stretchr/testify/require"
)

func TestTraceSearch_MatchesSearchOnFixture(t *testing.T) {
	base, trace := buildFixture(t, false)
	four, err := openFourFixture(t, base, fourWire(t))
	require.NoError(t, err)
	callers := map[string]Caller{"public": fakeCaller(), "entitled": fakeCaller("fw-gamma"), "full": fakeCaller("*")}
	modes := map[string]map[string][]string{
		"open":     nil,
		"filtered": {"frameworks": {"fw-alpha", "fw-beta"}},
		"target":   {"frameworks": {"fw-gamma"}, "versions": {"fw:fw-gamma:1"}},
	}
	scored, snippets, lookups, abstained := 0, 0, 0, 0
	for engineName, e := range map[string]*Engine{"two": base, "four": four} {
		for callerName, caller := range callers {
			for modeName, filters := range modes {
				for _, query := range []string{"quartz", "nebula", "Explain fw-alpha A-1?", "fw-alpha A-1"} {
					r := Request{Query: query, Limit: 2, Filters: filters}
					var previous *SearchTrace
					for page := 0; ; page++ {
						require.Less(t, page, 50, "%s %s %s %q", engineName, callerName, modeName, query)
						trace.reset()
						traced, traceErr := e.TraceSearch(t.Context(), r, caller)
						require.NoError(t, traceErr, "%s %s %s %q", engineName, callerName, modeName, query)
						trace.assertProjection(t, e.project(caller).readable)
						require.Equal(t, querySHA256(r.Query), traced.Request.QuerySHA256)
						if traced.Request.WholeLookup {
							require.Nil(t, traced.Request.QueryVectorRef)
							require.Nil(t, traced.Request.ScanBodyVersions)
							require.Nil(t, traced.Request.ScanReducedVersions)
						} else {
							require.NotNil(t, traced.Request.QueryVectorRef)
							require.Len(t, *traced.Request.QueryVectorRef, 64)
							require.NotNil(t, traced.Request.ScanBodyVersions)
							require.NotNil(t, traced.Request.ScanReducedVersions)
						}
						response, searchErr := e.Search(t.Context(), r, caller)
						require.Equal(t, searchErr, traced.Err)
						require.Equal(t, response, traced.Response)
						require.Equal(t, responseBytes(t, response, searchErr), responseBytes(t, traced.Response, traced.Err))
						if previous != nil {
							require.ErrorIs(t, agree(*previous, response, searchErr), ErrTraceDisagreement)
						}
						for _, hit := range response.Hits {
							if hit.Score != nil {
								scored++
							}
							if hit.Lookup != nil {
								lookups++
							}
							if hit.Snippet != "" {
								snippets++
							}
						}
						if response.Abstain {
							abstained++
						}
						if traced.Err != nil || response.NextCursor == "" {
							break
						}
						previous = &traced
						r.Cursor = response.NextCursor
					}
				}
			}
		}
	}
	require.Positive(t, scored)
	require.Positive(t, snippets)
	require.Positive(t, lookups)
	require.Positive(t, abstained)
}

func TestTraceSearch_MatchesSearchErrorsOnFixture(t *testing.T) {
	base, _ := buildFixture(t, false)
	e, err := openFourFixture(t, base, fourWire(t))
	require.NoError(t, err)
	e.embedder = failedQuery{err: ErrUnavailable}
	for _, caller := range []Caller{fakeCaller(), fakeCaller("*")} {
		for _, filters := range []map[string][]string{nil, {"frameworks": {"fw-beta"}}} {
			r := Request{Query: "quartz", Filters: filters}
			traced, traceErr := e.TraceSearch(t.Context(), r, caller)
			require.Equal(t, ErrUnavailable, traceErr)
			require.Zero(t, traced)
		}
	}
}

type nthQueryFails struct {
	retrieval.Embedder
	fails, calls int
}

func (q *nthQueryFails) Embed(ctx context.Context, text string) (embedding.Vector, error) {
	q.calls++
	if q.calls == q.fails {
		return embedding.Vector{}, ErrUnavailable
	}
	return q.Embedder.Embed(ctx, text)
}

func TestTraceSearch_ReturnsAFailureOfOneSearch(t *testing.T) {
	base, _ := buildFixture(t, false)
	e, err := openFourFixture(t, base, fourWire(t))
	require.NoError(t, err)
	source := e.embedder
	for fails, want := range map[int]error{1: ErrUnavailable, 2: ErrUnavailable, 3: nil} {
		e.embedder = &nthQueryFails{Embedder: source, fails: fails}
		_, traceErr := e.TraceSearch(t.Context(), Request{Query: "quartz", Limit: 1}, fakeCaller())
		require.Equal(t, want, traceErr, fails)
	}
}

func TestTraceSearch_RejectsForcedDisagreementOnFixture(t *testing.T) {
	base, _ := buildFixture(t, false)
	e, err := openFourFixture(t, base, fourWire(t))
	require.NoError(t, err)
	r := Request{Query: "quartz", Limit: 1}
	traced, err := e.TraceSearch(t.Context(), r, fakeCaller())
	require.NoError(t, err)
	require.NotEmpty(t, traced.Response.Hits)
	response, err := e.Search(t.Context(), r, fakeCaller())
	require.NoError(t, err)
	require.NoError(t, agree(traced, response, nil))
	for _, change := range []func(*Response){
		func(r *Response) { r.Hits[0].Snippet += " invented" },
		func(r *Response) { score := *r.Hits[0].Score + 1; r.Hits[0].Score = &score },
		func(r *Response) { r.Hits[0].Handle = "fw:fw-beta:1#B-9" },
		func(r *Response) { r.Abstain = !r.Abstain },
	} {
		forced := response
		forced.Hits = slices.Clone(response.Hits)
		change(&forced)
		require.ErrorIs(t, agree(traced, forced, nil), ErrTraceDisagreement)
	}
	require.ErrorIs(t, agree(traced, response, ErrUnavailable), ErrTraceDisagreement)
}
