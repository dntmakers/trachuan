//go:build frameworksproof

package proof

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"danny.vn/trachuan/internal/frameworks/serve"
	"danny.vn/trachuan/internal/releaseverify"
)

func formerVerifyInput(in FormerReplayInput) (FormerPoolIdentity, error) {
	if !releaseverify.ValidFrameworksRelease(in.SourceRelease) || in.RequestKey == "" || in.SourceTraceKey == "" || in.Trace == nil || in.Trace.Err != nil {
		return FormerPoolIdentity{}, ErrFormerReplayTrace
	}
	if in.Trace.Response.Release != in.SourceRelease || (in.Request.Release != "" && in.Request.Release != in.SourceRelease) {
		return FormerPoolIdentity{}, ErrFormerReplayTrace
	}
	if !utf8.ValidString(in.Request.Query) || strings.TrimSpace(in.Request.Query) == "" || strings.ContainsRune(in.Request.Query, 0) {
		return FormerPoolIdentity{}, ErrFormerReplayTrace
	}
	r := in.Trace.Recipe
	if r.Version != 2 || r.DenseDepth <= 0 || r.LexicalDepth <= 0 || r.K <= 0 ||
		!formerFinite(r.DenseWeight) || r.DenseWeight <= 0 || !formerFinite(r.LexicalWeight) || r.LexicalWeight <= 0 {
		return FormerPoolIdentity{}, ErrFormerReplayTrace
	}
	if in.Trace.Request.Path != "retrieval_2" || in.Trace.Order == nil {
		return FormerPoolIdentity{}, ErrFormerReplayTrace
	}
	pool, err := formerVerifyPool(in.Pool, in.Trace.Request.ReleaseBodyVersions, in.Trace.Request.ReleaseReducedVersions)
	if err != nil {
		return FormerPoolIdentity{}, err
	}
	if err = formerVerifyFilters(in.Request.Filters, in.Trace.Request.Filters, pool); err != nil {
		return FormerPoolIdentity{}, err
	}
	poolVersions := make(map[string]bool, len(pool.Versions))
	for _, v := range pool.Versions {
		poolVersions[v.Handle] = true
	}
	seenOrder := make(map[string]bool, len(in.Trace.Order))
	if in.Trace.Request.WholeLookup {
		if in.Trace.Request.Route != "lookup" || len(in.Trace.Order) == 0 {
			return FormerPoolIdentity{}, ErrFormerReplayTrace
		}
		for _, entry := range in.Trace.Order {
			vh, ok := formerControlVersion(entry.Handle)
			if !entry.Lookup || !ok || !poolVersions[vh] || seenOrder[entry.Handle] {
				return FormerPoolIdentity{}, ErrFormerReplayTrace
			}
			seenOrder[entry.Handle] = true
		}
		return pool, nil
	}
	if in.Trace.Request.Route != "ranked" || in.Trace.Threshold == nil || !formerFinite(*in.Trace.Threshold) || in.Trace.Global == nil {
		return FormerPoolIdentity{}, ErrFormerReplayTrace
	}
	for _, entry := range in.Trace.Order {
		vh, ok := formerControlVersion(entry.Handle)
		if !ok || !poolVersions[vh] || seenOrder[entry.Handle] {
			return FormerPoolIdentity{}, ErrFormerReplayTrace
		}
		seenOrder[entry.Handle] = true
	}
	return pool, nil
}

