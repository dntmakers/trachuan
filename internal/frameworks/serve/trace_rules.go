//go:build frameworksproof

package serve

import (
	"reflect"
	"slices"
	"sort"
)

func consistentRanked(s SearchTrace) bool {
	if s.Global == nil {
		return false
	}
	scanVersions := make(map[string]bool, len(s.Request.ScanBodyVersions)+len(s.Request.ScanReducedVersions))
	for _, vh := range s.Request.ScanBodyVersions {
		scanVersions[vh] = true
	}
	for _, vh := range s.Request.ScanReducedVersions {
		scanVersions[vh] = true
	}
	licensed := s.Request.Path == "licensed"
	if !consistentPass(s.Global, s.Recipe, scanVersions, s.Request.Filters, licensed, licensed) {
		return false
	}
	if licensed {
		return consistentLicensed(s)
	}
	return consistentRetrievalTwo(s, scanVersions)
}

func consistentPass(pass []TracedControl, r TraceRecipe, versions map[string]bool, filters map[string][]string, licensed, checkFilters bool) bool {
	seen := make(map[string]bool, len(pass))
	lex := make([]TracedControl, 0, len(pass))
	denseEnded := false
	for i, c := range pass {
		vh, ok := handleVersion(c.Handle)
		if !ok || !versions[vh] || seen[c.Handle] || c.TieKey.Order == nil {
			return false
		}
		if checkFilters && !versionAllowed(vh, filters) {
			return false
		}
		seen[c.Handle] = true
		if c.DenseRank == nil {
			denseEnded = true
			if c.DenseChunk != nil || c.Cosine != nil || c.DenseKept != nil || c.DenseContribution != 0 ||
				c.BM25 != nil || c.LexicalChunk != nil || c.LexicalRank != nil || c.EffectiveRank != nil || c.LexicalKept != nil || c.LexicalContribution != 0 {
				return false
			}
			if i > 0 && pass[i-1].DenseRank == nil && !tieLess(pass[i-1].TieKey, c.TieKey) {
				return false
			}
		} else {
			if denseEnded || *c.DenseRank != i+1 || c.DenseChunk == nil || *c.DenseChunk < 0 || c.Cosine == nil || !finite(*c.Cosine) || *c.Cosine < -1 || *c.Cosine > 1 {
				return false
			}
			if i > 0 && !(*pass[i-1].Cosine > *c.Cosine || (*pass[i-1].Cosine == *c.Cosine && tieLess(pass[i-1].TieKey, c.TieKey))) {
				return false
			}
		}
		if c.BM25 == nil {
			if c.LexicalChunk != nil || c.LexicalRank != nil || c.EffectiveRank != nil || c.LexicalKept != nil || c.LexicalContribution != 0 {
				return false
			}
		} else {
			if !finite(*c.BM25) || *c.BM25 <= 0 || c.LexicalChunk == nil || *c.LexicalChunk < 0 || c.LexicalRank == nil || *c.LexicalRank < 1 {
				return false
			}
			lex = append(lex, c)
		}
	}
	sort.Slice(lex, func(i, j int) bool { return *lex[i].LexicalRank < *lex[j].LexicalRank })
	wantEff := make(map[string]int, len(lex))
	freeCount := 0
	licensedCount := map[string]int{}
	for i, c := range lex {
		if *c.LexicalRank != i+1 {
			return false
		}
		if i > 0 && !(*lex[i-1].BM25 > *c.BM25 || (*lex[i-1].BM25 == *c.BM25 && tieLess(lex[i-1].TieKey, c.TieKey))) {
			return false
		}
		if licensed {
			vh, _ := handleVersion(c.Handle)
			if c.Free {
				freeCount++
				wantEff[c.Handle] = freeCount
			} else {
				licensedCount[vh]++
				wantEff[c.Handle] = freeCount + licensedCount[vh]
			}
		}
	}
	rankOne := r.DenseWeight / float64(r.K+1)
	cutFloor := r.DenseWeight / float64(r.K+r.LexicalDepth+1)
	for _, c := range pass {
		if c.LexicalDepth != r.LexicalDepth {
			return false
		}
		if licensed {
			if !consistentLicensedControl(c, r, wantEff[c.Handle], rankOne, cutFloor) {
				return false
			}
		} else if !consistentRetrievalTwoControl(c, r) {
			return false
		}
	}
	return true
}

func expectedLicensedScores(r TraceRecipe, d, l int) (float64, float64, float64) {
	recip := func(rank int) float64 { return r.DenseWeight / float64(r.K+rank) }
	base := recip(d)
	floor := max(base, recip(r.LexicalDepth+1))
	if l == 0 || l >= d || l > r.LexicalDepth {
		return base, floor, 0
	}
	return base, floor, r.LexicalWeight * max(0, recip(l)-floor)
}

