//go:build frameworksproof

package proof

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"danny.vn/trachuan/internal/frameworks/businesskey"
	"danny.vn/trachuan/internal/frameworks/serve"
	"danny.vn/trachuan/internal/retrieval"
	"golang.org/x/text/unicode/norm"
)

func validateGrowthPrefixes(f GrowthFixture, editionsByID map[string]GrowthEdition, controlsByEdition map[string]map[string]GrowthControl) (map[string]validatedPrefix, error) {
	if len(f.Base) == 0 || len(f.Orders) == 0 {
		return nil, fmt.Errorf("growth fixture requires base and orders")
	}
	used := map[string]bool{}
	buildPrefix := func(ids []string) (validatedPrefix, error) {
		vp := validatedPrefix{
			editions: make(map[string]bool, len(ids)),
			codes:    map[string]bool{},
			versions: map[string]bool{},
			handles:  map[string]bool{},
		}
		for _, id := range ids {
			ed, ok := editionsByID[id]
			if !ok {
				return validatedPrefix{}, fmt.Errorf("unknown edition id %q", id)
			}
			if vp.editions[id] {
				return validatedPrefix{}, fmt.Errorf("duplicate edition id %q in prefix", id)
			}
			vp.editions[id] = true
			used[id] = true
			vp.codes[ed.Code] = true
			vp.versions["fw:"+ed.Code+":"+ed.Version] = true
			for citation := range controlsByEdition[id] {
				handle := "fw:" + ed.Code + ":" + ed.Version + "#" + businesskey.EncodeCitation(citation)
				vp.handles[handle] = true
			}
		}
		for _, id := range ids {
			ed := editionsByID[id]
			if ed.Amends != "" && !vp.versions["fw:"+ed.Code+":"+ed.Amends] {
				return validatedPrefix{}, fmt.Errorf("amended edition missing for %q", id)
			}
		}
		return vp, nil
	}
	basePrefix, err := buildPrefix(f.Base)
	if err != nil {
		return nil, err
	}
	prefixes := map[string]validatedPrefix{"base": basePrefix}
	seenOrders := map[string]bool{}
	for _, order := range f.Orders {
		if !growthIDPattern.MatchString(order.Name) || seenOrders[order.Name] || len(order.Steps) == 0 {
			return nil, fmt.Errorf("invalid order %q", order.Name)
		}
		seenOrders[order.Name] = true
		current := append([]string(nil), f.Base...)
		for _, step := range order.Steps {
			if !growthIDPattern.MatchString(step.Prefix) || step.Prefix == "base" || len(step.Add) == 0 {
				return nil, fmt.Errorf("invalid order step %q", step.Prefix)
			}
			if _, dup := prefixes[step.Prefix]; dup {
				return nil, fmt.Errorf("duplicate prefix %q", step.Prefix)
			}
			current = append(current, step.Add...)
			vp, prefixErr := buildPrefix(current)
			if prefixErr != nil {
				return nil, fmt.Errorf("prefix %q: %w", step.Prefix, prefixErr)
			}
			prefixes[step.Prefix] = vp
		}
	}
	for id := range editionsByID {
		if !used[id] {
			return nil, fmt.Errorf("unused edition %q", id)
		}
	}
	return prefixes, nil
}

