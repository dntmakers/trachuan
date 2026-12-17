//go:build frameworksproof

package proof

import (
	"encoding/json"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/stretchr/testify/require"
)

func formerPinPool() FormerPoolIdentity {
	return FormerPoolIdentity{
		Versions: []FormerVersionIdentity{
			{
				Code: "fw-alpha", Version: "2", Handle: "fw:fw-alpha:2",
				Aliases: []string{"Alpha", "Édition", "Overlap Two", "Same"},
				Controls: []FormerControlIdentity{
					{Handle: "fw:fw-alpha:2#A-1", Norm: "A-1"},
					{Handle: "fw:fw-alpha:2#A-1(2)", Norm: "A-1(2)"},
					{Handle: "fw:fw-alpha:2#A-1%21", Norm: "A-1!"},
				},
			},
			{
				Code: "fw-alpha", Version: "1", Handle: "fw:fw-alpha:1",
				Aliases: []string{"Alpha", "Édition", "Overlap Two", "Same"},
				Controls: []FormerControlIdentity{
					{Handle: "fw:fw-alpha:1#A-1", Norm: "A-1"},
					{Handle: "fw:fw-alpha:1#A-1(2)", Norm: "A-1(2)"},
					{Handle: "fw:fw-alpha:1#A-3", Norm: "A-3"},
				},
			},
			{
				Code: "fw-beta", Version: "1", Handle: "fw:fw-beta:1",
				Aliases:      []string{"Alpha Extended", "Two Beta", "Same", "fw-alpha"},
				CISBenchmark: true,
				Controls: []FormerControlIdentity{
					{Handle: "fw:fw-beta:1#1.1", Norm: "1.1"},
					{Handle: "fw:fw-beta:1#1", Norm: "1"},
				},
			},
		},
	}
}

func formerRecipe2Trace(filters map[string][]string, order []serve.TracedRank, threshold float64) *serve.SearchTrace {
	if filters == nil {
		filters = map[string][]string{}
	}
	stats, scan, vecRef := "shared", "release_wide", strings.Repeat("a", 64)
	var firstCosine *float64
	decision := "answer"
	if len(order) == 0 {
		decision = "abstain"
	} else {
		c := *order[0].Cosine
		firstCosine = &c
		if c < threshold {
			decision = "abstain"
		}
	}
	return &serve.SearchTrace{
		Recipe: serve.TraceRecipe{Version: 2, DenseDepth: 50, LexicalDepth: 50, K: 60, DenseWeight: 1, LexicalWeight: .5},
		Request: serve.TraceRequest{
			Filters:                filters,
			ReleaseBodyVersions:    []string{"fw:fw-beta:1"},
			ReleaseReducedVersions: []string{"fw:fw-alpha:2", "fw:fw-alpha:1"},
			ScanBodyVersions:       []string{"fw:fw-beta:1"},
			ScanReducedVersions:    []string{"fw:fw-alpha:2", "fw:fw-alpha:1"},
			Path:                   "retrieval_2",
			Route:                  "ranked",
			QueryVectorRef:         &vecRef,
			Statistics:             &stats,
			Scan:                   &scan,
		},
		Decision:    decision,
		Global:      []serve.TracedControl{},
		Order:       order,
		FirstCosine: firstCosine,
		Threshold:   &threshold,
	}
}