func consistentLicensedControl(c TracedControl, r TraceRecipe, eff int, rankOne, cutFloor float64) bool {
	if c.DenseDepth != nil || c.DenseKept != nil {
		return false
	}
	if eff > 0 {
		if c.EffectiveRank == nil || *c.EffectiveRank != eff || c.LexicalKept == nil || *c.LexicalKept != (eff <= r.LexicalDepth) {
			return false
		}
	}
	if c.DenseRank == nil {
		return c.Base == nil && c.Floor == nil && c.Credit == nil && c.Score == nil && c.Chunk == nil &&
			c.DenseContribution == 0 && c.LexicalContribution == 0
	}
	base, floor, credit := expectedLicensedScores(r, *c.DenseRank, eff)
	if floor < base || floor < cutFloor || credit < 0 || ((eff == 0 || eff >= *c.DenseRank || eff > r.LexicalDepth) && credit != 0) || credit > r.LexicalWeight*max(0, rankOne-base) {
		return false
	}
	return sameFloat(c.Base, base) && sameFloat(c.Floor, floor) && sameFloat(c.Credit, credit) &&
		c.DenseContribution == base && c.LexicalContribution == credit && sameFloat(c.Score, base+credit) && sameInt(c.Chunk, *c.DenseChunk)
}

func consistentRetrievalTwoControl(c TracedControl, r TraceRecipe) bool {
	if c.EffectiveRank != nil || c.Base != nil || c.Floor != nil || c.Credit != nil || !sameInt(c.DenseDepth, r.DenseDepth) {
		return false
	}
	dKept, dContrib := false, 0.0
	if c.DenseRank != nil {
		dKept = *c.DenseRank <= r.DenseDepth
		if c.DenseKept == nil || *c.DenseKept != dKept {
			return false
		}
		if dKept {
			dContrib = r.DenseWeight / float64(r.K+*c.DenseRank)
		}
	}
	lKept, lContrib := false, 0.0
	if c.LexicalRank != nil {
		lKept = *c.LexicalRank <= r.LexicalDepth
		if c.LexicalKept == nil || *c.LexicalKept != lKept {
			return false
		}
		if lKept {
			lContrib = r.LexicalWeight / float64(r.K+*c.LexicalRank)
		}
	}
	if c.DenseContribution != dContrib || c.LexicalContribution != lContrib {
		return false
	}
	if dKept || lKept {
		wantChunk, ok := expectedRetrievalTwoChunk(c)
		return ok && sameFloat(c.Score, dContrib+lContrib) && sameInt(c.Chunk, wantChunk)
	}
	return c.Score == nil && c.Chunk == nil
}

func consistentRetrievalTwo(s SearchTrace, versions map[string]bool) bool {
	if s.Families != nil || s.Cap != nil || s.Removed != nil {
		return false
	}
	allAllowed := true
	for vh := range versions {
		if !versionAllowed(vh, s.Request.Filters) {
			allAllowed = false
			break
		}
	}
	if allAllowed {
		if s.Restricted != nil {
			return false
		}
		return equalOrder(s.Order, fusedOrder(s.Global, "global"))
	}
	if s.Restricted == nil || !consistentPass(s.Restricted, s.Recipe, versions, s.Request.Filters, false, true) {
		return false
	}
	byHandle := make(map[string]TracedControl, len(s.Global))
	allowedCount := 0
	for _, c := range s.Global {
		byHandle[c.Handle] = c
		if vh, _ := handleVersion(c.Handle); versionAllowed(vh, s.Request.Filters) {
			allowedCount++
		}
	}
	if len(s.Restricted) != allowedCount {
		return false
	}
	restrictedSet := make(map[string]bool, len(s.Restricted))
	for _, c := range s.Restricted {
		g, ok := byHandle[c.Handle]
		if !ok || !sameProjectedInput(g, c) {
			return false
		}
		restrictedSet[c.Handle] = true
	}
	want := make([]TracedRank, 0, len(s.Order))
	seen := map[string]bool{}
	for _, hit := range fusedOrder(s.Global, "global") {
		if restrictedSet[hit.Handle] {
			want = append(want, hit)
			seen[hit.Handle] = true
		}
	}
	for _, hit := range fusedOrder(s.Restricted, "restricted") {
		if !seen[hit.Handle] {
			want = append(want, hit)
		}
	}
	return equalOrder(s.Order, want)
}

