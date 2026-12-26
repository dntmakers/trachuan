package parse

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

const (
	cisLabelPinError       = "invalid benchmark label inventory"
	cisMisplacedLabelError = "misplaced benchmark field label"
)

func cisTestLabelHash(lines ...[5]uint32) string {
	var b []byte
	for _, line := range lines {
		for _, v := range line {
			b = binary.BigEndian.AppendUint32(b, v)
		}
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func cisLabelPage(in *PDFInputs, page, at, remove int, from, to string, blocks ...pdftext.Block) {
	in.BBox[page].Blocks = slices.Replace(in.BBox[page].Blocks, at, at+remove, blocks...)
	in.Layout[page] = strings.Replace(in.Layout[page], from, to, 1)
}

func cisLabelWidths() cisBandSet {
	return cisBandSet{count: 9, slots: [10]cisBand{{24, 24}, {28, 28}, {40, 40}, {44, 44}, {48, 48}, {52, 52}, {56, 56}, {88, 88}, {92, 92}}}
}

func cisLabelFixture() (PDFInputs, cisProfile) {
	in, p := cisFixtureDocument()
	cisLabelPage(&in, 8, 5, 1, "  time-piece.\n", "  Paper clock notes:\n", cisFixtureBlock(30, 170, 10, "An invented"), cisFixtureBlock(30, 190, 10, "Paper clock notes:"))
	in.BBox[9].Blocks[7].Lines[1] = cisFixtureBlock(50, 170, 10, "2. Green").Lines[0]
	p.gridSHA = cisDocumentGrid(9, 17, 14)
	p.main.labelWidths = cisLabelWidths()
	p.text.labelLines = cisLabelLines{before: 10, after: 10, sha: cisTestLabelHash([5]uint32{0, 1, 9, 8, 6})}
	return in, p
}

func cisWantLabelResult(t *testing.T, in PDFInputs, p cisProfile, fails string) {
	t.Helper()
	nodes, err := cisBenchmarkPagesResolved(in, cisFixtureDigest, p)
	if fails == "" && (err != nil || len(nodes) != 1) || fails != "" && (err == nil || nodes != nil || err.Error() != fails) {
		t.Errorf("want %q, got %d nodes, %v", fails, len(nodes), err)
	}
}

func cisTestLabelLines(t *testing.T, p cisProfile, want cisLabelLines) {
	t.Helper()
	if p.text.labelLines != want {
		t.Error("wrong label floors or label-line pin")
	}
}

func TestCISBenchmark_LabelInventory(t *testing.T) {
	t.Run("reviewed line", func(t *testing.T) {
		in, p := cisLabelFixture()
		cisWantLabelResult(t, in, p, "")
		p.text.labelLines.sha = ""
		cisWantLabelResult(t, in, p, cisLabelPinError)
		p.text.labelLines.sha = cisTestLabelHash([5]uint32{0, 1, 9, 8, 7})
		cisWantLabelResult(t, in, p, cisLabelPinError)
	})
	t.Run("pin without a line", func(t *testing.T) {
		in, p := cisFixtureDocument()
		cisWantLabelResult(t, in, p, "")
		for _, sha := range []string{cisTestLabelHash(), cisTestLabelHash([5]uint32{0, 1, 9, 8, 6})} {
			p.text.labelLines.sha = sha
			cisWantLabelResult(t, in, p, cisLabelPinError)
		}
	})
	for name, change := range map[string]func(*PDFInputs){
		"renamed":    func(in *PDFInputs) { cisChangeText(in, 8, len(in.BBox[8].Blocks)-6, "Impact:", "Outcome:") },
		"misspelled": func(in *PDFInputs) { cisChangeText(in, 8, len(in.BBox[8].Blocks)-6, "Impact:", "Imppact:") },
		"new": func(in *PDFInputs) {
			cisLabelPage(in, 9, 6, 0, "  References:\n", "  Warnings:\n  None.\n  References:\n", cisFixtureBlock(30, 140, 10, "Warnings:"), cisFixtureBlock(30, 160, 10, "None."))
			for i := range in.BBox[9].Blocks[8:] {
				cisShiftBlock(&in.BBox[9].Blocks[8+i], 40)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			in, p := cisFixtureDocument()
			p.main.labelWidths = cisLabelWidths()
			cisWantLabelResult(t, in, p, "")
			change(&in)
			cisWantLabelResult(t, in, p, cisLabelPinError)
			in, p = cisLabelFixture()
			cisWantLabelResult(t, in, p, "")
			change(&in)
			cisWantLabelResult(t, in, p, cisLabelPinError)
		})
	}
}

func cisShiftBlock(b *pdftext.Block, by int) {
	if b.Lines[0].Words[0].Text == "Page" {
		return
	}
	lines := slices.Clone(b.Lines)
	for i := range lines {
		lines[i].Words = slices.Clone(lines[i].Words)
		for j := range lines[i].Words {
			w := &lines[i].Words[j]
			w.YMin, w.YMax = cisShifted(w.YMin, by), cisShifted(w.YMax, by)
		}
	}
	b.Lines = lines
}

func cisShifted(value string, by int) string {
	n, err := strconv.Atoi(value)
	if err != nil {
		panic(err)
	}
	return strconv.Itoa(n + by)
}

func TestCISBenchmark_LabelInventoryMoves(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*PDFInputs, *cisProfile)
		moved  [][5]uint32
	}{
		{"removed", func(in *PDFInputs, _ *cisProfile) { cisChangeText(in, 8, 6, "Paper clock notes:", "Paper clock notes") }, nil},
		{"repeated", func(in *PDFInputs, p *cisProfile) {
			cisLabelPage(in, 8, 7, 1, "  Unwind.\n", "  Paper clock notes:\n", cisFixtureBlock(30, 210, 10, "Paper clock notes:"))
		}, [][5]uint32{{0, 1, 9, 8, 6}, {0, 1, 9, 10, 7}}},
		{"other field", func(in *PDFInputs, _ *cisProfile) {
			cisChangeText(in, 8, 6, "Paper clock notes:", "Paper clock notes")
			cisChangeText(in, 8, 9, "For reading.", "Read every day:")
		}, [][5]uint32{{0, 2, 9, 12, 9}}},
		{"other page", func(in *PDFInputs, _ *cisProfile) {
			cisChangeText(in, 8, 6, "Paper clock notes:", "Paper clock notes")
			cisChangeText(in, 9, 3, "Turn clockwise.", "Turn clockwise:")
		}, [][5]uint32{{0, 5, 10, 4, 3}}},
		{"other layout index", func(in *PDFInputs, p *cisProfile) {
			in.Layout[8] = strings.Replace(in.Layout[8], "  Paper clock notes:\n\n", "\n  Paper clock notes:\n", 1)
		}, [][5]uint32{{0, 1, 9, 9, 6}}},
		{"other block", func(in *PDFInputs, _ *cisProfile) {
			b := in.BBox[8].Blocks
			b[6], b[7] = b[7], b[6]
		}, [][5]uint32{{0, 1, 9, 8, 7}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in, p := cisLabelFixture()
			tc.change(&in, &p)
			cisWantLabelResult(t, in, p, cisLabelPinError)
			p.text.labelLines.sha = ""
			if tc.moved != nil {
				p.text.labelLines.sha = cisTestLabelHash(tc.moved...)
			}
			cisWantLabelResult(t, in, p, "")
		})
	}
	t.Run("other node", func(t *testing.T) {
		in, p := cisLabelFixture()
		headings, err := cisReadFields(PDFInputs{Layout: in.Layout[8:10], BBox: in.BBox[8:10]}, 9, p.geometry, p.main, p.text)
		if err != nil || !p.text.labelLines.inventory(headings, p.main) {
			t.Fatalf("rejected the reviewed line: %v", err)
		}
		if p.text.labelLines.inventory(slices.Insert(headings, 0, cisBodyHeading{}), p.main) {
			t.Error("accepted another node ordinal")
		}
		headings[0].Profile = false
		if p.text.labelLines.inventory(headings, p.main) || !(cisLabelLines{before: 10, after: 10}).inventory(headings, p.main) {
			t.Error("a section line is a label line")
		}
	})
}

