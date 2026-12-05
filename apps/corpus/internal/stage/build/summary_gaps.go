package build

import (
	"fmt"

	"danny.vn/trachuan/apps/corpus/internal/detector"
)

func structuralSummaryGap(kind string) (bool, error) {
	if err := detector.ValidateKind(kind); err != nil {
		return false, fmt.Errorf("unclassified summary gap kind %q: %w", kind, err)
	}
	switch kind {
	case "ambiguous_tree_text", "article_number_out_of_range", "article_sequence",
		"structure_uncertain", "text_number_mismatch", "tree_headings_only",
		"tree_headings_partial", "tree_text_partial", "unknown_node_kind",
		"invalid_ancestry", "no_tree", "text_source_ambiguous":
		return true, nil
	default:
		return false, nil
	}
}
