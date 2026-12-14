package parse

import (
	"slices"
	"strings"
	"testing"
)

const cisSingleControl = "    v8      blue               X           X"
const cisControlText = "    v8      blue"
const cisControlMarks = "                               X           X"
const cisSplitControl = cisControlText + "\n" + cisControlMarks

func cisSplitInput(delta int) PDFInputs {
	in := cisFixtureFields()
	p := &in.BBox[1]
	p.Blocks[17].Lines[1] = cisFixtureBlock(150, 292+delta, 10, "blue").Lines[0]
	p.Blocks[17].Lines[2] = cisFixtureBlock(150, 304+delta, 10, "dial").Lines[0]
	in.Layout[1] = strings.Replace(in.Layout[1], cisSingleControl, cisSplitControl, 1)
	return in
}

func TestCISBenchmark_SplitControls(t *testing.T) {
	for _, tc := range []struct {
		name      string
		delta     int
		tolerance float64
		valid     bool
	}{
		{"coincident", 0, 2, true}, {"inside", 1, 1, true}, {"boundary", 2, 1, true}, {"outside", 2, 0.99, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := cisSplitInput(tc.delta)
			f := cisFixtureText()
			f.baseline = tc.tolerance
			got, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), f)
			if !tc.valid {
				if err == nil || got != nil {
					t.Fatal("accepted out-of-tolerance baseline")
				}
				return
			}
			want := strings.Replace(cisFixtureBodyText, cisSingleControl[2:], cisControlText[2:]+"\n"+cisControlMarks[2:], 1)
			if err != nil || len(got) != 1 || got[0].Body != want || !slices.Contains(got[0].starts, "X") {
				t.Fatalf("split lost evidence or spacing: %v", err)
			}
		})
	}
}

func TestCISBenchmark_SplitGuards(t *testing.T) {
	for _, name := range []string{"reverse", "blank", "stray", "wrong control", "shift IG3 into IG2", "shift box", "duplicate", "wrong glyph both modes", "wrong unsplit glyph", "shift unsplit mark", "wrong version slot", "no header", "partial header", "no label", "outside controls", "cross row", "cross page", "different word center"} {
		t.Run(name, func(t *testing.T) {
			in := cisSplitInput(1)
			p := &in.BBox[1]
			raw := cisSplitControl
			switch name {
			case "reverse":
				raw = cisControlMarks + "\n" + cisControlText
			case "blank":
				raw = cisControlText + "\n\n" + cisControlMarks
			case "stray":
				raw += "!"
			case "wrong control":
				raw = strings.Replace(raw, "blue", "bleu", 1)
			case "shift IG3 into IG2":
				raw = cisControlText + "\n" + strings.Repeat(" ", 31) + "X     X"
			case "shift box":
				p.Blocks[19] = cisFixtureBlock(365, 292, 10, "X")
			case "duplicate":
				raw += " X"
				p.Blocks = append(p.Blocks, cisFixtureBlock(430, 292, 10, "X"))
			case "wrong glyph both modes", "wrong unsplit glyph":
				if name == "wrong unsplit glyph" {
					raw = cisSingleControl
				}
				raw = strings.Replace(raw, "X", "Y", 1)
				p.Blocks[18] = cisFixtureBlock(315, 292, 10, "Y")
			case "shift unsplit mark":
				raw = strings.Replace(cisSingleControl, "X           X", "X     X", 1)
			case "wrong version slot":
				raw = strings.Replace(raw, "    v8      blue", "          v8blue", 1)
			case "no header":
				p.Blocks = slices.Delete(p.Blocks, 11, 16)
				header, _, _ := strings.Cut(cisFixtureTableLayout, "\n\n")
				in.Layout[1] = strings.Replace(in.Layout[1], header, "", 1)
			case "partial header":
				p.Blocks[14] = cisFixtureBlock(365, 256, 10, "IG 4")
				in.Layout[1] = strings.Replace(in.Layout[1], "IG 2", "IG 4", 1)
			case "no label":
				p.Blocks = slices.Delete(p.Blocks, 10, 11)
				in.Layout[1] = strings.Replace(in.Layout[1], "  CIS Controls:\n", "", 1)
			case "outside controls":
				q := &in.BBox[0]
				q.Blocks = append(q.Blocks, cisFixtureBlock(45, 191, 10, "v8"), cisFixtureBlock(150, 192, 10, "blue"), cisFixtureBlock(315, 191, 10, "X"), cisFixtureBlock(415, 191, 10, "X"))
				in.Layout[0] = strings.Replace(in.Layout[0], "  Unwind.", cisSplitControl+"\n  Unwind.", 1)
			case "cross row":
				p.Blocks[17].Lines[1] = cisFixtureBlock(125, 293, 10, "blue").Lines[0]
			case "cross page":
				p.Blocks = slices.Delete(p.Blocks, 18, 20)
				raw = cisControlText
				in.BBox = append(in.BBox, cisFixturePage(4, cisFixtureBlock(315, 20, 10, "X"), cisFixtureBlock(415, 20, 10, "X")))
				in.Layout = append(in.Layout, cisControlMarks+"\n Page 3")
			case "different word center":
				p.Blocks[17].Lines[1] = cisFixtureBlock(150, 293, 10, "bl ue").Lines[0]
				w := &p.Blocks[17].Lines[1].Words[1]
				w.YMin = "298"
				w.YMax = "308"
			}
			in.Layout[1] = strings.Replace(in.Layout[1], cisSplitControl, raw, 1)
			cisWantFieldFailure(t, in)
		})
	}
}