func validateGrowthCalibration(cases []GrowthCalibrationCase, base validatedPrefix, editionsByID map[string]GrowthEdition, controlsByEdition map[string]map[string]GrowthControl, synthetic bool, dims int) (map[string]bool, map[string]bool, error) {
	ids := map[string]bool{}
	questions := map[string]bool{}
	positives, negatives := 0, 0
	for _, c := range cases {
		if !growthIDPattern.MatchString(c.ID) || ids[c.ID] {
			return nil, nil, fmt.Errorf("invalid or duplicate calibration case id %q", c.ID)
		}
		ids[c.ID] = true
		nq, err := normalizeQuestion(c.Question)
		if err != nil || questions[nq] {
			return nil, nil, fmt.Errorf("invalid or duplicate calibration question %q", c.ID)
		}
		questions[nq] = true
		if err := validateVectorWeights(c.Vector, synthetic, dims); err != nil {
			return nil, nil, fmt.Errorf("calibration case %q: %w", c.ID, err)
		}
		if c.Negative {
			if c.Code != "" || c.Version != "" || c.Citation != "" {
				return nil, nil, fmt.Errorf("negative calibration case %q must have empty target", c.ID)
			}
			negatives++
			continue
		}
		matched := false
		for id := range base.editions {
			ed := editionsByID[id]
			if ed.Code == c.Code && ed.Version == c.Version {
				if ed.Access != "free" {
					return nil, nil, fmt.Errorf("calibration case %q targets licensed edition", c.ID)
				}
				if _, ok := controlsByEdition[id][c.Citation]; !ok {
					return nil, nil, fmt.Errorf("calibration case %q citation missing", c.ID)
				}
				matched = true
				break
			}
		}
		if !matched {
			return nil, nil, fmt.Errorf("calibration case %q target absent from base", c.ID)
		}
		positives++
	}
	if positives == 0 || negatives == 0 {
		return nil, nil, fmt.Errorf("calibration requires both positive and negative public cases")
	}
	return ids, questions, nil
}

func validateGrowthProbes(probes []GrowthProbe, prefixes map[string]validatedPrefix, licensedCodes, calIDs, calQuestions map[string]bool, synthetic bool, dims int) (map[string]GrowthProbe, error) {
	if len(probes) == 0 {
		return nil, fmt.Errorf("growth fixture requires at least one probe")
	}
	byID := make(map[string]GrowthProbe, len(probes))
	queryVectors := map[string][]VectorWeight{}
	for _, p := range probes {
		if !growthIDPattern.MatchString(p.ID) || calIDs[p.ID] {
			return nil, fmt.Errorf("invalid or colliding probe id %q", p.ID)
		}
		if _, dup := byID[p.ID]; dup {
			return nil, fmt.Errorf("duplicate probe id %q", p.ID)
		}
		nq, err := normalizeQuestion(p.Question)
		if err != nil || calQuestions[nq] {
			return nil, fmt.Errorf("invalid or colliding probe question %q", p.ID)
		}
		if p.Limit < 1 || p.Limit > retrieval.MaxLimit {
			return nil, fmt.Errorf("invalid probe limit %d on %q", p.Limit, p.ID)
		}
		if err := validateProbeCaller(p, licensedCodes); err != nil {
			return nil, err
		}
		if err := validateVectorWeights(p.Vector, synthetic, dims); err != nil {
			return nil, fmt.Errorf("probe %q: %w", p.ID, err)
		}
		if prior, exists := queryVectors[p.Question]; exists && !equalVectorWeights(prior, p.Vector) {
			return nil, fmt.Errorf("conflicting synthetic vector for repeated question on %q", p.ID)
		}
		queryVectors[p.Question] = p.Vector
		if len(p.Prefixes) == 0 || len(p.Modes) == 0 {
			return nil, fmt.Errorf("probe %q requires prefixes and modes", p.ID)
		}
		seenPrefix := map[string]bool{}
		for _, pref := range p.Prefixes {
			if _, ok := prefixes[pref]; !ok || seenPrefix[pref] {
				return nil, fmt.Errorf("invalid or duplicate prefix %q on probe %q", pref, p.ID)
			}
			seenPrefix[pref] = true
		}
		seenMode := map[string]bool{}
		hasFiltered := false
		for _, mode := range p.Modes {
			if (mode != "open" && mode != "filtered") || seenMode[mode] {
				return nil, fmt.Errorf("invalid or duplicate mode %q on probe %q", mode, p.ID)
			}
			seenMode[mode] = true
			if mode == "filtered" {
				hasFiltered = true
			}
		}
		if err := validateProbeFilters(p, prefixes, hasFiltered); err != nil {
			return nil, err
		}
		byID[p.ID] = p
	}
	return byID, nil
}

