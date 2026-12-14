package parse

import (
	"reflect"
	"strconv"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func cisFixtureBlock(x, y, height int, lines ...string) pdftext.Block {
	var b pdftext.Block
	for _, text := range lines {
		var line pdftext.Line
		left := x
		for _, word := range strings.Fields(text) {
			right := left + 4*len(word)
			line.Words = append(line.Words, pdftext.Word{
				Text: word, XMin: strconv.Itoa(left), XMax: strconv.Itoa(right),
				YMin: strconv.Itoa(y), YMax: strconv.Itoa(y + height),
			})
			left = right + 4
		}
		b.Lines = append(b.Lines, line)
		y += height + 2
	}
	return b
}

func cisFixturePage(number int, blocks ...pdftext.Block) pdftext.Page {
	footer := cisFixtureBlock(420, 650, 10, "Page   "+strconv.Itoa(number-1))
	return pdftext.Page{Width: "500", Height: "700", Blocks: append(blocks, footer)}
}

func cisFixtureGeometry() cisGeometry {
	return cisGeometry{
		width: 500, height: 700, headerY: cisBand{0, 19}, contentX: cisBand{30, 470}, contentY: cisBand{20, 620},
		footerX: cisBand{400, 470}, footerY: cisBand{640, 670},
		regionTop: cisBand{20, 25}, regionLeft: cisBand{30, 32}, regionHeight: cisBand{19, 21},
	}
}

func cisFixtureSummary() cisSummary {
	return cisSummary{continuation: cisBand{95, 105}, bottom: cisBand{590, 610}, rowStartLeft: cisBand{94, 96}, wrapLeft: cisBand{149, 151},
		id: cisBand{30, 80}, title: cisBand{90, 360}, yes: cisBand{370, 410}, no: cisBand{420, 470},
		firstHeader: cisBand{50, 90}, header: cisBand{20, 60}, centerTolerance: 2, wrapGap: 4,
	}
}

func cisFixtureChecklist() []pdftext.Page {
	title := cisFixtureBlock(95, 130, 10, "Clock dial")
	title.Lines = append(title.Lines, cisFixtureBlock(150, 142, 10, "2.7 positions (Automated)").Lines...)
	return []pdftext.Page{
		cisFixturePage(8,
			cisFixtureBlock(30, 20, 20, "Appendix: Summary Table"),
			cisFixtureBlock(100, 62, 10, "CIS Benchmark Recommendation"),
			cisFixtureBlock(390, 50, 10, "Set", "Correctly"),
			cisFixtureBlock(380, 76, 10, "Yes"), cisFixtureBlock(430, 76, 10, "No"),
			cisFixtureBlock(34, 100, 10, "1"), cisFixtureBlock(95, 100, 10, "First branch"),
			title,
			cisFixtureBlock(34, 136, 10, "1.1"),
			cisFixtureBlock(380, 135, 12, "☐"), cisFixtureBlock(430, 135, 12, "☐")),
		cisFixturePage(9,
			cisFixtureBlock(100, 27, 10, "CIS Benchmark", "Recommendation"),
			cisFixtureBlock(385, 25, 10, "Set Correctly"),
			cisFixtureBlock(380, 43, 10, "Yes"), cisFixtureBlock(430, 43, 10, "No"),
			cisFixtureBlock(34, 80, 10, "2"), cisFixtureBlock(95, 80, 10, "Second branch")),
	}
}

func TestCISBenchmark_InventoryChecklist(t *testing.T) {
	got, err := cisReadChecklist(cisFixtureChecklist(), 8, cisFixtureGeometry(), cisFixtureSummary())
	want := []cisChecklistRow{
		{ID: "1", Title: "First branch", Page: 8},
		{ID: "1.1", Title: "Clock dial 2.7 positions", Assessment: "Automated", Page: 8},
		{ID: "2", Title: "Second branch", Page: 9},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("checklist = %#v, %v", got, err)
	}
}

func TestCISBenchmark_ChecklistRejects(t *testing.T) {
	for _, tc := range []struct {
		name        string
		page, index int
		block       pdftext.Block
	}{
		{"missing opener", 0, 0, cisFixtureBlock(30, 20, 20, "Lost")},
		{"incomplete repeated header", 1, 0, cisFixtureBlock(100, 27, 10, "CIS Benchmark")},
		{"misplaced header", 1, 3, cisFixtureBlock(380, 43, 10, "No")},
		{"header below checkboxes", 1, 1, cisFixtureBlock(385, 48, 10, "Set Correctly")},
		{"repeated header", 1, -1, cisFixtureBlock(100, 27, 10, "CIS Benchmark Recommendation")},
		{"duplicate ID across pages", 1, 4, cisFixtureBlock(34, 80, 10, "1.1")},
		{"malformed ID", 0, 8, cisFixtureBlock(34, 136, 10, "1.01")},
		{"missing box", 0, 10, pdftext.Block{}},
		{"duplicate box", 0, -1, cisFixtureBlock(380, 135, 12, "☐")},
		{"mark on section", 1, -1, pdftext.Block{Lines: []pdftext.Line{cisFixtureBlock(380, 80, 10, "☐").Lines[0], cisFixtureBlock(430, 80, 10, "☐").Lines[0]}}},
		{"suffix without marks", 0, 6, cisFixtureBlock(95, 100, 10, "Blue (Manual)")},
		{"marks without suffix", 0, 7, cisFixtureBlock(95, 136, 10, "Blue")},
		{"mixed suffixes", 0, 7, cisFixtureBlock(95, 136, 10, "Blue (Manual) (Automated)")},
		{"nonterminal suffix", 0, 7, cisFixtureBlock(95, 136, 10, "Blue (Manual) dial")},
		{"empty title", 0, 7, cisFixtureBlock(95, 136, 10, "(Manual)")},
		{"off center", 0, 8, cisFixtureBlock(34, 141, 10, "1.1")},
		{"ID spans two rows", 0, 8, cisFixtureBlock(34, 105, 72, "1.1")},
		{"checkbox spans two rows", 0, 9, cisFixtureBlock(380, 105, 72, "☐")},
		{"overlapping header wraps", 0, 2, pdftext.Block{Lines: []pdftext.Line{cisFixtureBlock(390, 50, 10, "Set").Lines[0], cisFixtureBlock(390, 55, 10, "Correctly").Lines[0]}}},
		{"overlapping titles", 0, -1, cisFixtureBlock(95, 135, 10, "Blue")},
		{"unowned title", 0, -1, cisFixtureBlock(95, 180, 10, "HiddenSentinel")},
		{"stray word", 0, -1, cisFixtureBlock(370, 190, 10, "HiddenSentinel")},
		{"crossing cell", 0, 8, cisFixtureBlock(79, 136, 10, "1.1")},
		{"invalid geometry", 0, -1, cisFixtureBlock(32, 115, 0, "1")},
		{"wrong footer", 1, 6, cisFixtureBlock(420, 650, 10, "Page 9")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pages := cisFixtureChecklist()
			blocks := pages[tc.page].Blocks
			switch {
			case tc.index < 0:
				pages[tc.page].Blocks = append(blocks, tc.block)
			case len(tc.block.Lines) == 0:
				pages[tc.page].Blocks = append(blocks[:tc.index], blocks[tc.index+1:]...)
			default:
				blocks[tc.index] = tc.block
			}
			if tc.name == "mark on section" && len(tc.block.Lines) != 2 {
				t.Fatal("section fixture must supply both marks")
			}
			got, err := cisReadChecklist(pages, 8, cisFixtureGeometry(), cisFixtureSummary())
			if err == nil || got != nil || strings.Contains(err.Error(), "HiddenSentinel") {
				t.Fatalf("expected private rejection, got %#v, %v", got, err)
			}
		})
	}
}
