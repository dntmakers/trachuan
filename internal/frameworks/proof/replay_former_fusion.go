//go:build frameworksproof

package proof

import (
	"container/heap"
	"slices"
	"sort"

	"danny.vn/trachuan/internal/frameworks/serve"
	"danny.vn/trachuan/internal/retrieval"
)

func ReplayFormerFusion(captured FormerCapturedRequest, pool FormerPoolIdentity) (FormerDiagnosticRow, error) {
	verifiedPool, key, err := formerVerifyInput(captured, pool)
	if err != nil {
		return FormerDiagnosticRow{}, err
	}
	trace := captured.Trace
	if trace.Request.WholeLookup {
		return formerLookupRow(key, FormerVariantFusionOnly, trace)
	}
	ranked, err := formerRankEditions(trace.Recipe, trace.Request.Filters, verifiedPool, trace.Global, trace.Restricted)
	if err != nil {
		return FormerDiagnosticRow{}, err
	}
	order := make([]string, 0, len(ranked))
	for _, hit := range ranked {
		order = append(order, hit.handle)
	}
	route := "ranked"
	decision := "abstain"
	var leader *FormerDiagnosticLeader
	if len(ranked) > 0 {
		cosine := ranked[0].cosine
		leader = &FormerDiagnosticLeader{Handle: ranked[0].handle, Cosine: &cosine}
		if cosine >= *trace.Threshold {
			decision = "answer"
		}
	}
	row := FormerDiagnosticRow{
		SourceReleases:  []string{key.Release},
		Recipe:          2,
		RequestKey:      key.RequestKeyString(),
		Variant:         FormerVariantFusionOnly,
		SourceTraceKeys: []string{key.TraceKeyString()},
		Order:           order,
		Leader:          leader,
		Route:           &route,
		Decision:        &decision,
	}
	if err = ValidateFormerDiagnosticRow(row); err != nil {
		return FormerDiagnosticRow{}, ErrFormerReplayTrace
	}
	return row, nil
}

type formerArmItem struct {
	handle  string
	version string
	free    bool
	tieKey  serve.TracedTieKey
	ordinal int
	value   float64
}

type formerEditionScore struct {
	handle  string
	tieKey  serve.TracedTieKey
	score   float64
	cosine  float64
	lexical float64
	ordinal int
}

func (r *formerEditionScore) add(ordinal int, score float64) {
	if score > r.score || score == r.score && ordinal < r.ordinal {
		r.ordinal = ordinal
	}
	r.score += score
}

type formerEditionScores struct {
	open, restricted formerEditionScore
}

