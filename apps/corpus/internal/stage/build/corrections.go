package build

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/source"
	"danny.vn/trachuan/internal/retrieval"
)

type correctionDocument struct {
	number     string
	provisions map[string]string
	from, to   *time.Time
}

type missingCorrectionDocument struct {
	key, kind string
}

func validateCorrections(entries []source.Correction, docs map[string]correctionDocument) (map[string]source.Correction, error) {
	result := make(map[string]source.Correction, len(entries))
	for _, entry := range entries {
		if _, duplicate := result[entry.Key]; duplicate {
			return nil, fmt.Errorf("correction %q: duplicate key", entry.Key)
		}
		if _, err := verifyCorrection(entry, docs, nil); err != nil {
			return nil, err
		}
		result[entry.Key] = entry
	}
	return result, nil
}

func verifyCorrection(entry source.Correction, docs map[string]correctionDocument, unavailable func(string) string) ([]missingCorrectionDocument, error) {
	kindOf := func(key string) string {
		if unavailable == nil {
			return ""
		}
		return unavailable(key)
	}
	var missing []missingCorrectionDocument
	target, present := docs[entry.Key]
	if !present {
		kind := kindOf(entry.Key)
		if kind == "" {
			return nil, fmt.Errorf("correction %q: document absent", entry.Key)
		}
		missing = append(missing, missingCorrectionDocument{entry.Key, kind})
	}
	if entry.Number == "" || (present && retrieval.NormalizeNumber(entry.Number) != retrieval.NormalizeNumber(target.number)) {
		return nil, fmt.Errorf("correction %q: number mismatch", entry.Key)
	}
	groups, err := source.NormalizeCorrectionEvidence(entry)
	if err != nil {
		return nil, fmt.Errorf("correction %q: %w", entry.Key, err)
	}
	if strings.TrimSpace(entry.Reason) == "" {
		return nil, fmt.Errorf("correction %q: missing reason or quote", entry.Key)
	}
	if _, err = time.Parse("2006-01-02", entry.Reviewed); err != nil {
		return nil, fmt.Errorf("correction %q: invalid review date: %w", entry.Key, err)
	}
	for _, group := range groups {
		if strings.TrimSpace(group.Quote) == "" {
			return nil, fmt.Errorf("correction %q: missing reason or quote", entry.Key)
		}
		key := group.DocumentKey(entry.Key)
		if key == "" {
			continue
		}
		doc, found := docs[key]
		if !found {
			if key == entry.Key {
				continue
			}
			kind := kindOf(key)
			if kind == "" {
				return nil, fmt.Errorf("correction %q: evidence document %q absent", entry.Key, key)
			}
			if present && !slices.ContainsFunc(missing, func(m missingCorrectionDocument) bool { return m.key == key }) {
				missing = append(missing, missingCorrectionDocument{key, kind})
			}
			continue
		}
		text, found := doc.provisions[group.Anchor]
		if !found || !strings.Contains(text, group.Quote) {
			return nil, fmt.Errorf("correction %q: evidence not found", entry.Key)
		}
	}
	set := entry.Set
	if set.StatusClass == nil && set.EffFrom == nil && set.EffTo == nil && entry.Eligible == nil && !entry.Hold {
		return nil, fmt.Errorf("correction %q: no changes", entry.Key)
	}
	if set.StatusClass != nil {
		switch *set.StatusClass {
		case "in_force", "partial", "not_yet", "expired", "suspended", "unknown":
		default:
			return nil, fmt.Errorf("correction %q: invalid status class", entry.Key)
		}
	}
	for _, value := range []*string{set.EffFrom, set.EffTo} {
		if value != nil {
			if _, err = time.Parse("2006-01-02", *value); err != nil {
				return nil, fmt.Errorf("correction %q: invalid date: %w", entry.Key, err)
			}
		}
	}
	if err = validateCorrectionInterval(entry.Key, validityValues{From: set.EffFrom, To: set.EffTo}); err != nil {
		return nil, err
	}
	return missing, nil
}

func checkCorrections(entries []source.Correction, docs map[string]correctionDocument) []error {
	var failures []error
	seen := map[string]bool{}
	for _, entry := range entries {
		if seen[entry.Key] {
			failures = append(failures, fmt.Errorf("correction %q: duplicate key", entry.Key))
			continue
		}
		seen[entry.Key] = true
		if _, err := validateCorrections([]source.Correction{entry}, docs); err != nil {
			failures = append(failures, err)
			continue
		}
		doc := docs[entry.Key]
		before := validityValues{}
		if doc.from != nil {
			from := doc.from.Format("2006-01-02")
			before.From = &from
		}
		if doc.to != nil {
			to := doc.to.Format("2006-01-02")
			before.To = &to
		}
		after, _ := applyCorrection(before, entry, false)
		if err := validateCorrectionInterval(entry.Key, after); err != nil {
			failures = append(failures, err)
		}
	}
	return failures
}

func validateCorrectionInterval(key string, values validityValues) error {
	if values.From != nil && values.To != nil && *values.To < *values.From {
		return fmt.Errorf("validity %s: invalid interval", key)
	}
	return nil
}

func addCorrectionEvidence(docs map[string]correctionDocument, labels map[int64]string, key string, id int64, parent *int64, label, anchor, text string) {
	name := label
	if parent != nil && labels[*parent] != "" {
		name = labels[*parent] + " " + strings.ToLower(label)
	}
	labels[id] = name
	doc := docs[key]
	doc.provisions[anchor] = text
	if name != "" {
		doc.provisions[name] = text
	}
	docs[key] = doc
}
