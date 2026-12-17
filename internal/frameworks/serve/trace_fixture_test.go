//go:build frameworksproof

package serve

import (
	"fmt"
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

func traceFixture(t *testing.T, e *Engine, caller Caller, request Request) (SearchTrace, Response) {
	t.Helper()
	r, err := e.validate(request)
	require.NoError(t, err)
	p, route := e.route(r, e.project(caller))
	var chunks []candidate
	if !route.whole {
		chunks = inventChunks(route.scan, p)
	}
	ranks, lookup := e.settle(p, route, chunks)
	run := searchRun{response: Response{Release: e.release, AccessSetVersion: p.version}, request: r, projection: p, route: route, ranks: ranks, lookup: lookup}
	if !lookup {
		threshold := e.threshold(p.licensedPath)
		abstainBelow(&run.response, ranks.hits, threshold)
		run.threshold = &threshold
	}
	controls := route.scan
	if controls == nil {
		controls = route.controls
	}
	versions := map[int64]version{}
	for _, v := range e.versions {
		versions[v.id] = v
	}
	page := ranks.hits[:min(len(ranks.hits), r.Limit)]
	for _, h := range page {
		c := controls[h.controlID]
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

func scenarioTrace(t *testing.T, name string) (SearchTrace, Response) {
	t.Helper()
	for _, s := range traceScenarios() {
		if s.name == name {
			return traceFixture(t, traceEngine(s.recipe), s.caller, s.request)
		}
	}
	t.Fatalf("missing scenario %s", name)
	return SearchTrace{}, Response{}
}

func TestTraceRules_AcceptRecipeFixtures(t *testing.T) {
	seen := map[string]bool{}
	for _, s := range traceScenarios() {
		t.Run(s.name, func(t *testing.T) {
			traced, response := traceFixture(t, traceEngine(s.recipe), s.caller, s.request)
			require.NoError(t, agree(traced, response, nil))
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
					if i > 0 && pass[i-1].Cosine == c.Cosine {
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
						if *c.EffectiveRank >= c.DenseRank {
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
		"licensed lexical false", "licensed lexical true", "path licensed", "path retrieval_2", "removed", "restricted",
		"retrieval_2 lexical false", "retrieval_2 lexical true", "route lookup", "route pins", "route ranked",
	}, keys)
}

func TestTraceRules_RecordsCutsAtBothDepths(t *testing.T) {
	traced, _ := scenarioTrace(t, "two public open")
	seenLex50, seenLex51 := false, false
	for _, c := range traced.Global {
		require.NotNil(t, c.DenseDepth)
		require.Equal(t, 50, *c.DenseDepth)
		require.Equal(t, 50, c.LexicalDepth)
		switch c.DenseRank {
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
	require.Equal(t, "shared", *traced.Request.Statistics)
	require.Equal(t, "release", *traced.Request.Scan)
	require.Nil(t, traced.Request.Pins)
	require.Nil(t, traced.Families)
	require.Nil(t, traced.Cap)
	require.Nil(t, traced.Removed)
	require.Equal(t, []string{"fw:fw-beta:1"}, traced.Request.BodyVersions)
	require.Equal(t, []string{"fw:fw-alpha:2", "fw:fw-alpha:1", "fw:fw-gamma:1"}, traced.Request.ReducedVersions)

	licensed, _ := scenarioTrace(t, "four entitled open")
	require.Equal(t, "local", *licensed.Request.Statistics)
	require.Equal(t, "release", *licensed.Request.Scan)
	require.Equal(t, 100, *licensed.Cap)
	require.NotNil(t, licensed.Removed)
	require.Empty(t, licensed.Removed)
	require.NotNil(t, licensed.Request.Pins)
	require.Empty(t, licensed.Request.Pins)
	require.Equal(t, []string{"fw:fw-beta:1", "fw:fw-gamma:1"}, licensed.Request.BodyVersions)
	require.Equal(t, []string{"fw:fw-alpha:2", "fw:fw-alpha:1"}, licensed.Request.ReducedVersions)
	seenEff50, seenEff51 := false, false
	for _, c := range licensed.Global {
		require.Nil(t, c.DenseDepth)
		require.Nil(t, c.DenseKept)
		require.Equal(t, 50, c.LexicalDepth)
		require.Equal(t, c.DenseChunk, *c.Chunk)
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
		if c.EffectiveRank == nil || *c.EffectiveRank > 50 || *c.EffectiveRank >= c.DenseRank {
			require.Zero(t, *c.Credit)
		}
	}
	require.True(t, seenEff50)
	require.True(t, seenEff51)

	freeFiltered, _ := scenarioTrace(t, "four entitled free filter")
	require.Equal(t, "licensed", freeFiltered.Request.Path)
	require.Equal(t, "filtered", *freeFiltered.Request.Scan)
	require.Equal(t, []string{"fw:fw-beta:1", "fw:fw-gamma:1"}, freeFiltered.Request.BodyVersions)
	require.Equal(t, []string{"fw:fw-alpha:2", "fw:fw-alpha:1"}, freeFiltered.Request.ReducedVersions)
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
	require.Nil(t, empty.FirstCosine)
	require.NotNil(t, empty.Threshold)
	require.Equal(t, "abstain", empty.Decision)

	lookup, _ := scenarioTrace(t, "four lookup")
	require.True(t, lookup.Request.WholeLookup)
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
				if s.Global[i-1].Cosine == s.Global[i].Cosine {
					s.Global[i-1], s.Global[i] = s.Global[i], s.Global[i-1]
					s.Global[i-1].DenseRank, s.Global[i].DenseRank = i, i+1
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
				if s.Global[i].BM25 == nil {
					s.Global[i].LexicalContribution = 0.001
					return
				}
			}
			t.Fatal("missing absent match")
		}},
		{"r2 wrong chunk", "two public open", func(s *SearchTrace) { s.Global[0].Chunk = intPtr(*s.Global[0].Chunk + 1) }},
		{"r2 unexpected base", "two public open", func(s *SearchTrace) { s.Global[0].Base = floatPtr(0.01) }},
		{"r2 wrong stats scope", "two public open", func(s *SearchTrace) { s.Request.Statistics = strPtr("local") }},
		{"r2 filtered missing restricted", "two entitled filtered", func(s *SearchTrace) { s.Restricted = nil }},
		{"r2 filtered wrong fill source", "two entitled filtered", func(s *SearchTrace) { s.Order[0].FillSource = "restricted" }},
		{"r2 restricted cosine mismatch", "two entitled filtered", func(s *SearchTrace) { s.Restricted[0].Cosine -= .0001 }},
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
		{"r4 licensed credit violates l>=d bound", "four entitled open", func(s *SearchTrace) {
			for i := range s.Global {
				if s.Global[i].EffectiveRank != nil && *s.Global[i].EffectiveRank >= s.Global[i].DenseRank {
					s.Global[i].Credit = floatPtr(0.001)
					s.Global[i].LexicalContribution = 0.001
					s.Global[i].Score = floatPtr(*s.Global[i].Base + 0.001)
					return
				}
			}
			t.Fatal("missing l>=d control")
		}},
		{"r4 licensed wrong floor", "four entitled open", func(s *SearchTrace) { s.Global[0].Floor = floatPtr(0) }},
		{"r4 licensed wrong chunk", "four entitled open", func(s *SearchTrace) { s.Global[0].Chunk = intPtr(s.Global[0].DenseChunk + 1) }},
		{"r4 licensed wrong cap", "four entitled open", func(s *SearchTrace) { s.Cap = intPtr(99) }},
		{"r4 licensed wrong family deferral", "four entitled open", func(s *SearchTrace) { s.Families[0].Deferred = boolPtr(true) }},
		{"r4 licensed nil removed", "four entitled open", func(s *SearchTrace) { s.Removed = nil }},
		{"r4 filtered wrong scan scope", "four entitled filtered", func(s *SearchTrace) { s.Request.Scan = strPtr("release") }},
		{"r4 pins wrong removed", "four pins", func(s *SearchTrace) { s.Removed = []string{} }},
		{"r4 pins non-nil threshold", "four pins", func(s *SearchTrace) { s.Threshold = floatPtr(0.5) }},
		{"lookup non-nil global", "four lookup", func(s *SearchTrace) { s.Global = []TracedControl{} }},
		{"lookup non-nil scan", "four lookup", func(s *SearchTrace) { s.Request.Scan = strPtr("release") }},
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
