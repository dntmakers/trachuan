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

func formerVerifyInput(captured FormerCapturedRequest, pool FormerPoolIdentity) (FormerPoolIdentity, FormerRequestKey, error) {
	verifiedPool, derivedKey, err := formerDeriveBinding(captured.Case, captured.Key.Caller, captured.Request, captured.Trace, pool)
	if err != nil {
		return FormerPoolIdentity{}, FormerRequestKey{}, err
	}
	if !formerEqualRequestKey(derivedKey, captured.Key) {
		return FormerPoolIdentity{}, FormerRequestKey{}, ErrFormerReplayTrace
	}
	return verifiedPool, derivedKey, nil
}

func formerDeriveBinding(verifiedCase FormerCase, caller string, request serve.Request, trace *serve.SearchTrace, pool FormerPoolIdentity) (FormerPoolIdentity, FormerRequestKey, error) {
	if trace == nil || trace.Err != nil || verifiedCase.ID == "" {
		return FormerPoolIdentity{}, FormerRequestKey{}, ErrFormerReplayTrace
	}
	if !releaseverify.ValidFrameworksRelease(trace.Response.Release) || pool.Release != trace.Response.Release || (request.Release != "" && request.Release != trace.Response.Release) {
		return FormerPoolIdentity{}, FormerRequestKey{}, ErrFormerReplayTrace
	}
	if !utf8.ValidString(verifiedCase.Query) || strings.TrimSpace(verifiedCase.Query) == "" || strings.ContainsRune(verifiedCase.Query, 0) {
		return FormerPoolIdentity{}, FormerRequestKey{}, ErrFormerReplayTrace
	}
	if request.Query != verifiedCase.Query || trace.Request.QuerySHA256 != FormerQuerySHA256(verifiedCase.Query) {
		return FormerPoolIdentity{}, FormerRequestKey{}, ErrFormerReplayTrace
	}
	r := trace.Recipe
	if r.Version != 2 || r.DenseDepth <= 0 || r.LexicalDepth <= 0 || r.K <= 0 ||
		!formerFinite(r.DenseWeight) || r.DenseWeight <= 0 || !formerFinite(r.LexicalWeight) || r.LexicalWeight <= 0 {
		return FormerPoolIdentity{}, FormerRequestKey{}, ErrFormerReplayTrace
	}
	if trace.Request.Path != "retrieval_2" || trace.Order == nil || trace.Position < 0 || trace.Position > len(trace.Order) {
		return FormerPoolIdentity{}, FormerRequestKey{}, ErrFormerReplayTrace
	}
	verifiedPool, err := formerVerifyPool(pool, trace.Request.ReleaseBodyVersions, trace.Request.ReleaseReducedVersions)
	if err != nil {
		return FormerPoolIdentity{}, FormerRequestKey{}, err
	}
	if err = formerVerifyCaller(caller, verifiedPool, trace.Request.ReleaseBodyVersions, trace.Request.ReleaseReducedVersions); err != nil {
		return FormerPoolIdentity{}, FormerRequestKey{}, err
	}
	normFilters, err := formerVerifyFilters(request.Filters, trace.Request.Filters, verifiedPool)
	if err != nil {
		return FormerPoolIdentity{}, FormerRequestKey{}, err
	}
	poolVersions := make(map[string]bool, len(verifiedPool.Versions))
	for _, v := range verifiedPool.Versions {
		poolVersions[v.Handle] = true
	}
	seenOrder := make(map[string]bool, len(trace.Order))
	if trace.Request.WholeLookup {
		if trace.Request.Route != "lookup" || len(trace.Order) == 0 {
			return FormerPoolIdentity{}, FormerRequestKey{}, ErrFormerReplayTrace
		}
		for _, entry := range trace.Order {
			vh, ok := formerControlVersion(entry.Handle)
			if !entry.Lookup || !ok || !poolVersions[vh] || seenOrder[entry.Handle] {
				return FormerPoolIdentity{}, FormerRequestKey{}, ErrFormerReplayTrace
			}
			seenOrder[entry.Handle] = true
		}
	} else {
		if trace.Request.Route != "ranked" || trace.Threshold == nil || !formerFinite(*trace.Threshold) || trace.Global == nil {
			return FormerPoolIdentity{}, FormerRequestKey{}, ErrFormerReplayTrace
		}
		for _, entry := range trace.Order {
			vh, ok := formerControlVersion(entry.Handle)
			if !ok || !poolVersions[vh] || seenOrder[entry.Handle] {
				return FormerPoolIdentity{}, FormerRequestKey{}, ErrFormerReplayTrace
			}
			seenOrder[entry.Handle] = true
		}
	}
	mode := FormerModeOpen
	if len(normFilters) > 0 {
		mode = FormerModeFiltered
	}
	derivedKey := FormerRequestKey{
		Release:     trace.Response.Release,
		Recipe:      r.Version,
		CaseID:      verifiedCase.ID,
		Caller:      caller,
		Mode:        mode,
		Page:        trace.Position,
		Path:        trace.Request.Path,
		Filters:     normFilters,
		QuerySHA256: trace.Request.QuerySHA256,
	}
	return verifiedPool, derivedKey, nil
}