func validateProbeCaller(p GrowthProbe, licensedCodes map[string]bool) error {
	switch p.Caller {
	case "free-only", "full":
		if len(p.Grants) != 0 {
			return fmt.Errorf("probe %q caller %q forbids grants", p.ID, p.Caller)
		}
	case "mixed":
		if len(p.Grants) == 0 {
			return fmt.Errorf("mixed probe %q requires grants", p.ID)
		}
		seen := map[string]bool{}
		for _, code := range p.Grants {
			if !licensedCodes[code] || seen[code] {
				return fmt.Errorf("invalid grant %q on probe %q", code, p.ID)
			}
			seen[code] = true
		}
	default:
		return fmt.Errorf("invalid caller %q on probe %q", p.Caller, p.ID)
	}
	return nil
}

func validateProbeFilters(p GrowthProbe, prefixes map[string]validatedPrefix, hasFiltered bool) error {
	if hasFiltered && len(p.Filters) == 0 {
		return fmt.Errorf("filtered probe %q requires filters", p.ID)
	}
	if !hasFiltered && len(p.Filters) > 0 {
		return fmt.Errorf("open-only probe %q forbids filters", p.ID)
	}
	for key, values := range p.Filters {
		if (key != "frameworks" && key != "versions") || len(values) == 0 {
			return fmt.Errorf("invalid filter %q on probe %q", key, p.ID)
		}
		seen := map[string]bool{}
		for _, v := range values {
			if v == "" || seen[v] {
				return fmt.Errorf("invalid filter value %q on probe %q", v, p.ID)
			}
			seen[v] = true
			for _, pref := range p.Prefixes {
				vp := prefixes[pref]
				if (key == "frameworks" && !vp.codes[v]) || (key == "versions" && !vp.versions[v]) {
					return fmt.Errorf("filter %s=%q absent from prefix %q on probe %q", key, v, pref, p.ID)
				}
			}
		}
	}
	return nil
}

func effectiveExpectationHandles(vp validatedPrefix, probe GrowthProbe, mode string, editionsByID map[string]GrowthEdition, controlsByEdition map[string]map[string]GrowthControl) map[string]bool {
	if mode != "filtered" || len(probe.Filters) == 0 {
		return vp.handles
	}
	fwFilter := probe.Filters["frameworks"]
	verFilter := probe.Filters["versions"]
	allowed := map[string]bool{}
	for id := range vp.editions {
		ed := editionsByID[id]
		if len(fwFilter) > 0 && !slices.Contains(fwFilter, ed.Code) {
			continue
		}
		if len(verFilter) > 0 && !slices.Contains(verFilter, "fw:"+ed.Code+":"+ed.Version) {
			continue
		}
		for citation := range controlsByEdition[id] {
			allowed["fw:"+ed.Code+":"+ed.Version+"#"+businesskey.EncodeCitation(citation)] = true
		}
	}
	return allowed
}

