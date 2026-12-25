package parse

import (
	"slices"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func TestCISBenchmark_OmissionEvidence(t *testing.T) {
	for _, tc := range []struct {
		name  string
		x, y  int
		text  string
		valid bool
	}{
		{"below band", 30, 26, "1.1 Returned (Manual)", false},
		{"no suffix", 30, 200, "1.1 Returned", false},
		{"indented", 120, 80, "1.1", false},
		{"other token", 30, 80, "1.10 Returned", true},
		{"not first", 30, 80, "Another 1.1", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pages := []pdftext.Page{cisFixturePage(2, cisFixtureBlock(30, 20, 20, "Recommendations"), cisFixtureBlock(30, 50, 14, "1 Branch")), cisFixturePage(3, cisFixtureBlock(tc.x, tc.y, 10, tc.text)), cisFixturePage(4, cisFixtureBlock(30, 20, 14, "1.2 Notes"))}
			b, err := cisReadBody(pages, 2, cisFixtureGeometry(), cisFixtureMain())
			if err != nil {
				t.Fatal(err)
			}
			r := []cisChecklistRow{{ID: "1", Title: "Branch", Page: 5}, {ID: "1.1", Title: "Returned", Assessment: "Manual", Page: 5}, {ID: "1.2", Title: "Notes", Page: 5}}
			proof := cisEvidence{ID: "1.1", Before: "1", After: "1.2", SourceSHA: cisFixtureDigest, Reviewed: true, SummaryBefore: 5, SummaryAfter: 5, BodyBefore: 2, BodyAfter: 4}
			got, err := cisBenchmarkInventory(r, b, cisFixtureDigest, cisExceptions{omissions: []cisOmission{{cisEvidence: proof, SummaryPage: 5}}}, false)
			if (err == nil) != tc.valid || (!tc.valid && got != nil) {
				t.Fatalf("unexpected omission decision: %v", err)
			}
		})
	}
}

func TestCISBenchmark_RowSegmentation(t *testing.T) {
	for _, tc := range []struct {
		name, suffix string
		marks        int
		valid        bool
	}{
		{"terminal manual", " (Manual)", 2, true}, {"terminal automated", " (Automated)", 2, true}, {"no pair", " (Manual)", 0, false}, {"partial pair", " (Manual)", 1, false}, {"missing suffix", "", 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pages := cisFixtureChecklist()
			p := &pages[0]
			blocks := []pdftext.Block{cisFixtureBlock(34, 100, 10, "1"), cisFixtureBlock(95, 100, 10, "Blue"+tc.suffix), cisFixtureBlock(95, 112, 2, "Short"), cisFixtureBlock(150, 116, 10, "wrap"), cisFixtureBlock(34, 115, 10, "1.1")}
			for j := range tc.marks {
				blocks = append(blocks, cisFixtureBlock(380+50*j, 100, 10, "☐"))
			}
			p.Blocks = slices.Replace(p.Blocks, 5, 11, blocks...)
			got, err := cisReadChecklist(pages, 8, cisFixtureGeometry(), cisFixtureSummary())
			if (err == nil) != tc.valid || (tc.valid && (len(got) != 3 || got[1].Title != "Short wrap")) {
				t.Errorf("row ownership: %v", err)
			}
		})
	}
	for _, tc := range []struct {
		name                    string
		firstVersion, largeMark bool
	}{
		{"duplicate version", true, false}, {"mark touches next span", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := cisFixtureFields()
			p := &in.BBox[1]
			f := cisFixtureText()
			if tc.firstVersion {
				p.Blocks = append(p.Blocks, cisFixtureBlock(125, 605, 10, "New"), cisFixtureBlock(45, 605, 10, "v7"))
				in.Layout[1] = strings.Replace(in.Layout[1], "       Page 2", "    v7      New\n       Page 2", 1)
				in.BBox = append(in.BBox, cisFixturePage(4, cisFixtureBlock(45, 20, 10, "v7"), cisFixtureBlock(45, 40, 10, "v8"), cisFixtureBlock(125, 40, 10, "row")))
				in.Layout = append(in.Layout, "    v7\n    v8      row\n  Page 3")
				f.mapping.bottom = cisBand{610, 620}
				f.mapping.continuation = cisBand{20, 25}
			} else if tc.largeMark {
				p.Blocks[18] = cisFixtureBlock(315, 270, 54, "X")
				p.Blocks = append(p.Blocks, cisFixtureBlock(125, 322, 10, "New"), cisFixtureBlock(45, 322, 10, "v7"))
				in.Layout[1] = strings.Replace(in.Layout[1], "       Page 2", "    v7      New\n       Page 2", 1)
			}
			got, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), f)
			if err == nil || got != nil {
				t.Error("accepted ambiguous control span")
			}
		})
	}
}

