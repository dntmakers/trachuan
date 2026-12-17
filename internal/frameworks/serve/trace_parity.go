//go:build frameworksproof

package serve

import (
	"math"
	"reflect"
)

const ErrTraceDisagreement failure = "trace_disagreement"

func agree(traced SearchTrace, response Response, err error) error {
	if !sameError(traced.Err, err) || !reflect.DeepEqual(traced.Response, response) || !consistent(traced) {
		return ErrTraceDisagreement
	}
	return nil
}

func sameError(a, b error) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Error() == b.Error()
}

func consistent(s SearchTrace) bool {
	if s.Err != nil {
		return s.Order == nil && s.Threshold == nil && s.FirstCosine == nil && !s.Lookup && s.Position == 0 &&
			s.Decision == "" && s.Global == nil && s.Restricted == nil && s.Families == nil && s.Cap == nil && s.Removed == nil &&
			s.Recipe == (TraceRecipe{}) && reflect.DeepEqual(s.Request, TraceRequest{})
	}
	if !validRecipe(s.Recipe) || !validRequest(s) || !consistentPage(s) || !decided(s) {
		return false
	}
	if s.Request.WholeLookup {
		return consistentLookup(s)
	}
	return consistentRanked(s)
}

func validRecipe(r TraceRecipe) bool {
	return (r.Version == 2 || r.Version == 4) && r.DenseDepth > 0 && r.LexicalDepth > 0 && r.K > 0 &&
		finite(r.DenseWeight) && r.DenseWeight > 0 && finite(r.LexicalWeight) && r.LexicalWeight > 0
}

func validRequest(s SearchTrace) bool {
	req := s.Request
	if req.Filters == nil || req.BodyVersions == nil || req.ReducedVersions == nil {
		return false
	}
	seen := make(map[string]bool, len(req.BodyVersions)+len(req.ReducedVersions))
	for _, list := range [][]string{req.BodyVersions, req.ReducedVersions} {
		for _, vh := range list {
			if vh == "" || seen[vh] {
				return false
			}
			seen[vh] = true
		}
	}
	if req.Path != "retrieval_2" && (req.Path != "licensed" || s.Recipe.Version != 4) {
		return false
	}
	switch req.Route {
	case "lookup":
		return req.WholeLookup && s.Lookup && req.Pins == nil && req.Statistics == nil && req.Scan == nil
	case "pins":
		if req.Path != "licensed" || req.WholeLookup || !s.Lookup || len(req.Pins) == 0 || !uniqueStrings(req.Pins) {
			return false
		}
		return validScopes(req)
	case "ranked":
		if req.WholeLookup || s.Lookup {
			return false
		}
		if req.Path == "licensed" {
			if req.Pins == nil || len(req.Pins) != 0 {
				return false
			}
		} else if req.Pins != nil {
			return false
		}
		return validScopes(req)
	default:
		return false
	}
}

func validScopes(req TraceRequest) bool {
	if req.Statistics == nil || req.Scan == nil {
		return false
	}
	wantStats, wantScan := "shared", "release"
	if req.Path == "licensed" {
		wantStats = "local"
		if len(req.Filters) > 0 {
			wantScan = "filtered"
		}
	}
	return *req.Statistics == wantStats && *req.Scan == wantScan
}

func consistentPage(s SearchTrace) bool {
	if s.Order == nil || s.Position < 0 {
		return false
	}
	end := s.Position + len(s.Response.Hits)
	if end > len(s.Order) || (s.Response.NextCursor != "") != (end < len(s.Order)) {
		return false
	}
	for i, hit := range s.Response.Hits {
		if !sameHit(hit, s.Order[s.Position+i]) {
			return false
		}
	}
	return true
}

func consistentLookup(s SearchTrace) bool {
	if s.Global != nil || s.Restricted != nil || s.Families != nil || s.Cap != nil || s.Removed != nil || len(s.Order) == 0 {
		return false
	}
	seen := make(map[string]bool, len(s.Order))
	for _, entry := range s.Order {
		if !entry.Lookup || entry.FillSource != "lookup" || !wellFormed(entry) || entry.Handle == "" || seen[entry.Handle] {
			return false
		}
		seen[entry.Handle] = true
	}
	return true
}

func uniqueStrings(items []string) bool {
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		if item == "" || seen[item] {
			return false
		}
		seen[item] = true
	}
	return true
}

func equalOrder(a, b []TracedRank) bool {
	return reflect.DeepEqual(a, b)
}

func sameHit(hit Hit, entry TracedRank) bool {
	lookup := hit.Lookup != nil && *hit.Lookup
	if hit.Handle != entry.Handle || lookup != entry.Lookup || (hit.Score == nil) != (entry.Score == nil) {
		return false
	}
	return hit.Score == nil || *hit.Score == *entry.Score
}

func wellFormed(entry TracedRank) bool {
	if entry.Lookup {
		return entry.Score == nil && entry.Cosine == nil && entry.ChunkOrdinal == nil
	}
	return entry.Score != nil && entry.Cosine != nil && entry.ChunkOrdinal != nil
}

func decided(s SearchTrace) bool {
	r := s.Response
	wantDecision := "answer"
	if r.Abstain {
		wantDecision = "abstain"
	}
	if s.Decision != wantDecision {
		return false
	}
	if s.Lookup {
		return len(s.Order) > 0 && s.Order[0].Lookup && s.Threshold == nil && s.FirstCosine == nil && !r.Abstain && r.Reason == ""
	}
	switch {
	case s.Threshold == nil || !finite(*s.Threshold):
		return false
	case len(s.Order) == 0:
		return s.FirstCosine == nil && r.Abstain && r.Reason == "no_hits"
	case s.FirstCosine == nil || *s.FirstCosine != *s.Order[0].Cosine:
		return false
	case *s.FirstCosine < *s.Threshold:
		return r.Abstain && r.Reason == "low_confidence"
	default:
		return !r.Abstain && r.Reason == ""
	}
}

func sameFloat(p *float64, want float64) bool { return p != nil && !math.IsNaN(*p) && *p == want }
func sameInt(p *int, want int) bool           { return p != nil && *p == want }

func sameFloatPtr(a, b *float64) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

func sameIntPtr(a, b *int) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

func sameStringPtr(a, b *string) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}