func TestCISBenchmark_LabelLineShape(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*PDFInputs, *cisProfile)
	}{
		{"list item", func(in *PDFInputs, _ *cisProfile) {
			cisChangeText(in, 8, 6, "Paper clock notes:", "• Paper clock notes:")
		}},
		{"no colon", func(in *PDFInputs, _ *cisProfile) { cisChangeText(in, 8, 6, "Paper clock notes:", "Paper clock notes") }},
		{"first line of a larger block", func(in *PDFInputs, p *cisProfile) {
			b := cisFixtureBlock(30, 190, 10, "Paper clock notes:")
			b.Lines = append(b.Lines, cisFixtureBlock(30, 210, 10, "Unwind.").Lines...)
			cisLabelPage(in, 8, 6, 2, "", "", b)
			p.gridSHA = cisDocumentGrid(9, 17, 13)
		}},
		{"last line of a larger block", func(in *PDFInputs, p *cisProfile) {
			b := cisFixtureBlock(30, 170, 10, "An invented")
			b.Lines = append(b.Lines, cisFixtureBlock(30, 190, 10, "Paper clock notes:").Lines...)
			cisLabelPage(in, 8, 5, 2, "", "", b)
			p.gridSHA = cisDocumentGrid(9, 17, 13)
		}},
		{"joined with a larger block", func(in *PDFInputs, _ *cisProfile) {
			b := cisFixtureBlock(54, 190, 10, "clock notes:")
			b.Lines = append(b.Lines, cisFixtureBlock(30, 210, 10, "Unwind.").Lines...)
			cisLabelPage(in, 8, 6, 2, "", "", cisFixtureBlock(30, 190, 10, "Paper"), b)
		}},
		{"taller than a label", func(in *PDFInputs, _ *cisProfile) {
			in.BBox[8].Blocks[6] = cisFixtureBlock(30, 190, 12, "Paper clock notes:")
		}},
		{"literal", func(in *PDFInputs, p *cisProfile) {
			in.BBox[8].Blocks[6] = cisFixtureBlock(30, 190, 8, "Paper:")
			in.Layout[8] = strings.Replace(in.Layout[8], "Paper clock notes:", "Paper:", 1)
			p.gridSHA = cisTestGridHash([8]uint32{9, 8, 6, 0, 0, 0, 0, 2}, [8]uint32{9, 17, 14, 0, 0, 0, 2, 4}, [8]uint32{9, 17, 14, 0, 1, 0, 7, 11}, [8]uint32{9, 17, 14, 0, 2, 0, 12, 16}, [8]uint32{10, 0, 0, 0, 0, 0, 0, 2}, [8]uint32{10, 2, 1, 0, 0, 0, 2, 4})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in, p := cisLabelFixture()
			tc.change(&in, &p)
			p.text.labelLines = cisLabelLines{}
			cisWantLabelResult(t, in, p, "")
		})
	}
}