func TestCISBenchmark_SplitContinuation(t *testing.T) {
	for _, name := range []string{"repeated", "headerless", "missing evidence"} {
		t.Run(name, func(t *testing.T) {
			in := cisFixtureFields()
			f := cisFixtureText()
			blocks := cisFixtureTable(20)
			raw := strings.Replace(cisFixtureTableLayout, cisSingleControl, cisSplitControl, 1)
			if name != "repeated" {
				blocks = blocks[5:]
				_, raw, _ = strings.Cut(raw, "\n\n")
				f.mapping.continuation = cisBand{50, 55}
				if name == "headerless" {
					f.mapping.bottom = cisBand{310, 315}
				}
			}
			in.BBox = append(in.BBox, cisFixturePage(4, blocks...))
			in.Layout = append(in.Layout, raw+"\n Page 3")
			h, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), f)
			if name == "missing evidence" {
				if err == nil || h != nil {
					t.Fatal("missing continuation admitted")
				}
				return
			}
			if err != nil || len(h) != 1 || strings.Count(h[0].Body, "Controls\n") != 1 || !strings.HasSuffix(h[0].Body, cisControlText[2:]+"\n"+cisControlMarks[2:]+"\n          dial") {
				t.Fatalf("invalid continuation: %v", err)
			}
		})
	}
}

func TestCISBenchmark_SplitMeasurements(t *testing.T) {
	if cisGCPFoundation501().text.mapping.mark != '\u25cf' {
		t.Fatal("wrong edition mark")
	}
	for _, change := range []string{"absent mark", "blank mark", "short slots", "overlap", "fractional slot"} {
		t.Run(change, func(t *testing.T) {
			in, p := cisFixtureDocument()
			m := &p.text.mapping
			switch change {
			case "absent mark":
				m.mark = 0
			case "blank mark":
				m.mark = ' '
			case "short slots":
				m.layoutColumns.count = 4
			case "overlap":
				m.layoutColumns.slots[3].min = m.layoutColumns.slots[2].max
			case "fractional slot":
				m.layoutColumns.slots[2].min += 0.5
			}
			in.Layout[0] = "\t"
			if _, err := cisBenchmarkPages(in, cisFixtureDigest, p); err == nil || err.Error() != "invalid benchmark mapping geometry" {
				t.Fatalf("unchecked measurement: %v", err)
			}
		})
	}
}

