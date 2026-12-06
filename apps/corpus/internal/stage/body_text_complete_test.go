package stage

import "testing"

func TestBodyTextComplete_Gaps(t *testing.T) {
	if BodyTextComplete(0, nil) {
		t.Fatal("empty body is complete")
	}
	for _, kind := range []string{"tree_headings_only", "tree_headings_partial", "tree_text_partial", "structure_uncertain", "table_text", "image_content", "ocr_flagged", "ocr_rejected", "ocr_label_flagged", "needs_ocr", "text_limit", "no_text", "text_number_mismatch"} {
		if BodyTextComplete(1, []Gap{{Kind: kind}}) {
			t.Fatalf("gap %s accepted", kind)
		}
	}
	if !BodyTextComplete(1, []Gap{{Kind: "other"}}) {
		t.Fatal("unrelated gap blocked body")
	}
}