func TestCISBenchmark_LabelLineBands(t *testing.T) {
	in, p := cisLabelFixture()
	headings, err := cisReadFields(PDFInputs{Layout: in.Layout[8:10], BBox: in.BBox[8:10]}, 9, p.geometry, p.main, p.text)
	if err != nil {
		t.Fatal(err)
	}
	unpinned := cisLabelLines{before: 10, after: 10}
	for _, tc := range []struct {
		name         string
		left, height cisBand
		line         bool
	}{
		{"at the bands", cisBand{30, 30}, cisBand{10, 10}, true},
		{"left of the edge", cisBand{math.Nextafter(30, 31), 32}, cisBand{10, 10}, false},
		{"right of the edge", cisBand{28, math.Nextafter(30, 29)}, cisBand{10, 10}, false},
		{"below the height", cisBand{30, 30}, cisBand{math.Nextafter(10, 11), 12}, false},
		{"above the height", cisBand{30, 30}, cisBand{8, math.Nextafter(10, 9)}, false},
	} {
		m := p.main
		m.labelLeft, m.labelHeight = tc.left, tc.height
		if p.text.labelLines.inventory(headings, m) != tc.line || unpinned.inventory(headings, m) == tc.line {
			t.Errorf("%s: want a label line %t", tc.name, tc.line)
		}
	}
}

