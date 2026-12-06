package fetch

import (
	"math"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/docx"
)

func TestAppendixOrdinals_SparseBodyAndPhysicalAnchors(t *testing.T) {
	parent := "body-root"
	body := []componentBodyProvision{{NodeID: parent, Ordinal: 7}, {NodeID: "child", ParentNodeID: &parent, Ordinal: 100}, {NodeID: "other", Ordinal: 3}}
	next, err := appendixOrdinalStart(body)
	if err != nil || next != 8 {
		t.Fatalf("root ordinal=%d err=%v", next, err)
	}
	first := []docx.Unit{{ID: "root-a", Anchor: "appendix-a"}, {ID: "p", ParentID: "root-a", Anchor: "appendix-a/doan-4"}, {ID: "r", ParentID: "root-a", Anchor: "appendix-a/bang-2/hang-5", Cells: []string{"x"}}}
	mapped, err := appendixUnitsForProof(first, next)
	if err != nil || len(mapped) != 3 || mapped[0].Provision.Ordinal != 8 || mapped[1].Provision.Ordinal != 1 || mapped[2].Provision.Ordinal != 2 || mapped[1].Provision.Path != "appendix-a/doan-4" || mapped[2].Provision.Path != "appendix-a/bang-2/hang-5" {
		t.Fatalf("mapped=%+v err=%v", mapped, err)
	}
	second, err := appendixUnitsForProof([]docx.Unit{{ID: "root-b", Anchor: "appendix-b"}}, next+1)
	if err != nil || second[0].Provision.Ordinal != 9 {
		t.Fatalf("second=%+v err=%v", second, err)
	}
}

func TestAppendixCompleteness_TableThreshold(t *testing.T) {
	for _, tc := range []struct {
		name, paragraph string
		cells           []string
		complete        bool
	}{
		{"empty", "", nil, true},
		{"one tenth", "123456789", []string{"x"}, true},
		{"above tenth", "12345678", []string{"x"}, false},
		{"literal pipe", "123456789", []string{"|"}, true},
		{"cell paragraphs", "123456789", []string{"x\n", ""}, true},
		{"unicode runes", "ắắắắắắắắắ", []string{"é"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			units := []docx.Unit{{Text: strings.Repeat("very long title", 100)}}
			if tc.paragraph != "" {
				units = append(units, docx.Unit{Text: tc.paragraph})
			}
			if tc.cells != nil {
				units = append(units, docx.Unit{Cells: tc.cells, Text: strings.Join(tc.cells, " | ")})
			}
			if got := appendixTextComplete(units); got != tc.complete {
				t.Fatalf("complete=%v want %v", got, tc.complete)
			}
		})
	}
}

func TestAppendixOrdinals_Overflow(t *testing.T) {
	if _, err := appendixOrdinalStart([]componentBodyProvision{{NodeID: "n", Ordinal: math.MaxInt32}}); err == nil {
		t.Fatal("accepted exhausted root ordinal")
	}
	if _, err := appendixUnitsForProof([]docx.Unit{{ID: "root", Anchor: "appendix-a"}}, int64ToIntForTest(math.MaxInt32+1)); err == nil {
		t.Fatal("accepted oversized root ordinal")
	}
}

func int64ToIntForTest(value int64) int { return int(value) }
