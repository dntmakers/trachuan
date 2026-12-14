package parse

import (
	"strings"
	"testing"
)

func TestCISBenchmark_AllowedCharacters(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		valid      bool
	}{
		{"printable", "Á2!+", true}, {"space", " ", true}, {"line separator", "\u2028", false}, {"paragraph separator", "\u2029", false},
		{"bidi", "\u200e", false}, {"joiner", "\u200d", false}, {"nonbreaking space", "\u00a0", false}, {"private", "\ue000", false}, {"unassigned", "\u0378", false}, {"tab", "\t", false}, {"invalid UTF-8", "\xff", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, mode := range []string{"both", "layout", "boxes"} {
				in, p := cisFixtureDocument()
				if mode != "boxes" || tc.valid {
					in.Layout[0] = "Blue" + tc.text + "dial"
				}
				if mode != "layout" || tc.valid {
					in.BBox[0].Blocks[0].Lines[0].Words[0].Text = "Blue" + tc.text
				}
				got, err := cisBenchmarkPages(in, cisFixtureDigest, p)
				if (err == nil) != tc.valid || (!tc.valid && got != nil) {
					t.Errorf("%s: invalid character decision, %v", mode, err)
				}
			}
			if !tc.valid {
				in := cisFixtureFields()
				in.Layout[0] = strings.Replace(in.Layout[0], "show   dial", "show"+tc.text+"dial", 1)
				if got, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), cisFixtureText()); err == nil || got != nil {
					t.Error("accepted invalid literal layout")
				}
				in = cisFixtureFields()
				in.BBox[0].Blocks[6] = cisFixtureBlock(30, 210, 10, "1.1"+tc.text+" Extra")
				in.Layout[0] = strings.Replace(in.Layout[0], "Unwind.", "1.1"+tc.text+" Extra", 1)
				if got, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), cisFixtureText()); err == nil || got != nil {
					t.Error("accepted invalid first token")
				}
			}
		})
	}
}

func TestCISBenchmark_OpenTableFirstLine(t *testing.T) {
	for _, tc := range []struct {
		name   string
		closed bool
		start  int
		valid  bool
	}{
		{"label", false, 2, false}, {"literal", false, 0, false}, {"closed before label", true, 2, true}, {"closed before literal", true, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := cisFixtureFields()
			p := &in.BBox[0]
			p.Blocks = append(p.Blocks, cisFixtureBlock(30, 570, 10, "Zone"), cisFixtureBlock(220, 570, 10, "Shade"), cisFixtureBlock(30, 600, 10, "East"), cisFixtureBlock(220, 600, 10, "Red"))
			in.Layout[0] = strings.Replace(in.Layout[0], "       Page 1", "  Zone             Shade\n  East             Red\n       Page 1", 1)
			f := cisFixtureText()
			f.tables = cisMeasuredSet[cisTableBand]{count: 1, slots: [10]cisTableBand{{page: 2, vertical: cisBand{570, 610}, columns: cisBandSet{count: 2, slots: [10]cisBand{{30, 190}, {200, 300}}}, header: []string{"Zone", "Shade"}, closed: tc.closed}}}
			if tc.start == 2 {
				in.BBox[1].Blocks = in.BBox[1].Blocks[2:]
				in.Layout[1] = strings.TrimPrefix(in.Layout[1], "  Audit:\n\n    end\n")
			}
			got, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), f)
			if (err == nil) != tc.valid || (!tc.valid && got != nil) {
				t.Errorf("incorrect first-line ownership: %v", err)
			}
		})
	}
}

func TestCISBenchmark_OpenMappingFirstLine(t *testing.T) {
	for _, tc := range []struct {
		name, line        string
		y, height         int
		incomplete, valid bool
	}{
		{"complete", "2 Branch", 20, 14, false, true}, {"incomplete", "2 Branch", 20, 14, true, false},
		{"label", "Audit:", 20, 10, false, false}, {"label after incomplete row", "Audit:", 20, 10, true, false}, {"unverified text", "Extra", 20, 10, false, false}, {"text after incomplete row", "Extra", 20, 10, true, false},
		{"unverified heading", "Extra", 20, 14, false, false}, {"outside window", "2 Branch", 40, 14, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := cisFixtureFields()
			in.BBox = append(in.BBox, cisFixturePage(4, cisFixtureBlock(30, tc.y, tc.height, tc.line)))
			in.Layout = append(in.Layout, "  "+tc.line+"\nPage 3")
			f := cisFixtureText()
			f.mapping.bottom = cisBand{310, 315}
			f.mapping.continuation = cisBand{20, 25}
			if tc.incomplete {
				blocks := in.BBox[1].Blocks
				in.BBox[1].Blocks = append(blocks[:16], blocks[17:]...)
				in.Layout[1] = strings.Replace(in.Layout[1], "v8", "  ", 1)
			}
			got, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), f)
			if tc.valid && (err != nil || len(got) != 2 || got[1].ID != "2" || got[0].Body != cisFixtureBodyText) || !tc.valid && (err == nil || got != nil) || tc.name == "incomplete" && err.Error() != "missing benchmark row identifier" {
				t.Fatalf("table closure: %v", err)
			}
		})
	}
}

func TestCISBenchmark_LayoutBeforeAgreement(t *testing.T) {
	lines, err := cisPageLines(cisFixturePage(2, cisFixtureBlock(30, 20, 10, "Before 1.1")), 2, cisFixtureGeometry())
	if err != nil {
		t.Fatal(err)
	}
	if got, err := cisFixtureText().align(lines, "Before 1.1\nPage 1"); err == nil || got != nil {
		t.Fatal("agreement accepted a line separator")
	}
}

func TestCISBenchmark_SeparatedRows(t *testing.T) {
	for _, tc := range []struct {
		name      string
		index     int
		low, high float64
		valid     bool
	}{
		{"first touches", 0, 98, 112, false}, {"second touches", 1, 112, 126, false}, {"first inside", 0, 98, 111.999, true}, {"second inside", 1, 112.001, 126, true}, {"first crosses", 0, 98, 112.001, false}, {"second crosses", 1, 111.999, 126, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, summary := range []bool{false, true} {
				var cols [5][]cisLine
				for i, y := range []float64{100, 114} {
					texts := []string{"v8", "Blue", "X", "X"}
					if summary {
						texts = []string{[]string{"1", "2"}[i], "Blue (Manual)", "☐", "☐"}
					}
					for col, text := range texts {
						cols[col] = append(cols[col], cisLine{pciBox: pciBox{xmin: 125, ymin: y, ymax: y + 10}, text: text, page: 8})
					}
				}
				cols[2][tc.index].ymin = tc.low
				cols[2][tc.index].ymax = tc.high
				got, err := cisRowSpans(cols, cisRowRules{rowStartLeft: cisBand{124, 126}, wrapLeft: cisBand{149, 151}, checklist: summary, gap: 2, tolerance: 2}, nil)
				if (err == nil) != tc.valid || (!tc.valid && got != nil) {
					t.Errorf("summary=%v: shared boundary decision: %v", summary, err)
				}
			}
		})
	}
}
