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

func formerVerifyInput(captured FormerCapturedRequest, pool FormerPoolIdentity) (FormerPoolIdentity, error) {
	key := captured.Key
	trace := captured.Trace
	if !releaseverify.ValidFrameworksRelease(key.Release) || key.RequestKey == "" || key.SourceTraceKey == "" || trace == nil || trace.Err != nil {
		return FormerPoolIdentity{}, ErrFormerReplayTrace
	}
	if trace.Response.Release != key.Release || (captured.Request.Release != "" && captured.Request.Release != key.Release) {
		return FormerPoolIdentity{}, ErrFormerReplayTrace
	}
	if !utf8.ValidString(captured.Request.Query) || strings.TrimSpace(captured.Request.Query) == "" || strings.ContainsRune(captured.Request.Query, 0) {
		return FormerPoolIdentity{}, ErrFormerReplayTrace
	}
	if trace.Request.QuerySHA256 != FormerQuerySHA256(captured.Request.Query) {
		return FormerPoolIdentity{}, ErrFormerReplayTrace
	}
	r := trace.Recipe
	if key.Recipe != 2 || r.Version != 2 || r.DenseDepth <= 0 || r.LexicalDepth <= 0 || r.K <= 0 ||
		!formerFinite(r.DenseWeight) || r.DenseWeight <= 0 || !formerFinite(r.LexicalWeight) || r.LexicalWeight <= 0 {
		return FormerPoolIdentity{}, ErrFormerReplayTrace
	}
	if key.Path != "retrieval_2" || trace.Request.Path != key.Path || trace.Order == nil {
		return FormerPoolIdentity{}, ErrFormerReplayTrace
	}
	verifiedPool, err := formerVerifyPool(pool, trace.Request.ReleaseBodyVersions, trace.Request.ReleaseReducedVersions)
	if err != nil {
		return FormerPoolIdentity{}, err
	}
	if err = formerVerifyFilters(key.Filters, captured.Request.Filters, trace.Request.Filters, verifiedPool); err != nil {
		return FormerPoolIdentity{}, err
	}
	poolVersions := make(map[string]bool, len(verifiedPool.Versions))
	for _, v := range verifiedPool.Versions {
		poolVersions[v.Handle] = true
	}
	seenOrder := make(map[string]bool, len(trace.Order))
	if trace.Request.WholeLookup {
		if trace.Request.Route != "lookup" || len(trace.Order) == 0 {
			return FormerPoolIdentity{}, ErrFormerReplayTrace
		}
		for _, entry := range trace.Order {
			vh, ok := formerControlVersion(entry.Handle)
			if !entry.Lookup || !ok || !poolVersions[vh] || seenOrder[entry.Handle] {
				return FormerPoolIdentity{}, ErrFormerReplayTrace
			}
			seenOrder[entry.Handle] = true
		}
		return verifiedPool, nil
	}
	if trace.Request.Route != "ranked" || trace.Threshold == nil || !formerFinite(*trace.Threshold) || trace.Global == nil {
		return FormerPoolIdentity{}, ErrFormerReplayTrace
	}
	for _, entry := range trace.Order {
		vh, ok := formerControlVersion(entry.Handle)
		if !ok || !poolVersions[vh] || seenOrder[entry.Handle] {
			return FormerPoolIdentity{}, ErrFormerReplayTrace
		}
		seenOrder[entry.Handle] = true
	}
	return verifiedPool, nil
}

func formerVerifyPool(pool FormerPoolIdentity, releaseBody, releaseReduced []string) (FormerPoolIdentity, error) {
	if len(pool.Versions) == 0 {
		return FormerPoolIdentity{}, ErrFormerReplayTrace
	}
	type orderKey struct {
		code     string
		dated    bool
		released string
		ordinal  int
	}
	versionSet := make(map[string]bool, len(pool.Versions))
	orderKeys := make(map[orderKey]bool, len(pool.Versions))
	sorted := make([]FormerVersionIdentity, len(pool.Versions))
	for i, v := range pool.Versions {
		if !formerValidVersionHandle(v.Handle) || v.Handle != "fw:"+v.Code+":"+v.Version || versionSet[v.Handle] || v.Ordinal <= 0 {
			return FormerPoolIdentity{}, ErrFormerReplayTrace
		}
		key := orderKey{code: v.Code, ordinal: v.Ordinal}
		if v.Released != nil {
			date := *v.Released
			if len(date) != len(time.DateOnly) {
				return FormerPoolIdentity{}, ErrFormerReplayTrace
			}
			if _, err := time.Parse(time.DateOnly, date); err != nil {
				return FormerPoolIdentity{}, ErrFormerReplayTrace
			}
			key.dated, key.released = true, date
		}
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
		switch {
		case a.Released != nil && b.Released == nil:
			return -1
		case a.Released == nil && b.Released != nil:
			return 1
		case a.Released != nil && b.Released != nil:
			if n := cmp.Compare(*b.Released, *a.Released); n != 0 {
				return n
			}
		}
		return cmp.Compare(b.Ordinal, a.Ordinal)
	})
	return FormerPoolIdentity{Versions: sorted}, nil
}

func formerVerifyFilters(keyFilters, reqFilters, traceFilters map[string][]string, pool FormerPoolIdentity) error {
	if keyFilters == nil || traceFilters == nil {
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
	if !maps.EqualFunc(norm, traceFilters, slices.Equal) || !maps.EqualFunc(norm, keyFilters, slices.Equal) {
		return ErrFormerReplayTrace
	}
	return nil
}

func formerLookupRow(key FormerRequestKey, variant string, trace *serve.SearchTrace) (FormerDiagnosticRow, error) {
	order := make([]string, 0, len(trace.Order))
	for _, entry := range trace.Order {
		order = append(order, entry.Handle)
	}
	route, decision := "lookup", "answer"
	row := FormerDiagnosticRow{
		SourceReleases:  []string{key.Release},
		Recipe:          2,
		RequestKey:      key.RequestKey,
		Variant:         variant,
		SourceTraceKeys: []string{key.SourceTraceKey},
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