func TestCISBenchmark_SplitSlots(t *testing.T) {
	for _, split := range []bool{false, true} {
		for mask := 1; mask < 8; mask++ {
			for _, wrong := range []bool{false, true} {
				in, p := cisFixtureDocument()
				f := &p.text
				f.mapping.mark = '\u25cf'
				blocks := in.BBox[9].Blocks
				blocks = slices.Delete(blocks, 18, 20)
				row := cisControlText
				if split {
					row += "\n"
				}
				offset := 0
				if !split {
					offset = len(row)
				}
				for k, x := range []int{315, 365, 415} {
					if mask&(1<<k) != 0 {
						blocks = append(blocks, cisFixtureBlock(x, 292, 10, string(f.mapping.mark)))
						slot := 31 + 6*k
						row += strings.Repeat(" ", slot-offset) + string(f.mapping.mark)
						offset = slot + 1
					}
				}
				if wrong {
					row = strings.Replace(row, string(f.mapping.mark), "Y", 1)
				}
				in.BBox[9].Blocks = blocks
				in.Layout[9] = strings.Replace(in.Layout[9], cisSingleControl, row, 1)
				got, err := cisBenchmarkPages(in, cisFixtureDigest, p)
				if wrong {
					if err == nil || got != nil {
						t.Errorf("accepted wrong mark mask=%d split=%t", mask, split)
					}
					continue
				}
				want := strings.Replace(cisFixtureBodyText, cisSingleControl[2:], strings.Replace(row[2:], "\n  ", "\n", 1), 1)
				if err != nil || len(got) != 1 || got[0].Body != want {
					t.Errorf("mask=%d split=%t: %v", mask, split, err)
				}
			}
		}
	}
}

func TestCISBenchmark_SplitNoVersion(t *testing.T) {
	in := cisSplitInput(0)
	in.BBox[1].Blocks = slices.Delete(in.BBox[1].Blocks, 16, 17)
	in.Layout[1] = strings.Replace(in.Layout[1], "    v8      blue", "            blue", 1)
	blocks := in.BBox[1].Blocks
	blocks = append(blocks, cisFixtureBlock(45, 290, 10, "v8"))
	in.BBox[1].Blocks = blocks
	in.Layout[1] = strings.Replace(in.Layout[1], "            blue", "    v8\n            blue", 1)
	f := cisFixtureText()
	f.baseline = 0.99
	h, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), f)
	if err != nil || len(h) != 1 || !strings.Contains(h[0].Body, "  v8\n          blue\n"+cisControlMarks[2:]) {
		t.Fatalf("unmarked version baseline: %v", err)
	}
}

func TestCISBenchmark_SplitRowOwner(t *testing.T) {
	shared := &cisLayout{raw: "            Word", second: &cisLayout{raw: "                               X"}}
	for _, leading := range []bool{false, true} {
		var cols [5][]cisLine
		if !leading {
			cols[1] = append(cols[1], cisLine{pciBox: pciBox{xmin: 125, ymin: 100, ymax: 110}, text: "First"})
		}
		cols[1] = append(cols[1], cisLine{pciBox: pciBox{xmin: 125, ymin: 120, ymax: 130}, text: "Word", layout: shared})
		cols[2] = []cisLine{{pciBox: pciBox{xmin: 315, ymin: 100, ymax: 110}, text: "X", layout: shared}}
		rules := cisRowRules{rowStartLeft: cisBand{124, 126}, wrapLeft: cisBand{149, 151}, tolerance: 2}
		if _, err := cisPartitionRows(cols, rules); err == nil {
			t.Error("split spans distinct row fragments")
		}
		cols[2][0].layout = nil
		if _, err := cisPartitionRows(cols, rules); err != nil {
			t.Fatalf("independent cells rejected: %v", err)
		}
	}
}

func TestCISBenchmark_SplitBaselineProof(t *testing.T) {
	f := cisFixtureText()
	for _, offset := range []int{0, 1, 2, 3, 4, 5} {
		for _, interleaved := range []bool{false, true} {
			x, y := 100, 100+offset
			if interleaved {
				x, y = y, x
			}
			pg := cisFixturePage(2, cisFixtureBlock(150, x, 10, "blue"), cisFixtureBlock(315, y, 10, "X"), cisFixtureBlock(415, y, 10, "X"))
			lines, err := cisPageLines(pg, 2, cisFixtureGeometry())
			if err != nil {
				t.Fatal(err)
			}
			raw := []cisLayout{{raw: "            blue"}, {raw: cisControlMarks}}
			one, strict := f.alignLines(lines, slices.Clone(raw))
			chosen, e := f.alignPage(lines, slices.Clone(raw), true)
			if offset <= 4 {
				if strict == nil || e != nil || len(chosen) != 1 || chosen[0].layout.second == nil {
					t.Fatalf("expected one shared baseline %d: %v %v", offset, strict, e)
				}
			} else if interleaved {
				if strict == nil || e == nil {
					t.Fatal("matched reversed independent baselines")
				}
			} else if strict != nil || e != nil || len(one) != 2 || len(chosen) != 2 || chosen[0].layout.second != nil {
				t.Fatalf("independent baselines collapsed: %v %v", strict, e)
			}
		}
	}
}
