package build

import (
	"encoding/json"
	"fmt"
	"sort"

	"danny.vn/trachuan/apps/corpus/internal/source"
)

type heldCorrection struct {
	entry         source.Correction
	missing       []missingCorrectionDocument
	targetMissing bool
}

func (l *loader) correctionGap(key string) string {
	for _, g := range l.gaps {
		if g.ItemKey == key && g.Stage == "fetch" && g.Kind == "source_unavailable" {
			return g.Kind
		}
	}
	return ""
}

func (l *loader) unavailableCorrectionDocument(key string) string {
	if l.members[key].Disposition != "active" {
		return ""
	}
	return l.correctionGap(key)
}

func (l *loader) validateCorrectionGaps(corrections []source.Correction, docs map[string]correctionDocument) (map[string]source.Correction, []heldCorrection, error) {
	entries := make(map[string]source.Correction, len(corrections))
	seen := map[string]bool{}
	var held []heldCorrection
	for _, c := range corrections {
		if seen[c.Key] {
			return nil, nil, fmt.Errorf("correction %q: duplicate key", c.Key)
		}
		seen[c.Key] = true
		missing, err := verifyCorrection(c, docs, l.unavailableCorrectionDocument)
		if err != nil {
			return nil, nil, err
		}
		if len(missing) == 0 {
			entries[c.Key] = c
			continue
		}
		_, present := docs[c.Key]
		held = append(held, heldCorrection{entry: c, missing: missing, targetMissing: !present})
	}
	return entries, held, nil
}

func (l *loader) recordCorrectionGaps(result *validityResult, held []heldCorrection) error {
	ordered := append([]heldCorrection(nil), held...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].entry.Key < ordered[j].entry.Key })
	for _, h := range ordered {
		for _, missing := range h.missing {
			detail, err := json.Marshal(struct {
				EntryKey   string `json:"entry_key"`
				MissingKey string `json:"missing_document_key"`
				GapKind    string `json:"gap_kind"`
			}{h.entry.Key, missing.key, missing.kind})
			if err != nil {
				return fmt.Errorf("encode correction gap: %w", err)
			}
			l.addGap("build", h.entry.Key, "correction_evidence_unavailable", string(detail))
			result.reviews = append(result.reviews, validityReview{kind: "correction_evidence_unavailable", key: h.entry.Key, number: h.entry.Number, targetKey: missing.key, detail: string(detail)})
			result.counts.review["correction_evidence_unavailable"]++
		}
		if h.targetMissing {
			continue
		}
		o, ok := result.documents[h.entry.Key]
		if !ok {
			return fmt.Errorf("correction %q: target missing", h.entry.Key)
		}
		before := o.values
		o.values.Conflict = true
		if len(o.history) == 0 {
			o.history = append(o.history, validityDecision{layer: "source", version: validityRulesVersion, before: before, after: before})
		}
		o.history = append(o.history, validityDecision{layer: "manual", version: "correction_unverified", before: before, after: o.values, actor: h.missing[0].key})
		if len(o.history) > 8 {
			return fmt.Errorf("validity %s: decision history exceeds 8", h.entry.Key)
		}
		result.documents[h.entry.Key] = o
	}
	return nil
}
