package parse

import (
	"slices"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func TestCISBenchmark_AzureFooter(t *testing.T) {
	for _, name := range []string{"valid", "spaces", "other edition", "moved", "wrong layout", "wrong box", "geometry", "extra box", "extra layout", "both extra", "missing", "orphan", "pending", "partial", "wrong section", "assessed", "late opening", "absent opening", "second blank", "no successor"} {
		t.Run(name, func(t *testing.T) {
			m, f := cisAzureSample()
			in, _ := cisLocalFixture()
			p := &in.BBox[1]
			blocks := p.Blocks[10 : len(p.Blocks)-1]
			layout := "  CIS Controls:\n" + cisFixtureTableLayout + "\n Page 107"
			in = PDFInputs{Layout: []string{layout, " Page 108\n", "  6 Spring\n Page 109"}, BBox: []pdftext.Page{cisFixturePage(108, blocks...), cisFixturePage(109), cisFixturePage(110, cisFixtureBlock(30, 20, 14, "6 Spring"))}}
			first := 108
			switch name {
			case "spaces":
				in.Layout[1] = " \n Page    108\n  \n"
			case "other edition":
				f.azure = false
				f.mapping.singleTolerance = 0
			case "moved":
				first = 107
			case "wrong layout":
				in.Layout[1] = "Page 107"
			case "wrong box":
				in.BBox[1] = cisFixturePage(108)
			case "geometry":
				in.BBox[1].Blocks[0] = cisFixtureBlock(340, 650, 10, "Page 108")
			case "extra box", "both extra":
				in.BBox[1] = cisFixturePage(109, cisFixtureBlock(30, 30, 10, "More"))
				if name == "both extra" {
					in.Layout[1] = "More\nPage 108"
				}
			case "extra layout":
				in.Layout[1] = "More\nPage 108"
			case "missing":
				in.Layout[1] = "  "
			case "orphan":
				in.Layout[0] = "More\nPage 107"
				in.BBox[0] = cisFixturePage(108, cisFixtureBlock(30, 30, 10, "More"))
			case "pending":
				in.Layout[0] = "  CIS Controls:\nPage 107"
				in.BBox[0] = cisFixturePage(108, blocks[0])
			case "partial":
				in.Layout[0] = strings.Replace(layout, "v8", "  ", 1)
				in.BBox[0].Blocks = slices.Delete(in.BBox[0].Blocks, 6, 7)
			case "wrong section":
				in.Layout[2] = "7 Spring\nPage 109"
				in.BBox[2] = cisFixturePage(110, cisFixtureBlock(30, 20, 14, "7 Spring"))
			case "assessed":
				in.Layout[2] = "6 Spring (Manual)\nPage 109"
				in.BBox[2] = cisFixturePage(110, cisFixtureBlock(30, 20, 14, "6 Spring (Manual)"))
			case "late opening":
				in.Layout[2] = "More\n6 Spring\nPage 109"
				in.BBox[2] = cisFixturePage(110, cisFixtureBlock(30, 20, 10, "More"), cisFixtureBlock(30, 50, 14, "6 Spring"))
			case "absent opening":
				in.Layout[2] = "More\nPage 109"
				in.BBox[2] = cisFixturePage(110, cisFixtureBlock(30, 20, 10, "More"))
			case "second blank":
				in.Layout[2] = "Page 109"
				in.BBox[2] = cisFixturePage(110)
			case "no successor":
				in.Layout = in.Layout[:2]
				in.BBox = in.BBox[:2]
			}
			got, e := f.documentPages(in, first, cisFixtureGeometry(), 107, 111, m)
			if name == "valid" || name == "spaces" {
				if e != nil || len(got) != 3 || len(got[1]) != 1 || got[1][0].exclusion == "" || got[2][0].page != 110 || got[2][0].layout.decision.opening.ID != "6" {
					t.Fatalf("missing verified furniture: %v", e)
				}
			} else if e == nil || got != nil {
				t.Fatal("accepted invalid page")
			}
		})
	}
}

func TestCISBenchmark_AzureOmission(t *testing.T) {
	in, f := cisLocalFixture()
	g, m := cisFixtureGeometry(), cisFixtureMain()
	pages, e := f.documentPages(in, 2, g, 2, 4, m)
	if e != nil {
		t.Fatal(e)
	}
	hs, e := cisWalkPrepared(g, m, &f, pages)
	if e != nil {
		t.Fatal(e)
	}
	for _, name := range []string{"valid", "present", "empty", "empty audit", "default present", "other edition", "previous", "next", "start", "end", "previous page", "next page", "repeated", "missing", "section", "checklist", "assessment", "previous row", "next row", "no table", "later field"} {
		t.Run(name, func(t *testing.T) {
			h := hs[0]
			h.ID = "5.3.4"
			h.Page = 59
			h.lines = slices.Clone(h.lines)
			for i := range h.lines {
				h.lines[i].page += 57
			}
			idx := slices.IndexFunc(h.lines, func(l cisLine) bool { return l.label == "Remediation:" })
			if idx < 1 {
				t.Fatal("invalid fixture")
			}
			switch name {
			case "present":
			case "empty":
				h.lines = slices.Delete(h.lines, idx+1, idx+2)
			case "default present":
				h.lines = slices.Delete(h.lines, idx, idx+2)
			default:
				h.lines = slices.Delete(h.lines, idx, idx+4)
			}
			headings := []cisBodyHeading{{ID: "5.3.3", Page: 55, Assessment: "Manual", Profile: true}, h, {ID: "5.3.5", Page: 61, Assessment: "Manual", Profile: true}}
			rows := []cisChecklistRow{{ID: "5.3.3", Assessment: "Manual"}, {ID: "5.3.4", Assessment: "Manual"}, {ID: "5.3.5", Assessment: "Manual"}}
			target := &headings[1]
			az := f
			az.azure = true
			switch name {
			case "empty audit":
				start := slices.IndexFunc(target.lines, func(l cisLine) bool { return l.label == "Audit:" })
				target.lines = slices.Delete(target.lines, start+1, idx)
			case "other edition":
				az.azure = false
			case "previous":
				headings[0].ID = "5.3.2"
			case "next":
				headings[2].ID = "5.3.6"
			case "start":
				target.Page++
			case "end":
				target.lines[len(target.lines)-1].page++
			case "previous page":
				headings[0].Page++
			case "next page":
				headings[2].Page++
			case "repeated":
				headings = append(headings, headings...)
				rows = append(rows, rows...)
			case "missing":
				target.ID = "5.4.4"
				rows[1].ID = target.ID
			case "section":
				target.Assessment = ""
				target.Profile = false
				rows[1].Assessment = ""
			case "checklist":
				rows[1].ID = "5.4.4"
			case "assessment":
				rows[1].Assessment = "Automated"
			case "previous row":
				rows[0].ID = "5.3.2"
			case "next row":
				rows[2].ID = "5.3.6"
			case "no table":
				target.lines = target.lines[:len(target.lines)-1]
				for target.lines[len(target.lines)-1].kind == cisMappingRow {
					target.lines = target.lines[:len(target.lines)-1]
				}
			case "later field":
				target.lines = append(target.lines, cisLine{kind: cisLabel, label: "Impact:", page: 60})
			}
			ix, err := az.omissionIndex(rows, headings)
			var text string
			if err == nil {
				text, err = az.fields(*target, m, ix == 1)
			}
			if name == "valid" {
				if err != nil || ix != 1 || !strings.Contains(text, "Observe.") || !strings.Contains(text, "end\n\nReferences:") || strings.Contains(text, "Remediation:") {
					t.Fatalf("lost audit: %v", err)
				}
			} else if err == nil {
				t.Fatal("invalid field omission")
			}
		})
	}
}
