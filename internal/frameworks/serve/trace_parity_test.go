//go:build frameworksproof

package serve

import (
	"context"
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTraceSearch_MatchesSearchErrors(t *testing.T) {
	e := testEngine()
	public, entitled := fakeCaller(), fakeCaller("fw-alpha")
	open := Request{Query: "quartz"}
	validated, err := e.validate(open)
	require.NoError(t, err)
	for _, tc := range []struct {
		name            string
		caller, cursors Caller
	}{{"public", public, entitled}, {"entitled", entitled, public}} {
		t.Run(tc.name, func(t *testing.T) {
			for _, rc := range []struct {
				name    string
				request Request
				want    error
			}{
				{"open", open, ErrUnavailable},
				{"filtered", Request{Query: "quartz", Filters: map[string][]string{"frameworks": {"fw-beta"}, "versions": {"fw:fw-beta:1"}}}, ErrUnavailable},
				{"unknown filter", Request{Query: "quartz", Filters: map[string][]string{"unknown": {"value"}}}, ErrInvalidRequest},
				{"unknown framework", Request{Query: "quartz", Filters: map[string][]string{"frameworks": {"fw-absent"}}}, ErrInvalidRequest},
				{"blank query", Request{Query: " "}, ErrInvalidRequest},
				{"release", Request{Query: "quartz", Release: "20990102"}, ErrReleaseExpired},
				{"malformed cursor", Request{Query: "quartz", Cursor: "invented"}, ErrInvalidRequest},
				{"foreign cursor", Request{Query: "quartz", Cursor: e.encodeCursor(validated, e.project(tc.cursors), 1)}, ErrCursorExpired},
				{"own cursor", Request{Query: "quartz", Cursor: e.encodeCursor(validated, e.project(tc.caller), 1)}, ErrUnavailable},
			} {
				t.Run(rc.name, func(t *testing.T) {
					traced, traceErr := e.TraceSearch(context.Background(), rc.request, tc.caller)
					if !SearchRefused(context.Background(), rc.want) {
						require.Equal(t, rc.want, traceErr)
						require.Zero(t, traced)
						return
					}
					require.NoError(t, traceErr)
					response, searchErr := e.Search(context.Background(), rc.request, tc.caller)
					require.ErrorIs(t, searchErr, rc.want)
					require.Equal(t, searchErr, traced.Err)
					require.Equal(t, response, traced.Response)
					require.Equal(t, e.project(tc.caller).version, traced.Response.AccessSetVersion)
					require.Nil(t, traced.Order)
					require.Nil(t, traced.Threshold)
					require.Nil(t, traced.FirstCosine)
				})
			}
		})
	}
}

func consistentTrace() (SearchTrace, Response) {
	value := func(v float64) *float64 { return &v }
	ordinal := func(v int) *int { return &v }
	yes := func(v bool) *bool { return &v }
	str := func(v string) *string { return &v }
	s1, s2, s3 := 1.0/61, 1.0/62, 1.0/63
	vecRef := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	queryDigest := querySHA256("quartz")
	page := func() Response {
		return Response{
			Release: "20990101", AccessSetVersion: "invented", NextCursor: "invented-next",
			Frameworks: map[string]Framework{"fw:fw-beta:1": {Code: "fw-beta", Version: "1", Access: "free", Readable: true}},
			Hits:       []Hit{{Handle: "fw:fw-beta:1#B-2", Citation: "B-2", Kind: "control", Score: value(s2), Snippet: "Invented quartz safeguard."}},
		}
	}
	return SearchTrace{
		Response: page(),
		Recipe:   TraceRecipe{Version: 2, DenseDepth: 50, LexicalDepth: 50, K: 60, DenseWeight: 1, LexicalWeight: .5},
		Request: TraceRequest{
			Filters: map[string][]string{}, ReleaseBodyVersions: []string{"fw:fw-beta:1"}, ReleaseReducedVersions: []string{},
			ScanBodyVersions: []string{"fw:fw-beta:1"}, ScanReducedVersions: []string{},
			Path: "retrieval_2", Route: "ranked", QuerySHA256: queryDigest, QueryVectorRef: &vecRef, Statistics: str("shared"), Scan: str(traceScanReleaseWide),
		},
		Decision:    "answer",
		Threshold:   value(.5),
		FirstCosine: value(.9),
		Position:    1,
		Global: []TracedControl{
			{Handle: "fw:fw-beta:1#B-1", Free: true, TieKey: TracedTieKey{Order: []int{1}, Citation: "B-1"}, DenseChunk: ordinal(0), Cosine: value(.9), DenseRank: ordinal(1), DenseDepth: ordinal(50), LexicalDepth: 50, DenseKept: yes(true), DenseContribution: s1, Score: value(s1), Chunk: ordinal(0)},
			{Handle: "fw:fw-beta:1#B-2", Free: true, TieKey: TracedTieKey{Order: []int{2}, Citation: "B-2"}, DenseChunk: ordinal(2), Cosine: value(.8), DenseRank: ordinal(2), DenseDepth: ordinal(50), LexicalDepth: 50, DenseKept: yes(true), DenseContribution: s2, Score: value(s2), Chunk: ordinal(2)},
			{Handle: "fw:fw-beta:1#B-3", Free: true, TieKey: TracedTieKey{Order: []int{3}, Citation: "B-3"}, DenseChunk: ordinal(1), Cosine: value(.7), DenseRank: ordinal(3), DenseDepth: ordinal(50), LexicalDepth: 50, DenseKept: yes(true), DenseContribution: s3, Score: value(s3), Chunk: ordinal(1)},
		},
		Order: []TracedRank{
			{Handle: "fw:fw-beta:1#B-1", Score: value(s1), Cosine: value(.9), ChunkOrdinal: ordinal(0), FillSource: "global"},
			{Handle: "fw:fw-beta:1#B-2", Score: value(s2), Cosine: value(.8), ChunkOrdinal: ordinal(2), FillSource: "global"},
			{Handle: "fw:fw-beta:1#B-3", Score: value(s3), Cosine: value(.7), ChunkOrdinal: ordinal(1), FillSource: "global"},
		},
	}, page()
}

func lookupTrace() (SearchTrace, Response) {
	yes := true
	page := func() Response {
		return Response{Release: "20990101", AccessSetVersion: "invented", Hits: []Hit{{Handle: "fw:fw-beta:1#B-1", Lookup: &yes, Snippet: "Invented quartz."}}}
	}
	return SearchTrace{
		Response: page(),
		Recipe:   TraceRecipe{Version: 2, DenseDepth: 50, LexicalDepth: 50, K: 60, DenseWeight: 1, LexicalWeight: .5},
		Request: TraceRequest{
			Filters: map[string][]string{}, ReleaseBodyVersions: []string{"fw:fw-beta:1"}, ReleaseReducedVersions: []string{},
			Path: "retrieval_2", Route: "lookup", WholeLookup: true, QuerySHA256: querySHA256("fw-beta B-1"),
		},
		Lookup:   true,
		Decision: "answer",
		Order:    []TracedRank{{Handle: "fw:fw-beta:1#B-1", Lookup: true, FillSource: "lookup"}},
	}, page()
}

func TestTraceSearch_AcceptsAgreement(t *testing.T) {
	traced, response := consistentTrace()
	require.NoError(t, agree(traced, response, nil))
	traced, response = lookupTrace()
	require.NoError(t, agree(traced, response, nil))
	empty := Response{Release: "20990101", Abstain: true, Reason: "no_hits"}
	threshold, stats, scan := .5, "shared", traceScanReleaseWide
	vecRef := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	require.NoError(t, agree(SearchTrace{
		Response: empty,
		Recipe:   TraceRecipe{Version: 2, DenseDepth: 50, LexicalDepth: 50, K: 60, DenseWeight: 1, LexicalWeight: .5},
		Request: TraceRequest{
			Filters: map[string][]string{}, ReleaseBodyVersions: []string{"fw:fw-beta:1"}, ReleaseReducedVersions: []string{},
			ScanBodyVersions: []string{"fw:fw-beta:1"}, ScanReducedVersions: []string{},
			Path: "retrieval_2", Route: "ranked", QuerySHA256: querySHA256("quartz"), QueryVectorRef: &vecRef, Statistics: &stats, Scan: &scan,
		},
		Decision:  "abstain",
		Threshold: &threshold,
		Global:    []TracedControl{},
		Order:     []TracedRank{},
	}, empty, nil))
	failed := Response{Release: "20990101", AccessSetVersion: "invented"}
	require.NoError(t, agree(SearchTrace{Response: failed, Err: ErrUnavailable}, failed, ErrUnavailable))
}

func TestTraceSearch_RejectsDisagreement(t *testing.T) {
	value := func(v float64) *float64 { return &v }
	for _, tc := range []struct {
		name   string
		lookup bool
		change func(*SearchTrace, *Response) error
	}{
		{"search error", false, func(*SearchTrace, *Response) error { return ErrUnavailable }},
		{"trace error", false, func(s *SearchTrace, _ *Response) error { s.Err = ErrUnavailable; return nil }},
		{"other error", false, func(s *SearchTrace, _ *Response) error { s.Err = ErrRateLimited; return ErrUnavailable }},
		{"handle", false, func(_ *SearchTrace, r *Response) error { r.Hits[0].Handle = "fw:fw-beta:1#B-3"; return nil }},
		{"score", false, func(_ *SearchTrace, r *Response) error { r.Hits[0].Score = value(.031); return nil }},
		{"snippet", false, func(_ *SearchTrace, r *Response) error { r.Hits[0].Snippet = "Invented other."; return nil }},
		{"decision", false, func(_ *SearchTrace, r *Response) error { r.Abstain, r.Reason = true, "low_confidence"; return nil }},
		{"cursor", false, func(_ *SearchTrace, r *Response) error { r.NextCursor = ""; return nil }},
		{"page", false, func(_ *SearchTrace, r *Response) error { r.Hits = nil; return nil }},
		{"gaps", false, func(_ *SearchTrace, r *Response) error { r.Gaps = []Gap{{Kind: "invented"}}; return nil }},
		{"access", false, func(_ *SearchTrace, r *Response) error { r.AccessSetVersion = "other"; return nil }},
		{"order handle", false, func(s *SearchTrace, _ *Response) error { s.Order[1].Handle = "fw:fw-beta:1#B-9"; return nil }},
		{"order score", false, func(s *SearchTrace, _ *Response) error { s.Order[1].Score = value(.05); return nil }},
		{"order lookup", false, func(s *SearchTrace, _ *Response) error { s.Order[1].Lookup = true; return nil }},
		{"missing score", false, func(s *SearchTrace, _ *Response) error { s.Order[2].Score = nil; return nil }},
		{"missing chunk", false, func(s *SearchTrace, _ *Response) error { s.Order[0].ChunkOrdinal = nil; return nil }},
		{"position", false, func(s *SearchTrace, _ *Response) error { s.Position = 0; return nil }},
		{"truncated order", false, func(s *SearchTrace, _ *Response) error { s.Order = s.Order[:2]; return nil }},
		{"threshold missing", false, func(s *SearchTrace, _ *Response) error { s.Threshold = nil; return nil }},
		{"first cosine", false, func(s *SearchTrace, _ *Response) error { s.FirstCosine = value(.8); return nil }},
		{"nil leader cosine", false, func(s *SearchTrace, _ *Response) error { s.Order[0].Cosine = nil; return nil }},
		{"nil leader and first cosine", false, func(s *SearchTrace, _ *Response) error { s.Order[0].Cosine = nil; s.FirstCosine = nil; return nil }},
		{"nan first cosine", false, func(s *SearchTrace, _ *Response) error { s.FirstCosine = value(math.NaN()); return nil }},
		{"threshold above leader", false, func(s *SearchTrace, _ *Response) error { s.Threshold = value(.95); return nil }},
		{"abstain both", false, func(s *SearchTrace, r *Response) error {
			s.Response.Abstain, s.Response.Reason, r.Abstain, r.Reason = true, "low_confidence", true, "low_confidence"
			return nil
		}},
		{"lookup with threshold", false, func(s *SearchTrace, _ *Response) error { s.Lookup = true; return nil }},
		{"error with order", false, func(s *SearchTrace, _ *Response) error { s.Err = ErrUnavailable; return ErrUnavailable }},
		{"lookup ranked first", true, func(s *SearchTrace, _ *Response) error { s.Order[0].Lookup = false; return nil }},
		{"lookup score", true, func(s *SearchTrace, _ *Response) error { s.Order[0].Score = value(.1); return nil }},
		{"lookup abstains", true, func(s *SearchTrace, r *Response) error {
			s.Response.Abstain, s.Response.Reason, r.Abstain, r.Reason = true, "no_hits", true, "no_hits"
			return nil
		}},
		{"lookup cosine", true, func(s *SearchTrace, _ *Response) error { s.FirstCosine = value(.9); return nil }},
		{"ranked empty query sha256", false, func(s *SearchTrace, _ *Response) error { s.Request.QuerySHA256 = ""; return nil }},
		{"ranked non-hex query sha256", false, func(s *SearchTrace, _ *Response) error {
			s.Request.QuerySHA256 = "0123456789ABCDEF0123456789abcdef0123456789abcdef0123456789abcdef"
			return nil
		}},
		{"lookup empty query sha256", true, func(s *SearchTrace, _ *Response) error { s.Request.QuerySHA256 = ""; return nil }},
		{"lookup short query sha256", true, func(s *SearchTrace, _ *Response) error { s.Request.QuerySHA256 = "abcdef"; return nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			traced, response := consistentTrace()
			if tc.lookup {
				traced, response = lookupTrace()
			}
			searchErr := tc.change(&traced, &response)
			require.ErrorIs(t, agree(traced, response, searchErr), ErrTraceDisagreement)
		})
	}
}
