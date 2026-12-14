package parse

import (
	"strconv"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func cisFixturePrior(id, text string) cisRowSpan {
	span := cisRowSpan{top: 580, bottom: 600}
	if id != "" {
		span.values[0] = []cisRowValue{{id, 7}}
	}
	span.values[1] = []cisRowValue{{text, 7}}
	return span
}

func TestCISBenchmark_MissingVersionBeforeNewRow(t *testing.T) {
	in := cisFixtureFields()
	in.BBox[1].Blocks = append(in.BBox[1].Blocks, cisFixtureBlock(125, 605, 10, "Blue"))
	in.Layout[1] = strings.Replace(in.Layout[1], "       Page 2", "            Blue\n       Page 2", 1)
	in.BBox = append(in.BBox, cisFixturePage(4, cisFixtureTable(20)...))
	in.Layout = append(in.Layout, cisFixtureTableLayout+"\n  Page 3")
	f := cisFixtureText()
	f.mapping.bottom = cisBand{610, 620}
	f.mapping.continuation = cisBand{50, 55}
	got, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), f)
	if err == nil || err.Error() != "missing benchmark row identifier" || got != nil {
		t.Fatalf("missing Version absorbed the next row: %v", err)
	}
}

func TestCISBenchmark_BottomRowClosure(t *testing.T) {
	headers := cisBreakHeaders(t)
	for _, summary := range []bool{true, false} {
		for _, pages := range []int{1, 2} {
			c := cisBreakCase{widths: []int{1, 1}, cuts: []int{1}, gap: 10, mode: "between", summary: summary}
			for _, mutation := range []string{"valid", "drop"} {
				f := c.table(mutation)
				f.pages, f.rows = f.pages[:pages], f.rows[:pages]
				if pages == 1 {
					f.layout = f.layout[:len(f.pages[0])]
				}
				equal, err := f.parse(headers, summary, false, false)
				want := "missing benchmark row identifier"
				if summary {
					want = "incomplete benchmark mark pair"
				}
				if mutation == "valid" && (err != nil || !equal) || mutation == "drop" && (err == nil || err.Error() != want) {
					t.Fatalf("summary=%v pages=%d %s: equal=%v, err=%v", summary, pages, mutation, equal, err)
				}
			}
		}
	}
}

func TestCISBenchmark_PagePartition(t *testing.T) {
	for _, summary := range []bool{false, true} {
		kind := "controls"
		if summary {
			kind = "summary"
		}
		for _, tc := range []struct {
			name                       string
			incoming, outgoing, middle bool
		}{
			{"none", false, false, true}, {"leading", true, false, true}, {"trailing", false, true, true}, {"both", true, true, true}, {"both without complete rows", true, true, false},
		} {
			t.Run(kind+"/"+tc.name, func(t *testing.T) {
				rules := cisRowRules{rowStartLeft: cisBand{124, 126}, wrapLeft: cisBand{149, 151}, checklist: summary, gap: 6, tolerance: 2, bottom: cisBand{590, 610}, continuation: cisBand{95, 105}}
				var cols [5][]cisLine
				add := func(c int, y float64, v string) {
					cols[c] = append(cols[c], cisLine{pciBox: pciBox{xmin: 125, ymin: y, ymax: y + 10}, text: v, page: 8})
				}
				var previous *cisRowSpan
				want := 0
				if tc.incoming {
					prior := cisFixturePrior("v8", "First")
					previous = &prior
					if summary {
						prior = cisFixturePrior("1", "First")
						add(1, 100, "part (Manual)")
						cols[1][0].xmin = 150
						add(2, 100, "☐")
						add(3, 100, "☐")
					} else {
						add(1, 100, "Carried")
						cols[1][0].xmin = 150
					}
					want++
				}
				if tc.middle {
					if summary {
						add(0, 112, "2")
						add(1, 112, "Middle (Automated)")
						add(2, 112, "☐")
						add(3, 112, "☐")
					} else {
						add(0, 112, "v8")
						add(1, 112, "Middle")
					}
					want++
				}
				if tc.outgoing {
					add(1, 590, "Last")
					if summary {
						add(0, 590, "3")
					}
					want++
				}
				got, err := cisRowSpans(cols, rules, previous)
				if err != nil || len(got) != want {
					t.Fatalf("wrong partition: %d rows, %v", len(got), err)
				}
				if tc.incoming && (got[0].top != 100 || got[0].bottom != 110 || len(got[0].values[0]) != 1) {
					t.Fatal("incoming fragment lost")
				}
				if summary && tc.incoming && got[0].row != (cisChecklistRow{ID: "1", Title: "First part", Page: 7, Assessment: "Manual"}) {
					t.Fatalf("incorrect merged summary: %#v", got[0].row)
				}
				if tc.outgoing {
					last := &got[len(got)-1]
					if last.top != 590 || last.bottom != 600 || (!summary && len(last.values[0]) > 0) {
						t.Fatal("outgoing fragment lost")
					}
					cols = [5][]cisLine{}
					if summary {
						add(1, 100, "part (Manual)")
						cols[1][0].xmin = 150
						add(2, 100, "☐")
						add(3, 100, "☐")
					} else {
						add(0, 100, "v7")
						add(1, 100, "part")

						cols[1][0].xmin = 150
					}
					next, err := cisRowSpans(cols, rules, last)
					if err != nil || len(next) != 1 || len(next[0].values[0]) != 1 || (summary && next[0].row.Title != "Last part") {
						t.Fatalf("next page did not finish the outgoing row: %v", err)
					}
				}
			})
		}
	}
}

