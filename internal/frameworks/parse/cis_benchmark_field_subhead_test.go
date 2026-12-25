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

const cisSubheadError = "invalid benchmark field subhead"

func cisTestWordHash(boxes ...pciBox) string {
	var b []byte
	for _, box := range boxes {
		for _, v := range []float64{box.xmin, box.ymin, box.xmax, box.ymax} {
			b = binary.BigEndian.AppendUint64(b, math.Float64bits(v))
		}
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func cisSubheadFixture(later bool) (PDFInputs, cisProfile) {
	in, p := cisFixtureDocument()
	page := &in.BBox[9]
	shift := func(from int) {
		for i := from; i < len(page.Blocks)-1; i++ {
			for j := range page.Blocks[i].Lines {
				for k := range page.Blocks[i].Lines[j].Words {
					w := &page.Blocks[i].Lines[j].Words[k]
					top, _ := strconv.Atoi(w.YMin)
					bottom, _ := strconv.Atoi(w.YMax)
					w.YMin, w.YMax = strconv.Itoa(top+24), strconv.Itoa(bottom+24)
				}
			}
		}
	}
	at, y := 3, 80
	entry := cisFieldSubhead{field: 5, page: 10, layout: 5, block: 3, before: 1, box: pciBox{30, 80, 70, 94}, words: 2,
		wordSHA:  cisTestWordHash(pciBox{30, 80, 50, 94}, pciBox{54, 80, 70, 94}),
		previous: cisSubheadNeighbor{layout: 3, block: 2, box: pciBox{30, 60, 78, 70}, kind: cisLabel},
		next:     cisSubheadNeighbor{layout: 6, block: 4, box: pciBox{30, 104, 90, 114}}}
	old, text := "  Turn clockwise.\n", "\n  Paper dial\n  Turn clockwise.\n"
	if later {
		at, y = 4, 104
		old, text = "  Turn clockwise.\n", "  Turn clockwise.\n\n  Paper dial\n  More words.\n"
		entry.layout, entry.block, entry.next.layout, entry.next.block = 6, 4, 7, 5
		entry.box = pciBox{30, 104, 70, 118}
		entry.wordSHA = cisTestWordHash(pciBox{30, 104, 50, 118}, pciBox{54, 104, 70, 118})
		entry.previous = cisSubheadNeighbor{layout: 4, block: 3, box: pciBox{30, 80, 90, 90}}
		entry.next.box = pciBox{30, 128, 74, 138}
	}
	shift(at)
	insert := []pdftext.Block{cisFixtureBlock(30, y, 14, "Paper dial")}
	if later {
		shift(at)
		insert = append(insert, cisFixtureBlock(30, 128, 10, "More words."))
	}
	page.Blocks = slices.Insert(page.Blocks, at, insert...)
	in.Layout[9] = strings.Replace(in.Layout[9], old, text, 1)
	p.text.subheads = []cisFieldSubhead{entry}
	return in, p
}

func TestCISBenchmark_FieldSubhead(t *testing.T) {
	for _, later := range []bool{false, true} {
		in, p := cisSubheadFixture(later)
		want := "Remediation:\nPaper dial\n\nTurn clockwise.\n\nDefault Value:"
		if later {
			want = "Remediation:\nTurn clockwise.\n\nPaper dial\n\nMore words.\n\nDefault Value:"
		}
		nodes, err := cisBenchmarkPagesResolved(in, cisFixtureDigest, p)
		if err != nil || len(nodes) != 1 || !strings.Contains(nodes[0].Body, want) {
			t.Errorf("later=%t: pinned subhead rejected: %v", later, err)
		}
		p.text.subheads = nil
		if nodes, err := cisBenchmarkPagesResolved(in, cisFixtureDigest, p); err == nil || nodes != nil || err.Error() != "unexpected benchmark heading" {
			t.Errorf("later=%t: unpinned subhead: %v", later, err)
		}
		p.main.heights = cisBandSet{count: 2, slots: [10]cisBand{{14.5, 15}, {16, 18}}}
		if nodes, err := cisBenchmarkPagesResolved(in, cisFixtureDigest, p); err == nil || nodes != nil || err.Error() == cisSubheadError {
			t.Errorf("later=%t: unpinned height: %v", later, err)
		}
	}
}

func TestCISBenchmark_FieldSubheadBeforeList(t *testing.T) {
	in, p := cisSubheadFixture(false)
	item := cisFixtureBlock(30, 104, 10, "• Turn clockwise.")
	words := item.Lines[0].Words
	right, err := strconv.ParseFloat(words[len(words)-1].XMax, 64)
	if err != nil {
		t.Fatal(err)
	}
	in.BBox[9].Blocks[4] = item
	in.Layout[9] = strings.Replace(in.Layout[9], "Turn clockwise.", "• Turn clockwise.", 1)
	p.text.subheads[0].next.box.xmax = right
	nodes, err := cisBenchmarkPagesResolved(in, cisFixtureDigest, p)
	if err != nil || len(nodes) != 1 || !strings.Contains(nodes[0].Body, "Remediation:\nPaper dial\n\n• Turn clockwise.\n\nDefault Value:") {
		t.Fatalf("subhead joined to a list: %v", err)
	}
}

func TestCISBenchmark_FieldSubheadAfterRepeatedHeader(t *testing.T) {
	line := func(page, block int, text string) cisLine {
		return cisLine{page: page, block: block, text: text, layout: &cisLayout{raw: "  " + text}}
	}
	header, subhead := line(10, 0, "Blue Green"), line(10, 1, "Paper dial")
	header.kind, header.role, header.exclusion = cisTableRow, cisRepeatedHeader, "repeated table header"
	subhead.style.fieldSubhead = 1
	got, err := cisFixtureText().text([]cisLine{line(9, 7, "Turn once."), header, subhead, line(11, 0, "Turn twice.")}, cisFixtureMain())
	if err != nil || got != "Turn once.\n\nPaper dial\n\nTurn twice." {
		t.Fatalf("subhead joined across a page: %q, %v", got, err)
	}
}

func TestCISBenchmark_FieldSubheadHeight(t *testing.T) {
	_, p := cisSubheadFixture(false)
	words := []cisWord{{pciBox{30, 80, 50, 94}, "Paper"}, {pciBox{54, 80, 70, 94}, "dial"}}
	l := cisLine{page: 10, block: 3, pciBox: pciBox{30, 80, 70, 94}, fragments: []cisFragment{{3, 0, 1, 2}}, words: words, text: "Paper dial", layout: &cisLayout{physical: 5, blanks: 1, raw: "  Paper dial"}}
	for _, tc := range []struct {
		name        string
		prose, code cisBand
		ok          bool
	}{
		{"above both", cisBand{9, 12}, cisBand{7, 8}, true},
		{"at code height", cisBand{9, 12}, cisBand{13, 14}, false},
		{"below code height", cisBand{9, 12}, cisBand{15, 16}, false},
		{"at prose height", cisBand{13, 14}, cisBand{7, 8}, false},
		{"below prose height", cisBand{15, 16}, cisBand{7, 8}, false},
	} {
		f := p.text
		f.proseHeight, f.codeHeight = tc.prose, tc.code
		style, ok, err := f.subheadStyle(l, p.main)
		if ok != tc.ok || (err == nil) != tc.ok || tc.ok && (style.kind != cisProse || style.fieldSubhead != 1) || err != nil && err.Error() != cisSubheadError {
			t.Errorf("%s: %+v, %t, %v", tc.name, style, ok, err)
		}
	}
}

func TestCISBenchmark_FieldSubheadPin(t *testing.T) {
	type change func(*cisFieldSubhead)
	for name, mutate := range map[string]change{
		"owner":           func(e *cisFieldSubhead) { e.owner++ },
		"field":           func(e *cisFieldSubhead) { e.field = 4 },
		"block":           func(e *cisFieldSubhead) { e.block++ },
		"before":          func(e *cisFieldSubhead) { e.before++ },
		"after":           func(e *cisFieldSubhead) { e.after++ },
		"left":            func(e *cisFieldSubhead) { e.box.xmin++ },
		"top":             func(e *cisFieldSubhead) { e.box.ymin++ },
		"right":           func(e *cisFieldSubhead) { e.box.xmax = math.Nextafter(e.box.xmax, 0) },
		"bottom":          func(e *cisFieldSubhead) { e.box.ymax++ },
		"words":           func(e *cisFieldSubhead) { e.words++ },
		"word hash":       func(e *cisFieldSubhead) { e.wordSHA = cisTestWordHash(pciBox{30, 80, 50, 94}) },
		"malformed hash":  func(e *cisFieldSubhead) { e.wordSHA = strings.ToUpper(e.wordSHA) },
		"previous layout": func(e *cisFieldSubhead) { e.previous.layout++ },
		"previous block":  func(e *cisFieldSubhead) { e.previous.block++ },
		"previous index":  func(e *cisFieldSubhead) { e.previous.index++ },
		"previous box":    func(e *cisFieldSubhead) { e.previous.box.xmax++ },
		"previous kind":   func(e *cisFieldSubhead) { e.previous.kind = cisLiteral },
		"next layout":     func(e *cisFieldSubhead) { e.next.layout++ },
		"next block":      func(e *cisFieldSubhead) { e.next.block++ },
		"next index":      func(e *cisFieldSubhead) { e.next.index++ },
		"next box":        func(e *cisFieldSubhead) { e.next.box.xmax++ },
		"next kind":       func(e *cisFieldSubhead) { e.next.kind = cisLabel },
	} {
		t.Run(name, func(t *testing.T) {
			in, p := cisSubheadFixture(false)
			mutate(&p.text.subheads[0])
			if nodes, err := cisBenchmarkPagesResolved(in, cisFixtureDigest, p); err == nil || nodes != nil || err.Error() != cisSubheadError {
				t.Fatalf("accepted changed evidence: %v", err)
			}
		})
	}
	for name, mutate := range map[string]change{"page": func(e *cisFieldSubhead) { e.page-- }, "layout": func(e *cisFieldSubhead) { e.layout = 40 }} {
		t.Run(name, func(t *testing.T) {
			in, p := cisSubheadFixture(false)
			mutate(&p.text.subheads[0])
			if nodes, err := cisBenchmarkPagesResolved(in, cisFixtureDigest, p); err == nil || nodes != nil {
				t.Fatalf("accepted a moved pin: %v", err)
			}
		})
	}
	for name, mutate := range map[string]func(*cisProfile){
		"repeated entry": func(p *cisProfile) { p.text.subheads = append(p.text.subheads, p.text.subheads[0]) },
		"entry order": func(p *cisProfile) {
			e := p.text.subheads[0]
			e.layout--
			p.text.subheads = append(p.text.subheads, e)
		},
		"one word":        func(p *cisProfile) { p.text.subheads[0].words = 1 },
		"controls field":  func(p *cisProfile) { p.text.subheads[0].field = 9 },
		"nonfinite box":   func(p *cisProfile) { p.text.subheads[0].box.xmax = math.NaN() },
		"section subhead": func(p *cisProfile) { p.text.storage, p.summary.storage = true, true },
	} {
		t.Run(name, func(t *testing.T) {
			in, p := cisSubheadFixture(false)
			in.Layout[0] = "InventedPrivateSentinel"
			mutate(&p)
			if nodes, err := cisBenchmarkPagesResolved(in, cisFixtureDigest, p); err == nil || nodes != nil || err.Error() != cisSubheadError {
				t.Fatalf("malformed pin reached the pages: %v", err)
			}
		})
	}
}

func TestCISBenchmark_FieldSubheadSource(t *testing.T) {
	word := func(in *PDFInputs, i int) *pdftext.Word { return &in.BBox[9].Blocks[3].Lines[0].Words[i] }
	rename := func(first, second string) func(*PDFInputs, *cisProfile) {
		return func(in *PDFInputs, _ *cisProfile) {
			word(in, 0).Text, word(in, 1).Text = first, second
			in.Layout[9] = strings.Replace(in.Layout[9], "Paper dial", first+" "+second, 1)
		}
	}
	for _, tc := range []struct {
		name, fails string
		change      func(*PDFInputs, *cisProfile)
	}{
		{"word box", cisSubheadError, func(in *PDFInputs, _ *cisProfile) { word(in, 0).XMax = "50.5" }},
		{"numeric start", cisSubheadError, rename("4", "dial")},
		{"manual assessment", cisSubheadError, rename("Paper", "(Manual)")},
		{"automated assessment", cisSubheadError, rename("Paper", "(Automated)")},
		{"split Layout token", cisSubheadError, func(in *PDFInputs, _ *cisProfile) {
			in.Layout[9] = strings.Replace(in.Layout[9], "Paper dial", "Pa per dial", 1)
		}},
		{"final colon", cisSubheadError, rename("Paper", "dial:")},
		{"list marker", cisSubheadError, rename("•", "dial")},
		{"checklist title", cisSubheadError, func(in *PDFInputs, p *cisProfile) {
			i := p.regions.summary - 1
			page := &in.BBox[i]
			for j := range page.Blocks {
				if page.Blocks[j].Lines[0].Words[0].Text == "Clock" {
					page.Blocks[j] = cisFixtureBlock(95, 100, 10, "Paper dial (Manual)")
				}
			}
			in.Layout[i] = strings.Replace(in.Layout[i], "Clock (Manual)", "Paper dial (Manual)", 1)
		}},
		{"second block line", cisSubheadError, func(in *PDFInputs, _ *cisProfile) {
			blocks := in.BBox[9].Blocks
			blocks[3].Lines = append(blocks[3].Lines, blocks[4].Lines...)
			in.BBox[9].Blocks = slices.Delete(blocks, 4, 5)
		}},
		{"ordinary height", cisSubheadError, func(in *PDFInputs, p *cisProfile) {
			word(in, 0).YMax, word(in, 1).YMax = "90", "90"
			e := &p.text.subheads[0]
			e.box.ymax = 90
			e.wordSHA = cisTestWordHash(pciBox{30, 80, 50, 90}, pciBox{54, 80, 70, 90})
		}},
		{"left edge", cisSubheadError, func(in *PDFInputs, p *cisProfile) {
			word(in, 0).XMin = "34"
			e := &p.text.subheads[0]
			e.box.xmin = 34
			e.wordSHA = cisTestWordHash(pciBox{34, 80, 50, 94}, pciBox{54, 80, 70, 94})
		}},
		{"missing line", cisSubheadError, func(in *PDFInputs, _ *cisProfile) {
			in.BBox[9].Blocks = slices.Delete(in.BBox[9].Blocks, 3, 4)
			in.Layout[9] = strings.Replace(in.Layout[9], "  Paper dial\n", "\n", 1)
		}},
		{"second unpinned line", "unexpected benchmark heading", func(in *PDFInputs, _ *cisProfile) {
			page := &in.BBox[9]
			page.Blocks = slices.Insert(page.Blocks, len(page.Blocks)-1, cisFixtureBlock(30, 600, 14, "Paper dial"))
			in.Layout[9] = strings.Replace(in.Layout[9], "\n       Page 9", "\n  Paper dial\n       Page 9", 1)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in, p := cisSubheadFixture(false)
			tc.change(&in, &p)
			nodes, err := cisBenchmarkPagesResolved(in, cisFixtureDigest, p)
			if err == nil || nodes != nil || tc.name != "second unpinned line" && err.Error() != tc.fails || strings.Contains(err.Error(), "dial") {
				t.Fatalf("accepted changed source: %v", err)
			}
		})
	}
}