func formerVerifyPool(pool FormerPoolIdentity, releaseBody, releaseReduced []string) (FormerPoolIdentity, error) {
	if len(pool.Versions) == 0 {
		return FormerPoolIdentity{}, ErrFormerReplayTrace
	}
	type orderKey struct {
		code, released string
		ordinal        int
	}
	versionSet := make(map[string]bool, len(pool.Versions))
	orderKeys := make(map[orderKey]bool, len(pool.Versions))
	sorted := make([]FormerVersionIdentity, len(pool.Versions))
	for i, v := range pool.Versions {
		if !formerValidVersionHandle(v.Handle) || v.Handle != "fw:"+v.Code+":"+v.Version || versionSet[v.Handle] {
			return FormerPoolIdentity{}, ErrFormerReplayTrace
		}
		if len(v.Released) != len(time.DateOnly) {
			return FormerPoolIdentity{}, ErrFormerReplayTrace
		}
		if _, err := time.Parse(time.DateOnly, v.Released); err != nil || v.Ordinal <= 0 {
			return FormerPoolIdentity{}, ErrFormerReplayTrace
		}
		key := orderKey{v.Code, v.Released, v.Ordinal}
		if orderKeys[key] {
			return FormerPoolIdentity{}, ErrFormerReplayTrace
		}
		versionSet[v.Handle] = true
		orderKeys[key] = true
		seenControl := make(map[string]bool, len(v.Controls))
		for _, c := range v.Controls {
			vh, ok := formerControlVersion(c.Handle)
			if !ok || vh != v.Handle || c.Norm == "" || seenControl[c.Handle] {
				return FormerPoolIdentity{}, ErrFormerReplayTrace
			}
			seenControl[c.Handle] = true
		}
		sorted[i] = v
	}
	traceVersions := make(map[string]bool, len(releaseBody)+len(releaseReduced))
	for _, list := range [][]string{releaseBody, releaseReduced} {
		for _, vh := range list {
			if !versionSet[vh] || traceVersions[vh] {
				return FormerPoolIdentity{}, ErrFormerReplayTrace
			}
			traceVersions[vh] = true
		}
	}
	if len(traceVersions) != len(versionSet) {
		return FormerPoolIdentity{}, ErrFormerReplayTrace
	}
	slices.SortFunc(sorted, func(a, b FormerVersionIdentity) int {
		if n := cmp.Compare(a.Code, b.Code); n != 0 {
			return n
		}
		if n := cmp.Compare(b.Released, a.Released); n != 0 {
			return n
		}
		return cmp.Compare(b.Ordinal, a.Ordinal)
	})
	return FormerPoolIdentity{Versions: sorted}, nil
}

func formerVerifyFilters(reqFilters, traceFilters map[string][]string, pool FormerPoolIdentity) error {
	if traceFilters == nil {
		return ErrFormerReplayTrace
	}
	codes := make(map[string]bool, len(pool.Versions))
	handles := make(map[string]bool, len(pool.Versions))
	for _, v := range pool.Versions {
		codes[v.Code], handles[v.Handle] = true, true
	}
	norm := make(map[string][]string)
	for key, values := range reqFilters {
		if key != "frameworks" && key != "versions" {
			return ErrFormerReplayTrace
		}
		for _, val := range values {
			if (key == "frameworks" && !codes[val]) || (key == "versions" && !handles[val]) {
				return ErrFormerReplayTrace
			}
		}
		if len(values) > 0 {
			cp := slices.Clone(values)
			slices.Sort(cp)
			norm[key] = slices.Compact(cp)
		}
	}
	if !maps.EqualFunc(norm, traceFilters, slices.Equal) {
		return ErrFormerReplayTrace
	}
	return nil
}

func formerLookupRow(release, requestKey, variant, traceKey string, trace *serve.SearchTrace) (FormerDiagnosticRow, error) {
	order := make([]string, 0, len(trace.Order))
	for _, entry := range trace.Order {
		order = append(order, entry.Handle)
	}
	route, decision := "lookup", "answer"
	row := FormerDiagnosticRow{
		SourceReleases:  []string{release},
		Recipe:          2,
		RequestKey:      requestKey,
		Variant:         variant,
		SourceTraceKeys: []string{traceKey},
		Order:           order,
		Leader:          &FormerDiagnosticLeader{Handle: order[0]},
		Route:           &route,
		Decision:        &decision,
	}
	if err := ValidateFormerDiagnosticRow(row); err != nil {
		return FormerDiagnosticRow{}, ErrFormerReplayTrace
	}
	return row, nil
}