func formerRankEditions(r serve.TraceRecipe, filters map[string][]string, pool FormerPoolIdentity, global, restrictedPass []serve.TracedControl) ([]formerEditionScore, error) {
	poolAccess := make(map[string]string, len(pool.Versions))
	allowedVersions := make(map[string]bool, len(pool.Versions))
	for _, v := range pool.Versions {
		poolAccess[v.Handle] = v.Access
		if formerVersionAllowed(v, filters) {
			allowedVersions[v.Handle] = true
		}
	}
	seenGlobal := make(map[string]bool, len(global))
	expectedRestricted := make(map[string]bool, len(global))
	hasFree := false
	dense := make([]formerArmItem, 0, len(global))
	lexical := make([]formerArmItem, 0, len(global))
	denseOrder := make([]int, 0, len(global))
	lexOrder := make([]int, 0, len(global))
	for _, c := range global {
		vh, ok := formerControlVersion(c.Handle)
		access, inPool := poolAccess[vh]
		if !ok || !inPool || c.Free != (access == "free") || seenGlobal[c.Handle] || c.TieKey.Order == nil {
			return nil, ErrFormerReplayTrace
		}
		seenGlobal[c.Handle] = true
		if allowedVersions[vh] {
			expectedRestricted[c.Handle] = true
		}
		if c.Free {
			hasFree = true
		}
		if c.DenseRank == nil {
			if c.DenseChunk != nil || c.Cosine != nil || c.BM25 != nil || c.LexicalRank != nil || c.LexicalChunk != nil {
				return nil, ErrFormerReplayTrace
			}
			continue
		}
		if *c.DenseRank < 1 || c.DenseChunk == nil || *c.DenseChunk < 0 || c.Cosine == nil || !formerFiniteCosine(*c.Cosine) {
			return nil, ErrFormerReplayTrace
		}
		dense = append(dense, formerArmItem{handle: c.Handle, version: vh, free: c.Free, tieKey: c.TieKey, ordinal: *c.DenseChunk, value: *c.Cosine})
		denseOrder = append(denseOrder, *c.DenseRank)
		if c.BM25 != nil || c.LexicalRank != nil || c.LexicalChunk != nil {
			if c.BM25 == nil || !formerFinite(*c.BM25) || *c.BM25 <= 0 || c.LexicalRank == nil || *c.LexicalRank < 1 || c.LexicalChunk == nil || *c.LexicalChunk < 0 {
				return nil, ErrFormerReplayTrace
			}
			lexical = append(lexical, formerArmItem{handle: c.Handle, version: vh, free: c.Free, tieKey: c.TieKey, ordinal: *c.LexicalChunk, value: *c.BM25})
			lexOrder = append(lexOrder, *c.LexicalRank)
		}
	}
	orderedDense, err := formerSortByRank(dense, denseOrder)
	if err != nil {
		return nil, err
	}
	orderedLex, err := formerSortByRank(lexical, lexOrder)
	if err != nil {
		return nil, err
	}
	filtered := len(expectedRestricted) < len(global)
	var allowed map[string]bool
	if filtered {
		if restrictedPass == nil || len(restrictedPass) != len(expectedRestricted) {
			return nil, ErrFormerReplayTrace
		}
		allowed = make(map[string]bool, len(restrictedPass))
		for _, c := range restrictedPass {
			if !expectedRestricted[c.Handle] || allowed[c.Handle] {
				return nil, ErrFormerReplayTrace
			}
			allowed[c.Handle] = true
		}
	} else if restrictedPass != nil {
		return nil, ErrFormerReplayTrace
	}
	byHandle := make(map[string]*formerEditionScores, len(orderedDense))
	scan := func(arm []formerArmItem, depth int, weight float64, sparse bool) {
		local := make(map[string]int)
		shared, restricted := 0, 0
		for _, c := range arm {
			rank := shared + local[c.version] + 1
			if !hasFree || c.free {
				shared++
			} else {
				local[c.version]++
			}
			if allowed != nil && !allowed[c.handle] {
				continue
			}
			restricted++
			s := byHandle[c.handle]
			if !sparse {
				hit := formerEditionScore{handle: c.handle, tieKey: c.tieKey, cosine: c.value}
				s = &formerEditionScores{open: hit, restricted: hit}
				byHandle[c.handle] = s
			} else {
				s.open.lexical, s.restricted.lexical = c.value, c.value
			}
			if rank <= depth {
				s.open.add(c.ordinal, retrieval.ReciprocalRank(r.K, rank, weight))
			}
			if filtered && restricted <= depth {
				s.restricted.add(c.ordinal, retrieval.ReciprocalRank(r.K, restricted, weight))
			}
		}
	}
	scan(orderedDense, r.DenseDepth, r.DenseWeight, false)
	scan(orderedLex, r.LexicalDepth, r.LexicalWeight, true)
	limit := r.DenseDepth + r.LexicalDepth
	result := make([]formerEditionScore, 0, limit)
	h := &formerEditionHeap{items: make([]formerEditionScore, 0, limit)}
	for _, s := range byHandle {
		h.offer(s.open)
	}
	result = h.appendSorted(result)
	if filtered && len(result) < limit {
		h.items = h.items[: 0 : limit-len(result)]
		for _, s := range byHandle {
			if s.open.score <= 0 {
				h.offer(s.restricted)
			}
		}
		result = h.appendSorted(result)
	}
	return result, nil
}

func formerSortByRank(items []formerArmItem, ranks []int) ([]formerArmItem, error) {
	out := make([]formerArmItem, len(items))
	used := make([]bool, len(items))
	for i, rank := range ranks {
		if rank < 1 || rank > len(items) || used[rank-1] {
			return nil, ErrFormerReplayTrace
		}
		used[rank-1] = true
		out[rank-1] = items[i]
	}
	return out, nil
}

func formerTieLess(a, b serve.TracedTieKey) bool {
	if a.VersionOrder != b.VersionOrder {
		return a.VersionOrder < b.VersionOrder
	}
	if n := slices.Compare(a.Order, b.Order); n != 0 {
		return n < 0
	}
	return a.Citation < b.Citation
}

type formerEditionHeap struct {
	items []formerEditionScore
}

func (h *formerEditionHeap) better(a, b formerEditionScore) bool {
	if a.score != b.score {
		return a.score > b.score
	}
	if a.cosine != b.cosine {
		return a.cosine > b.cosine
	}
	if a.lexical != b.lexical {
		return a.lexical > b.lexical
	}
	return formerTieLess(a.tieKey, b.tieKey)
}

func (h *formerEditionHeap) Len() int           { return len(h.items) }
func (h *formerEditionHeap) Less(i, j int) bool { return h.better(h.items[j], h.items[i]) }
func (h *formerEditionHeap) Swap(i, j int)      { h.items[i], h.items[j] = h.items[j], h.items[i] }
func (h *formerEditionHeap) Push(x any)         { h.items = append(h.items, x.(formerEditionScore)) }
func (h *formerEditionHeap) Pop() any {
	i := len(h.items) - 1
	last := h.items[i]
	h.items = h.items[:i]
	return last
}

func (h *formerEditionHeap) offer(hit formerEditionScore) {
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

func (h *formerEditionHeap) appendSorted(out []formerEditionScore) []formerEditionScore {
	sort.Sort(sort.Reverse(h))
	return append(out, h.items...)
}
