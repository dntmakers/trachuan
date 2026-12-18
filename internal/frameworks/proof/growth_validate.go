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
		return nil, errGrowthFixtureRequiresBaseAndOrders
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
				return validatedPrefix{}, errGrowthUnknownEditionId
			}
			if vp.editions[id] {
				return validatedPrefix{}, errGrowthDuplicateEditionIdInPrefix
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
				return validatedPrefix{}, errGrowthAmendedEditionMissing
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
			return nil, errGrowthInvalidOrder
		}
		seenOrders[order.Name] = true
		current := append([]string(nil), f.Base...)
		for _, step := range order.Steps {
			if !growthIDPattern.MatchString(step.Prefix) || step.Prefix == "base" || len(step.Add) == 0 {
				return nil, errGrowthInvalidOrderStep
			}
			if _, dup := prefixes[step.Prefix]; dup {
				return nil, errGrowthDuplicatePrefix
			}
			current = append(current, step.Add...)
			vp, prefixErr := buildPrefix(current)
			if prefixErr != nil {
				return nil, fmt.Errorf("growth prefix: %w", prefixErr)
			}
			prefixes[step.Prefix] = vp
		}
	}
	for id := range editionsByID {
		if !used[id] {
			return nil, errGrowthUnusedEdition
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
			return nil, nil, errGrowthInvalidOrDuplicateCalibrationCaseId
		}
		ids[c.ID] = true
		nq, err := normalizeQuestion(c.Question)
		if err != nil || questions[nq] {
			return nil, nil, errGrowthInvalidOrDuplicateCalibrationQuestion
		}
		questions[nq] = true
		if err := validateVectorWeights(c.Vector, synthetic, dims); err != nil {
			return nil, nil, fmt.Errorf("growth calibration vector: %w", err)
		}
		if c.Negative {
			if c.Code != "" || c.Version != "" || c.Citation != "" {
				return nil, nil, errGrowthNegativeCalibrationCaseMustHaveEmptyTarget
			}
			negatives++
			continue
		}
		matched := false
		for id := range base.editions {
			ed := editionsByID[id]
			if ed.Code == c.Code && ed.Version == c.Version {
				if ed.Access != "free" {
					return nil, nil, errGrowthCalibrationCaseTargetsLicensedEdition
				}
				if _, ok := controlsByEdition[id][c.Citation]; !ok {
					return nil, nil, errGrowthCalibrationCaseCitationMissing
				}
				matched = true
				break
			}
		}
		if !matched {
			return nil, nil, errGrowthCalibrationCaseTargetAbsentFromBase
		}
		positives++
	}
	if positives == 0 || negatives == 0 {
		return nil, nil, errGrowthCalibrationRequiresBothPositiveAndNegativePublicCases
	}
	return ids, questions, nil
}

