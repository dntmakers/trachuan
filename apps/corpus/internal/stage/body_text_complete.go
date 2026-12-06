package stage

func BodyTextComplete(nodeCount int, gaps []Gap) bool {
	if nodeCount == 0 {
		return false
	}
	for _, gap := range gaps {
		if BodyGapIncomplete(gap.Kind) {
			return false
		}
	}
	return true
}

func BodyGapIncomplete(kind string) bool {
	switch kind {
	case "tree_headings_only", "tree_headings_partial", "tree_text_partial", "structure_uncertain", "table_text", "image_content", "ocr_flagged", "ocr_rejected", "ocr_label_flagged", "needs_ocr", "text_limit", "no_text", "text_number_mismatch":
		return true
	}
	return false
}
