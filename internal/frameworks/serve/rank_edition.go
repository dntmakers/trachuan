package serve

import (
	"container/heap"
	"sort"

	"danny.vn/trachuan/internal/retrieval"
)

type editionScore struct {
	ranked
	lexical float64
}

func (r *editionScore) add(c candidate, score float64) {
	if score > r.score || score == r.score && c.ordinal < r.ordinal {
		r.chunkID, r.ordinal = c.chunkID, c.ordinal
	}
	r.score += score
}

type editionScores struct {
	open, restricted editionScore
}

func (e *Engine) rankEditions(chunks []candidate, controls, allowed map[int64]*control, pin *control) []ranked {
	order := make(map[int64]int, len(e.versions))
	free := make(map[int64]bool)
	for i, v := range e.versions {
		order[v.id] = i
		if v.info.Access == "free" {
			free[v.id] = true
		}
	}
	less := func(a, b int64) bool {
		x, y := controls[a], controls[b]
		if x.versionID != y.versionID {
			return order[x.versionID] < order[y.versionID]
		}
		return lessWithinVersion(x, y)
	}
	dense, lexical := sortedArms(chunks, less)
	byID := make(map[int64]*editionScores, len(allowed))
	filtered := len(allowed) < len(controls)
	scan := func(arm []candidate, depth int, weight float64, sparse bool) {
		local := make(map[int64]int)
		shared, restricted := 0, 0
		for _, c := range arm {
			v := controls[c.controlID].versionID
			rank := shared + local[v] + 1
			if len(free) == 0 || free[v] {
				shared++
			} else {
				local[v]++
			}
			if allowed[c.controlID] == nil {
				continue
			}
			restricted++
			if pin != nil && pin.id == c.controlID {
				continue
			}
			s := byID[c.controlID]
			if !sparse {
				hit := editionScore{ranked: ranked{controlID: c.controlID, cosine: c.cosine}}
				s = &editionScores{open: hit, restricted: hit}
				byID[c.controlID] = s
			} else {
				s.open.lexical, s.restricted.lexical = c.bm25, c.bm25
			}
			if rank <= depth {
				s.open.add(c, retrieval.ReciprocalRank(e.recipe.RRF.K, rank, weight))
			}
			if filtered && restricted <= depth {
				s.restricted.add(c, retrieval.ReciprocalRank(e.recipe.RRF.K, restricted, weight))
			}
		}
	}
	scan(dense, e.recipe.DenseDepth, e.recipe.RRF.DenseWeight, false)
	scan(lexical, e.recipe.LexicalDepth, e.recipe.RRF.LexicalWeight, true)
	limit := e.recipe.DenseDepth + e.recipe.LexicalDepth
	result := make([]ranked, 0, limit)
	if pin != nil {
		result = append(result, ranked{controlID: pin.id})
	}
	h := &editionHeap{less: less, items: make([]editionScore, 0, limit-len(result))}
	for _, s := range byID {
		h.offer(s.open)
	}
	result = h.appendSorted(result)
	if filtered && len(result) < limit {
		h.items = h.items[: 0 : limit-len(result)]
		for _, s := range byID {
			if s.open.score <= 0 {
				h.offer(s.restricted)
			}
		}
		result = h.appendSorted(result)
	}
	return result
}

type editionHeap struct {
	less  func(int64, int64) bool
	items []editionScore
}

func (h *editionHeap) better(a, b editionScore) bool {
	if a.score != b.score {
		return a.score > b.score
	}
	if a.cosine != b.cosine {
		return a.cosine > b.cosine
	}
	if a.lexical != b.lexical {
		return a.lexical > b.lexical
	}
	return h.less(a.controlID, b.controlID)
}

func (h *editionHeap) Len() int           { return len(h.items) }
func (h *editionHeap) Less(i, j int) bool { return h.better(h.items[j], h.items[i]) }
func (h *editionHeap) Swap(i, j int)      { h.items[i], h.items[j] = h.items[j], h.items[i] }
func (h *editionHeap) Push(x any)         { h.items = append(h.items, x.(editionScore)) }
func (h *editionHeap) Pop() any {
	i := len(h.items) - 1
	last := h.items[i]
	h.items = h.items[:i]
	return last
}
func (h *editionHeap) offer(hit editionScore) {
	if hit.score <= 0 {
		return
	}
	if len(h.items) < cap(h.items) {
		heap.Push(h, hit)
	} else if h.better(hit, h.items[0]) {
		h.items[0] = hit
		heap.Fix(h, 0)
	}
}
func (h *editionHeap) appendSorted(out []ranked) []ranked {
	sort.Sort(sort.Reverse(h))
	for _, hit := range h.items {
		out = append(out, hit.ranked)
	}
	return out
}