func TestCISBenchmark_ContinuedSummarySuffix(t *testing.T) {
	for _, tc := range []struct {
		name  string
		prior string
		valid bool
	}{
		{"only terminal suffix", "", true}, {"repeated suffix", "Manual", false}, {"changed suffix", "Automated", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var cols [5][]cisLine
			for i, text := range []string{"part (Manual)", "☐", "☐"} {
				cols[i+1] = []cisLine{{pciBox: pciBox{xmin: 125, ymin: 100, ymax: 110}, page: 8, text: text}}
			}
			cols[1][0].xmin = 150
			title := "First"
			if tc.prior != "" {
				title += " (" + tc.prior + ")"
			}
			previous := cisFixturePrior("1", title)
			rules := cisRowRules{rowStartLeft: cisBand{124, 126}, wrapLeft: cisBand{149, 151}, checklist: true, gap: 6, tolerance: 2, bottom: cisBand{590, 610}, continuation: cisBand{95, 105}}
			got, err := cisRowSpans(cols, rules, &previous)
			if (err == nil) != tc.valid || (!tc.valid && got != nil) {
				t.Fatalf("unexpected continued suffix decision: %v", err)
			}
		})
	}
}

func TestCISBenchmark_ChecklistAcrossBothBreaks(t *testing.T) {
	page := func(n int, blocks ...pdftext.Block) pdftext.Page {
		p := cisFixtureChecklist()[1]
		start := p.Blocks[:4:4]
		if n == 8 {
			start = cisFixtureChecklist()[0].Blocks[:5:5]
		}
		return cisFixturePage(n, append(start, blocks...)...)
	}
	for _, tc := range []struct {
		name              string
		leading, trailing bool
		valid             bool
	}{
		{"complete", true, true, true}, {"missing incoming marks", false, true, false}, {"missing outgoing marks", true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var pages []pdftext.Page
			for n := 8; n <= 10; n++ {
				var blocks []pdftext.Block
				if n > 8 {
					blocks = append(blocks, cisFixtureBlock(150, 100, 10, "part (Manual)"))
					if n == 9 && tc.leading || n == 10 && tc.trailing {
						blocks = append(blocks, cisFixtureBlock(380, 100, 10, "☐"), cisFixtureBlock(430, 100, 10, "☐"))
					}
				}
				if n < 10 {
					blocks = append(blocks, cisFixtureBlock(34, 590, 10, strconv.Itoa(n-7)), cisFixtureBlock(95, 590, 10, "Blue"))
				}
				pages = append(pages, page(n, blocks...))
			}
			s := cisFixtureSummary()
			s.bottom = cisBand{590, 610}
			s.continuation = cisBand{95, 105}
			got, err := cisReadChecklist(pages, 8, cisFixtureGeometry(), s)
			if (err == nil) != tc.valid || (tc.valid && (len(got) != 2 || got[0].ID != "1" || got[1].ID != "2" || got[0].Title != "Blue part" || got[1].Title != "Blue part" || got[1].Page != 9)) {
				t.Fatalf("cross-page checklist: %#v, %v", got, err)
			}
		})
	}
}
