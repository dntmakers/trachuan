package parse

import (
	"math"
	"strings"
	"testing"
)

func cisAWSControlFixture() (PDFInputs, cisText) {
	in, f := cisLocalFixture()
	p := &in.BBox[1]
	p.Blocks = p.Blocks[:16:16]
	p.Blocks = append(p.Blocks, cisFixtureBlock(125, 280, 10, "Round"), cisFixtureBlock(45, 286, 10, "v8"), cisFixtureBlock(125, 292, 10, "blue"), cisFixtureBlock(420, 650, 10, "Page 2"))
	first, _, _ := strings.Cut(in.Layout[1], "            Round")
	in.Layout[1] = first + "            Round\n" + cisControlText + "\n  Page 2"
	return in, f
}

func TestCISBenchmark_AWSControls(t *testing.T) {
	for _, name := range []string{"equal distance within one row", "other edition", "outside mapping", "shifted slot", "missing slot", "extra slot", "crossing boundary", "bad single word", "ambiguous split", "only separate lines", "ordinary word"} {
		t.Run(name, func(t *testing.T) {
			in, f := cisAWSControlFixture()
			if name != "other edition" {
				f.aws = true
				f.mapping.singleTolerance = 3
			}
			g := cisFixtureGeometry()
			p := &in.BBox[1]
			switch name {
			case "outside mapping":
				in.BBox[0].Blocks = append(in.BBox[0].Blocks, cisFixtureBlock(45, 193, 10, "v8"), cisFixtureBlock(125, 199, 10, "blue"))
				in.Layout[0] = strings.Replace(in.Layout[0], "  Unwind.", cisControlText+"\n  Unwind.", 1)
			case "shifted slot":
				in.Layout[1] = strings.Replace(in.Layout[1], cisControlText, "          v8blue", 1)
			case "missing slot":
				in.Layout[1] = strings.Replace(in.Layout[1], cisControlText, "            blue", 1)
			case "extra slot":
				p.Blocks = append(p.Blocks, cisFixtureBlock(315, 286, 10, "X"))
				in.Layout[1] = strings.Replace(in.Layout[1], cisControlText, cisControlText+strings.Repeat(" ", 15)+"X", 1)
			case "crossing boundary":
				f.mapping.gaps.slots[0] = cisBand{1, 1}
				f.mapping.gaps.slots[1] = cisBand{2, 3}
				in.Layout[1] = strings.Replace(in.Layout[1], cisControlText, "\n"+cisControlText, 1)
			case "bad single word":
				p.Blocks[18] = cisFixtureBlock(125, 292, 10, "bl ue")
				w := &p.Blocks[18].Lines[0].Words[1]
				w.YMin = "293"
				w.YMax = "303"
				g.baselineTolerance = 1
			case "ambiguous split", "only separate lines":
				f.mapping.centerTolerance = 8
				f.mapping.splitTolerance = 4
				if name == "only separate lines" {
					f.mapping.splitTolerance = math.Nextafter(4, 0)
				}
				p.Blocks = append(p.Blocks, cisFixtureBlock(315, 294, 10, "X"))
				in.Layout[1] = strings.Replace(in.Layout[1], cisControlText, cisControlText+"\n"+strings.Repeat(" ", 31)+"X", 1)
			case "ordinary word":
				in, f = cisLocalFixture()
				p = &in.BBox[1]
				g.baselineTolerance = 2
				f.baseline = 0.5
				p.Blocks[17].Lines[1] = cisFixtureBlock(125, 291, 10, "bl ue").Lines[0]
				w := &p.Blocks[17].Lines[1].Words[1]
				w.YMin = "293"
				w.YMax = "303"
			}
			got, err := cisReadFields(in, 2, g, cisFixtureMain(), f)
			if name == "equal distance within one row" {
				if err != nil || len(got) != 1 || strings.Count(got[0].Body, cisControlText[2:]) != 1 || !strings.HasSuffix(got[0].Body, "          Round\n"+cisControlText[2:]) {
					t.Fatalf("lost an unambiguous single line: %v", err)
				}
			} else if name == "only separate lines" {
				if err != nil || len(got) != 1 || !strings.HasSuffix(got[0].Body, cisControlText[2:]+"\n"+strings.Repeat(" ", 29)+"X") {
					t.Fatalf("lost the sole separate partition: %v", err)
				}
			} else if err == nil || got != nil {
				t.Fatal("accepted invalid Controls evidence")
			}
		})
	}
}

func TestCISBenchmark_AWSLimits(t *testing.T) {
	_, f := cisLocalFixture()
	f.aws = true
	for _, v := range []float64{0, -1, math.NaN(), math.Inf(1), f.mapping.adjacentMinimum, math.Nextafter(f.mapping.adjacentMinimum, math.Inf(1))} {
		f.mapping.singleTolerance = v
		if f.mapping.validLocal(f) {
			t.Fatal("invalid single-line limit")
		}
	}
	f.mapping.singleTolerance = math.Nextafter(f.mapping.adjacentMinimum, 0)
	if !f.mapping.validLocal(f) {
		t.Fatal("valid disjoint limit rejected")
	}
	f.aws = false
	if f.mapping.validLocal(f) {
		t.Fatal("single-line limit silently active outside AWS")
	}
}

func TestCISBenchmark_ExactDeviation(t *testing.T) {
	f := cisFixtureText()
	f.mapping.pageLocal = true
	f.aws = true
	f.mapping.singleTolerance = 1
	f.mapping.splitTolerance = 2
	f.baseline = 0.5
	for _, test := range []struct {
		name  string
		raw   []cisLayout
		limit float64
	}{
		{"ordinary", []cisLayout{{raw: cisSingleControl}}, f.baseline},
		{"single", []cisLayout{{raw: cisControlText}}, f.mapping.singleTolerance},
		{"split", []cisLayout{{raw: cisControlText}, {raw: cisControlMarks}}, f.mapping.splitTolerance},
	} {
		for _, d := range []float64{test.limit, math.Nextafter(test.limit, math.Inf(1))} {
			line := func(x, top, bottom float64, text string) cisLine {
				box := pciBox{xmin: x, xmax: x + 4, ymin: top, ymax: bottom}
				return cisLine{pciBox: box, text: text, words: []cisWord{{pciBox: box, Text: text}}}
			}
			cells := []cisLine{line(45, 0, 2*(2*test.limit-d), "v8"), line(125, 0, 4*test.limit, "blue")}
			if test.name != "single" {
				cells = append(cells, line(315, 0, 4*test.limit, "X"), line(415, 0, 4*test.limit, "X"))
			}
			span := cisBand{0, 4 * test.limit}
			if (f.projectCandidate(cells, span, test.raw) != nil) != (d == test.limit) {
				t.Errorf("%s lost the inclusive boundary at %g", test.name, d)
			}
			cells[0].ymax = 4 * test.limit
			if (f.projectCandidate(cells, span, test.raw) != nil) != (d == test.limit) {
				t.Errorf("%s lost the word boundary at %g", test.name, d)
			}
		}
	}
}