func TestFormerRouting_PinRulesAndFallback(t *testing.T) {
	pool := formerPinPool()
	fPtr := func(v float64) *float64 { return &v }
	iPtr := func(v int) *int { return &v }
	baseOrder := []serve.TracedRank{
		{Handle: "fw:fw-alpha:1#A-3", Score: fPtr(.025), Cosine: fPtr(.4), ChunkOrdinal: iPtr(0), FillSource: "global"},
		{Handle: "fw:fw-alpha:2#A-1", Score: fPtr(.020), Cosine: fPtr(.3), ChunkOrdinal: iPtr(0), FillSource: "global"},
	}
	const alpha = "fw:fw-alpha:2#A-1"
	const beta = "fw:fw-beta:1#1.1"
	for _, tc := range []struct {
		query, want string
		filters     map[string][]string
	}{
		{"explain fw-alpha A-1?", alpha, nil},
		{"explain Alpha    A - 1,", alpha, nil},
		{"why e\u0301dition A-1:", alpha, nil},
		{"explain fw-alpha A-1!", "fw:fw-alpha:2#A-1%21", nil},
		{"explain fw-alpha A-1 ( 2 )?", "fw:fw-alpha:2#A-1(2)", nil},
		{"read fw-alpha A-1;", alpha, nil},
		{"read fw-alpha A-1.", alpha, nil},
		{"fw-alpha A-1. explain", alpha, nil},
		{"explain Alpha Extended 1 . 1", beta, nil},
		{"read Alpha Extended 1.1. next", beta, nil},
		{"fw-beta 1.", "", nil},
		{"explain fw-beta 1.", "fw:fw-beta:1#1", nil},
		{"explain fw-beta 01.1", "", nil},
		{"explain fw-beta 1.1.99", "", nil},
		{"explain fw-alpha A-01", "", nil},
		{"explain fw-alpha A-1 / 2", "", nil},
		{"explain fw-alpha A-1 . 9", "", nil},
		{"explain fw-alpha A-1. 9", "", nil},
		{"explain fw-alpha A-1 (3)", "", nil},
		{"explain fw-alpha A-1??", "", nil},
		{"explain fw-alpha A-1)", "", nil},
		{"explain fw-alpha\tA-1", "", nil},
		{"explain fw-alpha A", "", nil},
		{"explain fw-alpha A-1 and fw-beta", "", nil},
		{"explain Alpha A-1 and Alpha", "", nil},
		{"explain Overlap Two Beta 1.1", "", nil},
		{"explain Same A-1", "", map[string][]string{"frameworks": {"fw-alpha"}}},
		{"explain Alpha Extended A-1", "", nil},
		{"explain _fw-alpha A-1", "", nil},
		{"explain z-fw-alpha A-1", "", nil},
		{"explain ９fw-alpha A-1", "", nil},
		{"explain fw-alpha A-1?", "fw:fw-alpha:1#A-1", map[string][]string{"versions": {"fw:fw-alpha:1"}, "frameworks": {"fw-alpha"}}},
		{"explain fw-alpha A-1!", "", map[string][]string{"versions": {"fw:fw-alpha:1"}}},
		{"explain fw-alpha A-1?", "", map[string][]string{"frameworks": {"fw-beta"}}},
		{"explain fw-alpha A-1?", "", map[string][]string{"frameworks": {"fw-alpha"}, "versions": {"fw:fw-beta:1"}}},
	} {
		t.Run(tc.query, func(t *testing.T) {
			trace := formerRecipe2Trace(tc.filters, baseOrder, .5)
			row, err := ReplayFormerRouting(FormerRoutingInput{
				SourceRelease:  "20990101",
				RequestKey:     "req-1",
				SourceTraceKey: "trace-1",
				Query:          tc.query,
				Trace:          trace,
				Pool:           pool,
			})
			require.NoError(t, err)
			require.False(t, row.NotApplicable)
			require.Nil(t, row.Reason)
			require.Equal(t, FormerVariantRoutingOnly, row.Variant)
			if tc.want == "" {
				require.Equal(t, "ranked", *row.Route)
				require.Equal(t, []string{"fw:fw-alpha:1#A-3", "fw:fw-alpha:2#A-1"}, row.Order)
				require.Equal(t, "abstain", *row.Decision)
				require.NotNil(t, row.Leader)
				require.Equal(t, .4, *row.Leader.Cosine)
			} else {
				require.Equal(t, "pins", *row.Route)
				require.Equal(t, tc.want, row.Order[0])
				require.Equal(t, "answer", *row.Decision)
				require.NotNil(t, row.Leader)
				require.Equal(t, tc.want, row.Leader.Handle)
				require.Nil(t, row.Leader.Cosine)
				if tc.want == alpha {
					require.Equal(t, []string{alpha, "fw:fw-alpha:1#A-3"}, row.Order)
				} else {
					require.Equal(t, []string{tc.want, "fw:fw-alpha:1#A-3", alpha}, row.Order)
				}
			}
		})
	}
}

