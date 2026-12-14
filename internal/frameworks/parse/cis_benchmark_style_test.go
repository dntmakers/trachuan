package parse

import (
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func TestCISBenchmark_HeadingStraddlesProse(t *testing.T) {
	in := PDFInputs{BBox: []pdftext.Page{cisFixturePage(2, cisFixtureBlock(30, 20, 20, "Recommendations"), cisFixtureBlock(30, 50, 14, "1 Branch"))}, Layout: []string{"Recommendations\n1 Branch\nPage 1"}}
	in.BBox[0].Blocks[1].Lines[0].Words[1].YMax = "65"
	g := cisFixtureGeometry()
	g.baselineTolerance = 1
	f := cisFixtureText()
	f.proseHeight.max = 14
	if h, err := cisReadFields(in, 2, g, cisFixtureMain(), f); err == nil || h != nil {
		t.Fatal("accepted heading across prose edge")
	}
}

func TestCISBenchmark_InventoryUnknownStyle(t *testing.T) {
	pages := cisFixtureBody()
	pages[0].Blocks[2] = cisFixtureBlock(30, 80, 5, "Unknown")
	if got, err := cisReadBody(pages, 2, cisFixtureGeometry(), cisFixtureMain()); err == nil || got != nil {
		t.Fatal("accepted unknown inventory style")
	}
}

func TestCISBenchmark_ExclusiveStyle(t *testing.T) {
	for _, tc := range []struct {
		name        string
		block       int
		prose, code cisBand
		top, bottom string
		valid       bool
	}{
		{"heading straddles prose", 1, cisBand{9, 14}, cisBand{7, 8}, "50", "65", false},
		{"heading straddles literal", 1, cisBand{9, 12}, cisBand{7, 14}, "50", "65", false},
		{"heading in two bands", 1, cisBand{9, 14}, cisBand{7, 8}, "50", "64", false},
		{"heading inside one", 1, cisBand{9, 12}, cisBand{7, 8}, "50", "65", true},
		{"label overlaps literal", 2, cisBand{9, 12}, cisBand{7, 10}, "90", "100", false},
		{"prose straddles literal", 5, cisBand{9, 12}, cisBand{7, 9}, "171", "180", false},
		{"table straddles literal", 13, cisBand{9, 12}, cisBand{7, 8}, "258", "266", false},
		{"table overlaps literal", 13, cisBand{9, 12}, cisBand{7, 8}, "258", "266", false},
		{"table outside all", 13, cisBand{9, 12}, cisBand{7, 8}, "257.5", "266", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := cisFixtureFields()
			f := cisFixtureText()
			f.proseHeight = tc.prose
			f.codeHeight = tc.code
			g := cisFixtureGeometry()
			g.baselineTolerance = 2
			page := 0
			if tc.block == 13 {
				page = 1
				if _, err := cisReadFields(in, 2, g, cisFixtureMain(), f); err != nil {
					t.Fatalf("valid table fixture failed before mutation: %v", err)
				}
			}
			w := &in.BBox[page].Blocks[tc.block].Lines[0].Words[1]
			w.YMin, w.YMax = tc.top, tc.bottom
			if tc.name == "table overlaps literal" || tc.name == "table outside all" {
				for _, block := range []int{12, 13, 14, 15} {
					for i := range in.BBox[1].Blocks[block].Lines[0].Words {
						w := &in.BBox[1].Blocks[block].Lines[0].Words[i]
						w.YMin, w.YMax = tc.top, tc.bottom
					}
				}
			}
			got, err := cisReadFields(in, 2, g, cisFixtureMain(), f)
			if (err == nil) != tc.valid || (err != nil && got != nil) {
				t.Fatalf("style classification: %v", err)
			}
		})
	}
}

func TestCISBenchmark_ContinuationMarkOwnership(t *testing.T) {
	for _, tc := range []struct {
		name  string
		mark  float64
		valid bool
	}{
		{"centered", 106, true}, {"off center", 100, false}, {"after last row", 160, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var cols [5][]cisLine
			add := func(col int, y float64, text string) {
				cols[col] = append(cols[col], cisLine{pciBox: pciBox{xmin: 125, ymin: y, ymax: y + 10}, text: text, page: 5})
			}
			for i := range 4 {
				add(1, 100+12*float64(i), "Blue")
			}
			for j := range cols[1] {
				if j == 2 {
					continue
				}
				cols[1][j].xmin = 150
			}
			add(0, 130, "v8")
			add(2, tc.mark, "X")
			previous := cisFixturePrior("v8", "First")
			rules := cisRowRules{rowStartLeft: cisBand{124, 126}, wrapLeft: cisBand{149, 151}, gap: 6, tolerance: 2, bottom: cisBand{145, 610}, continuation: cisBand{95, 105}}
			got, err := cisRowSpans(cols, rules, &previous)
			if (err == nil) != tc.valid || (tc.valid && (len(got) != 2 || len(got[0].values[2]) != 1)) {
				t.Fatalf("mark decision: %v", err)
			}
		})
	}
}

func TestCISBenchmark_ContinuedBeforeWrappedRow(t *testing.T) {
	for _, tc := range []struct {
		name             string
		leading, wrapped int
		marked, valid    bool
	}{
		{"one then two", 1, 2, false, true}, {"one then three", 1, 3, false, true}, {"two then two", 2, 2, false, true}, {"three then three", 3, 3, true, true}, {"missing evidence", 1, 2, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var cols [5][]cisLine
			add := func(col int, y float64, text string) {
				cols[col] = append(cols[col], cisLine{pciBox: pciBox{xmin: 125, ymin: y, ymax: y + 10}, text: text, page: 5})
			}
			for i := range tc.leading + tc.wrapped {
				add(1, 100+12*float64(i), "Blue")
			}
			for j := range cols[1] {
				if j == tc.leading {
					continue
				}
				cols[1][j].xmin = 150
			}
			top := 100 + 12*float64(tc.leading)
			y := top + 6*float64(tc.wrapped-1)
			add(0, y, "v8")
			if tc.marked {
				add(3, y, "X")
			}
			previous := cisFixturePrior("v8", "First")
			rules := cisRowRules{rowStartLeft: cisBand{124, 126}, wrapLeft: cisBand{149, 151}, gap: 6, tolerance: 2, bottom: cisBand{590, 610}, continuation: cisBand{95, 105}}
			if !tc.valid {
				rules.bottom = cisBand{601, 610}
			}
			got, err := cisRowSpans(cols, rules, &previous)
			if (err == nil) != tc.valid || (tc.valid && (len(got) != 2 || got[0].bottom != top-2 || got[1].top != top || (len(got[1].values[3]) == 1) != tc.marked)) {
				t.Fatalf("continuation: %#v, %v", got, err)
			}
		})
	}
}
