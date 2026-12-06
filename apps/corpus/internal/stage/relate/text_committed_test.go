package relate

import "testing"

func TestTextRelationsFromBytes_UsesCommittedReport(t *testing.T) {
	rows, report, err := textRelationsFromBytes([]byte(`[{"Kind":"needs_ocr"}]`), []byte(`[]`), nil, nil, false)
	if err != nil || len(rows) != 0 || report.Gaps["relation_text_source_incomplete"] != 1 {
		t.Fatalf("rows=%v report=%+v err=%v", rows, report, err)
	}
	if _, _, err = textRelationsFromBytes([]byte(`[]`), []byte(`invalid`), nil, nil, false); err == nil {
		t.Fatal("accepted invalid committed provisions")
	}
}
