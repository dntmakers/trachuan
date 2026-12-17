package serve

import (
	"slices"
	"sort"

	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/retrieval"
)

func (r recipe) licensedComponents(d, l int) (float64, float64, float64) {
	reciprocal := func(rank int) float64 { return retrieval.ReciprocalRank(r.RRF.K, rank, r.RRF.DenseWeight) }
	base := reciprocal(d)
	floor := max(base, reciprocal(r.LexicalDepth+1))
	if l == 0 || l >= d || l > r.LexicalDepth {
		return base, floor, 0
	}
	return base, floor, r.RRF.LexicalWeight * max(0, reciprocal(l)-floor)
}

func (r recipe) licensedScore(d, l int) float64 {
	base, _, credit := r.licensedComponents(d, l)
	return base + credit
}

type rankVersion struct {
	position int
	free     bool
	family   string
}

func (e *Engine) rankLicensed(chunks []candidate, controls map[int64]*control) rankResult {
	versions := make(map[int64]rankVersion, len(e.versions))
	for i, v := range e.versions {
		versions[v.id] = rankVersion{position: i, free: v.info.Access == "free", family: steprecipe.RetrievalFamily(v.info.Code, v.cisBenchmark)}
	}
	less := func(a, b *control) bool {
		if a.versionID != b.versionID {
			return versions[a.versionID].position < versions[b.versionID].position
		}
		if n := slices.Compare(a.order, b.order); n != 0 {
			return n < 0
		}
		return a.citation < b.citation
	}
	dense, lex := rankArms(chunks, controls, less)
	lexicalRanks := make(map[int64]int, len(lex))
	free := 0
	licensed := map[int64]int{}
	for _, c := range lex {
		id := controls[c.controlID].versionID
		if versions[id].free {
			free++
			lexicalRanks[c.controlID] = free
		} else {
			licensed[id]++
			lexicalRanks[c.controlID] = free + licensed[id]
		}
	}
	hits := make([]ranked, len(dense))
	denseRanks := make(map[int64]int, len(dense))
	for i, c := range dense {
		denseRanks[c.controlID] = i
		hits[i] = ranked{controlID: c.controlID, chunkID: c.chunkID, ordinal: c.ordinal, cosine: c.cosine, score: e.recipe.licensedScore(i+1, lexicalRanks[c.controlID])}
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].score == hits[j].score {
			return denseRanks[hits[i].controlID] < denseRanks[hits[j].controlID]
		}
		return hits[i].score > hits[j].score
	})
	limit := min(len(hits), e.recipe.DenseDepth+e.recipe.LexicalDepth)
	first := make([]ranked, 0, limit)
	deferred := make([]ranked, 0, limit)
	deferredAt := make([]int, len(hits))
	entries := make([]familyEntry, len(hits))
	counts := map[string]int{}
	for i, hit := range hits {
		family := versions[controls[hit.controlID].versionID].family
		counts[family]++
		pos := counts[family]
		entries[i] = familyEntry{controlID: hit.controlID, family: family, position: pos, deferred: pos > 4}
		if pos <= 4 {
			if len(first) < limit {
				first = append(first, hit)
				entries[i].source = "primary"
			} else {
				entries[i].capped = true
			}
		} else {
			deferredAt[i] = len(deferred) + 1
			if len(deferred) < limit {
				deferred = append(deferred, hit)
			} else {
				entries[i].capped = true
			}
		}
	}
	deferredKeep := limit - len(first)
	for i := range entries {
		if !entries[i].deferred {
			continue
		}
		if !entries[i].capped && deferredAt[i] <= deferredKeep {
			entries[i].source = "deferred"
		} else {
			entries[i].capped = true
		}
	}
	pass := rankPass{dense: dense, lex: lex, effective: lexicalRanks, hits: hits}
	return rankResult{hits: append(first, deferred[:deferredKeep]...), global: &pass, family: entries}
}
