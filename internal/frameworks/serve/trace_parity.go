//go:build frameworksproof

package serve

import (
	"math"
	"reflect"
	"slices"
	"strings"
)

const ErrTraceDisagreement failure = "trace_disagreement"

func (e *Engine) agreeTrace(traced SearchTrace, request Request, caller Caller, response Response, err error) error {
	if disagreement := agree(traced, response, err); disagreement != nil {
		return disagreement
	}
	if traced.Err != nil {
		return nil
	}
	if !e.matchesEngineRoster(traced, request, caller) {
		return ErrTraceDisagreement
	}
	return nil
}

func (e *Engine) matchesEngineRoster(traced SearchTrace, request Request, caller Caller) bool {
	r, err := e.validate(request)
	if err != nil {
		return false
	}
	if traced.Request.QuerySHA256 != querySHA256(request.Query) {
		return false
	}
	p := e.project(caller)
	versions := make(map[int64]version, len(e.versions))
	wantReleaseBody, wantReleaseReduced := []string{}, []string{}
	for _, v := range e.versions {
		versions[v.id] = v
		if p.allowed[v.id] {
			wantReleaseBody = append(wantReleaseBody, v.handle)
		} else {
			wantReleaseReduced = append(wantReleaseReduced, v.handle)
		}
	}
	if !slices.Equal(traced.Request.ReleaseBodyVersions, wantReleaseBody) || !slices.Equal(traced.Request.ReleaseReducedVersions, wantReleaseReduced) {
		return false
	}
	if traced.Request.WholeLookup {
		return true
	}
	ids := e.selectVersions(r)
	allowedControls := e.controlsFor(ids)
	if p.licensedPath {
		return passMatchesControls(traced.Global, allowedControls, versions) && traced.Restricted == nil
	}
	allControls := e.controlsFor(e.selectVersions(Request{}))
	if !passMatchesControls(traced.Global, allControls, versions) {
		return false
	}
	if len(allowedControls) == len(allControls) {
		return traced.Restricted == nil
	}
	return traced.Restricted != nil && passMatchesControls(traced.Restricted, allowedControls, versions)
}

func passMatchesControls(pass []TracedControl, controls map[int64]*control, versions map[int64]version) bool {
	if len(pass) != len(controls) {
		return false
	}
	expected := make(map[string]bool, len(controls))
	for _, c := range controls {
		expected[controlHandle(versions[c.versionID], c)] = true
	}
	for _, entry := range pass {
		if !expected[entry.Handle] {
			return false
		}
		delete(expected, entry.Handle)
	}
	return len(expected) == 0
}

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
	if req.Filters == nil || req.ReleaseBodyVersions == nil || req.ReleaseReducedVersions == nil || !isLowerHex64(req.QuerySHA256) {
		return false
	}
	if !disjointUniqueVersions(req.ReleaseBodyVersions, req.ReleaseReducedVersions) {
		return false
	}
	if req.Path != "retrieval_2" && (req.Path != "licensed" || s.Recipe.Version != 4) {
		return false
	}
	switch req.Route {
	case "lookup":
		return req.WholeLookup && s.Lookup && req.Pins == nil && req.QueryVectorRef == nil &&
			req.ScanBodyVersions == nil && req.ScanReducedVersions == nil && req.Statistics == nil && req.Scan == nil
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
	if req.Statistics == nil || req.Scan == nil || req.QueryVectorRef == nil || !isLowerHex64(*req.QueryVectorRef) ||
		req.ScanBodyVersions == nil || req.ScanReducedVersions == nil ||
		!disjointUniqueVersions(req.ScanBodyVersions, req.ScanReducedVersions) {
		return false
	}
	wantStats, wantScan := "shared", traceScanReleaseWide
	if req.Path == "licensed" {
		wantStats = "local"
		if len(req.Filters) > 0 {
			wantScan = "filtered"
		}
		if !slices.Equal(req.ScanBodyVersions, filterVersions(req.ReleaseBodyVersions, req.Filters)) ||
			!slices.Equal(req.ScanReducedVersions, filterVersions(req.ReleaseReducedVersions, req.Filters)) {
			return false
		}
	} else if !slices.Equal(req.ScanBodyVersions, req.ReleaseBodyVersions) || !slices.Equal(req.ScanReducedVersions, req.ReleaseReducedVersions) {
		return false
	}
	return *req.Statistics == wantStats && *req.Scan == wantScan
}

func disjointUniqueVersions(a, b []string) bool {
	seen := make(map[string]bool, len(a)+len(b))
	for _, list := range [][]string{a, b} {
		for _, vh := range list {
			if !validVersionHandle(vh) || seen[vh] {
				return false
			}
			seen[vh] = true
		}
	}
	return true
}

func filterVersions(list []string, filters map[string][]string) []string {
	out := make([]string, 0, len(list))
	for _, vh := range list {
		if versionAllowed(vh, filters) {
			out = append(out, vh)
		}
	}
	return out
}

func isLowerHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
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
	case s.FirstCosine == nil || !finite(*s.FirstCosine) || s.Order[0].Lookup || s.Order[0].Cosine == nil || !finite(*s.Order[0].Cosine) || *s.FirstCosine != *s.Order[0].Cosine:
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

func tieLess(a, b TracedTieKey) bool {
	if a.VersionOrder != b.VersionOrder {
		return a.VersionOrder < b.VersionOrder
	}
	if n := slices.Compare(a.Order, b.Order); n != 0 {
		return n < 0
	}
	return a.Citation < b.Citation
}

func validVersionHandle(vh string) bool {
	parts := strings.Split(vh, ":")
	return len(parts) == 3 && parts[0] == "fw" && parts[1] != "" && parts[2] != ""
}

func handleVersion(raw string) (string, bool) {
	vh, citation, ok := strings.Cut(raw, "#")
	return vh, ok && citation != "" && validVersionHandle(vh)
}

func versionAllowed(vh string, filters map[string][]string) bool {
	if !validVersionHandle(vh) {
		return false
	}
	parts := strings.Split(vh, ":")
	if f := filters["frameworks"]; len(f) > 0 && !slices.Contains(f, parts[1]) {
		return false
	}
	if f := filters["versions"]; len(f) > 0 && !slices.Contains(f, vh) {
		return false
	}
	return true
}