func TestFormerRouting_LookupAndErrors(t *testing.T) {
	pool := formerPinPool()
	lookupTrace := &serve.SearchTrace{
		Recipe: serve.TraceRecipe{Version: 2, DenseDepth: 50, LexicalDepth: 50, K: 60, DenseWeight: 1, LexicalWeight: .5},
		Request: serve.TraceRequest{
			Filters: map[string][]string{}, ReleaseBodyVersions: []string{"fw:fw-beta:1"}, ReleaseReducedVersions: []string{"fw:fw-alpha:2", "fw:fw-alpha:1"},
			Path: "retrieval_2", Route: "lookup", WholeLookup: true,
		},
		Lookup:   true,
		Decision: "answer",
		Order: []serve.TracedRank{
			{Handle: "fw:fw-alpha:2#A-1", Lookup: true, FillSource: "lookup"},
			{Handle: "fw:fw-alpha:1#A-1", Lookup: true, FillSource: "lookup"},
		},
	}
	row, err := ReplayFormerRouting(FormerRoutingInput{
		SourceRelease: "20990101", RequestKey: "req-lookup", SourceTraceKey: "trace-lookup",
		Query: "fw-alpha A-1", Trace: lookupTrace, Pool: pool,
	})
	require.NoError(t, err)
	require.Equal(t, "lookup", *row.Route)
	require.Equal(t, []string{"fw:fw-alpha:2#A-1", "fw:fw-alpha:1#A-1"}, row.Order)
	require.Equal(t, "answer", *row.Decision)
	require.Nil(t, row.Leader.Cosine)

	_, err = ReplayFormerRouting(FormerRoutingInput{
		SourceRelease: "20990101", RequestKey: "req-missing", SourceTraceKey: "trace-missing",
		Query: "explain fw-alpha A-1?", Pool: pool,
	})
	require.ErrorIs(t, err, ErrFormerReplayTrace)

	errTrace := &serve.SearchTrace{Err: serve.ErrUnavailable}
	_, err = ReplayFormerRouting(FormerRoutingInput{
		SourceRelease: "20990101", RequestKey: "req-err", SourceTraceKey: "trace-err",
		Query: "explain fw-alpha A-1?", Trace: errTrace, Pool: pool,
	})
	require.ErrorIs(t, err, ErrFormerReplayTrace)
}

type editionItem struct {
	handle string
	free   bool
	vOrder int
	cOrder int
	cosine float64
	bm25   float64
	dChunk int
	lChunk int
}

func editionTracedControls(allLicensed bool, items []editionItem) []serve.TracedControl {
	out := make([]serve.TracedControl, len(items))
	for i, it := range items {
		free := it.free && !allLicensed
		cos, dc := it.cosine, it.dChunk
		c := serve.TracedControl{
			Handle:       it.handle,
			Free:         free,
			TieKey:       serve.TracedTieKey{VersionOrder: it.vOrder, Order: []int{it.cOrder}, Citation: it.handle},
			DenseChunk:   &dc,
			Cosine:       &cos,
			LexicalDepth: 50,
		}
		if it.bm25 > 0 {
			bm, lc := it.bm25, it.lChunk
			c.BM25, c.LexicalChunk = &bm, &lc
		}
		out[i] = c
	}
	assignArmRanks(out)
	return out
}

