//go:build frameworksproof

package serve

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"math"
	"slices"
	"sort"

	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/retrieval"
)

type traceVersion struct {
	v   version
	pos int
}

func (e *Engine) TraceSearch(ctx context.Context, request Request, caller Caller) (SearchTrace, error) {
	run, err := e.search(ctx, request, caller, nil)
	if err != nil && !SearchRefused(ctx, err) {
		return SearchTrace{}, err
	}
	traced := e.observe(run, err)
	response, searchErr := e.Search(ctx, request, caller)
	if searchErr != nil && !SearchRefused(ctx, searchErr) {
		return SearchTrace{}, searchErr
	}
	if disagreement := e.agreeTrace(traced, request, caller, response, searchErr); disagreement != nil {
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
	releaseBody, releaseReduced := []string{}, []string{}
	for i, v := range e.versions {
		versions[v.id] = traceVersion{v: v, pos: i}
		if run.projection.allowed[v.id] {
			releaseBody = append(releaseBody, v.handle)
		} else {
			releaseReduced = append(releaseReduced, v.handle)
		}
	}
	traced.Recipe = TraceRecipe{
		Version: e.recipe.Version, DenseDepth: e.recipe.DenseDepth, LexicalDepth: e.recipe.LexicalDepth,
		K: e.recipe.RRF.K, DenseWeight: e.recipe.RRF.DenseWeight, LexicalWeight: e.recipe.RRF.LexicalWeight,
	}
	licensed := run.projection.licensedPath
	path := "retrieval_2"
	if licensed {
		path = "licensed"
	}
	traced.Request = TraceRequest{
		Filters: cloneFilters(run.request.Filters), ReleaseBodyVersions: releaseBody, ReleaseReducedVersions: releaseReduced,
		Path: path, WholeLookup: run.whole, QuerySHA256: querySHA256(run.request.Query),
	}
	traced.Lookup, traced.Position = run.lookup, run.position
	traced.Decision = "answer"
	if run.response.Abstain {
		traced.Decision = "abstain"
	}
	if !run.lookup {
		threshold := run.threshold
		traced.Threshold = &threshold
		if len(run.ranks.hits) > 0 {
			cosine := run.ranks.hits[0].cosine
			traced.FirstCosine = &cosine
		}
	}
	allowedControls := e.controlsFor(run.ids)
	controls := allowedControls
	if !run.whole && !licensed {
		controls = e.controlsFor(e.selectVersions(Request{}))
	}
	handleOf := func(id int64) string {
		c := controls[id]
		return controlHandle(versions[c.versionID].v, c)
	}
	if run.whole {
		traced.Request.Route = "lookup"
		traced.Order = make([]TracedRank, 0, len(run.ranks.hits))
		for _, r := range run.ranks.hits {
			traced.Order = append(traced.Order, TracedRank{Handle: handleOf(r.controlID), Lookup: true, FillSource: "lookup"})
		}
		return traced
	}
	traced.Request.ScanBodyVersions = versionHandles(run.projection.readable, versions)
	traced.Request.ScanReducedVersions = versionHandles(run.projection.reduced, versions)
	traced.Request.QueryVectorRef = queryVectorRef(run.vector)
	stats, scan := "shared", traceScanReleaseWide
	if licensed {
		stats = "local"
		if len(run.request.Filters) > 0 {
			scan = "filtered"
		}
	}
	traced.Request.Statistics, traced.Request.Scan = &stats, &scan
	traced.Global = e.observePass(run.ranks.global, controls, versions, licensed)
	if licensed {
		e.observeLicensed(&traced, run, controls, versions, handleOf)
		return traced
	}
	traced.Request.Route = "ranked"
	if run.ranks.hasRestricted {
		traced.Restricted = e.observePass(run.ranks.restricted, allowedControls, versions, false)
	}
	traced.Order = make([]TracedRank, 0, len(run.ranks.hits))
	for i, r := range run.ranks.hits {
		src := "global"
		if i >= run.ranks.globalCount {
			src = "restricted"
		}
		score, cosine, ordinal := r.score, r.cosine, r.ordinal
		traced.Order = append(traced.Order, TracedRank{
			Handle: handleOf(r.controlID), Score: &score, Cosine: &cosine, ChunkOrdinal: &ordinal, FillSource: src,
		})
	}
	return traced
}

func (e *Engine) observeLicensed(traced *SearchTrace, run searchRun, controls map[int64]*control, versions map[int64]traceVersion, handleOf func(int64) string) {
	pins := make([]string, 0, len(run.pins))
	pinSet := make(map[int64]bool, len(run.pins))
	for _, pin := range run.pins {
		pins = append(pins, handleOf(pin.controlID))
		pinSet[pin.controlID] = true
	}
	traced.Request.Pins = pins
	if len(pins) > 0 {
		traced.Request.Route = "pins"
	} else {
		traced.Request.Route = "ranked"
	}
	capLimit := e.recipe.DenseDepth + e.recipe.LexicalDepth
	traced.Cap = &capLimit
	sorted := run.ranks.global.hits
	limit := min(len(sorted), capLimit)
	counts := map[string]int{}
	var firstIDs, deferredIDs []int64
	deferredAt := make([]int, len(sorted))
	families := make([]TracedFamily, len(sorted))
	for i, hit := range sorted {
		v := versions[controls[hit.controlID].versionID].v
		family := steprecipe.RetrievalFamily(v.info.Code, v.cisBenchmark)
		counts[family]++
		pos := counts[family]
		deferred := pos > 4
		families[i] = TracedFamily{Handle: handleOf(hit.controlID), Family: family, Position: pos, Deferred: &deferred}
		if pos <= 4 {
			if len(firstIDs) < limit {
				firstIDs = append(firstIDs, hit.controlID)
			}
		} else {
			deferredAt[i] = len(deferredIDs) + 1
			if len(deferredIDs) < limit {
				deferredIDs = append(deferredIDs, hit.controlID)
			}
		}
	}
	deferredKeep := limit - len(firstIDs)
	keptFirst := make(map[int64]bool, len(firstIDs))
	for _, id := range firstIDs {
		keptFirst[id] = true
	}
	familySource := make(map[int64]string, limit)
	for i, hit := range sorted {
		capped := false
		if !*families[i].Deferred {
			if keptFirst[hit.controlID] {
				src := "primary"
				families[i].FillSource = &src
				familySource[hit.controlID] = src
			} else {
				capped = true
			}
		} else if deferredAt[i] > 0 && deferredAt[i] <= deferredKeep {
			src := "deferred"
			families[i].FillSource = &src
			familySource[hit.controlID] = src
		} else {
			capped = true
		}
		families[i].Capped = &capped
		families[i].Removed = !capped && pinSet[hit.controlID]
	}
	removed := []string{}
	for _, id := range append(firstIDs, deferredIDs[:deferredKeep]...) {
		if pinSet[id] {
			removed = append(removed, handleOf(id))
		}
	}
	traced.Families, traced.Removed = families, removed
	traced.Order = make([]TracedRank, 0, len(run.ranks.hits))
	for _, r := range run.ranks.hits {
		if r.lookup {
			traced.Order = append(traced.Order, TracedRank{Handle: handleOf(r.controlID), Lookup: true, FillSource: "pin"})
			continue
		}
		score, cosine, ordinal := r.score, r.cosine, r.ordinal
		traced.Order = append(traced.Order, TracedRank{
			Handle: handleOf(r.controlID), Score: &score, Cosine: &cosine, ChunkOrdinal: &ordinal, FillSource: familySource[r.controlID],
		})
	}
}

func (e *Engine) observePass(pass rankPass, controls map[int64]*control, versions map[int64]traceVersion, licensed bool) []TracedControl {
	lexRank := make(map[int64]int, len(pass.lex))
	lexCand := make(map[int64]candidate, len(pass.lex))
	for i, c := range pass.lex {
		lexRank[c.controlID] = i + 1
		lexCand[c.controlID] = c
	}
	var effective map[int64]int
	if licensed {
		rankVersions := make(map[int64]rankVersion, len(e.versions))
		for i, v := range e.versions {
			rankVersions[v.id] = rankVersion{position: i, free: v.info.Access == "free"}
		}
		effective = make(map[int64]int, len(pass.lex))
		fillLicensedLexicalRanks(pass.lex, controls, rankVersions, effective)
	}
	byHit := make(map[int64]ranked, len(pass.hits))
	for _, hit := range pass.hits {
		byHit[hit.controlID] = hit
	}
	emitted := make(map[int64]bool, len(pass.dense))
	out := make([]TracedControl, 0, len(controls))
	for i, d := range pass.dense {
		emitted[d.controlID] = true
		rank := i + 1
		out = append(out, e.observeControl(controls[d.controlID], versions, &d, &rank, lexCand, lexRank, effective, byHit, licensed))
	}
	missing := make([]*control, 0, max(0, len(controls)-len(emitted)))
	for id, c := range controls {
		if !emitted[id] {
			missing = append(missing, c)
		}
	}
	sort.Slice(missing, func(i, j int) bool {
		return tieLess(controlTieKey(missing[i], versions), controlTieKey(missing[j], versions))
	})
	for _, c := range missing {
		out = append(out, e.observeControl(c, versions, nil, nil, lexCand, lexRank, effective, byHit, licensed))
	}
	return out
}

func (e *Engine) observeControl(c *control, versions map[int64]traceVersion, dense *candidate, denseRank *int, lexCand map[int64]candidate, lexRank, effective map[int64]int, byHit map[int64]ranked, licensed bool) TracedControl {
	vi := versions[c.versionID]
	entry := TracedControl{
		Handle: controlHandle(vi.v, c), Free: vi.v.info.Access == "free",
		TieKey: controlTieKey(c, versions), LexicalDepth: e.recipe.LexicalDepth,
	}
	if dense != nil {
		chunk, cosine, rank := dense.ordinal, dense.cosine, *denseRank
		entry.DenseChunk, entry.Cosine, entry.DenseRank = &chunk, &cosine, &rank
	}
	if lc, ok := lexCand[c.id]; ok {
		bm25, chunk, rank := lc.bm25, lc.ordinal, lexRank[c.id]
		entry.BM25, entry.LexicalChunk, entry.LexicalRank = &bm25, &chunk, &rank
	}
	if licensed {
		eff := effective[c.id]
		if eff > 0 {
			er, kept := eff, eff <= e.recipe.LexicalDepth
			entry.EffectiveRank, entry.LexicalKept = &er, &kept
		}
		if dense != nil {
			base, floor, credit := traceLicensedScores(e.recipe, *denseRank, eff)
			entry.Base, entry.Floor, entry.Credit = &base, &floor, &credit
			entry.DenseContribution, entry.LexicalContribution = base, credit
		}
		if hit, ok := byHit[c.id]; ok {
			score, chunk := hit.score, hit.ordinal
			entry.Score, entry.Chunk = &score, &chunk
		}
		return entry
	}
	dd := e.recipe.DenseDepth
	entry.DenseDepth = &dd
	if dense != nil {
		dKept := *denseRank <= dd
		entry.DenseKept = &dKept
		if dKept {
			entry.DenseContribution = retrieval.ReciprocalRank(e.recipe.RRF.K, *denseRank, e.recipe.RRF.DenseWeight)
		}
	}
	if entry.LexicalRank != nil {
		lKept := *entry.LexicalRank <= e.recipe.LexicalDepth
		entry.LexicalKept = &lKept
		if lKept {
			entry.LexicalContribution = retrieval.ReciprocalRank(e.recipe.RRF.K, *entry.LexicalRank, e.recipe.RRF.LexicalWeight)
		}
	}
	if fused, ok := byHit[c.id]; ok {
		score, chunk := fused.score, fused.ordinal
		entry.Score, entry.Chunk = &score, &chunk
	}
	return entry
}

func traceLicensedScores(r recipe, d, l int) (float64, float64, float64) {
	recip := func(rank int) float64 { return r.RRF.DenseWeight / float64(r.RRF.K+rank) }
	base := recip(d)
	floor := max(base, recip(r.LexicalDepth+1))
	if l == 0 || l >= d || l > r.LexicalDepth {
		return base, floor, 0
	}
	return base, floor, r.RRF.LexicalWeight * max(0, recip(l)-floor)
}

func controlTieKey(c *control, versions map[int64]traceVersion) TracedTieKey {
	order := []int{}
	if len(c.order) > 0 {
		order = slices.Clone(c.order)
	}
	return TracedTieKey{VersionOrder: versions[c.versionID].pos, Order: order, Citation: c.citation}
}

func versionHandles(ids []int64, versions map[int64]traceVersion) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, versions[id].v.handle)
	}
	return out
}

func querySHA256(query string) string {
	sum := sha256.Sum256([]byte(query))
	return hex.EncodeToString(sum[:])
}

func queryVectorRef(values []float32) *string {
	if len(values) == 0 {
		return nil
	}
	h := sha256.New()
	var buf [4]byte
	for _, v := range values {
		binary.LittleEndian.PutUint32(buf[:], math.Float32bits(v))
		_, _ = h.Write(buf[:])
	}
	ref := hex.EncodeToString(h.Sum(nil))
	return &ref
}

func cloneFilters(filters map[string][]string) map[string][]string {
	out := make(map[string][]string, len(filters))
	for key, values := range filters {
		out[key] = slices.Clone(values)
	}
	return out
}
