//go:build frameworksproof

package serve

import (
	"context"
	"slices"

	"danny.vn/trachuan/internal/retrieval"
)

type TraceRecipe struct {
	Version       int
	DenseDepth    int
	LexicalDepth  int
	K             int
	DenseWeight   float64
	LexicalWeight float64
}

type TraceRequest struct {
	Filters         map[string][]string
	BodyVersions    []string
	ReducedVersions []string
	Path            string
	Route           string
	WholeLookup     bool
	Pins            []string
	Statistics      *string
	Scan            *string
}

type TracedTieKey struct {
	VersionOrder int
	Order        []int
	Citation     string
}

type TracedControl struct {
	Handle              string
	Free                bool
	TieKey              TracedTieKey
	DenseChunk          int
	Cosine              float64
	LexicalChunk        *int
	BM25                *float64
	DenseRank           int
	LexicalRank         *int
	EffectiveRank       *int
	DenseDepth          *int
	LexicalDepth        int
	DenseKept           *bool
	LexicalKept         *bool
	DenseContribution   float64
	LexicalContribution float64
	Base                *float64
	Floor               *float64
	Credit              *float64
	Score               *float64
	Chunk               *int
}

type TracedFamily struct {
	Handle     string
	Family     string
	Position   int
	Deferred   *bool
	Capped     *bool
	Removed    bool
	FillSource *string
}

type TracedRank struct {
	Handle       string
	Lookup       bool
	Score        *float64
	Cosine       *float64
	ChunkOrdinal *int
	FillSource   string
}

type SearchTrace struct {
	Response    Response
	Err         error
	Recipe      TraceRecipe
	Request     TraceRequest
	Lookup      bool
	Decision    string
	Global      []TracedControl
	Restricted  []TracedControl
	Families    []TracedFamily
	Cap         *int
	Removed     []string
	Order       []TracedRank
	Position    int
	FirstCosine *float64
	Threshold   *float64
}

type traceVersion struct {
	v   version
	pos int
}

func (e *Engine) TraceSearch(ctx context.Context, request Request, caller Caller) (SearchTrace, error) {
	run, err := e.search(ctx, request, caller, nil)
	traced := e.observe(run, err)
	response, searchErr := e.Search(ctx, request, caller)
	if disagreement := agree(traced, response, searchErr); disagreement != nil {
		return SearchTrace{}, disagreement
	}
	return traced, nil
}

func (e *Engine) observe(run searchRun, err error) SearchTrace {
	traced := SearchTrace{Response: run.response, Err: err}
	if err != nil {
		return traced
	}
	versions := make(map[int64]traceVersion, len(e.versions))
	bodyVersions := []string{}
	reducedVersions := []string{}
	for i, v := range e.versions {
		versions[v.id] = traceVersion{v: v, pos: i}
		if run.projection.allowed[v.id] {
			bodyVersions = append(bodyVersions, v.handle)
		} else {
			reducedVersions = append(reducedVersions, v.handle)
		}
	}
	traced.Recipe = TraceRecipe{
		Version:       e.recipe.Version,
		DenseDepth:    e.recipe.DenseDepth,
		LexicalDepth:  e.recipe.LexicalDepth,
		K:             e.recipe.RRF.K,
		DenseWeight:   e.recipe.RRF.DenseWeight,
		LexicalWeight: e.recipe.RRF.LexicalWeight,
	}
	licensed := run.projection.licensedPath
	path := "retrieval_2"
	if licensed {
		path = "licensed"
	}
	traced.Request = TraceRequest{
		Filters:         cloneFilters(run.request.Filters),
		BodyVersions:    bodyVersions,
		ReducedVersions: reducedVersions,
		Path:            path,
		WholeLookup:     run.route.whole,
	}
	traced.Lookup, traced.Position = run.lookup, run.position
	traced.Decision = "answer"
	if run.response.Abstain {
		traced.Decision = "abstain"
	}
	if run.threshold != nil {
		threshold := *run.threshold
		traced.Threshold = &threshold
	}
	if !run.lookup && len(run.ranks.hits) > 0 {
		cosine := run.ranks.hits[0].cosine
		traced.FirstCosine = &cosine
	}
	controls := run.route.scan
	if controls == nil {
		controls = run.route.controls
	}
	handleOf := func(id int64) string {
		c := controls[id]
		return controlHandle(versions[c.versionID].v, c)
	}
	if run.route.whole {
		traced.Request.Route = "lookup"
		traced.Order = make([]TracedRank, 0, len(run.ranks.hits))
		for _, r := range run.ranks.hits {
			traced.Order = append(traced.Order, TracedRank{Handle: handleOf(r.controlID), Lookup: true, FillSource: "lookup"})
		}
		return traced
	}
	stats := "shared"
	if licensed {
		stats = "local"
	}
	scan := "release"
	if licensed && len(run.request.Filters) > 0 {
		scan = "filtered"
	}
	traced.Request.Statistics = &stats
	traced.Request.Scan = &scan
	traced.Global = e.observePass(run.ranks.global, controls, versions, licensed)
	if licensed {
		pins := make([]string, 0, len(run.route.pins))
		for _, pin := range run.route.pins {
			pins = append(pins, handleOf(pin.controlID))
		}
		traced.Request.Pins = pins
		if len(pins) > 0 {
			traced.Request.Route = "pins"
		} else {
			traced.Request.Route = "ranked"
		}
		capLimit := e.recipe.DenseDepth + e.recipe.LexicalDepth
		traced.Cap = &capLimit
		removedSet := make(map[int64]bool, len(run.ranks.removed))
		traced.Removed = make([]string, 0, len(run.ranks.removed))
		for _, id := range run.ranks.removed {
			removedSet[id] = true
			traced.Removed = append(traced.Removed, handleOf(id))
		}
		familySource := make(map[int64]string, len(run.ranks.family))
		traced.Families = make([]TracedFamily, 0, len(run.ranks.family))
		for _, f := range run.ranks.family {
			deferred, capped := f.deferred, f.capped
			entry := TracedFamily{
				Handle:   handleOf(f.controlID),
				Family:   f.family,
				Position: f.position,
				Deferred: &deferred,
				Capped:   &capped,
				Removed:  removedSet[f.controlID],
			}
			if f.source != "" {
				src := f.source
				entry.FillSource = &src
				familySource[f.controlID] = f.source
			}
			traced.Families = append(traced.Families, entry)
		}
		traced.Order = make([]TracedRank, 0, len(run.ranks.hits))
		for _, r := range run.ranks.hits {
			if r.lookup {
				traced.Order = append(traced.Order, TracedRank{Handle: handleOf(r.controlID), Lookup: true, FillSource: "pin"})
				continue
			}
			score, cosine, ordinal := r.score, r.cosine, r.ordinal
			traced.Order = append(traced.Order, TracedRank{
				Handle:       handleOf(r.controlID),
				Score:        &score,
				Cosine:       &cosine,
				ChunkOrdinal: &ordinal,
				FillSource:   familySource[r.controlID],
			})
		}
		return traced
	}
	traced.Request.Route = "ranked"
	if run.ranks.restricted != nil {
		traced.Restricted = e.observePass(run.ranks.restricted, run.route.controls, versions, false)
	}
	traced.Order = make([]TracedRank, 0, len(run.ranks.hits))
	for i, r := range run.ranks.hits {
		src := "global"
		if i >= run.ranks.globalCount {
			src = "restricted"
		}
		score, cosine, ordinal := r.score, r.cosine, r.ordinal
		traced.Order = append(traced.Order, TracedRank{
			Handle:       handleOf(r.controlID),
			Score:        &score,
			Cosine:       &cosine,
			ChunkOrdinal: &ordinal,
			FillSource:   src,
		})
	}
	return traced
}