func TestCISBenchmark_LabelLineTable(t *testing.T) {
	in, p := cisFixtureDocument()
	p.main.labelWidths = cisLabelWidths()
	in.BBox[8].Blocks = slices.Insert(in.BBox[8].Blocks, 14, cisFixtureBlock(30, 570, 10, "Zone"), cisFixtureBlock(220, 570, 10, "Shade"), cisFixtureBlock(30, 600, 10, "East:"))
	in.Layout[8] = strings.Replace(in.Layout[8], "dial \\\n", "dial \\\n  Zone             Shade\n  East:\n", 1)
	p.text.tables = cisMeasuredSet[cisTableBand]{count: 1, slots: [10]cisTableBand{{closed: true, page: 9, vertical: cisBand{570, 610}, columns: cisBandSet{count: 2, slots: [10]cisBand{{30, 190}, {200, 300}}}, header: []string{"Zone", "Shade"}}}}
	cisWantLabelResult(t, in, p, "")
	p.text.tables = cisMeasuredSet[cisTableBand]{}
	cisWantLabelResult(t, in, p, cisLabelPinError)
}

func TestCISBenchmark_LabelFloors(t *testing.T) {
	edge := func(value float64, larger bool) string {
		to := math.Inf(-1)
		if larger {
			to = math.Inf(1)
		}
		return strconv.FormatFloat(math.Nextafter(value, to), 'g', -1, 64)
	}
	bottom := func(b *pdftext.Block, value string) {
		words := b.Lines[len(b.Lines)-1].Words
		for i := range words {
			words[i].YMax = value
		}
	}
	top := func(b *pdftext.Block, value string) {
		for i := range b.Lines[0].Words {
			b.Lines[0].Words[i].YMin = value
		}
	}
	for _, tc := range []struct {
		name            string
		set             func(*PDFInputs, bool)
		smaller, larger string
	}{
		{"label before", func(in *PDFInputs, far bool) { bottom(&in.BBox[8].Blocks[11], edge(300, !far)) }, cisLabelPinError, ""},
		{"label after", func(in *PDFInputs, far bool) { top(&in.BBox[8].Blocks[11], edge(290, far)) }, cisLabelPinError, ""},
		{"label line before", func(in *PDFInputs, far bool) { bottom(&in.BBox[8].Blocks[5], edge(180, !far)) }, "not a label line", ""},
		{"label line after", func(in *PDFInputs, far bool) { top(&in.BBox[8].Blocks[7], edge(210, far)) }, "not a label line", ""},
	} {
		for _, far := range []bool{false, true} {
			t.Run(tc.name+" larger "+strconv.FormatBool(far), func(t *testing.T) {
				in, p := cisLabelFixture()
				cisWantLabelResult(t, in, p, "")
				tc.set(&in, far)
				want := tc.smaller
				if far {
					want = tc.larger
				}
				if want == "not a label line" {
					cisWantLabelResult(t, in, p, cisLabelPinError)
					p.text.labelLines.sha = ""
					want = ""
				}
				cisWantLabelResult(t, in, p, want)
			})
		}
	}
	for name, change := range map[string]func(*cisLabelLines){
		"before": func(l *cisLabelLines) { l.before = math.Nextafter(10, 11) },
		"after":  func(l *cisLabelLines) { l.after = math.Nextafter(10, 11) },
	} {
		t.Run("floor above the labels "+name, func(t *testing.T) {
			in, p := cisLabelFixture()
			change(&p.text.labelLines)
			cisWantLabelResult(t, in, p, cisLabelPinError)
		})
	}
	t.Run("unset", func(t *testing.T) {
		in, p := cisLabelFixture()
		in.BBox[8].Blocks[6] = cisFixtureBlock(30, 187, 10, "Paper clock notes:")
		sha := p.text.labelLines.sha
		p.text.labelLines.sha = ""
		cisWantLabelResult(t, in, p, "")
		p.text.labelLines = cisLabelLines{}
		cisWantLabelResult(t, in, p, cisLabelPinError)
		p.text.labelLines.sha = sha
		cisWantLabelResult(t, in, p, "")
	})
}