func consistentLicensed(s SearchTrace) bool {
	if s.Restricted != nil || s.Families == nil || s.Removed == nil || !sameInt(s.Cap, s.Recipe.DenseDepth+s.Recipe.LexicalDepth) {
		return false
	}
	sorted := make([]TracedControl, 0, len(s.Global))
	for _, c := range s.Global {
		if c.DenseRank != nil {
			sorted = append(sorted, c)
		}
	}
	sort.Slice(sorted, func(i, j int) bool {
		if *sorted[i].Score == *sorted[j].Score {
			return *sorted[i].DenseRank < *sorted[j].DenseRank
		}
		return *sorted[i].Score > *sorted[j].Score
	})
	if len(s.Families) != len(sorted) {
		return false
	}
	limit := min(len(sorted), *s.Cap)
	counts := map[string]int{}
	var first, deferred []TracedControl
	deferredAt := make([]int, len(sorted))
	for i, c := range sorted {
		f := s.Families[i]
		if f.Handle != c.Handle || f.Family == "" || f.Deferred == nil || f.Capped == nil {
			return false
		}
		counts[f.Family]++
		pos := counts[f.Family]
		if f.Position != pos || *f.Deferred != (pos > 4) {
			return false
		}
		if pos <= 4 {
			if len(first) < limit {
				first = append(first, c)
			}
		} else {
			deferredAt[i] = len(deferred) + 1
			if len(deferred) < limit {
				deferred = append(deferred, c)
			}
		}
	}
	deferredKeep := limit - len(first)
	pinSet := make(map[string]bool, len(s.Request.Pins))
	for _, pin := range s.Request.Pins {
		pinSet[pin] = true
	}
	keptFirst := map[string]bool{}
	for _, c := range first {
		keptFirst[c.Handle] = true
	}
	for i, f := range s.Families {
		wantCapped := false
		var wantSource *string
		if !*f.Deferred {
			if keptFirst[f.Handle] {
				src := "primary"
				wantSource = &src
			} else {
				wantCapped = true
			}
		} else if deferredAt[i] > 0 && deferredAt[i] <= deferredKeep {
			src := "deferred"
			wantSource = &src
		} else {
			wantCapped = true
		}
		if *f.Capped != wantCapped || !sameStringPtr(f.FillSource, wantSource) || f.Removed != (!wantCapped && pinSet[f.Handle]) {
			return false
		}
	}
	kept := make([]TracedRank, 0, limit)
	for _, c := range first {
		kept = append(kept, controlToRank(c, "primary"))
	}
	for _, c := range deferred[:deferredKeep] {
		kept = append(kept, controlToRank(c, "deferred"))
	}
	wantRemoved := []string{}
	wantOrder := make([]TracedRank, 0, len(s.Request.Pins)+len(kept))
	for _, pin := range s.Request.Pins {
		wantOrder = append(wantOrder, TracedRank{Handle: pin, Lookup: true, FillSource: "pin"})
	}
	for _, hit := range kept {
		if pinSet[hit.Handle] {
			wantRemoved = append(wantRemoved, hit.Handle)
		} else {
			wantOrder = append(wantOrder, hit)
		}
	}
	return slices.Equal(s.Removed, wantRemoved) && equalOrder(s.Order, wantOrder)
}

func expectedRetrievalTwoChunk(c TracedControl) (int, bool) {
	if c.DenseContribution > 0 && c.LexicalContribution > 0 && c.DenseChunk != nil && c.LexicalChunk != nil && *c.LexicalChunk != *c.DenseChunk {
		if c.LexicalContribution > c.DenseContribution {
			return *c.LexicalChunk, true
		}
		if c.LexicalContribution == c.DenseContribution {
			return min(*c.DenseChunk, *c.LexicalChunk), true
		}
		return *c.DenseChunk, true
	}
	if c.DenseContribution > 0 && c.DenseChunk != nil {
		return *c.DenseChunk, true
	}
	if c.LexicalContribution > 0 && c.LexicalChunk != nil {
		return *c.LexicalChunk, true
	}
	return 0, false
}

func fusedOrder(pass []TracedControl, source string) []TracedRank {
	fused := make([]TracedControl, 0, len(pass))
	for _, c := range pass {
		if c.Score != nil {
			fused = append(fused, c)
		}
	}
	sort.Slice(fused, func(i, j int) bool {
		if *fused[i].Score != *fused[j].Score {
			return *fused[i].Score > *fused[j].Score
		}
		return tieLess(fused[i].TieKey, fused[j].TieKey)
	})
	out := make([]TracedRank, 0, len(fused))
	for _, c := range fused {
		out = append(out, controlToRank(c, source))
	}
	return out
}

func controlToRank(c TracedControl, source string) TracedRank {
	score, chunk := *c.Score, *c.Chunk
	rank := TracedRank{Handle: c.Handle, Score: &score, ChunkOrdinal: &chunk, FillSource: source}
	if c.Cosine != nil {
		cosine := *c.Cosine
		rank.Cosine = &cosine
	}
	return rank
}

func sameProjectedInput(a, b TracedControl) bool {
	return a.Free == b.Free && reflect.DeepEqual(a.TieKey, b.TieKey) && sameIntPtr(a.DenseChunk, b.DenseChunk) &&
		sameFloatPtr(a.Cosine, b.Cosine) && sameIntPtr(a.LexicalChunk, b.LexicalChunk) && sameFloatPtr(a.BM25, b.BM25)
}
