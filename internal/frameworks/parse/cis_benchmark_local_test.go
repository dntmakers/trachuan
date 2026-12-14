package parse

import (
	"math"
	"slices"
	"strings"
	"testing"
)

func cisLocalFixture() (PDFInputs, cisText) {
	in := cisFixtureFields()
	f := cisFixtureText()
	m := &f.mapping
	m.rowGap = 0
	m.pageLocal = true
	m.headerTolerance, m.containmentTolerance = 2, 2
	m.splitTolerance = 2.5
	m.adjacentMinimum = 5
	m.gaps = cisBandSet{count: 2, slots: [10]cisBand{{1, 4}, {8, 12}}}
	m.offsets = cisBandSet{count: 3, slots: [10]cisBand{{1, 1}, {1, 1}, {1, 1}}}
	m.layoutColumns = cisBandSet{count: 2, slots: [10]cisBand{{0, 9}, {10, 60}}}
	m.rowStartLeft, m.wrapLeft, m.bottom, m.continuation = cisBand{}, cisBand{}, cisBand{}, cisBand{}

	for i, y := range []int{292, 304} {
		in.BBox[1].Blocks[17].Lines[i+1] = cisFixtureBlock(125, y, 10, []string{"blue", "dial"}[i]).Lines[0]
	}
	return in, f
}

func TestCISBenchmark_LocalRows(t *testing.T) {
	for _, tc := range []struct {
		name         string
		gap          int
		blank, valid bool
	}{
		{"wrap and new", 10, true, true}, {"lower edge", 8, true, true}, {"upper edge", 12, true, true}, {"short", 7, true, false}, {"long", 13, true, false}, {"new without blank", 10, false, false}, {"blank on wrap", 2, true, false}, {"missing version", 10, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in, f := cisLocalFixture()
			p := &in.BBox[1]
			y := 314 + tc.gap
			p.Blocks = append(p.Blocks, cisFixtureBlock(125, y, 10, "Green"))
			row := "    v7      Green"
			if tc.name == "missing version" {
				row = "            Green"
			} else {
				p.Blocks = append(p.Blocks, cisFixtureBlock(45, y, 10, "v7"))
			}
			if tc.blank {
				row = "\n" + row
			}
			in.Layout[1] = strings.Replace(in.Layout[1], "       Page 2", row+"\n       Page 2", 1)
			got, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), f)
			if !tc.valid {
				if got != nil || err == nil {
					t.Fatal("accepted ambiguous partition")
				}
				return
			}
			if err != nil || len(got) != 1 || got[0].Body != cisFixtureBodyText+"\n\n  v7      Green" {
				t.Fatalf("bad shared-edge partition: %v", err)
			}
		})
	}
}

func TestCISBenchmark_LocalAnchor(t *testing.T) {
	for _, name := range []string{"original", "independent", "shift third header", "shift middle mark", "first empty", "overlap", "misordered", "split", "blank on wrap", "unvalidated header"} {
		t.Run(name, func(t *testing.T) {
			in, f := cisLocalFixture()
			raw := &in.Layout[1]
			p := &in.BBox[1]
			header := "IG 1  IG 2  IG 3"
			row := cisSingleControl
			valid := false
			switch name {
			case "original":
				valid = true
			case "independent", "shift third header", "split":
				header = "IG 1    IG 2     IG 3"
				if name != "shift third header" {
					valid = true
					row = cisControlText + strings.Repeat(" ", 15) + "X" + strings.Repeat(" ", 16) + "X"
				}
				if name == "split" {
					row = cisControlText + "\n" + strings.Repeat(" ", 31) + "X" + strings.Repeat(" ", 16) + "X"
				}
			case "shift middle mark":
				row = cisControlText + strings.Repeat(" ", 21) + "X     X"
			case "first empty":
				p.Blocks[18] = cisFixtureBlock(365, 292, 10, "X")
				row = cisControlText + strings.Repeat(" ", 21) + "X     X"
				valid = true
			case "overlap":
				header = "IG 1IG 2    IG 3"
			case "misordered":
				header = "IG 1  IG 3  IG 2"
			case "blank on wrap":
				*raw = strings.Replace(*raw, "            dial", "\n            dial", 1)
			case "unvalidated header":
				p.Blocks[12] = cisFixtureBlock(160, 256, 10, "Other")
				*raw = strings.Replace(*raw, " Control      IG", " Other      IG", 1)
			}
			*raw = strings.Replace(*raw, "IG 1  IG 2  IG 3", header, 1)
			*raw = strings.Replace(*raw, cisSingleControl, row, 1)
			h, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), f)
			if !valid {
				if h != nil || err == nil {
					t.Fatal("accepted unverified positions")
				}
				return
			}
			if err != nil || len(h) != 1 || !strings.Contains(h[0].Body, strings.Replace(row[2:], "\n  ", "\n", 1)) {
				t.Fatalf("independent anchors: %v", err)
			}
		})
	}
}