func TestCISBenchmark_BlockOwnership(t *testing.T) {
	for _, tc := range []struct {
		name    string
		literal string
		padding string
	}{
		{"literal profile", "Profile Applicability:", ""}, {"padding", "Audit:", "\n\n  \n"}, {"literal field", "Description:", "\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := cisFixtureFields()
			in.BBox[1].Blocks[0] = cisFixtureBlock(30, 20, 7, tc.literal)
			in.Layout[1] = tc.padding + strings.Replace(in.Layout[1], "Audit:", tc.literal, 1)
			m := cisFixtureMain()
			m.labelHeight = cisBand{7, 11}
			got, err := cisReadFields(in, 2, cisFixtureGeometry(), m, cisFixtureText())
			want := strings.Replace(cisFixtureBodyText, "\nAudit:\n\n  end", "\n"+tc.literal+"\n\n  end", 1)
			if err != nil || len(got) != 1 || got[0].Body != want {
				t.Errorf("lost literal ownership: %v", err)
			}
		})
	}
	for _, label := range []string{"Audit:", "Profile Applicability:", "Blue"} {
		t.Run("table "+label, func(t *testing.T) {
			in := cisFixtureFields()
			p := &in.BBox[0]
			p.Blocks = append(p.Blocks, cisFixtureBlock(30, 380, 10, "Zone"), cisFixtureBlock(220, 380, 10, "Shade"), cisFixtureBlock(30, 400, 10, label), cisFixtureBlock(30, 420, 10, "East"), cisFixtureBlock(220, 420, 10, "Red"))
			value := "Zone             Shade\n" + label + "\nEast             Red"
			in.Layout[0] = strings.Replace(in.Layout[0], "       Page 1", "  "+strings.ReplaceAll(value, "\n", "\n  ")+"\n       Page 1", 1)
			f := cisFixtureText()
			f.tables = cisMeasuredSet[cisTableBand]{count: 1, slots: [10]cisTableBand{{page: 2, closed: true, vertical: cisBand{380, 430}, columns: cisBandSet{count: 2, slots: [10]cisBand{{30, 190}, {200, 300}}}, header: []string{"Zone", "Shade"}}}}
			got, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), f)
			want := strings.Replace(cisFixtureBodyText, "\nAudit:\n\n  end", "\n\n"+value+"\n\nAudit:\n\n  end", 1)
			if err != nil || len(got) != 1 || got[0].Body != want {
				t.Errorf("lost table ownership: %v", err)
			}
		})
	}
}

func TestCISBenchmark_SummaryAgreement(t *testing.T) {
	for _, text := range []string{"Clock (Manual) extra", "Clock (Manual)\n1.1 Blue", "Clock", "Clock (Manual)\nClock (Manual)"} {
		in, p := cisFixtureDocument()
		in.Layout[10] = strings.Replace(in.Layout[10], "Clock (Manual)", text, 1)
		if result, err := cisBenchmarkPages(in, cisFixtureDigest, p); err == nil || result != nil {
			t.Errorf("accepted mismatched summary")
		}
	}
}

func TestCISBenchmark_IntroPosition(t *testing.T) {
	in, p := cisFixtureDocument()
	p.regions.intro[0] = 4
	p.regions.intro[1] = 4
	p.regions.introTop.slots[0] = cisBand{50, 90}
	p.regions.introTop.slots[1] = cisBand{50, 90}
	in.BBox[3].Blocks = append(in.BBox[3].Blocks, cisFixtureBlock(30, 50, 14, "Consensus Guidance"), cisFixtureBlock(30, 80, 14, "Typographical Conventions"))
	in.Layout[3] = "Overview\nConsensus Guidance\nTypographical Conventions\nPage 3"
	for i := 4; i < 6; i++ {
		in.BBox[i].Blocks[0] = cisFixtureBlock(30, 20, 10, "Other")
		in.Layout[i] = strings.Replace(in.Layout[i], strings.Split(in.Layout[i], "\n")[0], "Other", 1)
	}
	if _, err := cisBenchmarkPages(in, cisFixtureDigest, p); err != nil {
		t.Errorf("ordered same-page anchors rejected: %v", err)
	}
	valid := in.Layout[3]
	in.Layout[3] = "Overview\nTypographical Conventions\nConsensus Guidance\nPage 3"
	if _, err := cisBenchmarkPages(in, cisFixtureDigest, p); err == nil {
		t.Error("accepted layout-only anchor reversal")
	}
	in.Layout[3] = valid
	in.BBox[3].Blocks[2] = cisFixtureBlock(30, 50, 14, "Typographical Conventions")
	in.BBox[3].Blocks[3] = cisFixtureBlock(30, 80, 14, "Consensus Guidance")
	in.Layout[3] = "Overview\nTypographical Conventions\nConsensus Guidance\nPage 3"
	if _, err := cisBenchmarkPages(in, cisFixtureDigest, p); err == nil {
		t.Error("accepted reversed same-page anchors")
	}
}

func TestCISBenchmark_OmittedLayoutToken(t *testing.T) {
	in := PDFInputs{BBox: []pdftext.Page{
		cisFixturePage(2, cisFixtureBlock(30, 20, 20, "Recommendations"), cisFixtureBlock(30, 50, 14, "1 Branch"), cisFixtureBlock(30, 95, 10, "1. 1 Extra")),
		cisFixturePage(3, cisFixtureBlock(30, 20, 14, "1.2 Notes")),
	}, Layout: []string{"Recommendations\n1 Branch\n1.1 Extra\nPage 1", "1.2 Notes\nPage 2"}}
	b, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), cisFixtureText())
	if err != nil {
		t.Fatal(err)
	}
	r := []cisChecklistRow{{ID: "1", Title: "Branch", Page: 5}, {ID: "1.1", Title: "Returned", Assessment: "Manual", Page: 5}, {ID: "1.2", Title: "Notes", Page: 5}}
	proof := cisEvidence{ID: "1.1", Before: "1", After: "1.2", SourceSHA: cisFixtureDigest, Reviewed: true, SummaryBefore: 5, SummaryAfter: 5, BodyBefore: 2, BodyAfter: 3}
	cisWantInvalid(t, r, b, cisFixtureDigest, cisExceptions{omissions: []cisOmission{{cisEvidence: proof, SummaryPage: 5}}})
}

func TestCISBenchmark_LayoutPaddingStorage(t *testing.T) {
	page := strings.Repeat("\n", 1_000_000) + "Blue\nPage 1"
	lines, err := cisLayoutContent(page, 2, 2)
	if err != nil || len(lines) != 2 || cap(lines) > 8 {
		t.Fatalf("padding used %d line slots: %v", cap(lines), err)
	}
}