func validateGrowthExpectations(expectations []GrowthProbeExpectation, probesByID map[string]GrowthProbe, prefixes map[string]validatedPrefix, editionsByID map[string]GrowthEdition, controlsByEdition map[string]map[string]GrowthControl) error {
	type expKey struct{ probe, prefix, mode string }
	expectedKeys := map[expKey]bool{}
	for _, p := range probesByID {
		for _, pref := range p.Prefixes {
			for _, mode := range p.Modes {
				expectedKeys[expKey{p.ID, pref, mode}] = true
			}
		}
	}
	seen := map[expKey]bool{}
	for _, exp := range expectations {
		key := expKey{exp.ProbeID, exp.Prefix, exp.Mode}
		if !expectedKeys[key] {
			return fmt.Errorf("undeclared expectation %s/%s/%s", exp.ProbeID, exp.Prefix, exp.Mode)
		}
		if seen[key] {
			return fmt.Errorf("duplicate expectation %s/%s/%s", exp.ProbeID, exp.Prefix, exp.Mode)
		}
		seen[key] = true
		handles := effectiveExpectationHandles(prefixes[exp.Prefix], probesByID[exp.ProbeID], exp.Mode, editionsByID, controlsByEdition)
		switch exp.ExpectedRoute {
		case "lookup", "ranked":
			if len(exp.Pins) != 0 {
				return fmt.Errorf("route %q forbids pins on %s/%s/%s", exp.ExpectedRoute, exp.ProbeID, exp.Prefix, exp.Mode)
			}
		case "pin":
			if len(exp.Pins) == 0 {
				return fmt.Errorf("pin route requires pins on %s/%s/%s", exp.ProbeID, exp.Prefix, exp.Mode)
			}
		default:
			return fmt.Errorf("invalid expected_route %q", exp.ExpectedRoute)
		}
		seenPins := map[string]bool{}
		for _, pin := range exp.Pins {
			if !serve.IsHandle(pin) || !handles[pin] || seenPins[pin] {
				return fmt.Errorf("invalid pin %q on %s/%s/%s", pin, exp.ProbeID, exp.Prefix, exp.Mode)
			}
			seenPins[pin] = true
		}
		switch exp.Decision {
		case "answered":
			if len(exp.Targets) == 0 {
				return fmt.Errorf("answered expectation requires targets on %s/%s/%s", exp.ProbeID, exp.Prefix, exp.Mode)
			}
		case "abstained":
			if exp.ExpectedRoute != "ranked" || len(exp.Targets) != 0 {
				return fmt.Errorf("abstained expectation invalid on %s/%s/%s", exp.ProbeID, exp.Prefix, exp.Mode)
			}
		default:
			return fmt.Errorf("invalid decision %q", exp.Decision)
		}
		seenTargets := map[string]bool{}
		for _, t := range exp.Targets {
			if !serve.IsHandle(t.Handle) || !handles[t.Handle] || seenTargets[t.Handle] || t.MaxRank < 1 || t.MaxRank > 100 {
				return fmt.Errorf("invalid target %q on %s/%s/%s", t.Handle, exp.ProbeID, exp.Prefix, exp.Mode)
			}
			seenTargets[t.Handle] = true
		}
	}
	if len(seen) != len(expectedKeys) {
		return fmt.Errorf("missing expectations: got %d, want %d", len(seen), len(expectedKeys))
	}
	return nil
}

func validateVectorWeights(weights []VectorWeight, synthetic bool, dims int) error {
	if !synthetic {
		if len(weights) != 0 {
			return fmt.Errorf("service embedder forbids synthetic vector weights")
		}
		return nil
	}
	if len(weights) == 0 {
		return fmt.Errorf("synthetic embedder requires vector weights")
	}
	seen := make(map[int]bool, len(weights))
	normSq := 0.0
	for _, w := range weights {
		if w.Dim < 0 || w.Dim >= dims || seen[w.Dim] {
			return fmt.Errorf("invalid or duplicate vector dimension %d", w.Dim)
		}
		if math.IsNaN(w.Weight) || math.IsInf(w.Weight, 0) || w.Weight == 0 {
			return fmt.Errorf("invalid vector weight")
		}
		seen[w.Dim] = true
		normSq += w.Weight * w.Weight
	}
	if normSq <= 0 || math.IsInf(normSq, 0) {
		return fmt.Errorf("degenerate vector norm")
	}
	return nil
}

func equalVectorWeights(a, b []VectorWeight) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func normalizeQuestion(q string) (string, error) {
	if !utf8.ValidString(q) || utf8.RuneCountInString(q) > 2000 || strings.ContainsRune(q, 0) {
		return "", fmt.Errorf("invalid question")
	}
	trimmed := strings.TrimSpace(norm.NFC.String(q))
	if trimmed == "" {
		return "", fmt.Errorf("empty question")
	}
	return trimmed, nil
}
