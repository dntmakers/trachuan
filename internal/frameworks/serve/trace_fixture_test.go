//go:build frameworksproof

package serve

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func traceEngine(recipeVersion int) *Engine {
	e := &Engine{release: "20990101", key: []byte(strings.Repeat("s", 32)), recipe: rankRecipe(), partitions: map[int64]*partition{}}
	if recipeVersion == 4 {
		entitled := .5
		e.recipe.Version, e.recipe.Status, e.recipe.Abstention.EntitledThreshold = 4, "measured", &entitled
	}
	for i, v := range []struct {
		code, edition, access, prefix string
		count                         int
	}{
		{"fw-alpha", "2", "licensed", "A", 30}, {"fw-alpha", "1", "licensed", "A", 30},
		{"fw-beta", "1", "free", "B", 60}, {"fw-gamma", "1", "licensed", "G", 12},
	} {
		id := int64(i + 1)
		handle := "fw:" + v.code + ":" + v.edition
		e.versions = append(e.versions, version{id: id, ordinal: i, handle: handle, info: Framework{Code: v.code, Version: v.edition, Access: v.access}})
		part := &partition{handle: handle, controls: map[int64]*control{}, citations: map[string]*control{}}
		for n := 1; n <= v.count; n++ {
			citation := fmt.Sprintf("%s-%d", v.prefix, n)
			c := &control{id: id*1000 + int64(n), versionID: id, citation: citation, norm: citation, kind: "control", order: []int{n}}
			part.controls[c.id], part.citations[citation] = c, c
		}
		e.partitions[id] = part
	}
	return e
}

