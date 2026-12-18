//go:build frameworksproof

package proof

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/stretchr/testify/require"
)

func strPtr(v string) *string { return &v }

func formerPinPool() FormerPoolIdentity {
	return FormerPoolIdentity{
		Release: "20990101",
		Versions: []FormerVersionIdentity{
			{
				Code: "fw-alpha", Version: "2", Handle: "fw:fw-alpha:2", Access: "licensed", Released: strPtr("2099-01-02"), Ordinal: 1,
				Aliases: []string{"Alpha", "Édition", "Overlap Two", "Same"},
				Controls: []FormerControlIdentity{
					{Handle: "fw:fw-alpha:2#A-1", Norm: "A-1"},
					{Handle: "fw:fw-alpha:2#A-1(2)", Norm: "A-1(2)"},
					{Handle: "fw:fw-alpha:2#A-1%21", Norm: "A-1!"},
				},
			},
			{
				Code: "fw-alpha", Version: "1", Handle: "fw:fw-alpha:1", Access: "licensed", Released: strPtr("2099-01-01"), Ordinal: 1,
				Aliases: []string{"Alpha", "Édition", "Overlap Two", "Same"},
				Controls: []FormerControlIdentity{
					{Handle: "fw:fw-alpha:1#A-1", Norm: "A-1"},
					{Handle: "fw:fw-alpha:1#A-1(2)", Norm: "A-1(2)"},
					{Handle: "fw:fw-alpha:1#A-3", Norm: "A-3"},
				},
			},
			{
				Code: "fw-beta", Version: "1", Handle: "fw:fw-beta:1", Access: "free", Released: strPtr("2099-01-01"), Ordinal: 1,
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

func formerRecipe2Trace(query string, filters map[string][]string, order []serve.TracedRank, threshold float64) *serve.SearchTrace {
	normFilters := map[string][]string{}
	for k, vals := range filters {
		if len(vals) > 0 {
			cp := slices.Clone(vals)
			slices.Sort(cp)
			normFilters[k] = slices.Compact(cp)
		}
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
		Response: serve.Response{Release: "20990101"},
		Recipe:   serve.TraceRecipe{Version: 2, DenseDepth: 50, LexicalDepth: 50, K: 60, DenseWeight: 1, LexicalWeight: .5},
		Request: serve.TraceRequest{
			Filters:                normFilters,
			ReleaseBodyVersions:    []string{"fw:fw-beta:1"},
			ReleaseReducedVersions: []string{"fw:fw-alpha:2", "fw:fw-alpha:1"},
			ScanBodyVersions:       []string{"fw:fw-beta:1"},
			ScanReducedVersions:    []string{"fw:fw-alpha:2", "fw:fw-alpha:1"},
			Path:                   "retrieval_2",
			Route:                  "ranked",
			QuerySHA256:            FormerQuerySHA256(query),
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

func mustCaptureFormer(t *testing.T, caseID, caller string, req serve.Request, trace *serve.SearchTrace, pool FormerPoolIdentity) FormerCapturedRequest {
	t.Helper()
	captured, err := CaptureFormerRequest(FormerCase{ID: caseID, Query: req.Query}, caller, req, trace, pool)
	require.NoError(t, err)
	return captured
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
			trace := formerRecipe2Trace(tc.query, tc.filters, baseOrder, .5)
			captured := mustCaptureFormer(t, "case-1", FormerCallerFreeOnly, serve.Request{Query: tc.query, Filters: tc.filters}, trace, pool)
			row, err := ReplayFormerRouting(captured, pool)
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

func TestFormerRouting_NewestMatchIgnoresInputOrder(t *testing.T) {
	fPtr := func(v float64) *float64 { return &v }
	iPtr := func(v int) *int { return &v }
	order := []serve.TracedRank{
		{Handle: "fw:fw-alpha:1#A-3", Score: fPtr(.025), Cosine: fPtr(.4), ChunkOrdinal: iPtr(0), FillSource: "global"},
	}
	v1 := FormerVersionIdentity{
		Code: "fw-alpha", Version: "1", Handle: "fw:fw-alpha:1", Access: "licensed", Released: strPtr("2099-01-01"), Ordinal: 1,
		Controls: []FormerControlIdentity{{Handle: "fw:fw-alpha:1#A-1", Norm: "A-1"}, {Handle: "fw:fw-alpha:1#A-3", Norm: "A-3"}},
	}
	v2 := FormerVersionIdentity{
		Code: "fw-alpha", Version: "2", Handle: "fw:fw-alpha:2", Access: "licensed", Released: strPtr("2099-01-02"), Ordinal: 1,
		Controls: []FormerControlIdentity{{Handle: "fw:fw-alpha:2#A-1", Norm: "A-1"}},
	}
	beta := FormerVersionIdentity{
		Code: "fw-beta", Version: "1", Handle: "fw:fw-beta:1", Access: "free", Released: strPtr("2099-01-01"), Ordinal: 1,
		Controls: []FormerControlIdentity{{Handle: "fw:fw-beta:1#B-1", Norm: "B-1"}},
	}
	for _, tc := range []struct {
		name     string
		versions []FormerVersionIdentity
		want     string
	}{
		{"v1 before v2 by date", []FormerVersionIdentity{v1, v2, beta}, "fw:fw-alpha:2#A-1"},
		{"v2 before v1 by date", []FormerVersionIdentity{v2, v1, beta}, "fw:fw-alpha:2#A-1"},
		{
			"same date ordinal 1 before ordinal 2",
			[]FormerVersionIdentity{
				{Code: "fw-alpha", Version: "1", Handle: "fw:fw-alpha:1", Access: "licensed", Released: strPtr("2099-01-02"), Ordinal: 1, Controls: v1.Controls},
				{Code: "fw-alpha", Version: "2", Handle: "fw:fw-alpha:2", Access: "licensed", Released: strPtr("2099-01-02"), Ordinal: 2, Controls: v2.Controls},
				beta,
			},
			"fw:fw-alpha:2#A-1",
		},
		{
			"same date ordinal 2 before ordinal 1",
			[]FormerVersionIdentity{
				{Code: "fw-alpha", Version: "2", Handle: "fw:fw-alpha:2", Access: "licensed", Released: strPtr("2099-01-02"), Ordinal: 2, Controls: v2.Controls},
				{Code: "fw-alpha", Version: "1", Handle: "fw:fw-alpha:1", Access: "licensed", Released: strPtr("2099-01-02"), Ordinal: 1, Controls: v1.Controls},
				beta,
			},
			"fw:fw-alpha:2#A-1",
		},
		{
			"undated before dated keeps dated first",
			[]FormerVersionIdentity{
				{Code: "fw-alpha", Version: "2", Handle: "fw:fw-alpha:2", Access: "licensed", Released: nil, Ordinal: 9, Controls: v2.Controls},
				{Code: "fw-alpha", Version: "1", Handle: "fw:fw-alpha:1", Access: "licensed", Released: strPtr("2099-01-01"), Ordinal: 1, Controls: v1.Controls},
				beta,
			},
			"fw:fw-alpha:1#A-1",
		},
		{
			"dated before undated keeps dated first",
			[]FormerVersionIdentity{
				{Code: "fw-alpha", Version: "1", Handle: "fw:fw-alpha:1", Access: "licensed", Released: strPtr("2099-01-01"), Ordinal: 1, Controls: v1.Controls},
				{Code: "fw-alpha", Version: "2", Handle: "fw:fw-alpha:2", Access: "licensed", Released: nil, Ordinal: 9, Controls: v2.Controls},
				beta,
			},
			"fw:fw-alpha:1#A-1",
		},
		{
			"two undated ordinal 1 before ordinal 2",
			[]FormerVersionIdentity{
				{Code: "fw-alpha", Version: "1", Handle: "fw:fw-alpha:1", Access: "licensed", Released: nil, Ordinal: 1, Controls: v1.Controls},
				{Code: "fw-alpha", Version: "2", Handle: "fw:fw-alpha:2", Access: "licensed", Released: nil, Ordinal: 2, Controls: v2.Controls},
				beta,
			},
			"fw:fw-alpha:2#A-1",
		},
		{
			"two undated ordinal 2 before ordinal 1",
			[]FormerVersionIdentity{
				{Code: "fw-alpha", Version: "2", Handle: "fw:fw-alpha:2", Access: "licensed", Released: nil, Ordinal: 2, Controls: v2.Controls},
				{Code: "fw-alpha", Version: "1", Handle: "fw:fw-alpha:1", Access: "licensed", Released: nil, Ordinal: 1, Controls: v1.Controls},
				beta,
			},
			"fw:fw-alpha:2#A-1",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pool := FormerPoolIdentity{Release: "20990101", Versions: tc.versions}
			trace := formerRecipe2Trace("explain fw-alpha A-1?", nil, order, .5)
			captured := mustCaptureFormer(t, "case-ord", FormerCallerFreeOnly, serve.Request{Query: "explain fw-alpha A-1?"}, trace, pool)
			row, err := ReplayFormerRouting(captured, pool)
			require.NoError(t, err)
			require.Equal(t, "pins", *row.Route)
			require.Equal(t, tc.want, row.Order[0])
		})
	}
}

func TestFormerReplay_RejectsInputMismatches(t *testing.T) {
	pool := formerPinPool()
	fPtr := func(v float64) *float64 { return &v }
	iPtr := func(v int) *int { return &v }
	baseOrder := []serve.TracedRank{
		{Handle: "fw:fw-alpha:2#A-1", Score: fPtr(.025), Cosine: fPtr(.8), ChunkOrdinal: iPtr(0), FillSource: "global"},
	}
	baseCase := func(fullCaller bool) (FormerCapturedRequest, FormerPoolIdentity) {
		trace := formerRecipe2Trace("explain fw-alpha A-1?", nil, baseOrder, .5)
		if fullCaller {
			trace.Request.ReleaseBodyVersions = []string{"fw:fw-beta:1", "fw:fw-alpha:2", "fw:fw-alpha:1"}
			trace.Request.ReleaseReducedVersions = []string{}
			trace.Request.ScanBodyVersions = slices.Clone(trace.Request.ReleaseBodyVersions)
			trace.Request.ScanReducedVersions = []string{}
		}
		trace.Global = editionTracedControls(false, []editionItem{
			{"fw:fw-alpha:2#A-1", false, 0, 1, .8, 5, 0, 0},
			{"fw:fw-alpha:1#A-1", false, 1, 1, .7, 4, 0, 0},
			{"fw:fw-beta:1#1.1", true, 2, 1, .6, 3, 0, 0},
		})
		p := FormerPoolIdentity{Release: pool.Release, Versions: slices.Clone(pool.Versions)}
		caller := FormerCallerFreeOnly
		if fullCaller {
			caller = FormerCallerFull
		}
		captured := mustCaptureFormer(t, "case-bind", caller, serve.Request{Query: "explain fw-alpha A-1?"}, trace, p)
		return captured, p
	}
	wholeLookupTrace := func(query string) *serve.SearchTrace {
		return &serve.SearchTrace{
			Response: serve.Response{Release: "20990101"},
			Recipe:   serve.TraceRecipe{Version: 2, DenseDepth: 50, LexicalDepth: 50, K: 60, DenseWeight: 1, LexicalWeight: .5},
			Request: serve.TraceRequest{
				Filters: map[string][]string{}, ReleaseBodyVersions: []string{"fw:fw-beta:1"}, ReleaseReducedVersions: []string{"fw:fw-alpha:2", "fw:fw-alpha:1"},
				Path: "retrieval_2", Route: "lookup", WholeLookup: true, QuerySHA256: FormerQuerySHA256(query),
			},
			Lookup:   true,
			Decision: "answer",
			Order:    []serve.TracedRank{{Handle: "fw:fw-alpha:2#A-1", Lookup: true, FillSource: "lookup"}},
		}
	}
	t.Run("capture", func(t *testing.T) {
		_, captureErr := CaptureFormerRequest(FormerCase{ID: "case-lookup", Query: "fw-alpha A-3"}, FormerCallerFreeOnly, serve.Request{Query: "fw-alpha A-3"}, wholeLookupTrace("fw-alpha A-1"), pool)
		require.ErrorIs(t, captureErr, ErrFormerReplayTrace)
		otherReleasePool := FormerPoolIdentity{Release: "20990102", Versions: slices.Clone(pool.Versions)}
		_, captureErr = CaptureFormerRequest(FormerCase{ID: "case-lookup", Query: "fw-alpha A-1"}, FormerCallerFreeOnly, serve.Request{Query: "fw-alpha A-1"}, wholeLookupTrace("fw-alpha A-1"), otherReleasePool)
		require.ErrorIs(t, captureErr, ErrFormerReplayTrace)
	})
	for _, replay := range []struct {
		name string
		fn   func(FormerCapturedRequest, FormerPoolIdentity) (FormerDiagnosticRow, error)
	}{
		{"routing", ReplayFormerRouting},
		{"fusion", ReplayFormerFusion},
	} {
		t.Run(replay.name, func(t *testing.T) {
			capFree, poolFree := baseCase(false)
			freeKey, err := capFree.Key(poolFree)
			require.NoError(t, err)
			require.Equal(t, FormerCallerFreeOnly, freeKey.Caller)
			require.Equal(t, FormerModeOpen, freeKey.Mode)
			_, err = replay.fn(capFree, poolFree)
			require.NoError(t, err)

			capFull, poolFull := baseCase(true)
			fullKey, err := capFull.Key(poolFull)
			require.NoError(t, err)
			require.Equal(t, FormerCallerFull, fullKey.Caller)
			_, err = replay.fn(capFull, poolFull)
			require.NoError(t, err)

			t.Run("all-free pool keeps distinct keys for both callers", func(t *testing.T) {
				allFreePool := FormerPoolIdentity{
					Release: "20990101",
					Versions: []FormerVersionIdentity{
						{Code: "fw-beta", Version: "1", Handle: "fw:fw-beta:1", Access: "free", Released: strPtr("2099-01-01"), Ordinal: 1,
							Controls: []FormerControlIdentity{{Handle: "fw:fw-beta:1#B-1", Norm: "B-1"}}},
					},
				}
				trace := formerRecipe2Trace("quartz", nil, []serve.TracedRank{
					{Handle: "fw:fw-beta:1#B-1", Score: fPtr(.025), Cosine: fPtr(.8), ChunkOrdinal: iPtr(0), FillSource: "global"},
				}, .5)
				trace.Request.ReleaseBodyVersions = []string{"fw:fw-beta:1"}
				trace.Request.ReleaseReducedVersions = []string{}
				trace.Request.ScanBodyVersions = []string{"fw:fw-beta:1"}
				trace.Request.ScanReducedVersions = []string{}
				trace.Global = editionTracedControls(false, []editionItem{
					{"fw:fw-beta:1#B-1", true, 0, 1, .8, 5, 0, 0},
				})
				req := serve.Request{Query: "quartz"}
				freeCap := mustCaptureFormer(t, "case-free", FormerCallerFreeOnly, req, trace, allFreePool)
				fullCap := mustCaptureFormer(t, "case-free", FormerCallerFull, req, trace, allFreePool)
				kFree, err := freeCap.Key(allFreePool)
				require.NoError(t, err)
				kFull, err := fullCap.Key(allFreePool)
				require.NoError(t, err)
				require.Equal(t, FormerCallerFreeOnly, kFree.Caller)
				require.Equal(t, FormerCallerFull, kFull.Caller)
				require.NotEqual(t, kFree.RequestKeyString(), kFull.RequestKeyString())
				require.NotEqual(t, kFree.TraceKeyString(), kFull.TraceKeyString())
				freeRow, err := replay.fn(freeCap, allFreePool)
				require.NoError(t, err)
				fullRow, err := replay.fn(fullCap, allFreePool)
				require.NoError(t, err)
				require.Equal(t, kFree.RequestKeyString(), freeRow.RequestKey)
				require.Equal(t, kFull.RequestKeyString(), fullRow.RequestKey)
				require.NotEqual(t, freeRow.RequestKey, fullRow.RequestKey)
				require.NotEqual(t, freeRow.SourceTraceKeys, fullRow.SourceTraceKeys)
				switched := freeCap
				switched.Caller = FormerCallerFull
				kSwitched, err := switched.Key(allFreePool)
				require.NoError(t, err)
				require.Equal(t, kFull.RequestKeyString(), kSwitched.RequestKeyString())
				require.NotEqual(t, kFree.RequestKeyString(), kSwitched.RequestKeyString())
				switchedRow, err := replay.fn(switched, allFreePool)
				require.NoError(t, err)
				require.Equal(t, fullRow.RequestKey, switchedRow.RequestKey)
				require.NotEqual(t, freeRow.RequestKey, switchedRow.RequestKey)
				bad := freeCap
				bad.Caller = "entitled"
				_, err = bad.Key(allFreePool)
				require.ErrorIs(t, err, ErrFormerReplayTrace)
				_, err = replay.fn(bad, allFreePool)
				require.ErrorIs(t, err, ErrFormerReplayTrace)
			})
			t.Run("full-access trace under free-only caller", func(t *testing.T) {
				c, p := baseCase(true)
				c.Caller = FormerCallerFreeOnly
				_, err := replay.fn(c, p)
				require.ErrorIs(t, err, ErrFormerReplayTrace)
			})
			t.Run("free-only trace under full-access caller", func(t *testing.T) {
				c, p := baseCase(false)
				c.Caller = FormerCallerFull
				_, err := replay.fn(c, p)
				require.ErrorIs(t, err, ErrFormerReplayTrace)
			})
			for _, tc := range []struct {
				name   string
				mutate func(*FormerCapturedRequest, *FormerPoolIdentity)
			}{
				{"missing trace", func(c *FormerCapturedRequest, _ *FormerPoolIdentity) { c.Trace = nil }},
				{"trace error", func(c *FormerCapturedRequest, _ *FormerPoolIdentity) { c.Trace.Err = serve.ErrUnavailable }},
				{"release mismatch trace", func(c *FormerCapturedRequest, _ *FormerPoolIdentity) { c.Trace.Response.Release = "20990102" }},
				{"release mismatch request", func(c *FormerCapturedRequest, _ *FormerPoolIdentity) { c.Request.Release = "20990102" }},
				{"empty case id", func(c *FormerCapturedRequest, _ *FormerPoolIdentity) { c.Case.ID = "" }},
				{"case query mismatch request", func(c *FormerCapturedRequest, _ *FormerPoolIdentity) { c.Case.Query = "explain fw-alpha A-3?" }},
				{"negative trace position", func(c *FormerCapturedRequest, _ *FormerPoolIdentity) { c.Trace.Position = -1 }},
				{"position past order", func(c *FormerCapturedRequest, _ *FormerPoolIdentity) { c.Trace.Position = len(c.Trace.Order) + 1 }},
				{"recipe mismatch trace", func(c *FormerCapturedRequest, _ *FormerPoolIdentity) { c.Trace.Recipe.Version = 4 }},
				{"path mismatch trace", func(c *FormerCapturedRequest, _ *FormerPoolIdentity) { c.Trace.Request.Path = "licensed" }},
				{"query digest mismatch", func(c *FormerCapturedRequest, _ *FormerPoolIdentity) { c.Request.Query = "explain fw-alpha A-3?" }},
				{"trace query digest empty", func(c *FormerCapturedRequest, _ *FormerPoolIdentity) { c.Trace.Request.QuerySHA256 = "" }},
				{"trace query digest uppercase", func(c *FormerCapturedRequest, _ *FormerPoolIdentity) {
					c.Trace.Request.QuerySHA256 = strings.ToUpper(c.Trace.Request.QuerySHA256)
				}},
				{"partial licensed entitlement", func(c *FormerCapturedRequest, _ *FormerPoolIdentity) {
					c.Trace.Request.ReleaseBodyVersions = []string{"fw:fw-beta:1", "fw:fw-alpha:2"}
					c.Trace.Request.ReleaseReducedVersions = []string{"fw:fw-alpha:1"}
				}},
				{"free version reduced", func(c *FormerCapturedRequest, _ *FormerPoolIdentity) {
					c.Trace.Request.ReleaseBodyVersions = []string{"fw:fw-alpha:2"}
					c.Trace.Request.ReleaseReducedVersions = []string{"fw:fw-beta:1", "fw:fw-alpha:1"}
				}},
				{"pool release mismatch", func(_ *FormerCapturedRequest, p *FormerPoolIdentity) { p.Release = "20990102" }},
				{"pool empty release", func(_ *FormerCapturedRequest, p *FormerPoolIdentity) { p.Release = "" }},
				{"unknown caller", func(c *FormerCapturedRequest, _ *FormerPoolIdentity) { c.Caller = "other" }},
				{"pool bad access", func(_ *FormerCapturedRequest, p *FormerPoolIdentity) { p.Versions[0].Access = "other" }},
				{"pool missing version", func(_ *FormerCapturedRequest, p *FormerPoolIdentity) { p.Versions = p.Versions[:2] }},
				{"pool extra version", func(_ *FormerCapturedRequest, p *FormerPoolIdentity) {
					p.Versions = append(slices.Clone(p.Versions), FormerVersionIdentity{
						Code: "fw-gamma", Version: "1", Handle: "fw:fw-gamma:1", Access: "licensed", Released: strPtr("2099-01-01"), Ordinal: 1,
						Controls: []FormerControlIdentity{{Handle: "fw:fw-gamma:1#G-1", Norm: "G-1"}},
					})
				}},
				{"pool bad released date", func(_ *FormerCapturedRequest, p *FormerPoolIdentity) {
					p.Versions[0].Released = strPtr("not-a-date")
				}},
				{"pool zero ordinal", func(_ *FormerCapturedRequest, p *FormerPoolIdentity) {
					p.Versions[0].Ordinal = 0
				}},
				{"pool duplicate dated order key", func(_ *FormerCapturedRequest, p *FormerPoolIdentity) {
					p.Versions[1].Released = p.Versions[0].Released
					p.Versions[1].Ordinal = p.Versions[0].Ordinal
				}},
				{"pool duplicate undated order key", func(_ *FormerCapturedRequest, p *FormerPoolIdentity) {
					p.Versions[0].Released = nil
					p.Versions[1].Released = nil
					p.Versions[1].Ordinal = p.Versions[0].Ordinal
				}},
				{"filters mismatch request", func(c *FormerCapturedRequest, _ *FormerPoolIdentity) {
					c.Request.Filters = map[string][]string{"frameworks": {"fw-alpha"}}
				}},
				{"filters mismatch trace", func(c *FormerCapturedRequest, _ *FormerPoolIdentity) {
					c.Trace.Request.Filters = map[string][]string{"frameworks": {"fw-alpha"}}
				}},
				{"unknown filter framework", func(c *FormerCapturedRequest, _ *FormerPoolIdentity) {
					f := map[string][]string{"frameworks": {"fw-absent"}}
					c.Request.Filters, c.Trace.Request.Filters = f, f
				}},
			} {
				t.Run(tc.name, func(t *testing.T) {
					c, p := baseCase(false)
					tc.mutate(&c, &p)
					_, err := replay.fn(c, p)
					require.ErrorIs(t, err, ErrFormerReplayTrace)
				})
			}
			t.Run("whole lookup A-1 trace with A-3 request", func(t *testing.T) {
				trace := wholeLookupTrace("fw-alpha A-1")
				p := FormerPoolIdentity{Release: pool.Release, Versions: slices.Clone(pool.Versions)}
				valid := mustCaptureFormer(t, "case-lookup", FormerCallerFreeOnly, serve.Request{Query: "fw-alpha A-1"}, trace, p)
				_, err := replay.fn(valid, p)
				require.NoError(t, err)
				mismatched := FormerCapturedRequest{
					Case:    FormerCase{ID: "case-lookup", Query: "fw-alpha A-3"},
					Caller:  FormerCallerFreeOnly,
					Request: serve.Request{Query: "fw-alpha A-3"},
					Trace:   trace,
				}
				_, err = replay.fn(mismatched, p)
				require.ErrorIs(t, err, ErrFormerReplayTrace)
				matched := mismatched
				matched.Trace = wholeLookupTrace("fw-alpha A-3")
				_, err = replay.fn(matched, p)
				require.NoError(t, err)
			})
		})
	}
}

func TestFormerRouting_LookupFirst(t *testing.T) {
	pool := formerPinPool()
	lookupTrace := &serve.SearchTrace{
		Response: serve.Response{Release: "20990101"},
		Recipe:   serve.TraceRecipe{Version: 2, DenseDepth: 50, LexicalDepth: 50, K: 60, DenseWeight: 1, LexicalWeight: .5},
		Request: serve.TraceRequest{
			Filters: map[string][]string{}, ReleaseBodyVersions: []string{"fw:fw-beta:1"}, ReleaseReducedVersions: []string{"fw:fw-alpha:2", "fw:fw-alpha:1"},
			Path: "retrieval_2", Route: "lookup", WholeLookup: true, QuerySHA256: FormerQuerySHA256("fw-alpha A-1"),
		},
		Lookup:   true,
		Decision: "answer",
		Order: []serve.TracedRank{
			{Handle: "fw:fw-alpha:2#A-1", Lookup: true, FillSource: "lookup"},
			{Handle: "fw:fw-alpha:1#A-1", Lookup: true, FillSource: "lookup"},
		},
	}
	captured := mustCaptureFormer(t, "case-lookup", FormerCallerFreeOnly, serve.Request{Query: "fw-alpha A-1"}, lookupTrace, pool)
	for _, fn := range []func(FormerCapturedRequest, FormerPoolIdentity) (FormerDiagnosticRow, error){ReplayFormerRouting, ReplayFormerFusion} {
		row, err := fn(captured, pool)
		require.NoError(t, err)
		require.Equal(t, "lookup", *row.Route)
		require.Equal(t, []string{"fw:fw-alpha:2#A-1", "fw:fw-alpha:1#A-1"}, row.Order)
		require.Equal(t, "answer", *row.Decision)
		require.Nil(t, row.Leader.Cosine)
	}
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
		_, citation, _ := strings.Cut(it.handle, "#")
		c := serve.TracedControl{
			Handle:       it.handle,
			Free:         free,
			TieKey:       serve.TracedTieKey{VersionOrder: it.vOrder, Order: []int{it.cOrder}, Citation: citation},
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

func fusionPool(versions ...FormerVersionIdentity) FormerPoolIdentity {
	return FormerPoolIdentity{Release: "20990101", Versions: versions}
}

func TestFormerFusion_CompetitionTieBreaksDepthCutAndRestrictedFill(t *testing.T) {
	defaultPool := fusionPool(
		FormerVersionIdentity{Code: "fw-alpha", Version: "2", Handle: "fw:fw-alpha:2", Access: "licensed", Released: strPtr("2099-01-02"), Ordinal: 1},
		FormerVersionIdentity{Code: "fw-alpha", Version: "1", Handle: "fw:fw-alpha:1", Access: "licensed", Released: strPtr("2099-01-01"), Ordinal: 1},
		FormerVersionIdentity{Code: "fw-beta", Version: "1", Handle: "fw:fw-beta:1", Access: "free", Released: strPtr("2099-01-01"), Ordinal: 1},
	)
	allLicensedPool := fusionPool(
		FormerVersionIdentity{Code: "fw-alpha", Version: "2", Handle: "fw:fw-alpha:2", Access: "licensed", Released: strPtr("2099-01-02"), Ordinal: 1},
		FormerVersionIdentity{Code: "fw-alpha", Version: "1", Handle: "fw:fw-alpha:1", Access: "licensed", Released: strPtr("2099-01-01"), Ordinal: 1},
		FormerVersionIdentity{Code: "fw-beta", Version: "1", Handle: "fw:fw-beta:1", Access: "licensed", Released: strPtr("2099-01-01"), Ordinal: 1},
	)
	amberPool := fusionPool(
		FormerVersionIdentity{Code: "fw-alpha", Version: "2", Handle: "fw:fw-alpha:2", Access: "licensed", Released: strPtr("2099-01-02"), Ordinal: 1},
		FormerVersionIdentity{Code: "fw-amber", Version: "1", Handle: "fw:fw-amber:1", Access: "licensed", Released: strPtr("2099-01-01"), Ordinal: 1},
		FormerVersionIdentity{Code: "fw-beta", Version: "1", Handle: "fw:fw-beta:1", Access: "free", Released: strPtr("2099-01-01"), Ordinal: 1},
	)
	baseItems := []editionItem{
		{"fw:fw-alpha:2#C-1", false, 0, 0, 1.0, 6, 0, 0},
		{"fw:fw-alpha:1#C-2", false, 1, 1, .9, 5, 0, 0},
		{"fw:fw-beta:1#C-3", true, 2, 2, .8, 4, 0, 0},
		{"fw:fw-alpha:1#C-4", false, 1, 3, .7, 3, 0, 0},
		{"fw:fw-alpha:2#C-5", false, 0, 4, .6, 2, 0, 0},
		{"fw:fw-beta:1#C-6", true, 2, 5, .5, 1, 0, 0},
	}
	run := func(pool FormerPoolIdentity, filters map[string][]string, global, restricted []serve.TracedControl, dDepth, lDepth int, threshold float64) FormerDiagnosticRow {
		t.Helper()
		trace := formerRecipe2Trace("quartz", filters, []serve.TracedRank{}, threshold)
		body, reduced := []string{}, []string{}
		for _, v := range pool.Versions {
			if v.Access == "free" {
				body = append(body, v.Handle)
			} else {
				reduced = append(reduced, v.Handle)
			}
		}
		trace.Request.ReleaseBodyVersions, trace.Request.ReleaseReducedVersions = body, reduced
		trace.Recipe.DenseDepth, trace.Recipe.LexicalDepth = dDepth, lDepth
		trace.Global = global
		trace.Restricted = restricted
		captured := mustCaptureFormer(t, "case-f", FormerCallerFreeOnly, serve.Request{Query: "quartz", Filters: filters}, trace, pool)
		row, err := ReplayFormerFusion(captured, pool)
		require.NoError(t, err)
		return row
	}

	withFree := run(defaultPool, nil, editionTracedControls(false, baseItems), nil, 50, 50, .5)
	require.Equal(t, []string{
		"fw:fw-alpha:2#C-1", "fw:fw-alpha:1#C-2", "fw:fw-beta:1#C-3",
		"fw:fw-beta:1#C-6", "fw:fw-alpha:1#C-4", "fw:fw-alpha:2#C-5",
	}, withFree.Order)
	require.Equal(t, "answer", *withFree.Decision)
	require.Equal(t, 1.0, *withFree.Leader.Cosine)

	allLicensed := run(allLicensedPool, nil, editionTracedControls(true, baseItems), nil, 50, 50, .5)
	require.Equal(t, []string{
		"fw:fw-alpha:2#C-1", "fw:fw-alpha:1#C-2", "fw:fw-beta:1#C-3",
		"fw:fw-alpha:1#C-4", "fw:fw-alpha:2#C-5", "fw:fw-beta:1#C-6",
	}, allLicensed.Order)

	tieItems := []editionItem{
		{"fw:fw-alpha:2#C-1", false, 0, 0, .90, 7, 1, 2},
		{"fw:fw-amber:1#C-2", false, 1, 1, .90, 8, 0, 1},
		{"fw:fw-beta:1#C-3", true, 2, 2, .80, 6, 0, 0},
	}
	tieBM25 := run(amberPool, nil, editionTracedControls(false, tieItems), nil, 1, 1, .5)
	require.Equal(t, []string{"fw:fw-amber:1#C-2", "fw:fw-alpha:2#C-1"}, tieBM25.Order)

	tieItems[0].cosine = .95
	tieCosine := run(amberPool, nil, editionTracedControls(false, tieItems), nil, 1, 1, .5)
	require.Equal(t, []string{"fw:fw-alpha:2#C-1", "fw:fw-amber:1#C-2"}, tieCosine.Order)

	tieItems[0].cosine = .90
	tieItems[0].bm25 = 8
	tieOrder := run(amberPool, nil, editionTracedControls(false, tieItems), nil, 1, 1, .5)
	require.Equal(t, []string{"fw:fw-alpha:2#C-1", "fw:fw-amber:1#C-2"}, tieOrder.Order)

	fillFilter := map[string][]string{"versions": {"fw:fw-alpha:1"}}
	fillItems := []editionItem{
		{"fw:fw-beta:1#B-1", true, 2, 1, .99, 30, 0, 0},
		{"fw:fw-beta:1#B-2", true, 2, 2, .95, 20, 0, 0},
		{"fw:fw-alpha:2#A-1", false, 0, 1, .90, 0, 0, 0},
		{"fw:fw-alpha:1#C-1", false, 1, 1, .80, 1, 0, 0},
		{"fw:fw-alpha:1#C-3", false, 1, 3, .70, 15, 0, 0},
		{"fw:fw-alpha:1#C-2", false, 1, 2, .50, 40, 0, 0},
	}
	globalFill := editionTracedControls(false, fillItems)
	for i, c := range globalFill {
		require.Equal(t, i+1, *c.DenseRank)
	}
	restrictedFill := editionTracedControls(false, fillItems[3:])
	require.Equal(t, []int{1, 2, 3}, []int{*restrictedFill[0].DenseRank, *restrictedFill[1].DenseRank, *restrictedFill[2].DenseRank})
	require.Equal(t, []int{3, 2, 1}, []int{*restrictedFill[0].LexicalRank, *restrictedFill[1].LexicalRank, *restrictedFill[2].LexicalRank})

	filled := run(defaultPool, fillFilter, globalFill, restrictedFill, 2, 2, .6)
	require.Equal(t, []string{"fw:fw-alpha:1#C-2", "fw:fw-alpha:1#C-3", "fw:fw-alpha:1#C-1"}, filled.Order)
	require.Equal(t, "abstain", *filled.Decision)
	require.Equal(t, .50, *filled.Leader.Cosine)

	scores, err := formerRankEditions(serve.TraceRecipe{Version: 2, DenseDepth: 2, LexicalDepth: 2, K: 60, DenseWeight: 1, LexicalWeight: .5}, fillFilter, defaultPool, globalFill, restrictedFill)
	require.NoError(t, err)
	require.Len(t, scores, 3)
	require.InDelta(t, .5/61, scores[0].score, 1e-16)
	require.InDelta(t, 1.5/62, scores[1].score, 1e-16)
	require.InDelta(t, 1.0/61, scores[2].score, 1e-16)

	withLookupOnly := append(editionTracedControls(false, baseItems), serve.TracedControl{
		Handle: "fw:fw-alpha:2#C-99", TieKey: serve.TracedTieKey{VersionOrder: 0, Order: []int{99}, Citation: "C-99"}, LexicalDepth: 50,
	})
	rowWithLookupOnly := run(defaultPool, nil, withLookupOnly, nil, 50, 50, .5)
	require.Equal(t, withFree.Order, rowWithLookupOnly.Order)
}

func TestFormerFusion_RejectsMissingOrIncompleteRestrictedPass(t *testing.T) {
	pool := fusionPool(
		FormerVersionIdentity{Code: "fw-alpha", Version: "2", Handle: "fw:fw-alpha:2", Access: "licensed", Released: strPtr("2099-01-02"), Ordinal: 1},
		FormerVersionIdentity{Code: "fw-alpha", Version: "1", Handle: "fw:fw-alpha:1", Access: "licensed", Released: strPtr("2099-01-01"), Ordinal: 1},
		FormerVersionIdentity{Code: "fw-beta", Version: "1", Handle: "fw:fw-beta:1", Access: "free", Released: strPtr("2099-01-01"), Ordinal: 1},
	)
	filters := map[string][]string{"versions": {"fw:fw-alpha:1"}}
	items := []editionItem{
		{"fw:fw-beta:1#B-1", true, 2, 1, .95, 10, 0, 0},
		{"fw:fw-alpha:1#C-1", false, 1, 1, .80, 8, 0, 0},
		{"fw:fw-alpha:1#C-2", false, 1, 2, .70, 5, 0, 0},
	}
	global := editionTracedControls(false, items)
	independent := editionTracedControls(false, items[1:])
	for _, tc := range []struct {
		name       string
		restricted []serve.TracedControl
	}{
		{"dropped restricted pass", nil},
		{"incomplete restricted pass", independent[:1]},
		{"disallowed control in restricted pass", global},
	} {
		t.Run(tc.name, func(t *testing.T) {
			trace := formerRecipe2Trace("quartz", filters, []serve.TracedRank{}, .5)
			trace.Global = global
			trace.Restricted = tc.restricted
			captured := mustCaptureFormer(t, "case-r", FormerCallerFreeOnly, serve.Request{Query: "quartz", Filters: filters}, trace, pool)
			_, err := ReplayFormerFusion(captured, pool)
			require.ErrorIs(t, err, ErrFormerReplayTrace)
		})
	}
}

func TestFormerDiagnosticRow_ClosedCodecAndRefusals(t *testing.T) {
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
		{"non-handle in order", `{"source_releases":["20990101"],"recipe":2,"request_key":"r","variant":"fusion_only","source_trace_keys":["t"],"not_applicable":false,"reason":null,"order":["not-a-handle"],"leader":{"handle":"not-a-handle","cosine":0.9},"route":"ranked","decision":"answer"}`},
		{"version-only handle in order", `{"source_releases":["20990101"],"recipe":2,"request_key":"r","variant":"fusion_only","source_trace_keys":["t"],"not_applicable":false,"reason":null,"order":["fw:fw-alpha:2"],"leader":{"handle":"fw:fw-alpha:2","cosine":0.9},"route":"ranked","decision":"answer"}`},
		{"non-canonical escaping in order", `{"source_releases":["20990101"],"recipe":2,"request_key":"r","variant":"fusion_only","source_trace_keys":["t"],"not_applicable":false,"reason":null,"order":["fw:fw-alpha:2#A%2D1"],"leader":{"handle":"fw:fw-alpha:2#A%2D1","cosine":0.9},"route":"ranked","decision":"answer"}`},
	} {
		t.Run(bad.name, func(t *testing.T) {
			_, err := DecodeFormerDiagnosticRow([]byte(bad.raw))
			require.Error(t, err)
		})
	}
}
