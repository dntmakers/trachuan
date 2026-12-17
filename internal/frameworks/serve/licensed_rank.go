package serve

import (
	"slices"
	"sort"

	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/retrieval"
)

func (r recipe) licensedScore(d, l int) float64 {
	reciprocal := func(rank int) float64 { return retrieval.ReciprocalRank(r.RRF.K, rank, r.RRF.DenseWeight) }
	base := reciprocal(d)
	if l == 0 || l >= d || l > r.LexicalDepth {
		return base
	}
	floor := max(base, reciprocal(r.LexicalDepth+1))
	return base + r.RRF.LexicalWeight*max(0, reciprocal(l)-floor)
}

type rankVersion struct {
	position int
	free     bool
	family   string
}

func fillLicensedLexicalRanks(lex []candidate, controls map[int64]*control, versions map[int64]rankVersion, dst map[int64]int) {
	free := 0
	licensed := map[int64]int{}
	for _, c := range lex {
		id := controls[c.controlID].versionID
		if versions[id].free {
			free++
			dst[c.controlID] = free
		} else {
			licensed[id]++
			dst[c.controlID] = free + licensed[id]
		}
	}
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
	fillLicensedLexicalRanks(lex, controls, versions, lexicalRanks)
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
	counts := map[string]int{}
	for _, hit := range hits {
		family := versions[controls[hit.controlID].versionID].family
		counts[family]++
		if counts[family] <= 4 {
			first = append(first, hit)
			if len(first) == limit {
				break
			}
		} else if len(deferred) < limit {
			deferred = append(deferred, hit)
		}
	}
	return rankResult{hits: append(first, deferred[:limit-len(first)]...), global: rankPass{dense: dense, lex: lex, hits: hits}}
}