func (e *Engine) observePass(pass *rankPass, controls map[int64]*control, versions map[int64]traceVersion, licensed bool) []TracedControl {
	if pass == nil {
		return []TracedControl{}
	}
	lexRank := make(map[int64]int, len(pass.lex))
	lexCand := make(map[int64]candidate, len(pass.lex))
	for i, c := range pass.lex {
		lexRank[c.controlID] = i + 1
		lexCand[c.controlID] = c
	}
	out := make([]TracedControl, 0, len(pass.dense))
	for i, d := range pass.dense {
		c := controls[d.controlID]
		vi := versions[c.versionID]
		order := []int{}
		if len(c.order) > 0 {
			order = slices.Clone(c.order)
		}
		entry := TracedControl{
			Handle:       controlHandle(vi.v, c),
			Free:         vi.v.info.Access == "free",
			TieKey:       TracedTieKey{VersionOrder: vi.pos, Order: order, Citation: c.citation},
			DenseChunk:   d.ordinal,
			Cosine:       d.cosine,
			DenseRank:    i + 1,
			LexicalDepth: e.recipe.LexicalDepth,
		}
		if lc, ok := lexCand[d.controlID]; ok {
			bm25, chunk, rank := lc.bm25, lc.ordinal, lexRank[d.controlID]
			entry.BM25, entry.LexicalChunk, entry.LexicalRank = &bm25, &chunk, &rank
		}
		if licensed {
			eff := pass.effective[d.controlID]
			if eff > 0 {
				er, kept := eff, eff <= e.recipe.LexicalDepth
				entry.EffectiveRank, entry.LexicalKept = &er, &kept
			}
			base, floor, credit := e.recipe.licensedComponents(i+1, eff)
			score, chunk := base+credit, d.ordinal
			entry.Base, entry.Floor, entry.Credit = &base, &floor, &credit
			entry.DenseContribution, entry.LexicalContribution = base, credit
			entry.Score, entry.Chunk = &score, &chunk
		} else {
			dd, dKept := e.recipe.DenseDepth, i+1 <= e.recipe.DenseDepth
			entry.DenseDepth, entry.DenseKept = &dd, &dKept
			if dKept {
				entry.DenseContribution = retrieval.ReciprocalRank(e.recipe.RRF.K, i+1, e.recipe.RRF.DenseWeight)
			}
			if entry.LexicalRank != nil {
				lKept := *entry.LexicalRank <= e.recipe.LexicalDepth
				entry.LexicalKept = &lKept
				if lKept {
					entry.LexicalContribution = retrieval.ReciprocalRank(e.recipe.RRF.K, *entry.LexicalRank, e.recipe.RRF.LexicalWeight)
				}
			}
			if fused := pass.fused[d.controlID]; fused != nil {
				score, chunk := fused.score, fused.ordinal
				entry.Score, entry.Chunk = &score, &chunk
			}
		}
		out = append(out, entry)
	}
	return out
}

func cloneFilters(filters map[string][]string) map[string][]string {
	out := make(map[string][]string, len(filters))
	for key, values := range filters {
		out[key] = slices.Clone(values)
	}
	return out
}