func formerEqualRequestKey(a, b FormerRequestKey) bool {
	return a.Release == b.Release &&
		a.Recipe == b.Recipe &&
		a.CaseID == b.CaseID &&
		a.Caller == b.Caller &&
		a.Mode == b.Mode &&
		a.Page == b.Page &&
		a.Path == b.Path &&
		a.QuerySHA256 == b.QuerySHA256 &&
		b.Filters != nil &&
		maps.EqualFunc(a.Filters, b.Filters, slices.Equal)
}

func formerVerifyPool(pool FormerPoolIdentity, releaseBody, releaseReduced []string) (FormerPoolIdentity, error) {
	if len(pool.Versions) == 0 || releaseBody == nil || releaseReduced == nil {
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
		if v.Access != "free" && v.Access != "licensed" {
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
	return FormerPoolIdentity{Release: pool.Release, Versions: sorted}, nil
}

func formerVerifyCaller(caller string, pool FormerPoolIdentity, releaseBody, releaseReduced []string) error {
	body := make(map[string]bool, len(releaseBody))
	for _, vh := range releaseBody {
		body[vh] = true
	}
	switch caller {
	case FormerCallerFreeOnly:
		for _, v := range pool.Versions {
			if body[v.Handle] != (v.Access == "free") {
				return ErrFormerReplayTrace
			}
		}
		return nil
	case FormerCallerFull:
		if len(releaseReduced) != 0 || len(body) != len(pool.Versions) {
			return ErrFormerReplayTrace
		}
		return nil
	default:
		return ErrFormerReplayTrace
	}
}

func formerVerifyFilters(reqFilters, traceFilters map[string][]string, pool FormerPoolIdentity) (map[string][]string, error) {
	if traceFilters == nil {
		return nil, ErrFormerReplayTrace
	}
	codes := make(map[string]bool, len(pool.Versions))
	handles := make(map[string]bool, len(pool.Versions))
	for _, v := range pool.Versions {
		codes[v.Code], handles[v.Handle] = true, true
	}
	norm := make(map[string][]string)
	for key, values := range reqFilters {
		if key != "frameworks" && key != "versions" {
			return nil, ErrFormerReplayTrace
		}
		for _, val := range values {
			if (key == "frameworks" && !codes[val]) || (key == "versions" && !handles[val]) {
				return nil, ErrFormerReplayTrace
			}
		}
		if len(values) > 0 {
			cp := slices.Clone(values)
			slices.Sort(cp)
			norm[key] = slices.Compact(cp)
		}
	}
	if !maps.EqualFunc(norm, traceFilters, slices.Equal) {
		return nil, ErrFormerReplayTrace
	}
	return norm, nil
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
		RequestKey:      key.RequestKeyString(),
		Variant:         variant,
		SourceTraceKeys: []string{key.TraceKeyString()},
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
