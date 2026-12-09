package extract

import (
	"context"
	"fmt"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/source"
)

type HeadingCorrectionCheck struct {
	Key         string `json:"key"`
	EvidenceKey string `json:"evidence_key"`
	Anchor      string `json:"anchor"`
	QuoteFound  bool   `json:"quote_found"`
}

func CheckHeadingCorrections(ctx context.Context, entries []source.Correction, bundles map[string]string) ([]HeadingCorrectionCheck, error) {
	checks := make([]HeadingCorrectionCheck, 0)
	type evidenceText struct {
		switched bool
		anchors  map[string]string
	}
	cached := make(map[string]evidenceText)
	for _, entry := range entries {
		groups, err := source.NormalizeCorrectionEvidence(entry)
		if err != nil {
			return nil, fmt.Errorf("correction %q: %w", entry.Key, err)
		}
		for _, group := range groups {
			key := group.DocumentKey(entry.Key)
			if key == "" {
				continue
			}
			if err = ctx.Err(); err != nil {
				return nil, err
			}
			dir, found := bundles[key]
			if !found {
				continue
			}
			evidence, loaded := cached[key]
			if !loaded {
				selected, _, chooseErr := choose(ctx, dir, key)
				if chooseErr != nil {
					return nil, fmt.Errorf("select correction evidence %q: %w", key, chooseErr)
				}
				evidence.anchors = make(map[string]string)
				evidence.switched = selected.tree != nil && selected.tree.SetAside
				if evidence.switched {
					_, _, record := parseTranscription(selected.data, selected.name, selected.hash)
					for _, p := range record.Provisions {
						evidence.anchors[p.Anchor] = p.Text
					}
				}
				cached[key] = evidence
			}
			if !evidence.switched {
				continue
			}
			text, found := evidence.anchors[group.Anchor]
			quoteFound := found && strings.TrimSpace(group.Quote) != "" && strings.Contains(text, group.Quote)
			checks = append(checks, HeadingCorrectionCheck{Key: entry.Key, EvidenceKey: key, Anchor: group.Anchor, QuoteFound: quoteFound})
		}
	}
	return checks, nil
}