func TestCISBenchmark_LabelFloorNeighbors(t *testing.T) {
	t.Run("bottom of a page", func(t *testing.T) {
		in, p := cisLabelFixture()
		cisLabelPage(&in, 8, 15, 0, "\\\n", "\\\n  Fallen leaf note:\n", cisFixtureBlock(30, 368, 10, "Fallen leaf note:"))
		cisWantLabelResult(t, in, p, cisLabelPinError)
		p.text.labelLines.sha = cisTestLabelHash([5]uint32{0, 1, 9, 8, 6}, [5]uint32{0, 4, 9, 18, 15})
		cisWantLabelResult(t, in, p, "")
	})
	t.Run("top of a page", func(t *testing.T) {
		in, p := cisLabelFixture()
		p.gridSHA = cisTestGridHash([8]uint32{9, 17, 14, 0, 0, 0, 2, 4}, [8]uint32{9, 17, 14, 0, 1, 0, 7, 11}, [8]uint32{9, 17, 14, 0, 2, 0, 12, 16})
		cisLabelPage(&in, 9, 0, 2, "  Audit:\n\n    end\n", "")
		cisWantLabelResult(t, in, p, "")
		cisLabelPage(&in, 9, 0, 0, "  Remediation:\n", "  Fallen leaf note:\n  Remediation:\n", cisFixtureBlock(30, 40, 10, "Fallen leaf note:"))
		cisWantLabelResult(t, in, p, cisLabelPinError)
		p.text.labelLines.sha = cisTestLabelHash([5]uint32{0, 1, 9, 8, 6}, [5]uint32{0, 4, 10, 0, 0})
		cisWantLabelResult(t, in, p, "")
	})
	t.Run("title", func(t *testing.T) {
		in, p := cisLabelFixture()
		in.BBox[8].Blocks[1] = cisFixtureBlock(30, 55, 14, "1 Round", "clock (Manual)")
		cisWantLabelResult(t, in, p, "")
	})
}

func TestCISBenchmark_LabelInventoryPin(t *testing.T) {
	valid := cisTestLabelHash([5]uint32{0, 1, 9, 8, 6})
	for name, change := range map[string]func(*cisLabelLines){
		"short": func(l *cisLabelLines) { l.sha = valid[1:] }, "long": func(l *cisLabelLines) { l.sha += "0" },
		"upper": func(l *cisLabelLines) { l.sha = strings.Repeat("A", 64) }, "other": func(l *cisLabelLines) { l.sha = strings.Repeat("g", 64) },
		"negative before": func(l *cisLabelLines) { l.before = math.Nextafter(0, -1) }, "negative after": func(l *cisLabelLines) { l.after = math.Nextafter(0, -1) },
		"infinite before": func(l *cisLabelLines) { l.before = math.Inf(1) }, "infinite after": func(l *cisLabelLines) { l.after = math.Inf(1) },
		"NaN before": func(l *cisLabelLines) { l.before = math.NaN() }, "NaN after": func(l *cisLabelLines) { l.after = math.NaN() },
	} {
		t.Run(name, func(t *testing.T) {
			in, p := cisLabelFixture()
			in.Layout[0] = "InventedPrivateSentinel"
			change(&p.text.labelLines)
			cisWantLabelResult(t, in, p, cisLabelPinError)
		})
	}
}