func assignArmRanks(controls []serve.TracedControl) {
	n := len(controls)
	dIdx := make([]int, n)
	for i := range dIdx {
		dIdx[i] = i
	}
	lessTie := func(a, b serve.TracedTieKey) bool {
		if a.VersionOrder != b.VersionOrder {
			return a.VersionOrder < b.VersionOrder
		}
		if a.Order[0] != b.Order[0] {
			return a.Order[0] < b.Order[0]
		}
		return a.Citation < b.Citation
	}
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			a, b := controls[dIdx[i]], controls[dIdx[j]]
			if *b.Cosine > *a.Cosine || (*b.Cosine == *a.Cosine && lessTie(b.TieKey, a.TieKey)) {
				dIdx[i], dIdx[j] = dIdx[j], dIdx[i]
			}
		}
	}
	for rank, idx := range dIdx {
		r := rank + 1
		controls[idx].DenseRank = &r
	}
	var lIdx []int
	for i := range controls {
		if controls[i].BM25 != nil {
			lIdx = append(lIdx, i)
		}
	}
	for i := 0; i < len(lIdx); i++ {
		for j := i + 1; j < len(lIdx); j++ {
			a, b := controls[lIdx[i]], controls[lIdx[j]]
			if *b.BM25 > *a.BM25 || (*b.BM25 == *a.BM25 && lessTie(b.TieKey, a.TieKey)) {
				lIdx[i], lIdx[j] = lIdx[j], lIdx[i]
			}
		}
	}
	for rank, idx := range lIdx {
		r := rank + 1
		controls[idx].LexicalRank = &r
	}
}

