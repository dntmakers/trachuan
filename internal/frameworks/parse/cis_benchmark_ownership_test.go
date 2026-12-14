package parse

import (
	"reflect"
	"slices"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func TestCISBenchmark_MalformedOmittedOpening(t *testing.T) {
	pages := []pdftext.Page{
		cisFixturePage(2, cisFixtureBlock(30, 20, 20, "Recommendations"), cisFixtureBlock(30, 50, 14, "1 Branch")),
		cisFixturePage(3, cisFixtureBlock(30, 20, 10, "1.1 Returned (Manual)")),
		cisFixturePage(4, cisFixtureBlock(30, 20, 14, "1.2 Notes")),
	}
	body, err := cisReadBody(pages, 2, cisFixtureGeometry(), cisFixtureMain())
	if err != nil {
		t.Fatal(err)
	}
	r := []cisChecklistRow{{ID: "1", Title: "Branch", Page: 5}, {ID: "1.1", Title: "Returned", Assessment: "Manual", Page: 5}, {ID: "1.2", Title: "Notes", Page: 5}}
	proof := cisEvidence{ID: "1.1", Before: "1", After: "1.2", SourceSHA: cisFixtureDigest, Reviewed: true, SummaryBefore: 5, SummaryAfter: 5, BodyBefore: 2, BodyAfter: 4}
	cisWantInvalid(t, r, body, cisFixtureDigest, cisExceptions{omissions: []cisOmission{{cisEvidence: proof, SummaryPage: 5}}})
}

func TestCISBenchmark_HeadingBaseline(t *testing.T) {
	for _, tc := range []struct {
		name  string
		spans [3][2]string
	}{
		{"chain", [3][2]string{{"30", "34"}, {"25", "31"}, {"20", "26"}}},
		{"offset", [3][2]string{{"27", "34"}, {"20", "31"}, {"20", "31"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pages := cisFixtureBody()
			words := pages[3].Blocks[0].Lines[0].Words
			for i := range words {
				words[i].YMin = tc.spans[i][0]
				words[i].YMax = tc.spans[i][1]
			}
			if _, err := cisReadBody(pages, 2, cisFixtureGeometry(), cisFixtureMain()); err == nil {
				t.Fatal("accepted disjoint heading baseline")
			}
		})
	}
}

func TestCISBenchmark_ProseOverlap(t *testing.T) {
	for _, i := range []int{0, 2} {
		pages := cisFixtureBody()
		y := 84
		if i == 2 {
			y = 24
		}
		pages[i].Blocks = append(pages[i].Blocks, cisFixtureBlock(32, y, 10, "Duplicate"))
		if _, err := cisReadBody(pages, 2, cisFixtureGeometry(), cisFixtureMain()); err == nil {
			t.Errorf("accepted overlapping prose on page %d", i+2)
		}
	}
}

func TestCISBenchmark_ChecklistCombinedLine(t *testing.T) {
	pages := cisFixtureChecklist()
	p := &pages[0]
	combined := cisFixtureBlock(34, 136, 10, "1.1")
	for _, b := range []pdftext.Block{cisFixtureBlock(95, 136, 10, "Blue (Manual)"), cisFixtureBlock(380, 136, 10, "☐"), cisFixtureBlock(430, 136, 10, "☐")} {
		combined.Lines[0].Words = append(combined.Lines[0].Words, b.Lines[0].Words...)
	}
	p.Blocks = slices.Replace(p.Blocks, 7, 11, combined)
	rows, err := cisReadChecklist(pages, 8, cisFixtureGeometry(), cisFixtureSummary())
	if err != nil || len(rows) != 3 || rows[1] != (cisChecklistRow{ID: "1.1", Page: 8, Title: "Blue", Assessment: "Manual"}) {
		t.Fatalf("lost combined row: %v", err)
	}
	combined.Lines[0].Words[0].XMax = "91"
	if _, err := cisReadChecklist(pages, 8, cisFixtureGeometry(), cisFixtureSummary()); err == nil {
		t.Fatal("accepted crossing ID")
	}
}

func TestCISBenchmark_CloseRows(t *testing.T) {
	pages := cisFixtureChecklist()
	p := &pages[0]
	p.Blocks = slices.Replace(p.Blocks, 7, 11, cisFixtureBlock(34, 112, 10, "1.1"), cisFixtureBlock(95, 112, 10, "Next"))
	rows, err := cisReadChecklist(pages, 8, cisFixtureGeometry(), cisFixtureSummary())
	want := []cisChecklistRow{{ID: "1", Page: 8, Title: "First branch"}, {ID: "1.1", Page: 8, Title: "Next"}, {ID: "2", Page: 9, Title: "Second branch"}}
	if err != nil || !reflect.DeepEqual(rows, want) {
		t.Fatalf("lost close rows: %v", err)
	}
}

func TestCISBenchmark_FooterWhitespace(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		duplicate  bool
	}{{"duplicate", "Page\t7", true}, {"vertical", "Page\n7", false}} {
		t.Run(tc.name, func(t *testing.T) {
			p := cisFixturePage(8, cisFixtureBlock(30, 20, 10, "Prose"))
			idx := 1
			if tc.duplicate {
				idx = 0
			}
			line := &p.Blocks[idx].Lines[0]
			line.Words = line.Words[:1]
			line.Words[0].Text = tc.text
			if _, err := cisPageLines(p, 8, cisFixtureGeometry()); err == nil {
				t.Fatal("accepted malformed footer")
			}
		})
	}
}
