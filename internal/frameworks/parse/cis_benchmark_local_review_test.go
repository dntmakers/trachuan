package parse

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func TestCISBenchmark_AnchorsAfterOwnership(t *testing.T) {
	in, f := cisLocalFixture()
	p := &in.BBox[1]
	raw := &in.Layout[1]
	var falseHeader pdftext.Block
	for _, b := range cisFixtureTable(102)[:5] {
		falseHeader.Lines = append(falseHeader.Lines, b.Lines...)
	}
	p.Blocks = slices.Insert(p.Blocks, 4, cisFixtureBlock(30, 92, 8, "CIS Controls:"), falseHeader)
	for j, y := range []int{125, 137, 149} {
		b := &p.Blocks[6+j]
		for _, w := range b.Lines {
			for k := range w.Words {
				w.Words[k].YMin = strconv.Itoa(y)
				w.Words[k].YMax = strconv.Itoa(y + 10)
			}
		}
	}
	fake, _, _ := strings.Cut(cisFixtureTableLayout, "\n\n")
	fake = strings.Replace(fake, "IG 1  IG 2  IG 3", "IG 1      IG 2      IG 3", 1)
	*raw = strings.Replace(*raw, "  Default Value:", "  CIS Controls:\n"+fake+"\n  Default Value:", 1)
	*raw = strings.Replace(*raw, cisSingleControl, cisSplitControl, 1)
	got, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), f)
	if err != nil || len(got) != 1 || !strings.Contains(got[0].Body, cisControlText[2:]+"\n"+cisControlMarks[2:]) {
		t.Fatalf("earlier literal stole anchors: %v", err)
	}
}

func TestCISBenchmark_OnlyOrdinaryCandidate(t *testing.T) {
	in, f := cisLocalFixture()
	f.baseline = 0.5
	f.mapping.splitTolerance = 1
	f.proseHeight.max = 12
	p := &in.BBox[1]
	p.Blocks = p.Blocks[:16:16]
	b := cisFixtureBlock(125, 292, 10, "Blue dial")
	w := &b.Lines[0].Words[1]
	w.YMin = "293"
	w.YMax = "303"
	p.Blocks = append(p.Blocks, cisFixtureBlock(45, 292, 10, "v8"), b, cisFixtureBlock(315, 294, 10, "X"), cisFixtureBlock(420, 650, 10, "Page 2"))
	for j := range p.Blocks[18].Lines[0].Words {
		word := &p.Blocks[18].Lines[0].Words[j]
		word.YMin = "293.75"
		word.YMax = "304.75"
	}
	p.Blocks[16].Lines[0].Words[0].YMin = "292.5"
	p.Blocks[16].Lines[0].Words[0].YMax = "302.5"
	before, _, _ := strings.Cut(in.Layout[1], "            Round")
	in.Layout[1] = before + "    v8      Blue dial\n                               X\n  Page 2"
	g := cisFixtureGeometry()
	g.baselineTolerance = 3
	got, err := cisReadFields(in, 2, g, cisFixtureMain(), f)
	if err != nil || len(got) != 1 || !strings.HasSuffix(got[0].Body, "  v8      Blue dial\n                             X") {
		t.Fatalf("rejected sole ordinary candidate: %v", err)
	}
}

func TestCISBenchmark_LeadingLayoutCell(t *testing.T) {
	for _, summary := range []bool{true, false} {
		for _, separator := range []string{"leading", "title", "both", "neither"} {
			var cols [5][]cisLine
			add := func(k int, y float64, text string, blank bool) {
				layout := &cisLayout{raw: text, order: int(y)*10 + k}
				if blank {
					layout.blanks = 1
				}
				cols[k] = append(cols[k], cisLine{pciBox: pciBox{xmin: 90, xmax: 120, ymin: y, ymax: y + 10}, page: 2, text: text, layout: layout})
			}
			add(0, 100, "1", false)
			add(1, 100, "Branch", false)
			add(0, 128, "2", separator == "leading" || separator == "both")
			add(1, 130, "Next", separator == "title" || separator == "both")
			got, err := cisRowSpans(cols, cisRowRules{gaps: cisLocalSummary().gaps, checklist: summary, tolerance: 2, containment: 2}, nil)
			if (err == nil) != (separator == "leading") || err == nil && len(got) != 2 {
				t.Errorf("summary %t, separator %s: %v", summary, separator, err)
			}
		}
	}
}