func TestCISBenchmark_MisplacedLabel(t *testing.T) {
	document := func(blocks []pdftext.Block, layout string) (PDFInputs, cisProfile) {
		in, p := cisFixtureDocument()
		cisLabelPage(&in, 8, 5, 1, "  An invented\n  time-piece.\n", layout, blocks...)
		p.gridSHA = cisDocumentGrid(9, 17, uint32(12+len(blocks)))
		return in, p
	}
	for _, tc := range []struct {
		name, layout, fails string
		blocks              []pdftext.Block
	}{
		{"later line of a block", "  An invented\n  Impact:\n", cisMisplacedLabelError, []pdftext.Block{cisFixtureBlock(30, 170, 10, "An invented", "Impact:")}},
		{"off the label edge", "  An invented\n     Impact:\n", cisMisplacedLabelError, []pdftext.Block{cisFixtureBlock(30, 170, 10, "An invented"), cisFixtureBlock(40, 189, 10, "Impact:")}},
		{"after a list item in another block", "  • An invented\n     Impact:\n", cisMisplacedLabelError, []pdftext.Block{cisFixtureBlock(30, 170, 10, "• An invented"), cisFixtureBlock(40, 189, 10, "Impact:")}},
		{"before a list item in the block", "  Impact:\n  • An invented\n", cisMisplacedLabelError, []pdftext.Block{cisFixtureBlock(40, 170, 10, "Impact:", "• An invented")}},
		{"part of another line", "  An invented\n  See Impact:\n", "", []pdftext.Block{cisFixtureBlock(30, 170, 10, "An invented", "See Impact:")}},
		{"list item", "  An invented\n  • Impact:\n", "", []pdftext.Block{cisFixtureBlock(30, 170, 10, "An invented", "• Impact:")}},
		{"list item text", "  • An invented\n    Impact:\n", "", []pdftext.Block{cisFixtureBlock(30, 170, 10, "• An invented", "Impact:")}},
		{"list item text beside its marker", "  • An invented\n    Impact:\n", "", []pdftext.Block{cisFixtureBlock(30, 170, 10, "•"), cisFixtureBlock(46, 170, 10, "An invented", "Impact:")}},
		{"below a separate marker", "  • An invented\n  Impact:\n", cisMisplacedLabelError, []pdftext.Block{cisFixtureBlock(30, 170, 10, "•", "Impact:"), cisFixtureBlock(46, 170, 10, "An invented")}},
		{"list item text in two blocks", "  • An invented\n    Impact:\n", "", []pdftext.Block{cisFixtureBlock(30, 170, 10, "• An", "Impact:"), cisFixtureBlock(60, 170, 10, "invented")}},
		{"half in list item text", "  • An invented\n    CIS Controls:\n", cisMisplacedLabelError, []pdftext.Block{cisFixtureBlock(30, 170, 10, "• An invented", "CIS"), cisFixtureBlock(50, 182, 10, "Controls:")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in, p := document(tc.blocks, tc.layout)
			cisWantLabelResult(t, in, p, tc.fails)
		})
	}
	t.Run("list block of the page before", func(t *testing.T) {
		in, p := cisFixtureDocument()
		in.BBox[9].Blocks[3].Lines = append(in.BBox[9].Blocks[3].Lines, cisFixtureBlock(30, 90, 10, "Impact:").Lines...)
		in.Layout[9] = strings.Replace(in.Layout[9], "  Turn clockwise.\n", "  Turn clockwise.\n  Impact:\n", 1)
		cisWantLabelResult(t, in, p, cisMisplacedLabelError)
	})
	t.Run("every known label", func(t *testing.T) {
		for _, field := range cisFields() {
			in, p := document([]pdftext.Block{cisFixtureBlock(30, 170, 10, "An invented", field.label)}, "  An invented\n  "+field.label+"\n")
			cisWantLabelResult(t, in, p, cisMisplacedLabelError)
		}
	})
	t.Run("literal", func(t *testing.T) {
		in, p := cisFixtureDocument()
		if in.BBox[9].Blocks[0].Lines[0].Words[0].Text != "Audit:" {
			t.Fatal("fixture has no literal label name")
		}
		cisWantLabelResult(t, in, p, "")
	})
	t.Run("table", func(t *testing.T) {
		in := cisFixtureFields()
		in.BBox[0].Blocks = slices.Insert(in.BBox[0].Blocks, 14, cisFixtureBlock(30, 570, 10, "Zone"), cisFixtureBlock(220, 570, 10, "Shade"), cisFixtureBlock(30, 600, 10, "Impact:"))
		in.Layout[0] = strings.Replace(in.Layout[0], "       Page 1", "  Zone             Shade\n  Impact:\n       Page 1", 1)
		f := cisFixtureText()
		f.tables = cisMeasuredSet[cisTableBand]{count: 1, slots: [10]cisTableBand{{closed: true, page: 2, vertical: cisBand{570, 610}, columns: cisBandSet{count: 2, slots: [10]cisBand{{30, 190}, {200, 300}}}, header: []string{"Zone", "Shade"}}}}
		if _, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), f); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("section", func(t *testing.T) {
		for page, fails := range map[string]string{"Blue notes.\nImpact:": cisMisplacedLabelError, "Impact:": "orphan benchmark label", "Blue notes.\nFallen leaf note:": ""} {
			in := PDFInputs{BBox: []pdftext.Page{cisFixturePage(2, cisFixtureBlock(30, 20, 20, "Recommendations"), cisFixtureBlock(30, 50, 14, "1 Branch"), cisFixtureBlock(30, 80, 10, strings.Split(page, "\n")...))}, Layout: []string{"Recommendations\n1 Branch\n" + page + "\nPage 1"}}
			f := cisFixtureText()
			f.margin = 0
			headings, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), f)
			if fails == "" && (err != nil || !f.labelLines.inventory(headings, cisFixtureMain())) || fails != "" && (err == nil || headings != nil || err.Error() != fails) {
				t.Errorf("want %q, got %v", fails, err)
			}
		}
	})
}
