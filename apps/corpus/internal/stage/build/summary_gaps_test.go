package build

import (
	"context"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/detector"
	"danny.vn/trachuan/apps/corpus/internal/detector/gapsource"
)

func TestSummary_UnknownGapRefusesBuild(t *testing.T) {
	for _, key := range []string{"vn:vbpl:1", "vn:vbpl:outside", ""} {
		t.Run(key, func(t *testing.T) {
			gaps := []InventoryGap{{Stage: "extract", ItemKey: key, Kind: "future_structure_gap"}}
			if _, _, err := makeUnitSummary(summaryFixture(), gaps, nil); err == nil || !strings.Contains(err.Error(), "future_structure_gap") {
				t.Fatalf("unknown gap accepted: %v", err)
			}
		})
	}
}

func TestSummary_UnknownGapRefusesGapLoad(t *testing.T) {
	l := loader{gaps: []InventoryGap{{Stage: "build", Kind: "future_structure_gap"}}}
	if err := l.loadGaps(context.Background()); err == nil || !strings.Contains(err.Error(), "future_structure_gap") {
		t.Fatalf("unknown gap accepted without documents: %v", err)
	}
}

func TestSummary_AllCorpusGapKindsRegisteredAndClassified(t *testing.T) {
	files, err := gapsource.Parse("../../..")
	if err != nil {
		t.Fatal(err)
	}
	kinds := gapsource.Names(files)
	if len(kinds) < 50 {
		t.Fatalf("gap source enumeration incomplete: %d names", len(kinds))
	}
	for _, kind := range kinds {
		if err := detector.ValidateKind(kind); err != nil {
			t.Errorf("corpus gap %q is not registered: %v", kind, err)
			continue
		}
		structural, err := structuralSummaryGap(kind)
		if err != nil {
			t.Errorf("corpus gap %q is not classified: %v", kind, err)
			continue
		}
		row, _, err := makeUnitSummary(summaryFixture(), []InventoryGap{{ItemKey: "vn:vbpl:1", Kind: kind}}, nil)
		if err != nil {
			t.Errorf("known gap %q rejected: %v", kind, err)
			continue
		}
		if (row.Payload.Outline[0].Heading == "") != structural {
			t.Errorf("gap %q structural classification does not match summary output", kind)
		}
	}
	t.Logf("registered and classified %d corpus gap kinds", len(kinds))
}