func TestFormerFusion_CompetitionTieBreaksDepthCutAndRestrictedFill(t *testing.T) {
	baseItems := []editionItem{
		{"fw:fw-alpha:2#C-1", false, 0, 0, 1.0, 6, 0, 0},
		{"fw:fw-alpha:1#C-2", false, 1, 1, .9, 5, 0, 0},
		{"fw:fw-beta:1#C-3", true, 2, 2, .8, 4, 0, 0},
		{"fw:fw-alpha:1#C-4", false, 1, 3, .7, 3, 0, 0},
		{"fw:fw-alpha:2#C-5", false, 0, 4, .6, 2, 0, 0},
		{"fw:fw-beta:1#C-6", true, 2, 5, .5, 1, 0, 0},
	}
	run := func(global, restricted []serve.TracedControl, dDepth, lDepth int, threshold float64) FormerDiagnosticRow {
		t.Helper()
		trace := formerRecipe2Trace(nil, []serve.TracedRank{}, threshold)
		trace.Recipe.DenseDepth, trace.Recipe.LexicalDepth = dDepth, lDepth
		trace.Global = global
		trace.Restricted = restricted
		row, err := ReplayFormerFusion(FormerFusionInput{
			SourceRelease: "20990101", RequestKey: "req-f", SourceTraceKey: "trace-f", Trace: trace,
		})
		require.NoError(t, err)
		return row
	}

	withFree := run(editionTracedControls(false, baseItems), nil, 50, 50, .5)
	require.Equal(t, []string{
		"fw:fw-alpha:2#C-1", "fw:fw-alpha:1#C-2", "fw:fw-beta:1#C-3",
		"fw:fw-beta:1#C-6", "fw:fw-alpha:1#C-4", "fw:fw-alpha:2#C-5",
	}, withFree.Order)
	require.Equal(t, "answer", *withFree.Decision)
	require.Equal(t, 1.0, *withFree.Leader.Cosine)

	allLicensed := run(editionTracedControls(true, baseItems), nil, 50, 50, .5)
	require.Equal(t, []string{
		"fw:fw-alpha:2#C-1", "fw:fw-alpha:1#C-2", "fw:fw-beta:1#C-3",
		"fw:fw-alpha:1#C-4", "fw:fw-alpha:2#C-5", "fw:fw-beta:1#C-6",
	}, allLicensed.Order)

	tieItems := []editionItem{
		{"fw:fw-alpha:2#C-1", false, 0, 0, .90, 7, 1, 2},
		{"fw:fw-amber:1#C-2", false, 1, 1, .90, 8, 0, 1},
		{"fw:fw-beta:1#C-3", true, 2, 2, .80, 6, 0, 0},
	}
	tieBM25 := run(editionTracedControls(false, tieItems), nil, 1, 1, .5)
	require.Equal(t, []string{"fw:fw-amber:1#C-2", "fw:fw-alpha:2#C-1"}, tieBM25.Order)

	tieItems[0].cosine = .95
	tieCosine := run(editionTracedControls(false, tieItems), nil, 1, 1, .5)
	require.Equal(t, []string{"fw:fw-alpha:2#C-1", "fw:fw-amber:1#C-2"}, tieCosine.Order)

	tieItems[0].cosine = .90
	tieItems[0].bm25 = 8
	tieOrder := run(editionTracedControls(false, tieItems), nil, 1, 1, .5)
	require.Equal(t, []string{"fw:fw-alpha:2#C-1", "fw:fw-amber:1#C-2"}, tieOrder.Order)

	fillItems := append([]editionItem(nil), baseItems...)
	fillItems[2].cosine, fillItems[2].bm25 = 1.0, 0
	fillItems[3].cosine, fillItems[3].bm25 = .1, 10
	globalFill := editionTracedControls(false, fillItems)
	restrictedFill := []serve.TracedControl{globalFill[1], globalFill[3]}
	filled := run(globalFill, restrictedFill, 1, 1, .5)
	require.Equal(t, []string{"fw:fw-alpha:1#C-4", "fw:fw-alpha:1#C-2"}, filled.Order)
	require.Equal(t, "abstain", *filled.Decision)
	require.Equal(t, .1, *filled.Leader.Cosine)

	scores, err := formerRankEditions(serve.TraceRecipe{Version: 2, DenseDepth: 1, LexicalDepth: 1, K: 60, DenseWeight: 1, LexicalWeight: .5}, globalFill, restrictedFill)
	require.NoError(t, err)
	require.Len(t, scores, 2)
	require.InDelta(t, .5/61, scores[0].score, 1e-16)
	require.InDelta(t, 1.0/61, scores[1].score, 1e-16)

	withLookupOnly := append(editionTracedControls(false, baseItems), serve.TracedControl{
		Handle: "fw:fw-alpha:2#C-99", TieKey: serve.TracedTieKey{VersionOrder: 0, Order: []int{99}, Citation: "C-99"}, LexicalDepth: 50,
	})
	rowWithLookupOnly := run(withLookupOnly, nil, 50, 50, .5)
	require.Equal(t, withFree.Order, rowWithLookupOnly.Order)

	lookupTrace := &serve.SearchTrace{
		Recipe: serve.TraceRecipe{Version: 2, DenseDepth: 50, LexicalDepth: 50, K: 60, DenseWeight: 1, LexicalWeight: .5},
		Request: serve.TraceRequest{
			Filters: map[string][]string{}, Path: "retrieval_2", Route: "lookup", WholeLookup: true,
		},
		Lookup:   true,
		Decision: "answer",
		Order:    []serve.TracedRank{{Handle: "fw:fw-alpha:2#C-1", Lookup: true, FillSource: "lookup"}},
	}
	lookupRow, err := ReplayFormerFusion(FormerFusionInput{SourceRelease: "20990101", RequestKey: "req-l", SourceTraceKey: "trace-l", Trace: lookupTrace})
	require.NoError(t, err)
	require.Equal(t, "lookup", *lookupRow.Route)
	require.Equal(t, []string{"fw:fw-alpha:2#C-1"}, lookupRow.Order)
	require.Equal(t, "answer", *lookupRow.Decision)
	require.Nil(t, lookupRow.Leader.Cosine)

	_, err = ReplayFormerFusion(FormerFusionInput{SourceRelease: "20990101", RequestKey: "req-m", SourceTraceKey: "trace-m"})
	require.ErrorIs(t, err, ErrFormerReplayTrace)
	_, err = ReplayFormerFusion(FormerFusionInput{SourceRelease: "20990101", RequestKey: "req-e", SourceTraceKey: "trace-e", Trace: &serve.SearchTrace{Err: serve.ErrUnavailable}})
	require.ErrorIs(t, err, ErrFormerReplayTrace)
}

