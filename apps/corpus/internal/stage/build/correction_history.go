package build

import (
	"fmt"
	"sort"

	"danny.vn/trachuan/apps/corpus/internal/source"
)

func correctionEvidence(corrections map[string]source.Correction) (map[string][]source.CorrectionEvidenceGroup, error) {
	keys := make([]string, 0, len(corrections))
	for key := range corrections {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	evidence := make(map[string][]source.CorrectionEvidenceGroup, len(corrections))
	for _, key := range keys {
		groups, err := source.NormalizeCorrectionEvidence(corrections[key])
		if err != nil {
			return nil, fmt.Errorf("correction %q: %w", key, err)
		}
		evidence[key] = groups
	}
	return evidence, nil
}

func (e *validityEngine) correctionHistory(doc validityDocument, before validityValues, c source.Correction, groups []source.CorrectionEvidenceGroup) []validityDecision {
	var history []validityDecision
	current := before
	for _, group := range groups {
		part, ok := correctionPart(c, group.Fields)
		if !ok {
			continue
		}
		next, _ := applyCorrection(current, part, false)
		anchor, artifact := group.Anchor, doc.extractHash
		if group.URL != "" {
			anchor, artifact = "external:"+group.URL, ""
		} else if group.Key != "" {
			artifact = e.docs[group.Key].extractHash
		}
		history = append(history, validityDecision{layer: "manual", version: validityRulesVersion, before: current, after: next, actor: group.Key, anchor: anchor, quote: truncateQuote(group.Quote), artifact: artifact})
		current = next
	}
	return history
}

func correctionPart(c source.Correction, fields []string) (source.Correction, bool) {
	var part source.Correction
	values := false
	for _, field := range fields {
		switch field {
		case "status_class":
			part.Set.StatusClass = c.Set.StatusClass
		case "eff_from":
			part.Set.EffFrom = c.Set.EffFrom
		case "eff_to":
			part.Set.EffTo = c.Set.EffTo
		case "eligible":
			part.Eligible = c.Eligible
		default:
			continue
		}
		values = true
	}
	return part, values
}