func TestCISBenchmark_LocalGuards(t *testing.T) {
	for _, name := range []string{"touching gap", "tolerance overlap", "nonfinite", "extra offset", "missing offset", "cross page before", "cross page after", "headerless", "full repeat", "independent split tolerance", "strict header"} {
		t.Run(name, func(t *testing.T) {
			in, f := cisLocalFixture()
			m := &f.mapping
			valid := false
			switch name {
			case "touching gap":
				m.gaps.slots[0].max = 8
			case "tolerance overlap":
				m.splitTolerance = m.adjacentMinimum
			case "nonfinite":
				m.adjacentMinimum = math.Inf(1)
			case "extra offset":
				m.offsets.slots[3] = cisBand{1, 1}
			case "missing offset":
				m.offsets.count = 2
			case "independent split tolerance", "strict header":
				in = cisSplitInput(2)
				f.baseline = 0.5
				m.splitTolerance = 1
				valid = true
				if name == "strict header" {
					in.BBox[1].Blocks[13] = cisFixtureBlock(315, 258, 10, "IG 1")
					valid = false
				}
			default:
				blocks := cisFixtureTable(20)
				raw := cisFixtureTableLayout
				if name == "headerless" {
					blocks = blocks[5:]
					_, raw, _ = strings.Cut(raw, "\n\n")
				}
				if name == "cross page before" {
					in.BBox[1].Blocks = slices.Delete(in.BBox[1].Blocks, 16, 17)
					in.Layout[1] = strings.Replace(in.Layout[1], "v8", "  ", 1)
				}
				if name == "cross page after" {
					blocks = slices.Delete(blocks, 5, 6)
					raw = strings.Replace(raw, "v8", "  ", 1)
				}
				if name == "full repeat" {
					valid = true
				}
				in.BBox = append(in.BBox, cisFixturePage(4, blocks...))
				in.Layout = append(in.Layout, raw+"\n Page 3")
			}
			h, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), f)
			if valid && (err != nil || len(h) != 1) || !valid && (err == nil || h != nil) {
				t.Fatalf("unexpected local page decision: %v", err)
			}
		})
	}
}

func TestCISBenchmark_LocalUnique(t *testing.T) {
	in, f := cisLocalFixture()
	f.baseline = 0.5
	f.mapping.splitTolerance = 1
	in.Layout[1] = strings.Replace(in.Layout[1], cisSingleControl, cisSplitControl, 1)
	for _, i := range []int{18, 19} {
		w := &in.BBox[1].Blocks[i].Lines[0].Words[0]
		w.YMin = "294"
		w.YMax = "304"
	}
	if h, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), f); err == nil || h != nil {
		t.Fatal("accepted competing single-line and split partitions")
	}
	f.mapping.splitTolerance = 0.9
	if h, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), f); err != nil || len(h) != 1 {
		t.Fatalf("rejected unambiguous ordinary alignment: %v", err)
	}
}
