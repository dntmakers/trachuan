package source

import (
	"fmt"
	"sort"
)

var correctionEvidenceFields = []string{"status_class", "eff_from", "eff_to", "eligible", "hold"}

func NormalizeCorrectionEvidence(correction Correction) ([]CorrectionEvidenceGroup, error) {
	actions := correctionEvidenceActions(correction)
	evidence := correction.Evidence
	var groups []CorrectionEvidenceGroup
	if evidence.Sequence == nil {
		if len(actions) == 0 {
			if evidence.Key != "" || evidence.Anchor != "" || evidence.URL != "" || evidence.Quote != "" {
				return nil, fmt.Errorf("correction evidence has no action")
			}
			return []CorrectionEvidenceGroup{}, nil
		}
		groups = []CorrectionEvidenceGroup{{
			Fields: actions,
			Key:    evidence.Key,
			Anchor: evidence.Anchor,
			URL:    evidence.URL,
			Quote:  evidence.Quote,
		}}
	} else {
		if len(evidence.Sequence) == 0 {
			return nil, fmt.Errorf("correction evidence sequence is empty")
		}
		groups = make([]CorrectionEvidenceGroup, len(evidence.Sequence))
		copy(groups, evidence.Sequence)
	}
	if len(groups) > maxEvidenceGroups {
		return nil, fmt.Errorf("correction evidence exceeds %d groups", maxEvidenceGroups)
	}
	actionSet := make(map[string]bool, len(actions))
	for _, action := range actions {
		actionSet[action] = true
	}
	seenActions := make(map[string]bool, len(actions))
	for i := range groups {
		group := &groups[i]
		if len(group.Fields) == 0 {
			return nil, fmt.Errorf("correction evidence group has no fields")
		}
		if err := validateEvidenceLocation(*group); err != nil {
			return nil, err
		}
		if len([]byte(group.Quote)) > maxEvidenceQuote {
			return nil, fmt.Errorf("correction evidence quote exceeds %d bytes", maxEvidenceQuote)
		}
		fields := append([]string(nil), group.Fields...)
		for j, field := range fields {
			if !correctionEvidenceFieldKnown(field) {
				return nil, fmt.Errorf("unknown correction evidence action %q", field)
			}
			if !actionSet[field] {
				return nil, fmt.Errorf("correction evidence action %q has no correction action", field)
			}
			if j > 0 && containsString(fields[:j], field) {
				return nil, fmt.Errorf("duplicate correction evidence action %q", field)
			}
			if seenActions[field] {
				return nil, fmt.Errorf("correction evidence action %q appears more than once", field)
			}
			seenActions[field] = true
		}
		sort.Slice(fields, func(a, b int) bool { return correctionEvidenceFieldLess(fields[a], fields[b]) })
		group.Fields = fields
	}
	for _, action := range actions {
		if !seenActions[action] {
			return nil, fmt.Errorf("correction action %q has no evidence", action)
		}
	}
	sort.Slice(groups, func(i, j int) bool { return correctionEvidenceGroupLess(groups[i], groups[j]) })
	for i := 1; i < len(groups); i++ {
		if correctionEvidenceGroupEqual(groups[i-1], groups[i]) {
			return nil, fmt.Errorf("duplicate normalized correction evidence group")
		}
	}
	return groups, nil
}

func (g CorrectionEvidenceGroup) DocumentKey(target string) string {
	if g.URL != "" {
		return ""
	}
	if g.Key != "" {
		return g.Key
	}
	return target
}

func correctionEvidenceActions(correction Correction) []string {
	actions := make([]string, 0, len(correctionEvidenceFields))
	if correction.Set.StatusClass != nil {
		actions = append(actions, "status_class")
	}
	if correction.Set.EffFrom != nil {
		actions = append(actions, "eff_from")
	}
	if correction.Set.EffTo != nil {
		actions = append(actions, "eff_to")
	}
	if correction.Eligible != nil {
		actions = append(actions, "eligible")
	}
	if correction.Hold {
		actions = append(actions, "hold")
	}
	return actions
}

func correctionEvidenceFieldKnown(field string) bool {
	for _, candidate := range correctionEvidenceFields {
		if candidate == field {
			return true
		}
	}
	return false
}

func correctionEvidenceFieldLess(a, b string) bool {
	for _, field := range correctionEvidenceFields {
		if a == field {
			return b != field
		}
		if b == field {
			return false
		}
	}
	return a < b
}

func correctionEvidenceGroupLess(a, b CorrectionEvidenceGroup) bool {
	if a.Fields[0] != b.Fields[0] {
		return correctionEvidenceFieldLess(a.Fields[0], b.Fields[0])
	}
	if a.Key != b.Key {
		return a.Key < b.Key
	}
	if a.Anchor != b.Anchor {
		return a.Anchor < b.Anchor
	}
	if a.URL != b.URL {
		return a.URL < b.URL
	}
	return a.Quote < b.Quote
}

func correctionEvidenceGroupEqual(a, b CorrectionEvidenceGroup) bool {
	if a.Key != b.Key || a.Anchor != b.Anchor || a.URL != b.URL || a.Quote != b.Quote || len(a.Fields) != len(b.Fields) {
		return false
	}
	for i := range a.Fields {
		if a.Fields[i] != b.Fields[i] {
			return false
		}
	}
	return true
}

func validateEvidenceLocation(group CorrectionEvidenceGroup) error {
	if group.Quote == "" {
		return fmt.Errorf("correction evidence quote is empty")
	}
	if group.URL != "" {
		if group.Key != "" || group.Anchor != "" {
			return fmt.Errorf("external correction evidence has corpus location fields")
		}
		return nil
	}
	if group.Anchor == "" {
		return fmt.Errorf("correction evidence requires an anchor or URL")
	}
	return nil
}

func containsString(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}
