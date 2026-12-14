package parse

import (
	"strings"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func cisFixtureText() cisText {
	return cisText{
		margin: 2, baseline: 2, proseHeight: cisBand{9, 12},
		codeHeight: cisBand{7, 8}, grid: cisSmallGrid{pitch: 4, origins: [3]cisGridOrigin{{30, cisResidual{-.25, .25}, cisResidual{-.25, .25}}}},
		mapping: cisMapping{mark: 'X', layoutColumns: cisBandSet{count: 5, slots: [10]cisBand{{0, 9}, {10, 29}, {30, 32}, {35, 38}, {42, 44}}},
			continuation: cisBand{20, 25}, bottom: cisBand{590, 600}, rowStartLeft: cisBand{124, 126}, wrapLeft: cisBand{149, 151}, columns: cisBandSet{count: 5, slots: [10]cisBand{{30, 110}, {120, 300}, {310, 350}, {360, 400}, {410, 450}}},
			headerHeight: cisBand{9, 11}, headerGap: 4, rowGap: 6, centerTolerance: 2},
	}
}

func cisFixtureTable(y int) []pdftext.Block {
	control := cisFixtureBlock(125, y+30, 10, "Round")
	control.Lines = append(control.Lines, cisFixtureBlock(150, y+42, 10, "blue", "dial").Lines...)
	return []pdftext.Block{
		cisFixtureBlock(35, y, 10, "Controls", "Version"), cisFixtureBlock(160, y+6, 10, "Control"),
		cisFixtureBlock(315, y+6, 10, "IG 1"), cisFixtureBlock(365, y+6, 10, "IG 2"), cisFixtureBlock(415, y+6, 10, "IG 3"),
		cisFixtureBlock(45, y+42, 10, "v8"), control,
		cisFixtureBlock(315, y+42, 10, "X"), cisFixtureBlock(415, y+42, 10, "X"),
	}
}

const cisFixtureTableLayout = "  Controls\n                  Control      IG 1  IG 2  IG 3\n  Version\n\n            Round\n    v8      blue               X           X\n            dial"

func cisFixtureFields() PDFInputs {
	blocks := []pdftext.Block{
		cisFixtureBlock(30, 20, 7, "Audit:"), cisFixtureBlock(38, 40, 7, "end"),
		cisFixtureBlock(30, 60, 10, "Remediation:"), cisFixtureBlock(30, 80, 10, "Turn clockwise."),
		cisFixtureBlock(30, 100, 10, "Default Value:"), cisFixtureBlock(30, 120, 10, "Still."),
		cisFixtureBlock(30, 140, 10, "References:"), cisFixtureBlock(50, 160, 10, "1. Blue", "2. Green"),
		cisFixtureBlock(30, 190, 10, "Additional Information:"), cisFixtureBlock(30, 210, 10, "Read twice."),
		cisFixtureBlock(30, 230, 10, "CIS Controls:"),
	}
	blocks = append(blocks, cisFixtureTable(250)...)
	return PDFInputs{BBox: []pdftext.Page{
		cisFixturePage(2, cisFixtureBlock(30, 20, 20, "Recommendations"), cisFixtureBlock(30, 50, 14, "1 Round", "clock (Manual)"),
			cisFixtureBlock(30, 90, 10, "Profile Applicability:"), cisFixtureBlock(50, 110, 10, "• Level 1", "• Level 2"),
			cisFixtureBlock(30, 150, 10, "Description:"), cisFixtureBlock(30, 170, 10, "An invented", "time-piece."),
			cisFixtureBlock(30, 210, 10, "Unwind."), cisFixtureBlock(30, 230, 10, "Rationale:"), cisFixtureBlock(30, 250, 10, "For reading."),
			cisFixtureBlock(30, 270, 10, "Impact:"), cisFixtureBlock(30, 290, 10, "None."),
			cisFixtureBlock(30, 310, 10, "Audit:"), cisFixtureBlock(30, 330, 10, "Observe."),
			cisFixtureBlock(38, 350, 8, "show   dial \\")),
		cisFixturePage(3, blocks...),
	}, Layout: []string{
		"  Recommendations\n  1 Round\n  clock (Manual)\n  Profile Applicability:\n    • Level 1\n    • Level 2\n  Description:\n  An invented\n  time-piece.\n\n  Unwind.\n  Rationale:\n  For reading.\n  Impact:\n  None.\n  Audit:\n  Observe.\n    show   dial \\\n\n\n       Page 1\n",
		"  Audit:\n\n    end\n  Remediation:\n  Turn clockwise.\n  Default Value:\n  Still.\n  References:\n    1. Blue\n    2. Green\n  Additional Information:\n  Read twice.\n  CIS Controls:\n" + cisFixtureTableLayout + "\n       Page 2\n",
	}}
}

func TestCISBenchmark_RequiredWrapLeft(t *testing.T) {
	for _, table := range []string{"summary", "mapping"} {
		for _, band := range []cisBand{{}, {151, 149}} {
			t.Run(table, func(t *testing.T) {
				in, profile := cisFixtureDocument()
				in.Layout[0] = "\t"
				in.BBox[0].Width = "invalid"
				if table == "summary" {
					profile.summary.wrapLeft = band
				} else {
					profile.text.mapping.wrapLeft = band
				}
				got, err := cisBenchmarkPages(in, cisFixtureDigest, profile)
				if got != nil || err == nil || err.Error() != "invalid benchmark "+table+" geometry" {
					t.Fatalf("read input before checking %s wrapLeft %v: %v", table, band, err)
				}
			})
		}
	}
}

func TestCISBenchmark_Geometry(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*PDFInputs)
		valid  bool
	}{
		{"inside", func(_ *PDFInputs) {}, true},
		{"opening lower edge", func(in *PDFInputs) { in.BBox[0].Blocks[1] = cisFixtureBlock(30, 48, 13, "1 Round", "clock (Manual)") }, true},
		{"opening upper edge", func(in *PDFInputs) { in.BBox[0].Blocks[1] = cisFixtureBlock(33, 55, 15, "1 Round", "clock (Manual)") }, true},
		{"above opening", func(in *PDFInputs) { in.BBox[0].Blocks[1] = cisFixtureBlock(30, 47, 14, "1 Round", "clock (Manual)") }, false},
		{"below opening", func(in *PDFInputs) { in.BBox[0].Blocks[1] = cisFixtureBlock(30, 56, 14, "1 Round", "clock (Manual)") }, false},
		{"heading height", func(in *PDFInputs) { in.BBox[0].Blocks[1] = cisFixtureBlock(30, 50, 12, "1 Round", "clock (Manual)") }, false},
		{"heading edge", func(in *PDFInputs) { in.BBox[0].Blocks[1] = cisFixtureBlock(34, 50, 14, "1 Round", "clock (Manual)") }, false},
		{"misplaced footer", func(in *PDFInputs) { in.BBox[0].Blocks[14] = cisFixtureBlock(399, 650, 10, "Page 1") }, false},
		{"footer edge", func(in *PDFInputs) { in.BBox[0].Blocks[14] = cisFixtureBlock(400, 660, 10, "Page 1") }, true},
		{"footer impostor", func(in *PDFInputs) { in.BBox[0].Blocks[14] = cisFixtureBlock(420, 650, 10, "Page 01") }, false},
		{"layout footer impostor", func(in *PDFInputs) { in.Layout[1] = strings.Replace(in.Layout[1], "Page 2", "Page 1", 1) }, false},
		{"repeated footer", func(in *PDFInputs) {
			in.BBox[0].Blocks = append(in.BBox[0].Blocks, cisFixtureBlock(415, 665, 5, "Page 1"))
		}, false},
		{"extra margin", func(in *PDFInputs) {
			in.BBox[1].Blocks = append(in.BBox[1].Blocks, cisFixtureBlock(30, 630, 10, "Extra"))
		}, false},
		{"grid tolerance", func(in *PDFInputs) { in.BBox[1].Blocks[1].Lines[0].Words[0].XMax = "50.25" }, true},
		{"grid width", func(in *PDFInputs) { in.BBox[1].Blocks[1].Lines[0].Words[0].XMax = "50.26" }, false},
		{"grid shift", func(in *PDFInputs) { in.BBox[1].Blocks[1] = cisFixtureBlock(39, 40, 7, "end") }, false},
		{"unknown line height", func(in *PDFInputs) { in.BBox[1].Blocks[1] = cisFixtureBlock(38, 40, 6, "end") }, false},
		{"cell crosses cut", func(in *PDFInputs) { in.BBox[1].Blocks[18] = cisFixtureBlock(349, 292, 10, "X") }, false},
		{"overlapping cells", func(in *PDFInputs) { in.BBox[1].Blocks[19] = cisFixtureBlock(316, 292, 10, "X") }, false},
		{"misplaced version", func(in *PDFInputs) { in.BBox[1].Blocks[16] = cisFixtureBlock(45, 304, 10, "v8") }, false},
		{"orphan mark", func(in *PDFInputs) { in.BBox[1].Blocks[19] = cisFixtureBlock(415, 340, 10, "X") }, false},
		{"wrong header band", func(in *PDFInputs) { in.BBox[1].Blocks[15] = cisFixtureBlock(390, 256, 10, "IG 3") }, false},
		{"layout mismatch", func(in *PDFInputs) { in.Layout[0] = strings.Replace(in.Layout[0], "Observe.", "HiddenSentinel", 1) }, false},
		{"ambiguous split", func(in *PDFInputs) {
			in.Layout[0] = strings.Replace(in.Layout[0], "1 Round\n  clock", "1 Round clock\n ", 1)
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := cisFixtureFields()
			tc.change(&in)
			got, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), cisFixtureText())
			if tc.valid && (err != nil || len(got) != 1) {
				t.Fatalf("valid geometry rejected: %v", err)
			}
			if !tc.valid && (err == nil || got != nil || strings.Contains(err.Error(), "HiddenSentinel")) {
				t.Fatalf("expected private geometry rejection, got %d, %v", len(got), err)
			}
		})
	}
}
