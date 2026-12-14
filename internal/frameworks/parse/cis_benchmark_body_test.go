package parse

import (
	"reflect"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func cisFixtureMain() cisMain {
	return cisMain{
		labelWidths: cisBandSet{count: 1, slots: [10]cisBand{{1, 440}}}, firstTop: cisBand{48, 55}, top: cisBand{20, 25}, left: cisBand{30, 33},
		heights: cisBandSet{count: 2, slots: [10]cisBand{{13, 15}, {16, 18}}}, wrapGap: 4,
		labelLeft: cisBand{30, 32}, labelHeight: cisBand{9, 11}, paragraphGap: 6,
	}
}

func cisFixtureBody() []pdftext.Page {
	return []pdftext.Page{
		cisFixturePage(2, cisFixtureBlock(30, 20, 20, "Recommendations"),
			cisFixtureBlock(30, 50, 17, "1 First branch"),
			cisFixtureBlock(30, 80, 10, "Introductory", "prose.")),
		cisFixturePage(3, cisFixtureBlock(30, 20, 14, "1.1 First", "item (Automated)"),
			cisFixtureBlock(30, 65, 10, "Profile Applicability:"), cisFixtureBlock(50, 85, 10, "• Level 1")),
		cisFixturePage(4, cisFixtureBlock(30, 20, 10, "1.2 This belongs to the open item.")),
		cisFixturePage(5, cisFixtureBlock(30, 20, 17, "2 Second branch"),
			cisFixtureBlock(30, 55, 10, "Standalone")),
		cisFixturePage(6, cisFixtureBlock(30, 20, 10, "prose.")),
		cisFixturePage(7, cisFixtureBlock(30, 20, 14, "2.1 Introduction")),
	}
}

func TestCISBenchmark_Body(t *testing.T) {
	got, err := cisReadBody(cisFixtureBody(), 2, cisFixtureGeometry(), cisFixtureMain())
	if err != nil || len(got) != 4 {
		t.Fatalf("headings = %d, %v", len(got), err)
	}
	if got[0].Body != "Introductory prose." || got[2].Body != "Standalone prose." || got[3].Body != "" {
		t.Fatal("direct section prose lost")
	}
	if got[1].ID != "1.1" || got[1].Title != "First item" || got[1].Assessment != "Automated" || !got[1].Profile || got[1].Page != 3 {
		t.Fatal("wrong assessed heading")
	}
	var lines []string
	for _, l := range got[1].lines {
		lines = append(lines, l.text)
	}
	if !reflect.DeepEqual(lines, []string{"Profile Applicability:", "• Level 1", "1.2 This belongs to the open item."}) {
		t.Fatalf("field lines = %v", lines)
	}
}

func TestCISBenchmark_BodyWraps(t *testing.T) {
	pages := []pdftext.Page{
		cisFixturePage(2, cisFixtureBlock(30, 20, 20, "Recommendations"), cisFixtureBlock(30, 50, 14, "1 Blue", "2.7 dials"),
			cisFixtureBlock(30, 90, 10, "A paragraph.", "A wrap.", "• A list item.", "• Another item."), cisFixtureBlock(30, 160, 10, "Next paragraph.")),
		cisFixturePage(3, cisFixtureBlock(30, 20, 14, "1.1 Dial (Manual)")),
		cisFixturePage(4, cisFixtureBlock(30, 20, 10, "Profile Applicability:"), cisFixtureBlock(50, 40, 10, "• Level 2")),
	}
	got, err := cisReadBody(pages, 2, cisFixtureGeometry(), cisFixtureMain())
	if err != nil || len(got) != 2 || got[0].Title != "Blue 2.7 dials" || got[0].Body != "A paragraph. A wrap.\n• A list item.\n• Another item.\n\nNext paragraph." || got[1].Assessment != "Manual" {
		t.Fatalf("unexpected wrapped heading or prose, %v", err)
	}
}

func TestCISBenchmark_BodyRejects(t *testing.T) {
	for _, tc := range []struct {
		name        string
		page, index int
		block       pdftext.Block
	}{
		{"missing opener", 0, 0, cisFixtureBlock(30, 20, 20, "Recommendations ... 5")},
		{"orphan continuation", 0, 1, cisFixtureBlock(30, 50, 10, "HiddenSentinel")},
		{"overlapping profile", 1, 1, cisFixtureBlock(30, 46, 10, "Profile Applicability:")},
		{"overlapping prose", 0, 2, cisFixtureBlock(30, 56, 10, "HiddenSentinel")},
		{"mixed wrap style", 0, 1, pdftext.Block{Lines: []pdftext.Line{cisFixtureBlock(30, 50, 17, "1 First").Lines[0], cisFixtureBlock(30, 69, 10, "branch").Lines[0]}}},
		{"incomplete citation", 1, 0, cisFixtureBlock(30, 20, 14, "1. Heading (Manual)")},
		{"leading zero", 1, 0, cisFixtureBlock(30, 20, 14, "1.01 Heading (Manual)")},
		{"too long", 1, 0, cisFixtureBlock(30, 20, 14, strings.Repeat("1", 65)+" Heading (Manual)")},
		{"empty section title", 3, 0, cisFixtureBlock(30, 20, 17, "2")},
		{"empty assessed title", 1, 0, cisFixtureBlock(30, 20, 14, "1.1 (Manual)")},
		{"orphan suffix", 1, 1, cisFixtureBlock(30, 65, 10, "HiddenSentinel")},
		{"misplaced profile", 1, 1, cisFixtureBlock(50, 65, 10, "Profile Applicability:")},
		{"wrong profile height", 1, 1, cisFixtureBlock(30, 65, 12, "Profile Applicability:")},
		{"profile only", 1, 0, cisFixtureBlock(30, 20, 14, "1.1 Plain")},
		{"late profile", 0, 2, cisFixtureBlock(30, 80, 10, "Wrapped", "Profile Applicability:")},
		{"duplicate profile", 2, 0, cisFixtureBlock(30, 20, 10, "Profile Applicability:")},
		{"two suffixes", 1, 0, cisFixtureBlock(30, 20, 14, "1.1 Dial (Manual) (Automated)")},
		{"nonterminal suffix", 3, 0, cisFixtureBlock(30, 20, 17, "2 Dial (Manual) note")},
		{"continued page impostor", 2, 0, cisFixtureBlock(30, 20, 14, "HiddenSentinel")},
		{"late opening", 3, 0, cisFixtureBlock(30, 36, 17, "2 HiddenSentinel")},
		{"wrong left edge", 3, 0, cisFixtureBlock(55, 20, 17, "2 HiddenSentinel")},
		{"misplaced heading", 0, 2, cisFixtureBlock(30, 80, 17, "2 HiddenSentinel")},
		{"second opener", 3, 0, cisFixtureBlock(30, 20, 20, "Recommendations")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pages := cisFixtureBody()
			pages[tc.page].Blocks[tc.index] = tc.block
			got, err := cisReadBody(pages, 2, cisFixtureGeometry(), cisFixtureMain())
			if err == nil || got != nil || strings.Contains(err.Error(), "HiddenSentinel") {
				t.Fatalf("expected private rejection, got %d, %v", len(got), err)
			}
		})
	}
}
