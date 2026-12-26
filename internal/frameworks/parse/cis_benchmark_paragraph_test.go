package parse

import (
	"math"
	"slices"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

const cisParagraphError = "ambiguous benchmark paragraph"

func cisParagraphLine(page, index int, top float64, text string, blocks ...int) cisLine {
	l := cisLine{page: page, block: blocks[0], index: index, joined: len(blocks) > 1, pciBox: pciBox{30, top, 90, top + 10}, text: text, list: cisListItem(text), layout: &cisLayout{raw: "  " + text}}
	for _, block := range blocks {
		l.fragments = append(l.fragments, cisFragment{block: block, index: index, count: index + 1, words: 1})
	}
	return l
}

func cisParagraphFixture(blocks ...pdftext.Block) PDFInputs {
	in := cisFixtureFields()
	p := &in.BBox[0]
	at := slices.IndexFunc(p.Blocks, func(b pdftext.Block) bool { return b.Lines[0].Words[0].Text == "An" })
	p.Blocks = slices.Replace(p.Blocks, at, at+1, blocks...)
	return in
}

func TestCISBenchmark_JoinedListParagraph(t *testing.T) {
	marker, text := cisFixtureBlock(30, 170, 10, "•"), cisFixtureBlock(46, 170, 10, "An invented", "time-piece.")
	joined := cisFixtureBlock(30, 170, 10, "• An invented", "time-piece.")
	for name, blocks := range map[string][]pdftext.Block{"marker in its own block": {marker, text}, "marker in the text block": {joined}} {
		t.Run(name, func(t *testing.T) {
			in := cisParagraphFixture(blocks...)
			in.Layout[0] = strings.Replace(in.Layout[0], "  An invented\n  time-piece.", "  • An invented\n    time-piece.", 1)
			got, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), cisFixtureText())
			if err != nil || len(got) != 1 || !strings.Contains(got[0].Body, "Description:\n• An invented time-piece.\n\nUnwind.\n\nRationale:") {
				t.Fatalf("list item split: %v", err)
			}
		})
	}
	item := cisParagraphLine(9, 0, 100, "• Turn once", 3, 4)
	for _, tc := range []struct {
		name string
		next cisLine
		want string
	}{
		{"at the limit", cisParagraphLine(9, 1, 116, "then stop.", 4), " "},
		{"above the limit", cisParagraphLine(9, 1, math.Nextafter(116, 117), "then stop.", 4), "\n\n"},
		{"joined continuation", cisParagraphLine(9, 1, 112, "then stop.", 4, 5), " "},
		{"following list item", cisParagraphLine(9, 0, 112, "• Turn twice", 5, 6), "\n"},
		{"item in the text block", cisParagraphLine(9, 1, 112, "• Turn twice", 4), "\n"},
		{"page break", cisParagraphLine(10, 0, 20, "then stop.", 0), " "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := cisFixtureText().text([]cisLine{item, tc.next}, cisFixtureMain())
			if err != nil || got != item.text+tc.want+tc.next.text {
				t.Fatalf("got %q, %v", got, err)
			}
		})
	}
	t.Run("third line", func(t *testing.T) {
		lines := []cisLine{item, cisParagraphLine(9, 1, 112, "then", 4), cisParagraphLine(9, 2, 124, "stop.", 4)}
		if got, err := cisFixtureText().text(lines, cisFixtureMain()); err != nil || got != "• Turn once then stop." {
			t.Fatalf("got %q, %v", got, err)
		}
	})
}

func TestCISBenchmark_AmbiguousParagraph(t *testing.T) {
	above := math.Nextafter(116, 117)
	for _, tc := range []struct {
		name        string
		first, next cisLine
	}{
		{"unrelated blocks", cisParagraphLine(9, 0, 100, "Turn once.", 3), cisParagraphLine(9, 0, 116, "Unwind.", 4)},
		{"block after the text", cisParagraphLine(9, 0, 100, "• Turn once", 3, 4), cisParagraphLine(9, 0, 116, "Unwind.", 5)},
		{"skipped line index", cisParagraphLine(9, 0, 100, "• Turn once", 3, 4), cisParagraphLine(9, 2, 116, "Unwind.", 4)},
		{"repeated line index", cisParagraphLine(9, 0, 100, "• Turn once", 3, 4), cisParagraphLine(9, 0, 116, "Unwind.", 4)},
		{"next index in another block", cisParagraphLine(9, 0, 100, "Turn once.", 3), cisParagraphLine(9, 1, 116, "Unwind.", 4)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, m := cisFixtureText(), cisFixtureMain()
			if got, err := f.text([]cisLine{tc.first, tc.next}, m); err == nil || got != "" || err.Error() != cisParagraphError {
				t.Fatalf("accepted unrelated blocks within the limit: %q, %v", got, err)
			}
			far := tc.next
			far.ymin = above
			if got, err := f.text([]cisLine{tc.first, far}, m); err != nil || got != tc.first.text+"\n\n"+tc.next.text {
				t.Fatalf("above the limit: %q, %v", got, err)
			}
			for name, change := range map[string]func(a, b *cisLine){
				"subhead first":     func(a, _ *cisLine) { a.style.fieldSubhead = 1 },
				"subhead second":    func(_, b *cisLine) { b.style.fieldSubhead = 1 },
				"OCI Audit, first":  func(a, _ *cisLine) { a.ociAudit = true },
				"OCI Audit, second": func(_, b *cisLine) { b.ociAudit = true },
			} {
				a, b := tc.first, tc.next
				change(&a, &b)
				if got, err := f.text([]cisLine{a, b}, m); err != nil || got != a.text+"\n\n"+b.text {
					t.Errorf("%s: %q, %v", name, got, err)
				}
			}
			wrap := tc.next
			wrap.style.wrap = true
			if got, err := f.text([]cisLine{tc.first, wrap}, m); err != nil || got != tc.first.text+" "+tc.next.text {
				t.Errorf("inline wrap: %q, %v", got, err)
			}
		})
	}
	t.Run("whole parse", func(t *testing.T) {
		in := cisParagraphFixture(cisFixtureBlock(30, 170, 10, "An invented"), cisFixtureBlock(30, 182, 10, "time-piece."))
		if got, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), cisFixtureText()); err == nil || got != nil || err.Error() != cisParagraphError {
			t.Fatalf("accepted unrelated blocks within the limit: %v", err)
		}
	})
}
