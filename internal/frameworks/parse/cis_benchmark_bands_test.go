package parse

import (
	"strconv"
	"strings"
	"testing"
)

func TestCISBenchmark_FullBoxBands(t *testing.T) {
	for _, tc := range []struct {
		name  string
		left  int
		edge  float64
		valid bool
	}{
		{"lower straddle", 609, 607.5, false}, {"lower outside", 609, 609, true}, {"lower inside", 598, 597.5, true},
	} {
		t.Run("table "+tc.name, func(t *testing.T) {
			in := cisFixtureFields()
			p := &in.BBox[0]
			right := cisFixtureBlock(220, tc.left, 9, "Green")
			word := &right.Lines[0].Words[0]
			word.YMin = strconv.FormatFloat(tc.edge, 'f', -1, 64)
			word.YMax = strconv.FormatFloat(float64(2*tc.left+9)-tc.edge, 'f', -1, 64)
			p.Blocks = append(p.Blocks, cisFixtureBlock(30, 570, 10, "Zone"), cisFixtureBlock(220, 570, 10, "Shade"), cisFixtureBlock(30, 585, 10, "East"), cisFixtureBlock(220, 585, 10, "Red"), cisFixtureBlock(30, tc.left, 9, "West"), right)
			in.Layout[0] = strings.Replace(in.Layout[0], "       Page 1", "  Zone             Shade\n  East             Red\n  West             Green\n       Page 1", 1)
			f := cisFixtureText()
			f.tables = cisMeasuredSet[cisTableBand]{count: 1, slots: [10]cisTableBand{{page: 2, closed: true, vertical: cisBand{570, 608}, columns: cisBandSet{count: 2, slots: [10]cisBand{{30, 190}, {200, 300}}}, header: []string{"Zone", "Shade"}}}}
			got, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), f)
			if tc.name == "lower inside" && (len(got) != 1 || !strings.Contains(got[0].Body, "East             Red\nWest             Green")) {
				t.Fatal("inside row lost column spacing")
			}
			if (err == nil) != tc.valid || (!tc.valid && got != nil) {
				t.Fatalf("table membership: %v", err)
			}
		})
	}
	for _, tc := range []struct {
		name              string
		page, block, word int
		top, bottom       string
	}{
		{"region height", 0, 0, 0, "20", "38"},
		{"heading top", 0, 1, 1, "56", "70"},
		{"label height", 0, 2, 1, "91.5", "100"},
		{"footer extent", 0, 14, 1, "650", "671"},
		{"mapping header height", 1, 13, 1, "257.5", "266"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := cisFixtureFields()
			g := cisFixtureGeometry()
			g.baselineTolerance = 12
			if tc.name == "heading top" {
				in.BBox[0].Blocks[1] = cisFixtureBlock(30, 55, 14, "1 Round", "clock (Manual)")
			}
			w := &in.BBox[tc.page].Blocks[tc.block].Lines[0].Words[tc.word]
			w.YMin, w.YMax = tc.top, tc.bottom
			if tc.name == "region height" {
				in.BBox[0].Blocks[0] = cisFixtureBlock(30, 20, 20, "Recommendations")
				in.BBox[0].Blocks[0].Lines[0].Words[0].Text = "Recom"
				w := in.BBox[0].Blocks[0].Lines[0].Words[0]
				w.XMin = "105"
				w.XMax = "150"
				w.Text = "mendations"
				w.YMin = "22"
				in.BBox[0].Blocks[0].Lines[0].Words = append(in.BBox[0].Blocks[0].Lines[0].Words, w)
				lines, err := cisPageLines(in.BBox[0], 2, g)
				if err == nil && g.opener(lines[0], "Recom mendations") {
					t.Fatal("accepted mixed region heights")
				}
				return
			}
			got, err := cisReadFields(in, 2, g, cisFixtureMain(), cisFixtureText())
			if err == nil || got != nil {
				t.Fatal("accepted partial band membership")
			}
		})
	}
}