func inventChunks(scan map[int64]*control, p projection) []candidate {
	ids := make([]int64, 0, len(scan))
	for id := range scan {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	var chunks []candidate
	cosine, bm25 := 0.0, 0.0
	for k, id := range ids {
		if k%13 == 12 {
			continue
		}
		if k%10 != 5 {
			cosine = .95 - float64(k)/1000
		}
		if k%11 != 4 {
			bm25 = float64((k*37)%130 + 1)
		}
		lexical := bm25
		if k%7 == 3 {
			lexical = 0
		}
		c := scan[id]
		if p.allowed[c.versionID] {
			chunks = append(chunks,
				candidate{chunkID: id*10 + 2, controlID: id, versionID: c.versionID, ordinal: 2, length: 9, cosine: cosine - .2, bm25: lexical},
				candidate{chunkID: id * 10, controlID: id, versionID: c.versionID, ordinal: 0, length: 9, cosine: cosine})
		} else {
			chunks = append(chunks, candidate{chunkID: id * 10, controlID: id, versionID: c.versionID, ordinal: 0, length: 9, cosine: cosine, bm25: lexical})
		}
	}
	return chunks
}

var fixtureQueryVector = []float32{0.6, 0.8, 0, 0}

func expectedVectorRef(values []float32) string {
	h := sha256.New()
	var buf [4]byte
	for _, v := range values {
		binary.LittleEndian.PutUint32(buf[:], math.Float32bits(v))
		_, _ = h.Write(buf[:])
	}
	return hex.EncodeToString(h.Sum(nil))
}

func traceFixtureWithChunks(t *testing.T, e *Engine, caller Caller, request Request, buildChunks func(map[int64]*control, projection) []candidate) (SearchTrace, Response) {
	t.Helper()
	r, err := e.validate(request)
	require.NoError(t, err)
	p := e.project(caller)
	ids := e.selectVersions(r)
	if p.licensedPath {
		p = p.restrict(ids)
	}
	controls := e.controlsFor(ids)
	lookupHits := e.lookup(r.Query, controls)
	whole := len(lookupHits) > 0
	lookup := whole
	var pins []ranked
	var vector []float32
	var ranks rankResult
	scanControls := controls
	if whole {
		ranks = rankResult{hits: lookupHits}
	} else {
		if p.licensedPath {
			pins = e.terminalPins(r.Query, controls)
		} else {
			scanControls = e.controlsFor(e.selectVersions(Request{}))
		}
		vector = fixtureQueryVector
		chunks := buildChunks(scanControls, p)
		if p.licensedPath {
			ranks = e.rankLicensed(chunks, controls)
			ranks.hits = prependPins(pins, ranks.hits)
			lookup = len(pins) > 0
		} else {
			ranks = e.rankFiltered(chunks, scanControls, controls)
		}
	}
	run := searchRun{
		response: Response{Release: e.release, AccessSetVersion: p.version},
		request:  r, projection: p, ids: ids, pins: pins, vector: vector, ranks: ranks, lookup: lookup, whole: whole,
	}
	if !lookup {
		threshold := e.threshold(p.licensedPath)
		abstainBelow(&run.response, ranks.hits, threshold)
		run.threshold = threshold
	}
	versions := map[int64]version{}
	for _, v := range e.versions {
		versions[v.id] = v
	}
	page := ranks.hits[:min(len(ranks.hits), r.Limit)]
	for _, h := range page {
		c := scanControls[h.controlID]
		hit := Hit{Handle: controlHandle(versions[c.versionID], c), Citation: c.citation}
		if h.lookup {
			yes := true
			hit.Lookup = &yes
		} else {
			score := h.score
			hit.Score = &score
		}
		run.response.Hits = append(run.response.Hits, hit)
	}
	if len(page) < len(ranks.hits) {
		run.response.NextCursor = "invented-next"
	}
	traced := e.observe(run, nil)
	response := run.response
	response.Hits = slices.Clone(run.response.Hits)
	return traced, response
}

func traceFixture(t *testing.T, e *Engine, caller Caller, request Request) (SearchTrace, Response) {
	t.Helper()
	return traceFixtureWithChunks(t, e, caller, request, inventChunks)
}

type traceScenario struct {
	name    string
	recipe  int
	caller  Caller
	request Request
}

func traceScenarios() []traceScenario {
	filtered := map[string][]string{"frameworks": {"fw-alpha", "fw-gamma"}}
	return []traceScenario{
		{"two public open", 2, fakeCaller(), Request{Query: "quartz"}},
		{"two entitled filtered", 2, fakeCaller("*"), Request{Query: "quartz", Filters: filtered}},
		{"two lookup", 2, fakeCaller(), Request{Query: "fw-gamma G-1"}},
		{"four public open", 4, fakeCaller(), Request{Query: "quartz"}},
		{"four public filtered", 4, fakeCaller(), Request{Query: "quartz", Filters: filtered}},
		{"four entitled open", 4, fakeCaller("fw-gamma"), Request{Query: "quartz"}},
		{"four entitled filtered", 4, fakeCaller("*"), Request{Query: "quartz", Filters: filtered}},
		{"four pins", 4, fakeCaller("fw-gamma"), Request{Query: "Explain fw-alpha A-1?"}},
		{"four lookup", 4, fakeCaller("fw-gamma"), Request{Query: "fw-gamma G-1"}},
		{"four entitled free filter", 4, fakeCaller("fw-gamma"), Request{Query: "quartz", Filters: map[string][]string{"frameworks": {"fw-beta"}}}},
		{"four empty", 4, fakeCaller("fw-gamma"), Request{Query: "quartz", Filters: map[string][]string{"frameworks": {"fw-alpha"}, "versions": {"fw:fw-beta:1"}}}},
	}
}

func scenarioFixture(t *testing.T, name string) (*Engine, traceScenario, SearchTrace, Response) {
	t.Helper()
	for _, s := range traceScenarios() {
		if s.name == name {
			e := traceEngine(s.recipe)
			traced, response := traceFixture(t, e, s.caller, s.request)
			return e, s, traced, response
		}
	}
	t.Fatalf("missing scenario %s", name)
	return nil, traceScenario{}, SearchTrace{}, Response{}
}

func scenarioTrace(t *testing.T, name string) (SearchTrace, Response) {
	t.Helper()
	_, _, traced, response := scenarioFixture(t, name)
	return traced, response
}

func TestTraceRules_AcceptRecipeFixtures(t *testing.T) {
	seen := map[string]bool{}
	for _, s := range traceScenarios() {
		t.Run(s.name, func(t *testing.T) {
			e := traceEngine(s.recipe)
			traced, response := traceFixture(t, e, s.caller, s.request)
			require.NoError(t, e.agreeTrace(traced, s.request, s.caller, response, nil))
			require.Equal(t, querySHA256(s.request.Query), traced.Request.QuerySHA256)
			otherReq := s.request
			otherReq.Query += " other"
			require.ErrorIs(t, e.agreeTrace(traced, otherReq, s.caller, response, nil), ErrTraceDisagreement)
			seen["route "+traced.Request.Route] = true
			seen["path "+traced.Request.Path] = true
			if traced.Restricted != nil {
				seen["restricted"] = true
			}
			if len(traced.Removed) > 0 {
				seen["removed"] = true
			}
			for _, pass := range [][]TracedControl{traced.Global, traced.Restricted} {
				for i, c := range pass {
					if c.DenseRank == nil {
						seen["lookup-only"] = true
						continue
					}
					if i > 0 && pass[i-1].Cosine != nil && *pass[i-1].Cosine == *c.Cosine {
						seen["dense tie"] = true
					}
					if c.BM25 == nil {
						seen["absent"] = true
						continue
					}
					for _, other := range pass {
						if other.Handle != c.Handle && other.BM25 != nil && *other.BM25 == *c.BM25 {
							seen["lexical tie"] = true
						}
					}
					rank := *c.LexicalRank
					if c.EffectiveRank != nil {
						rank = *c.EffectiveRank
						if *c.EffectiveRank >= *c.DenseRank {
							seen["credit l>=d"] = true
						}
					}
					seen[fmt.Sprintf("%s lexical %t", traced.Request.Path, rank <= 50)] = true
					if c.DenseKept != nil {
						seen[fmt.Sprintf("dense %t", *c.DenseKept)] = true
					}
				}
			}
			for _, f := range traced.Families {
				if f.Deferred != nil && *f.Deferred {
					seen["deferred"] = true
				}
				if f.Capped != nil && *f.Capped {
					seen["capped"] = true
				}
			}
		})
	}
	keys := make([]string, 0, len(seen))
	for key := range seen {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	require.Equal(t, []string{
		"absent", "capped", "credit l>=d", "deferred", "dense false", "dense tie", "dense true", "lexical tie",
		"licensed lexical false", "licensed lexical true", "lookup-only", "path licensed", "path retrieval_2", "removed", "restricted",
		"retrieval_2 lexical false", "retrieval_2 lexical true", "route lookup", "route pins", "route ranked",
	}, keys)
}

func TestTraceRules_RecordsCutsAtBothDepths(t *testing.T) {
	wantRef := expectedVectorRef(fixtureQueryVector)
	traced, _ := scenarioTrace(t, "two public open")
	require.Len(t, traced.Global, 132)
	require.NotNil(t, traced.Request.QueryVectorRef)
	require.Equal(t, wantRef, *traced.Request.QueryVectorRef)
	seenLex50, seenLex51, seenLookupOnly := false, false, false
	for _, c := range traced.Global {
		require.NotNil(t, c.DenseDepth)
		require.Equal(t, 50, *c.DenseDepth)
		require.Equal(t, 50, c.LexicalDepth)
		if c.DenseRank == nil {
			seenLookupOnly = true
			require.Nil(t, c.DenseChunk)
			require.Nil(t, c.Cosine)
			require.Nil(t, c.DenseKept)
			require.Zero(t, c.DenseContribution)
			require.Nil(t, c.BM25)
			require.Nil(t, c.LexicalRank)
			require.Nil(t, c.LexicalChunk)
			require.Nil(t, c.LexicalKept)
			require.Zero(t, c.LexicalContribution)
			require.Nil(t, c.Score)
			require.Nil(t, c.Chunk)
			continue
		}
		switch *c.DenseRank {
		case 50:
			require.True(t, *c.DenseKept)
			require.Equal(t, 1.0/110, c.DenseContribution)
		case 51:
			require.False(t, *c.DenseKept)
			require.Zero(t, c.DenseContribution)
		}
		if c.LexicalRank == nil {
			require.Nil(t, c.LexicalKept)
			require.Nil(t, c.LexicalChunk)
			require.Zero(t, c.LexicalContribution)
			require.Nil(t, c.EffectiveRank)
			continue
		}
		switch *c.LexicalRank {
		case 50:
			seenLex50 = true
			require.True(t, *c.LexicalKept)
			require.Equal(t, .5/110, c.LexicalContribution)
		case 51:
			seenLex51 = true
			require.False(t, *c.LexicalKept)
			require.Zero(t, c.LexicalContribution)
		}
		require.Equal(t, *c.LexicalRank <= 50, *c.LexicalKept)
		require.Nil(t, c.Base)
		require.Nil(t, c.Floor)
		require.Nil(t, c.Credit)
		require.Nil(t, c.EffectiveRank)
		if !*c.DenseKept && !*c.LexicalKept {
			require.Nil(t, c.Score)
			require.Nil(t, c.Chunk)
		}
	}
	require.True(t, seenLex50)
	require.True(t, seenLex51)
	require.True(t, seenLookupOnly)
	require.Equal(t, "shared", *traced.Request.Statistics)
	require.Equal(t, traceScanReleaseWide, *traced.Request.Scan)
	require.Nil(t, traced.Request.Pins)
	require.Nil(t, traced.Families)
	require.Nil(t, traced.Cap)
	require.Nil(t, traced.Removed)
	require.Equal(t, []string{"fw:fw-beta:1"}, traced.Request.ReleaseBodyVersions)
	require.Equal(t, []string{"fw:fw-alpha:2", "fw:fw-alpha:1", "fw:fw-gamma:1"}, traced.Request.ReleaseReducedVersions)
	require.Equal(t, []string{"fw:fw-beta:1"}, traced.Request.ScanBodyVersions)
	require.Equal(t, []string{"fw:fw-alpha:2", "fw:fw-alpha:1", "fw:fw-gamma:1"}, traced.Request.ScanReducedVersions)

	licensed, _ := scenarioTrace(t, "four entitled open")
	require.Len(t, licensed.Global, 132)
	require.NotNil(t, licensed.Request.QueryVectorRef)
	require.Equal(t, wantRef, *licensed.Request.QueryVectorRef)
	require.Equal(t, "local", *licensed.Request.Statistics)
	require.Equal(t, traceScanReleaseWide, *licensed.Request.Scan)
	require.Equal(t, 100, *licensed.Cap)
	require.NotNil(t, licensed.Removed)
	require.Empty(t, licensed.Removed)
	require.NotNil(t, licensed.Request.Pins)
	require.Empty(t, licensed.Request.Pins)
	require.Equal(t, []string{"fw:fw-beta:1", "fw:fw-gamma:1"}, licensed.Request.ReleaseBodyVersions)
	require.Equal(t, []string{"fw:fw-alpha:2", "fw:fw-alpha:1"}, licensed.Request.ReleaseReducedVersions)
	require.Equal(t, []string{"fw:fw-beta:1", "fw:fw-gamma:1"}, licensed.Request.ScanBodyVersions)
	require.Equal(t, []string{"fw:fw-alpha:2", "fw:fw-alpha:1"}, licensed.Request.ScanReducedVersions)
	seenEff50, seenEff51 := false, false
	for _, c := range licensed.Global {
		require.Nil(t, c.DenseDepth)
		require.Nil(t, c.DenseKept)
		require.Equal(t, 50, c.LexicalDepth)
		if c.DenseRank == nil {
			require.Nil(t, c.Base)
			require.Nil(t, c.Floor)
			require.Nil(t, c.Credit)
			require.Nil(t, c.Score)
			require.Nil(t, c.Chunk)
			continue
		}
		require.Equal(t, *c.DenseChunk, *c.Chunk)
		require.Equal(t, *c.Base, c.DenseContribution)
		require.Equal(t, *c.Credit, c.LexicalContribution)
		require.NotNil(t, c.Floor)
		require.GreaterOrEqual(t, *c.Floor, *c.Base)
		if c.EffectiveRank != nil {
			switch *c.EffectiveRank {
			case 50:
				seenEff50 = true
				require.True(t, *c.LexicalKept)
			case 51:
				seenEff51 = true
				require.False(t, *c.LexicalKept)
				require.Zero(t, *c.Credit)
			}
		}
		if c.EffectiveRank == nil || *c.EffectiveRank > 50 || *c.EffectiveRank >= *c.DenseRank {
			require.Zero(t, *c.Credit)
		}
	}
	require.True(t, seenEff50)
	require.True(t, seenEff51)

	freeFiltered, _ := scenarioTrace(t, "four entitled free filter")
	require.Equal(t, "licensed", freeFiltered.Request.Path)
	require.Equal(t, "filtered", *freeFiltered.Request.Scan)
	require.Equal(t, []string{"fw:fw-beta:1", "fw:fw-gamma:1"}, freeFiltered.Request.ReleaseBodyVersions)
	require.Equal(t, []string{"fw:fw-alpha:2", "fw:fw-alpha:1"}, freeFiltered.Request.ReleaseReducedVersions)
	require.Equal(t, []string{"fw:fw-beta:1"}, freeFiltered.Request.ScanBodyVersions)
	require.NotNil(t, freeFiltered.Request.ScanReducedVersions)
	require.Empty(t, freeFiltered.Request.ScanReducedVersions)
	require.Len(t, freeFiltered.Global, 60)
	for _, c := range freeFiltered.Global {
		require.True(t, strings.HasPrefix(c.Handle, "fw:fw-beta:1#"))
	}

	empty, _ := scenarioTrace(t, "four empty")
	require.NotNil(t, empty.Global)
	require.Empty(t, empty.Global)
	require.NotNil(t, empty.Families)
	require.Empty(t, empty.Families)
	require.NotNil(t, empty.Order)
	require.Empty(t, empty.Order)
	require.NotNil(t, empty.Request.ScanBodyVersions)
	require.Empty(t, empty.Request.ScanBodyVersions)
	require.NotNil(t, empty.Request.ScanReducedVersions)
	require.Empty(t, empty.Request.ScanReducedVersions)
	require.Nil(t, empty.FirstCosine)
	require.NotNil(t, empty.Threshold)
	require.Equal(t, "abstain", empty.Decision)

	lookup, _ := scenarioTrace(t, "four lookup")
	require.True(t, lookup.Request.WholeLookup)
	require.Nil(t, lookup.Request.QueryVectorRef)
	require.Nil(t, lookup.Request.ScanBodyVersions)
	require.Nil(t, lookup.Request.ScanReducedVersions)
	require.Equal(t, []string{"fw:fw-beta:1", "fw:fw-gamma:1"}, lookup.Request.ReleaseBodyVersions)
	require.Equal(t, []string{"fw:fw-alpha:2", "fw:fw-alpha:1"}, lookup.Request.ReleaseReducedVersions)
	require.Nil(t, lookup.Global)
	require.Nil(t, lookup.Restricted)
	require.Nil(t, lookup.Families)
	require.Nil(t, lookup.Cap)
	require.Nil(t, lookup.Removed)
	require.Nil(t, lookup.Request.Pins)
	require.Nil(t, lookup.Request.Scan)
	require.Nil(t, lookup.Request.Statistics)
	require.Nil(t, lookup.Threshold)
	require.Nil(t, lookup.FirstCosine)
	require.Equal(t, "answer", lookup.Decision)
}

func TestTraceRules_RejectsRosterDropAndLexicalWithoutDense(t *testing.T) {
	for _, tc := range []struct {
		name, scenario string
		dropRestricted bool
	}{
		{"drop lookup-only from global r2", "two public open", false},
		{"drop lookup-only from global r4", "four entitled open", false},
		{"drop lookup-only from restricted r2", "two entitled filtered", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, s, traced, response := scenarioFixture(t, tc.scenario)
			require.NoError(t, e.agreeTrace(traced, s.request, s.caller, response, nil))
			drop := func(pass []TracedControl) []TracedControl {
				for i, c := range pass {
					if c.DenseRank == nil {
						return append(slices.Clone(pass[:i]), pass[i+1:]...)
					}
				}
				t.Fatal("missing lookup-only row")
				return pass
			}
			if tc.dropRestricted {
				traced.Restricted = drop(traced.Restricted)
			} else {
				traced.Global = drop(traced.Global)
			}
			require.ErrorIs(t, e.agreeTrace(traced, s.request, s.caller, response, nil), ErrTraceDisagreement)
		})
	}
	intPtr := func(v int) *int { return &v }
	floatPtr := func(v float64) *float64 { return &v }
	boolPtr := func(v bool) *bool { return &v }
	strPtr := func(v string) *string { return &v }
	s1 := 1.0 / 61
	sLex := .5 / 61
	vecRef := expectedVectorRef(fixtureQueryVector)
	response := Response{
		Release: "20990101", AccessSetVersion: "invented",
		Hits: []Hit{
			{Handle: "fw:fw-beta:1#B-1", Score: floatPtr(s1)},
			{Handle: "fw:fw-beta:1#B-2", Score: floatPtr(sLex)},
		},
	}
	traced := SearchTrace{
		Response: response,
		Recipe:   TraceRecipe{Version: 2, DenseDepth: 50, LexicalDepth: 50, K: 60, DenseWeight: 1, LexicalWeight: .5},
		Request: TraceRequest{
			Filters: map[string][]string{}, ReleaseBodyVersions: []string{"fw:fw-beta:1"}, ReleaseReducedVersions: []string{},
			ScanBodyVersions: []string{"fw:fw-beta:1"}, ScanReducedVersions: []string{},
			Path: "retrieval_2", Route: "ranked", QuerySHA256: querySHA256("quartz"), QueryVectorRef: &vecRef, Statistics: strPtr("shared"), Scan: strPtr(traceScanReleaseWide),
		},
		Decision:    "answer",
		Threshold:   floatPtr(.5),
		FirstCosine: floatPtr(.9),
		Global: []TracedControl{
			{Handle: "fw:fw-beta:1#B-1", Free: true, TieKey: TracedTieKey{Order: []int{1}, Citation: "B-1"}, DenseChunk: intPtr(0), Cosine: floatPtr(.9), DenseRank: intPtr(1), DenseDepth: intPtr(50), LexicalDepth: 50, DenseKept: boolPtr(true), DenseContribution: s1, Score: floatPtr(s1), Chunk: intPtr(0)},
			{Handle: "fw:fw-beta:1#B-2", Free: true, TieKey: TracedTieKey{Order: []int{2}, Citation: "B-2"}, LexicalChunk: intPtr(1), BM25: floatPtr(4.0), LexicalRank: intPtr(1), DenseDepth: intPtr(50), LexicalDepth: 50, LexicalKept: boolPtr(true), LexicalContribution: sLex, Score: floatPtr(sLex), Chunk: intPtr(1)},
		},
		Order: []TracedRank{
			{Handle: "fw:fw-beta:1#B-1", Score: floatPtr(s1), Cosine: floatPtr(.9), ChunkOrdinal: intPtr(0), FillSource: "global"},
			{Handle: "fw:fw-beta:1#B-2", Score: floatPtr(sLex), ChunkOrdinal: intPtr(1), FillSource: "global"},
		},
	}
	require.ErrorIs(t, agree(traced, response, nil), ErrTraceDisagreement)

	two, _ := scenarioTrace(t, "two public open")
	seenLexOnlyBeyondCut := false
	for _, c := range two.Global {
		if c.DenseRank != nil && *c.DenseRank > 50 && c.LexicalKept != nil && *c.LexicalKept {
			seenLexOnlyBeyondCut = true
			require.False(t, *c.DenseKept)
			require.Zero(t, c.DenseContribution)
			require.Positive(t, c.LexicalContribution)
			require.NotNil(t, c.Score)
			require.Equal(t, c.LexicalContribution, *c.Score)
			require.NotNil(t, c.Chunk)
			require.Equal(t, *c.LexicalChunk, *c.Chunk)
		}
	}
	require.True(t, seenLexOnlyBeyondCut)
}

func TestTraceRules_RejectsMutatedCappedHit(t *testing.T) {
	entitled := .5
	e := &Engine{release: "20990101", key: []byte(strings.Repeat("s", 32)), recipe: rankRecipe(), partitions: map[int64]*partition{}}
	e.recipe.Version, e.recipe.Status, e.recipe.Abstention.EntitledThreshold = 4, "measured", &entitled
	for i := 0; i < 30; i++ {
		id := int64(i + 1)
		code := fmt.Sprintf("fw-fam-%02d", i)
		handle := "fw:" + code + ":1"
		e.versions = append(e.versions, version{id: id, ordinal: i, handle: handle, info: Framework{Code: code, Version: "1", Access: "licensed"}})
		part := &partition{handle: handle, controls: map[int64]*control{}, citations: map[string]*control{}}
		for n := 1; n <= 5; n++ {
			citation := fmt.Sprintf("C-%d", n)
			c := &control{id: id*100 + int64(n), versionID: id, citation: citation, norm: citation, kind: "control", order: []int{n}}
			part.controls[c.id], part.citations[citation] = c, c
		}
		e.partitions[id] = part
	}
	caller := fakeCaller("*")
	request := Request{Query: "quartz", Limit: 8}
	r, err := e.validate(request)
	require.NoError(t, err)
	p := e.project(caller)
	ids := e.selectVersions(r)
	p = p.restrict(ids)
	controls := e.controlsFor(ids)
	controlIDs := make([]int64, 0, len(controls))
	for id := range controls {
		controlIDs = append(controlIDs, id)
	}
	slices.Sort(controlIDs)
	chunks := make([]candidate, 0, len(controlIDs))
	for i, id := range controlIDs {
		c := controls[id]
		chunks = append(chunks, candidate{chunkID: id, controlID: id, versionID: c.versionID, ordinal: 0, length: 9, cosine: .99 - float64(i)/1000})
	}
	for _, mutate := range []struct {
		name   string
		change func(*ranked)
	}{
		{"capped score", func(h *ranked) { h.score += 0.0001 }},
		{"capped chunk", func(h *ranked) { h.ordinal = 9 }},
	} {
		t.Run(mutate.name, func(t *testing.T) {
			ranks := e.rankLicensed(chunks, controls)
			require.Len(t, ranks.global.hits, 150)
			require.Len(t, ranks.hits, 100)
			mutate.change(&ranks.global.hits[110])
			run := searchRun{
				response: Response{Release: e.release, AccessSetVersion: p.version},
				request:  r, projection: p, ids: ids, vector: fixtureQueryVector, ranks: ranks, threshold: e.threshold(true),
			}
			abstainBelow(&run.response, ranks.hits, run.threshold)
			versions := map[int64]version{}
			for _, v := range e.versions {
				versions[v.id] = v
			}
			for _, h := range ranks.hits[:r.Limit] {
				c := controls[h.controlID]
				score := h.score
				run.response.Hits = append(run.response.Hits, Hit{Handle: controlHandle(versions[c.versionID], c), Citation: c.citation, Score: &score})
			}
			run.response.NextCursor = "invented-next"
			traced := e.observe(run, nil)
			response := run.response
			response.Hits = slices.Clone(run.response.Hits)
			require.ErrorIs(t, e.agreeTrace(traced, request, caller, response, nil), ErrTraceDisagreement)
		})
	}
}

func TestTraceRules_LicensedEarlyBreakParity(t *testing.T) {
	entitled := .5
	e := &Engine{release: "20990101", key: []byte(strings.Repeat("s", 32)), recipe: rankRecipe(), partitions: map[int64]*partition{}}
	e.recipe.Version, e.recipe.Status, e.recipe.Abstention.EntitledThreshold = 4, "measured", &entitled
	for i := 0; i < 30; i++ {
		id := int64(i + 1)
		code := fmt.Sprintf("fw-fam-%02d", i)
		handle := "fw:" + code + ":1"
		e.versions = append(e.versions, version{id: id, ordinal: i, handle: handle, info: Framework{Code: code, Version: "1", Access: "licensed"}})
		part := &partition{handle: handle, controls: map[int64]*control{}, citations: map[string]*control{}}
		for n := 1; n <= 5; n++ {
			citation := fmt.Sprintf("C-%d", n)
			c := &control{id: id*100 + int64(n), versionID: id, citation: citation, norm: citation, kind: "control", order: []int{n}}
			part.controls[c.id], part.citations[citation] = c, c
		}
		e.partitions[id] = part
	}
	caller := fakeCaller("*")
	request := Request{Query: "quartz", Limit: 8}
	traced, response := traceFixtureWithChunks(t, e, caller, request, func(scan map[int64]*control, _ projection) []candidate {
		ids := make([]int64, 0, len(scan))
		for id := range scan {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		chunks := make([]candidate, 0, len(ids))
		for i, id := range ids {
			c := scan[id]
			chunks = append(chunks, candidate{chunkID: id, controlID: id, versionID: c.versionID, ordinal: 0, length: 9, cosine: .99 - float64(i)/1000})
		}
		return chunks
	})
	require.NoError(t, e.agreeTrace(traced, request, caller, response, nil))
	require.Len(t, traced.Global, 150)
	require.Len(t, traced.Families, 150)
	require.Len(t, traced.Order, 100)
	primaryCapped, deferredCapped := 0, 0
	for _, f := range traced.Families {
		if *f.Capped {
			require.Nil(t, f.FillSource)
			if *f.Deferred {
				deferredCapped++
			} else {
				primaryCapped++
			}
		} else {
			require.NotNil(t, f.FillSource)
			require.Equal(t, "primary", *f.FillSource)
		}
	}
	require.Equal(t, 20, primaryCapped)
	require.Equal(t, 30, deferredCapped)
}

func TestTraceRules_EffectiveRankDiffersFromGlobalRank(t *testing.T) {
	entitled := .5
	e := &Engine{release: "20990101", key: []byte(strings.Repeat("s", 32)), recipe: rankRecipe(), partitions: map[int64]*partition{}}
	e.recipe.Version, e.recipe.Status, e.recipe.Abstention.EntitledThreshold = 4, "measured", &entitled
	for i, edition := range []string{"2", "1"} {
		id := int64(i + 1)
		handle := "fw:fw-alpha:" + edition
		e.versions = append(e.versions, version{id: id, ordinal: i, handle: handle, info: Framework{Code: "fw-alpha", Version: edition, Access: "licensed"}})
		part := &partition{handle: handle, controls: map[int64]*control{}, citations: map[string]*control{}}
		for n := 1; n <= 3; n++ {
			citation := fmt.Sprintf("A-%d", n)
			c := &control{id: id*10 + int64(n), versionID: id, citation: citation, norm: citation, kind: "control", order: []int{n}}
			part.controls[c.id], part.citations[citation] = c, c
		}
		e.partitions[id] = part
	}
	caller := fakeCaller("*")
	request := Request{Query: "quartz", Limit: 8}
	traced, response := traceFixtureWithChunks(t, e, caller, request, func(scan map[int64]*control, _ projection) []candidate {
		return []candidate{
			{chunkID: 21, controlID: 21, versionID: 2, ordinal: 0, length: 9, cosine: .95, bm25: 9},
			{chunkID: 11, controlID: 11, versionID: 1, ordinal: 0, length: 9, cosine: .90, bm25: 10},
			{chunkID: 12, controlID: 12, versionID: 1, ordinal: 0, length: 9, cosine: .85, bm25: 8},
			{chunkID: 13, controlID: 13, versionID: 1, ordinal: 0, length: 9, cosine: .80, bm25: 7},
			{chunkID: 22, controlID: 22, versionID: 2, ordinal: 0, length: 9, cosine: .70, bm25: 6},
		}
	})
	require.NoError(t, e.agreeTrace(traced, request, caller, response, nil))
	rankVersions := map[int64]rankVersion{1: {position: 0}, 2: {position: 1}}
	gotRanks := map[int64]int{}
	fillLicensedLexicalRanks([]candidate{{controlID: 11}, {controlID: 21}, {controlID: 12}, {controlID: 13}, {controlID: 22}}, e.controlsFor(e.selectVersions(Request{})), rankVersions, gotRanks)
	require.Equal(t, map[int64]int{11: 1, 21: 1, 12: 2, 13: 3, 22: 2}, gotRanks)

	leader := traced.Global[0]
	require.Equal(t, "fw:fw-alpha:1#A-1", leader.Handle)
	require.Equal(t, 1, *leader.DenseRank)
	require.Equal(t, 2, *leader.LexicalRank)
	require.Equal(t, 1, *leader.EffectiveRank)
	require.Zero(t, *leader.Credit)

	boosted := traced.Global[4]
	require.Equal(t, "fw:fw-alpha:1#A-2", boosted.Handle)
	require.Equal(t, 5, *boosted.DenseRank)
	require.Equal(t, 5, *boosted.LexicalRank)
	require.Equal(t, 2, *boosted.EffectiveRank)
	wantCredit := .5 * (1.0/62 - 1.0/65)
	require.InDelta(t, wantCredit, *boosted.Credit, 1e-17)
	require.InDelta(t, 1.0/65+wantCredit, *boosted.Score, 1e-17)

	mutatedLeader := traced
	mutatedLeader.Global = slices.Clone(traced.Global)
	wrongLeaderRank := 2
	mutatedLeader.Global[0].EffectiveRank = &wrongLeaderRank
	require.ErrorIs(t, agree(mutatedLeader, response, nil), ErrTraceDisagreement)

	mutatedBoosted := traced
	mutatedBoosted.Global = slices.Clone(traced.Global)
	wrongBoostedRank := 5
	mutatedBoosted.Global[4].EffectiveRank = &wrongBoostedRank
	require.ErrorIs(t, agree(mutatedBoosted, response, nil), ErrTraceDisagreement)
}

func TestTraceRules_RejectsMutatedFloorAtRank70(t *testing.T) {
	entitled := .5
	e := &Engine{release: "20990101", key: []byte(strings.Repeat("s", 32)), recipe: rankRecipe(), partitions: map[int64]*partition{}}
	e.recipe.Version, e.recipe.Status, e.recipe.Abstention.EntitledThreshold = 4, "measured", &entitled
	handle := "fw:fw-alpha:1"
	e.versions = []version{{id: 1, ordinal: 0, handle: handle, info: Framework{Code: "fw-alpha", Version: "1", Access: "licensed"}}}
	part := &partition{handle: handle, controls: map[int64]*control{}, citations: map[string]*control{}}
	for n := 1; n <= 80; n++ {
		citation := fmt.Sprintf("A-%d", n)
		c := &control{id: int64(n), versionID: 1, citation: citation, norm: citation, kind: "control", order: []int{n}}
		part.controls[c.id], part.citations[citation] = c, c
	}
	e.partitions[1] = part
	caller := fakeCaller("*")
	request := Request{Query: "quartz", Limit: 8}
	traced, response := traceFixtureWithChunks(t, e, caller, request, func(scan map[int64]*control, _ projection) []candidate {
		chunks := make([]candidate, 0, 80)
		for n := 1; n <= 80; n++ {
			bm25 := 0.0
			if n == 70 {
				bm25 = 10.0
			}
			chunks = append(chunks, candidate{chunkID: int64(n), controlID: int64(n), versionID: 1, ordinal: 0, length: 9, cosine: .99 - float64(n)/1000, bm25: bm25})
		}
		return chunks
	})
	require.NoError(t, e.agreeTrace(traced, request, caller, response, nil))
	target := &traced.Global[69]
	require.Equal(t, 70, *target.DenseRank)
	require.Equal(t, 1, *target.EffectiveRank)
	require.Equal(t, 1.0/111, *target.Floor)
	badFloor := *target.Base
	badCredit := .5 * (1.0/61 - badFloor)
	badScore := *target.Base + badCredit
	target.Floor = &badFloor
	target.Credit = &badCredit
	target.LexicalContribution = badCredit
	target.Score = &badScore
	for i := range traced.Order {
		if traced.Order[i].Handle == target.Handle {
			traced.Order[i].Score = &badScore
		}
	}
	for i := range response.Hits {
		if response.Hits[i].Handle == target.Handle {
			response.Hits[i].Score = &badScore
			traced.Response.Hits[i].Score = &badScore
		}
	}
	require.ErrorIs(t, agree(traced, response, nil), ErrTraceDisagreement)
}

func TestTraceRules_RejectsObservationViolations(t *testing.T) {
	intPtr := func(v int) *int { return &v }
	floatPtr := func(v float64) *float64 { return &v }
	boolPtr := func(v bool) *bool { return &v }
	strPtr := func(v string) *string { return &v }
	for _, tc := range []struct {
		name     string
		scenario string
		mutate   func(*SearchTrace)
	}{
		{"r2 dense cut flipped", "two public open", func(s *SearchTrace) { s.Global[49].DenseKept = boolPtr(false) }},
		{"r2 dense tie reversed", "two public open", func(s *SearchTrace) {
			for i := 1; i < len(s.Global); i++ {
				if s.Global[i-1].Cosine != nil && s.Global[i].Cosine != nil && *s.Global[i-1].Cosine == *s.Global[i].Cosine {
					s.Global[i-1], s.Global[i] = s.Global[i], s.Global[i-1]
					s.Global[i-1].DenseRank, s.Global[i].DenseRank = intPtr(i), intPtr(i+1)
					return
				}
			}
			t.Fatal("missing dense tie")
		}},
		{"r2 lexical tie reversed", "two public open", func(s *SearchTrace) {
			for i := range s.Global {
				if s.Global[i].LexicalRank == nil {
					continue
				}
				for j := i + 1; j < len(s.Global); j++ {
					if s.Global[j].BM25 != nil && *s.Global[i].BM25 == *s.Global[j].BM25 {
						s.Global[i].LexicalRank, s.Global[j].LexicalRank = s.Global[j].LexicalRank, s.Global[i].LexicalRank
						return
					}
				}
			}
			t.Fatal("missing lexical tie")
		}},
		{"r2 absent match non-zero contribution", "two public open", func(s *SearchTrace) {
			for i := range s.Global {
				if s.Global[i].DenseRank != nil && s.Global[i].BM25 == nil {
					s.Global[i].LexicalContribution = 0.001
					return
				}
			}
			t.Fatal("missing absent match")
		}},
		{"r2 wrong chunk", "two public open", func(s *SearchTrace) { s.Global[0].Chunk = intPtr(*s.Global[0].Chunk + 1) }},
		{"r2 unexpected base", "two public open", func(s *SearchTrace) { s.Global[0].Base = floatPtr(0.01) }},
		{"r2 wrong stats scope", "two public open", func(s *SearchTrace) { s.Request.Statistics = strPtr("local") }},
		{"r2 missing query vector ref", "two public open", func(s *SearchTrace) { s.Request.QueryVectorRef = nil }},
		{"r2 invalid query vector ref", "two public open", func(s *SearchTrace) { s.Request.QueryVectorRef = strPtr("ABCD") }},
		{"r2 filtered missing restricted", "two entitled filtered", func(s *SearchTrace) { s.Restricted = nil }},
		{"r2 filtered wrong fill source", "two entitled filtered", func(s *SearchTrace) { s.Order[0].FillSource = "restricted" }},
		{"r2 restricted cosine mismatch", "two entitled filtered", func(s *SearchTrace) { bumped := *s.Restricted[0].Cosine - .0001; s.Restricted[0].Cosine = &bumped }},
		{"r4 licensed dense kept set", "four entitled open", func(s *SearchTrace) { s.Global[0].DenseKept = boolPtr(true) }},
		{"r4 licensed effective rank shifted", "four entitled open", func(s *SearchTrace) {
			for i := range s.Global {
				if s.Global[i].EffectiveRank != nil {
					s.Global[i].EffectiveRank = intPtr(*s.Global[i].EffectiveRank + 1)
					return
				}
			}
			t.Fatal("missing lexical match")
		}},
		{"r4 licensed credit exceeds bound", "four entitled open", func(s *SearchTrace) {
			for i := range s.Global {
				if s.Global[i].Credit != nil && *s.Global[i].Credit > 0 {
					bumped := *s.Global[i].Credit + .001
					s.Global[i].Credit = &bumped
					s.Global[i].LexicalContribution = bumped
					s.Global[i].Score = floatPtr(*s.Global[i].Base + bumped)
					return
				}
			}
			t.Fatal("missing positive credit control")
		}},
		{"r4 filtered excluded version leaked", "four entitled filtered", func(s *SearchTrace) { s.Global[0].Handle = "fw:fw-beta:1#B-1" }},
		{"r4 filtered malformed release version", "four entitled filtered", func(s *SearchTrace) { s.Request.ReleaseBodyVersions[0] = "bogus" }},
		{"r4 filtered malformed scan version", "four entitled filtered", func(s *SearchTrace) { s.Request.ScanBodyVersions[0] = "bogus" }},
		{"r4 free filter excluded body listed as scanned", "four entitled free filter", func(s *SearchTrace) {
			s.Request.ScanBodyVersions = []string{"fw:fw-beta:1", "fw:fw-gamma:1"}
		}},
		{"r4 licensed credit violates l>=d bound", "four entitled open", func(s *SearchTrace) {
			for i := range s.Global {
				if s.Global[i].DenseRank != nil && s.Global[i].EffectiveRank != nil && *s.Global[i].EffectiveRank >= *s.Global[i].DenseRank {
					s.Global[i].Credit = floatPtr(0.001)
					s.Global[i].LexicalContribution = 0.001
					s.Global[i].Score = floatPtr(*s.Global[i].Base + 0.001)
					return
				}
			}
			t.Fatal("missing l>=d control")
		}},
		{"r4 licensed wrong floor", "four entitled open", func(s *SearchTrace) { s.Global[0].Floor = floatPtr(0) }},
		{"r4 licensed wrong chunk", "four entitled open", func(s *SearchTrace) { s.Global[0].Chunk = intPtr(*s.Global[0].DenseChunk + 1) }},
		{"r4 licensed wrong cap", "four entitled open", func(s *SearchTrace) { s.Cap = intPtr(99) }},
		{"r4 licensed wrong family deferral", "four entitled open", func(s *SearchTrace) { s.Families[0].Deferred = boolPtr(true) }},
		{"r4 licensed nil removed", "four entitled open", func(s *SearchTrace) { s.Removed = nil }},
		{"r4 filtered wrong scan scope", "four entitled filtered", func(s *SearchTrace) { s.Request.Scan = strPtr(traceScanReleaseWide) }},
		{"r4 pins wrong removed", "four pins", func(s *SearchTrace) { s.Removed = []string{} }},
		{"r4 pins non-nil threshold", "four pins", func(s *SearchTrace) { s.Threshold = floatPtr(0.5) }},
		{"lookup non-nil global", "four lookup", func(s *SearchTrace) { s.Global = []TracedControl{} }},
		{"lookup non-nil scan", "four lookup", func(s *SearchTrace) { s.Request.Scan = strPtr(traceScanReleaseWide) }},
		{"lookup non-nil scan body versions", "four lookup", func(s *SearchTrace) { s.Request.ScanBodyVersions = []string{} }},
		{"lookup non-nil query vector ref", "four lookup", func(s *SearchTrace) { s.Request.QueryVectorRef = strPtr(expectedVectorRef(fixtureQueryVector)) }},
		{"lookup wrong decision", "four lookup", func(s *SearchTrace) { s.Decision = "abstain" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			traced, response := scenarioTrace(t, tc.scenario)
			require.NoError(t, agree(traced, response, nil))
			tc.mutate(&traced)
			require.ErrorIs(t, agree(traced, response, nil), ErrTraceDisagreement)
		})
	}
}