func TestFormerDiagnosticRow_ClosedCodecAndRefusals(t *testing.T) {
	strPtr := func(v string) *string { return &v }
	fPtr := func(v float64) *float64 { return &v }
	validRows := []FormerDiagnosticRow{
		{
			SourceReleases: []string{"20990101"}, Recipe: 2, RequestKey: "req-1", Variant: FormerVariantRoutingOnly,
			SourceTraceKeys: []string{"t-1"}, Order: []string{"fw:fw-alpha:2#A-1"},
			Leader: &FormerDiagnosticLeader{Handle: "fw:fw-alpha:2#A-1"}, Route: strPtr("pins"), Decision: strPtr("answer"),
		},
		{
			SourceReleases: []string{"20990101"}, Recipe: 2, RequestKey: "req-2", Variant: FormerVariantFusionOnly,
			SourceTraceKeys: []string{"t-2"}, Order: []string{"fw:fw-beta:1#B-1"},
			Leader: &FormerDiagnosticLeader{Handle: "fw:fw-beta:1#B-1", Cosine: fPtr(.8)}, Route: strPtr("ranked"), Decision: strPtr("answer"),
		},
		{
			SourceReleases: []string{"20990101"}, Recipe: 2, RequestKey: "req-3", Variant: FormerVariantFusionOnly,
			SourceTraceKeys: []string{"t-3"}, Order: []string{},
			Route: strPtr("ranked"), Decision: strPtr("abstain"),
		},
	}
	for _, reason := range []string{
		FormerReasonLookup, FormerReasonRouteChanged, FormerReasonProjectionChanged,
		FormerReasonNoSharedStatistics, FormerReasonNoCommonRequest,
	} {
		row, err := FormerNotApplicableRow([]string{"20990101"}, 2, "req-na", FormerVariantFusionOnly, []string{"t-na"}, reason)
		require.NoError(t, err)
		validRows = append(validRows, row)
	}
	for i, row := range validRows {
		raw, err := EncodeFormerDiagnosticRow(row)
		require.NoError(t, err, "row %d", i)
		decoded, err := DecodeFormerDiagnosticRow(raw)
		require.NoError(t, err, "row %d", i)
		require.Equal(t, row, decoded, "row %d", i)
	}

	rawNA, err := EncodeFormerDiagnosticRow(validRows[3])
	require.NoError(t, err)
	var naMap map[string]any
	require.NoError(t, json.Unmarshal(rawNA, &naMap))
	require.Nil(t, naMap["order"])
	require.Nil(t, naMap["leader"])
	require.Nil(t, naMap["route"])
	require.Nil(t, naMap["decision"])

	for _, bad := range []struct {
		name, raw string
	}{
		{"unknown field", `{"source_releases":["20990101"],"recipe":2,"request_key":"r","variant":"fusion_only","source_trace_keys":["t"],"not_applicable":true,"reason":"lookup","order":null,"leader":null,"route":null,"decision":null,"extra":1}`},
		{"missing field", `{"source_releases":["20990101"],"recipe":2,"request_key":"r","variant":"fusion_only","source_trace_keys":["t"],"not_applicable":true,"reason":"lookup","order":null,"leader":null,"route":null}`},
		{"duplicate key", `{"source_releases":["20990101"],"recipe":2,"recipe":2,"request_key":"r","variant":"fusion_only","source_trace_keys":["t"],"not_applicable":true,"reason":"lookup","order":null,"leader":null,"route":null,"decision":null}`},
		{"bad variant", `{"source_releases":["20990101"],"recipe":2,"request_key":"r","variant":"other","source_trace_keys":["t"],"not_applicable":true,"reason":"lookup","order":null,"leader":null,"route":null,"decision":null}`},
		{"bad reason", `{"source_releases":["20990101"],"recipe":2,"request_key":"r","variant":"fusion_only","source_trace_keys":["t"],"not_applicable":true,"reason":"other","order":null,"leader":null,"route":null,"decision":null}`},
		{"na null reason", `{"source_releases":["20990101"],"recipe":2,"request_key":"r","variant":"fusion_only","source_trace_keys":["t"],"not_applicable":true,"reason":null,"order":null,"leader":null,"route":null,"decision":null}`},
		{"na non-null order", `{"source_releases":["20990101"],"recipe":2,"request_key":"r","variant":"fusion_only","source_trace_keys":["t"],"not_applicable":true,"reason":"lookup","order":[],"leader":null,"route":null,"decision":null}`},
		{"applicable with reason", `{"source_releases":["20990101"],"recipe":2,"request_key":"r","variant":"fusion_only","source_trace_keys":["t"],"not_applicable":false,"reason":"lookup","order":[],"leader":null,"route":"ranked","decision":"abstain"}`},
		{"fusion with pins route", `{"source_releases":["20990101"],"recipe":2,"request_key":"r","variant":"fusion_only","source_trace_keys":["t"],"not_applicable":false,"reason":null,"order":["fw:fw-alpha:2#A-1"],"leader":{"handle":"fw:fw-alpha:2#A-1","cosine":null},"route":"pins","decision":"answer"}`},
		{"ranked nil cosine", `{"source_releases":["20990101"],"recipe":2,"request_key":"r","variant":"fusion_only","source_trace_keys":["t"],"not_applicable":false,"reason":null,"order":["fw:fw-alpha:2#A-1"],"leader":{"handle":"fw:fw-alpha:2#A-1","cosine":null},"route":"ranked","decision":"answer"}`},
		{"pins with cosine", `{"source_releases":["20990101"],"recipe":2,"request_key":"r","variant":"routing_only","source_trace_keys":["t"],"not_applicable":false,"reason":null,"order":["fw:fw-alpha:2#A-1"],"leader":{"handle":"fw:fw-alpha:2#A-1","cosine":0.9},"route":"pins","decision":"answer"}`},
		{"leader handle mismatch", `{"source_releases":["20990101"],"recipe":2,"request_key":"r","variant":"fusion_only","source_trace_keys":["t"],"not_applicable":false,"reason":null,"order":["fw:fw-alpha:2#A-1"],"leader":{"handle":"fw:fw-alpha:1#A-1","cosine":0.9},"route":"ranked","decision":"answer"}`},
		{"empty order answers", `{"source_releases":["20990101"],"recipe":2,"request_key":"r","variant":"fusion_only","source_trace_keys":["t"],"not_applicable":false,"reason":null,"order":[],"leader":null,"route":"ranked","decision":"answer"}`},
		{"recipe 3 rejected", `{"source_releases":["20990101"],"recipe":3,"request_key":"r","variant":"fusion_only","source_trace_keys":["t"],"not_applicable":true,"reason":"lookup","order":null,"leader":null,"route":null,"decision":null}`},
		{"bad release", `{"source_releases":["bad"],"recipe":2,"request_key":"r","variant":"fusion_only","source_trace_keys":["t"],"not_applicable":true,"reason":"lookup","order":null,"leader":null,"route":null,"decision":null}`},
		{"leader unknown field", `{"source_releases":["20990101"],"recipe":2,"request_key":"r","variant":"fusion_only","source_trace_keys":["t"],"not_applicable":false,"reason":null,"order":["fw:fw-alpha:2#A-1"],"leader":{"handle":"fw:fw-alpha:2#A-1","cosine":0.9,"extra":1},"route":"ranked","decision":"answer"}`},
	} {
		t.Run(bad.name, func(t *testing.T) {
			_, err := DecodeFormerDiagnosticRow([]byte(bad.raw))
			require.Error(t, err)
		})
	}
}