func validateGrowthProbes(probes []GrowthProbe, prefixes map[string]validatedPrefix, licensedCodes, calIDs, calQuestions map[string]bool, synthetic bool, dims int) (map[string]GrowthProbe, error) {
	if len(probes) == 0 {
		return nil, errGrowthFixtureRequiresAtLeastOneProbe
	}
	byID := make(map[string]GrowthProbe, len(probes))
	queryVectors := map[string][]VectorWeight{}
	for _, p := range probes {
		if !growthIDPattern.MatchString(p.ID) || calIDs[p.ID] {
			return nil, errGrowthInvalidOrCollidingProbeId
		}
		if _, dup := byID[p.ID]; dup {
			return nil, errGrowthDuplicateProbeId
		}
		nq, err := normalizeQuestion(p.Question)
		if err != nil || calQuestions[nq] {
			return nil, errGrowthInvalidOrCollidingProbeQuestion
		}
		if p.Limit < 1 || p.Limit > retrieval.MaxLimit {
			return nil, errGrowthInvalidProbeLimit
		}
		if err := validateProbeCaller(p, licensedCodes); err != nil {
			return nil, err
		}
		if err := validateVectorWeights(p.Vector, synthetic, dims); err != nil {
			return nil, fmt.Errorf("growth probe vector: %w", err)
		}
		if prior, exists := queryVectors[p.Question]; exists && !equalVectorWeights(prior, p.Vector) {
			return nil, errGrowthConflictingSyntheticVectorForRepeatedQuestion
		}
		queryVectors[p.Question] = p.Vector
		if len(p.Prefixes) == 0 || len(p.Modes) == 0 {
			return nil, errGrowthProbeRequiresPrefixesAndModes
		}
		seenPrefix := map[string]bool{}
		for _, pref := range p.Prefixes {
			if _, ok := prefixes[pref]; !ok || seenPrefix[pref] {
				return nil, errGrowthInvalidOrDuplicatePrefixOnProbe
			}
			seenPrefix[pref] = true
		}
		seenMode := map[string]bool{}
		hasFiltered := false
		for _, mode := range p.Modes {
			if (mode != "open" && mode != "filtered") || seenMode[mode] {
				return nil, errGrowthInvalidOrDuplicateModeOnProbe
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
			return errGrowthProbeCallerForbidsGrants
		}
	case "mixed":
		if len(p.Grants) == 0 {
			return errGrowthMixedProbeRequiresGrants
		}
		seen := map[string]bool{}
		for _, code := range p.Grants {
			if !licensedCodes[code] || seen[code] {
				return errGrowthInvalidGrantOnProbe
			}
			seen[code] = true
		}
	default:
		return errGrowthInvalidCallerOnProbe
	}
	return nil
}

func validateProbeFilters(p GrowthProbe, prefixes map[string]validatedPrefix, hasFiltered bool) error {
	if hasFiltered && len(p.Filters) == 0 {
		return errGrowthFilteredProbeRequiresFilters
	}
	if !hasFiltered && len(p.Filters) > 0 {
		return errGrowthOpenOnlyProbeForbidsFilters
	}
	for key, values := range p.Filters {
		if (key != "frameworks" && key != "versions") || len(values) == 0 {
			return errGrowthInvalidFilterOnProbe
		}
		seen := map[string]bool{}
		for _, v := range values {
			if v == "" || seen[v] {
				return errGrowthInvalidFilterValueOnProbe
			}
			seen[v] = true
			for _, pref := range p.Prefixes {
				vp := prefixes[pref]
				if (key == "frameworks" && !vp.codes[v]) || (key == "versions" && !vp.versions[v]) {
					return errGrowthFilterAbsentFromPrefixOnProbe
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
			return errGrowthUndeclaredExpectation
		}
		if seen[key] {
			return errGrowthDuplicateExpectation
		}
		seen[key] = true
		handles := effectiveExpectationHandles(prefixes[exp.Prefix], probesByID[exp.ProbeID], exp.Mode, editionsByID, controlsByEdition)
		switch exp.ExpectedRoute {
		case "lookup", "ranked":
			if len(exp.Pins) != 0 {
				return errGrowthRouteForbidsPins
			}
		case "pin":
			if len(exp.Pins) == 0 {
				return errGrowthPinRouteRequiresPins
			}
		default:
			return errGrowthInvalidExpectedRoute
		}
		seenPins := map[string]bool{}
		for _, pin := range exp.Pins {
			if !serve.IsHandle(pin) || !handles[pin] || seenPins[pin] {
				return errGrowthInvalidPin
			}
			seenPins[pin] = true
		}
		switch exp.Decision {
		case "answered":
			if len(exp.Targets) == 0 {
				return errGrowthAnsweredExpectationRequiresTargets
			}
		case "abstained":
			if exp.ExpectedRoute != "ranked" || len(exp.Targets) != 0 {
				return errGrowthAbstainedExpectationInvalid
			}
		default:
			return errGrowthInvalidDecision
		}
		seenTargets := map[string]bool{}
		for _, t := range exp.Targets {
			if !serve.IsHandle(t.Handle) || !handles[t.Handle] || seenTargets[t.Handle] || t.MaxRank < 1 || t.MaxRank > 100 {
				return errGrowthInvalidTarget
			}
			seenTargets[t.Handle] = true
		}
	}
	if len(seen) != len(expectedKeys) {
		return errGrowthMissingExpectations
	}
	return nil
}

func validateVectorWeights(weights []VectorWeight, synthetic bool, dims int) error {
	if !synthetic {
		if len(weights) != 0 {
			return errGrowthServiceEmbedderForbidsSyntheticVectorWeights
		}
		return nil
	}
	if len(weights) == 0 {
		return errGrowthSyntheticEmbedderRequiresVectorWeights
	}
	seen := make(map[int]bool, len(weights))
	normSq := 0.0
	for _, w := range weights {
		if w.Dim < 0 || w.Dim >= dims || seen[w.Dim] {
			return errGrowthInvalidOrDuplicateVectorDimension
		}
		if math.IsNaN(w.Weight) || math.IsInf(w.Weight, 0) || w.Weight == 0 {
			return errGrowthInvalidVectorWeight
		}
		seen[w.Dim] = true
		normSq += w.Weight * w.Weight
	}
	if normSq <= 0 || math.IsInf(normSq, 0) {
		return errGrowthDegenerateVectorNorm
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
		return "", errGrowthInvalidQuestion
	}
	trimmed := strings.TrimSpace(norm.NFC.String(q))
	if trimmed == "" {
		return "", errGrowthEmptyQuestion
	}
	return trimmed, nil
}
