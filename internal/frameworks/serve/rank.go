package serve

import (
	"slices"
	"sort"

	"danny.vn/trachuan/internal/retrieval"
)

type candidate struct {
	chunkID, controlID, versionID int64
	ordinal, length               int
	cosine, bm25                  float64
}

type ranked struct {
	controlID, chunkID int64
	score, cosine      float64
	ordinal            int
	lookup             bool
}

type rankPass struct {
	dense     []candidate
	lex       []candidate
	effective map[int64]int
	fused     map[int64]*ranked
	hits      []ranked
}

type familyEntry struct {
	controlID int64
	family    string
	position  int
	deferred  bool
	capped    bool
	source    string
}

type rankResult struct {
	hits        []ranked
	global      *rankPass
	restricted  *rankPass
	globalCount int
	family      []familyEntry
	removed     []int64
}

func (e *Engine) less(a, b *control) bool {
	if a.versionID != b.versionID {
		for _, v := range e.versions {
			if v.id == a.versionID {
				return true
			}
			if v.id == b.versionID {
				return false
			}
		}
	}
	if compared := slices.Compare(a.order, b.order); compared != 0 {
		return compared < 0
	}
	return a.citation < b.citation
}

type armWinners struct{ dense, lexical candidate }

func rankArms(chunks []candidate, controls map[int64]*control, less func(*control, *control) bool) ([]candidate, []candidate) {
	byControl := make(map[int64]armWinners)
	for _, c := range chunks {
		best, seen := byControl[c.controlID]
		if !seen || c.cosine > best.dense.cosine || (c.cosine == best.dense.cosine && c.ordinal < best.dense.ordinal) {
			best.dense = c
		}
		if !seen || c.bm25 > best.lexical.bm25 || (c.bm25 == best.lexical.bm25 && c.ordinal < best.lexical.ordinal) {
			best.lexical = c
		}
		byControl[c.controlID] = best
	}
	dense := make([]candidate, 0, len(byControl))
	var lex []candidate
	for _, best := range byControl {
		dense = append(dense, best.dense)
		if best.lexical.bm25 > 0 {
			lex = append(lex, best.lexical)
		}
	}
	sort.Slice(dense, func(i, j int) bool {
		if dense[i].cosine != dense[j].cosine {
			return dense[i].cosine > dense[j].cosine
		}
		return less(controls[dense[i].controlID], controls[dense[j].controlID])
	})
	sort.Slice(lex, func(i, j int) bool {
		if lex[i].bm25 != lex[j].bm25 {
			return lex[i].bm25 > lex[j].bm25
		}
		return less(controls[lex[i].controlID], controls[lex[j].controlID])
	})
	return dense, lex
}

func (e *Engine) rank(chunks []candidate, controls map[int64]*control) rankPass {
	dense, lex := rankArms(chunks, controls, e.less)
	fused := map[int64]*ranked{}
	chunkScores := map[int64]map[int64]float64{}
	add := func(arm []candidate, depth int, weight float64) {
		for i, c := range arm[:min(depth, len(arm))] {
			r, ok := fused[c.controlID]
			if !ok {
				r = &ranked{controlID: c.controlID}
				fused[c.controlID] = r
				chunkScores[c.controlID] = map[int64]float64{}
			}
			score := retrieval.ReciprocalRank(e.recipe.RRF.K, i+1, weight)
			r.score += score
			chunkScores[c.controlID][c.chunkID] += score
		}
	}
	add(dense, e.recipe.DenseDepth, e.recipe.RRF.DenseWeight)
	add(lex, e.recipe.LexicalDepth, e.recipe.RRF.LexicalWeight)
	result := make([]ranked, 0, len(fused))
	for _, c := range dense {
		if r := fused[c.controlID]; r != nil {
			r.cosine = c.cosine
		}
	}
	for _, c := range chunks {
		r := fused[c.controlID]
		if r == nil {
			continue
		}
		scores := chunkScores[c.controlID]
		if scores[c.chunkID] > scores[r.chunkID] || (scores[c.chunkID] == scores[r.chunkID] && c.ordinal < r.ordinal) {
			r.chunkID, r.ordinal = c.chunkID, c.ordinal
		}
	}
	for _, r := range fused {
		result = append(result, *r)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].score != result[j].score {
			return result[i].score > result[j].score
		}
		return e.less(controls[result[i].controlID], controls[result[j].controlID])
	})
	return rankPass{dense: dense, lex: lex, fused: fused, hits: result}
}

func (e *Engine) threshold(licensed bool) float64 {
	if licensed {
		return *e.recipe.Abstention.EntitledThreshold
	}
	return *e.recipe.Abstention.Threshold
}

func abstainBelow(response *Response, hits []ranked, threshold float64) {
	response.Abstain, response.Reason, response.Message = false, "", ""
	if len(hits) == 0 {
		response.Abstain, response.Reason = true, "no_hits"
	} else if hits[0].cosine < threshold {
		response.Abstain, response.Reason = true, "low_confidence"
	}
}