func TestCISBenchmark_ControlsContinuationAnchors(t *testing.T) {
	for _, tc := range []struct {
		name            string
		previousVersion bool
		versions, marks []float64
		valid           bool
	}{
		{"first fragment has version without marks", true, []float64{112}, nil, true},
		{"first fragment has version", true, []float64{112}, []float64{100, 112}, true},
		{"second fragment has version", false, []float64{100, 112}, []float64{100, 112}, true},
		{"both fragments have version", true, []float64{100, 112}, []float64{112}, false},
		{"neither fragment has version", false, []float64{112}, []float64{100, 112}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var cols [5][]cisLine
			add := func(col int, y float64, text string) {
				cols[col] = append(cols[col], cisLine{pciBox: pciBox{xmin: 125, ymin: y, ymax: y + 10}, text: text, page: 5})
			}
			add(1, 100, "Blue")
			cols[1][0].xmin = 150
			add(1, 112, "Green")
			for _, y := range tc.versions {
				add(0, y, "v8")
			}
			for _, y := range tc.marks {
				add(3, y, "X")
			}
			previous := cisFixturePrior("", "First")
			if tc.previousVersion {
				previous = cisFixturePrior("v8", "First")
			}
			got, err := cisRowSpans(cols, cisRowRules{rowStartLeft: cisBand{124, 126}, wrapLeft: cisBand{149, 151}, gap: 6, tolerance: 2, bottom: cisBand{590, 610}, continuation: cisBand{95, 105}}, &previous)
			if (err == nil) != tc.valid || (tc.valid && len(got) != 2) {
				t.Fatalf("wrong continuation split: %d rows, %v", len(got), err)
			}
		})
	}
}

func TestCISBenchmark_ControlsAnchors(t *testing.T) {
	for _, tc := range []struct {
		name            string
		versions, marks []float64
		lines           int
		valid           bool
	}{
		{"adjacent", []float64{100, 112}, nil, 2, true},
		{"adjacent marked", []float64{100, 112}, []float64{100, 112}, 2, true},
		{"wrap then adjacent", []float64{106, 124}, []float64{106}, 3, true},
		{"adjacent then wrap", []float64{100, 118}, []float64{118}, 3, true},
		{"wrap either side", []float64{112, 136}, []float64{112, 136}, 4, true},
		{"one wrap", []float64{106}, nil, 2, true},
		{"unowned mark", []float64{106}, []float64{112}, 2, false},
		{"duplicate anchor", []float64{100, 100}, nil, 2, false},
		{"misplaced second anchor", []float64{100, 116}, nil, 2, false},
		{"row without version", []float64{100}, []float64{112}, 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var cols [5][]cisLine
			add := func(col int, y float64, text string) {
				cols[col] = append(cols[col], cisLine{pciBox: pciBox{xmin: 125, ymin: y, ymax: y + 10}, text: text, page: 5})
			}
			for i := range tc.lines {
				add(1, 100+12*float64(i), "Blue")
			}
			switch tc.name {
			case "one wrap", "wrap then adjacent", "unowned mark":
				cols[1][1].xmin = 150
			case "adjacent then wrap":
				cols[1][2].xmin = 150
			case "wrap either side":
				cols[1][1].xmin, cols[1][2].xmin = 150, 150
			}
			for _, y := range tc.versions {
				add(0, y, "v8")
			}
			for _, y := range tc.marks {
				add(3, y, "X")
			}
			got, err := cisRowSpans(cols, cisRowRules{rowStartLeft: cisBand{124, 126}, wrapLeft: cisBand{149, 151}, gap: 6, tolerance: 2}, nil)
			if (err == nil) != tc.valid || (tc.valid && len(got) != len(tc.versions)) {
				t.Fatalf("wrong anchor split: %d rows, %v", len(got), err)
			}
		})
	}
}
