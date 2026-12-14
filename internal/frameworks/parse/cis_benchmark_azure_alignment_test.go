package parse

import (
	"slices"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func TestCISBenchmark_AzureRawMarkers(t *testing.T) {
	const all = "29da8163b00f3da58edbb3b8f60629385e27dc750d855811c5ac86e53f725024"
	const wide = "9cbfc0747f342ed03b26970a5ecec7424790a15707a2e7f6aa3dbee492acd590"
	for _, name := range []string{"valid", "shifted blank", "swap spacing", "marker block", "missing fragment", "payload changed"} {
		t.Run(name, func(t *testing.T) {
			m, f := cisAzureSample()
			g := cisFixtureGeometry()
			g.lineOverlap = 1
			if err := g.validate(&m, &f, nil, nil); err != nil {
				t.Fatal(err)
			}
			block := func(y int, word string) pdftext.Block {
				b := cisFixtureBlock(55, y, 10, word)
				b.Lines = append(b.Lines, cisFixtureBlock(55, y+12, 11, "turn.").Lines...)
				return b
			}
			page := cisFixturePage(23, cisFixtureBlock(35, 29, 12, "•"), block(30, "First"), cisFixtureBlock(35, 79, 12, "•"), block(80, "Second"))
			raw := "  • First\n    turn.\n\n\n  •   Second\n    turn.\n Page 22\n"
			switch name {
			case "shifted blank":
				raw = strings.Replace(raw, "\n\n\n", "\n\n", 1)
			case "swap spacing":
				raw = strings.Replace(strings.Replace(raw, "• First", "•   First", 1), "•   Second", "• Second", 1)
			case "marker block":
				page.Blocks[0].Lines = append(page.Blocks[0].Lines, page.Blocks[1].Lines[1])
				page.Blocks[1].Lines = page.Blocks[1].Lines[:1]
			case "missing fragment":
				page.Blocks[2].Lines[0].Words = append(page.Blocks[2].Lines[0].Words, page.Blocks[3].Lines[0].Words...)
				page.Blocks[3].Lines = page.Blocks[3].Lines[1:]
				g.baselineTolerance = 1
			case "payload changed":
				raw = strings.Replace(raw, "Second", "Sec ond", 1)
			}
			pages, err := f.documentPages(PDFInputs{Layout: []string{raw}, BBox: []pdftext.Page{page}}, 23, g, 22, 24, m)
			if name != "valid" {
				if err == nil && cisAzureInventory(pages, all, wide, nil) {
					t.Fatal("accepted altered raw marker")
				}
				return
			}
			if err != nil || len(pages) != 1 || len(pages[0]) != 4 || !cisAzureInventory(pages, all, wide, nil) {
				t.Fatalf("raw marker inventory: %v", err)
			}
			lines := pages[0]
			for _, i := range []int{0, 2} {
				l := lines[i]
				want := []cisFragment{{i, 0, 1, 1}, {i + 1, 0, 2, 1}}
				if !l.joined || !slices.Equal(l.fragments, want) || l.block != i+1 || l.index != 0 || !l.list || !lines[i+1].style.wrap || l.layout.physical != 2*i || l.layout.blanks != i {
					t.Error("lost aligned fragment or physical index")
				}
			}
			text, err := f.text(lines, m)
			if err != nil || text != "• First turn.\n• Second turn." {
				t.Fatalf("raw list serialization: %v", err)
			}
		})
	}
}

func TestCISBenchmark_AzureLabelOwnership(t *testing.T) {
	for _, name := range []string{"omitted", "normal", "inline start", "inline end", "prose straddle", "wrong field", "unknown", "split fragments", "inline away", "no colon"} {
		t.Run(name, func(t *testing.T) {
			in, _ := cisLocalFixture()
			m, f := cisAzureSample()
			g := cisFixtureGeometry()
			g.baselineTolerance = 1
			g.lineOverlap = 1
			first, second := &in.BBox[0], &in.BBox[1]
			first.Blocks[1].Lines[0] = cisFixtureBlock(30, 50, 14, "5.3.4 Round").Lines[0]
			first.Blocks[len(first.Blocks)-1] = cisFixtureBlock(420, 650, 10, "Page 58")
			for i := range first.Blocks[3].Lines {
				w := &first.Blocks[3].Lines[i].Words[0]
				w.YMin = []string{"108", "120"}[i]
			}
			in.Layout[0] = strings.Replace(strings.Replace(in.Layout[0], "1 Round", "5.3.4 Round", 1), "Page 1", "Page 58", 1)
			second.Blocks[len(second.Blocks)-1] = cisFixtureBlock(420, 650, 10, "Page 59")
			in.Layout[1] = strings.Replace(in.Layout[1], "Page 2", "Page 59", 1)
			second.Blocks = slices.Delete(second.Blocks, 2, 4)
			in.Layout[1] = strings.Replace(in.Layout[1], "  Remediation:\n  Turn clockwise.\n", "", 1)
			w := second.Blocks[2].Lines[0].Words
			switch name {
			case "omitted":
				second.Blocks = slices.Delete(second.Blocks, 2, 4)
				in.Layout[1] = strings.Replace(in.Layout[1], "  Default Value:\n  Still.\n", "", 1)
			case "normal":
			case "inline start":
				w[0].YMin = "99"
			case "inline end":
				w[1].YMin = "99"
			case "prose straddle":
				w[1].YMin = "101"
				m.labelHeight = cisBand{10, 10.5}
			case "wrong field", "unknown", "inline away", "no colon":
				label := map[string]string{"wrong field": "Additional Information:", "unknown": "Odd Label:", "inline away": "Odd Label:", "no colon": "Odd Label"}[name]
				x := 30
				if name == "inline away" {
					x = 60
				}
				second.Blocks[2] = cisFixtureBlock(x, 100, 10, label)
				second.Blocks[2].Lines[0].Words[1].YMin = "99"
				in.Layout[1] = strings.Replace(in.Layout[1], "Default Value:", label, 1)
			case "split fragments":
				second.Blocks[2] = cisFixtureBlock(30, 100, 10, "Default")
				second.Blocks = slices.Insert(second.Blocks, 3, cisFixtureBlock(66, 99, 11, "Value:"))
			}
			run := func() (string, error) {
				pages, e := f.documentPages(in, 59, g, 59, 61, m)
				if e != nil {
					return "", e
				}
				hs, e := cisWalkPrepared(g, m, &f, pages)
				if e != nil {
					return "", e
				}
				rows := []cisChecklistRow{{ID: "5.3.3", Assessment: "Manual"}, {ID: "5.3.4", Assessment: "Manual"}, {ID: "5.3.5", Assessment: "Manual"}}
				headings := []cisBodyHeading{{ID: "5.3.3", Page: 55, Assessment: "Manual"}, hs[0], {ID: "5.3.5", Page: 61, Assessment: "Manual"}}
				index, e := f.omissionIndex(rows, headings)
				if e != nil {
					return "", e
				}
				return f.fields(hs[0], m, index == 1)
			}
			text, e := run()
			want := name == "omitted" || name == "inline away" || name == "no colon"
			if want {
				if e != nil || !strings.Contains(text, "Observe.") || !strings.Contains(text, "References:") {
					t.Fatalf("valid audit lost: %v", e)
				}
			} else if e == nil {
				t.Error("accepted competing field as audit prose")
			}
		})
	}
}

func TestCISBenchmark_AzureFieldEligibility(t *testing.T) {
	for _, name := range []string{"list block", "nonzero index", "eligible", "eligible straddle", "list straddle", "nonzero straddle"} {
		t.Run(name, func(t *testing.T) {
			m, f := cisAzureSample()
			m.labelHeight = cisBand{10, 10.5}
			m.labelWidths = cisBandSet{count: 1, slots: [10]cisBand{{18, 18}}}
			anchor := cisAzureMark(23, 0, true, true)
			list := -1
			style, err := cisStyleKind(anchor, m, &f)
			if err != nil || cisOwnLine(&anchor, style, &f, cisTableMatch{}, &list) != nil || list != 4 {
				t.Fatal("list anchor not captured")
			}
			candidate := cisAzureLine(23, 1, 5, "Default Value:", 9, 11)
			if strings.Contains(name, "straddle") {
				candidate.words[0].ymax = 10
			}
			if strings.HasPrefix(name, "list") {
				candidate.block = list
				candidate.fragments[0].block = list
			}
			if strings.HasPrefix(name, "nonzero") {
				candidate.index = 1
				candidate.fragments[0].index = 1
			}
			style, err = cisStyleKind(candidate, m, &f)
			if err != nil {
				t.Fatalf("premature field decision: %v", err)
			}
			err = cisOwnLine(&candidate, style, &f, cisTableMatch{}, &list)
			if strings.HasPrefix(name, "eligible") {
				if err == nil {
					t.Error("accepted eligible mixed label")
				}
				return
			}
			if err != nil || candidate.kind != cisProse || candidate.label != "" || candidate.list {
				t.Fatalf("lost continuation: %v", err)
			}
			if strings.HasPrefix(name, "list") {
				got, err := f.text([]cisLine{anchor, candidate}, m)
				if err != nil || got != "• Sample Default Value:" {
					t.Fatalf("lost list text: %v", err)
				}
			}
		})
	}
}
