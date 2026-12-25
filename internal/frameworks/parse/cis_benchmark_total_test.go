package parse

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func TestCISBenchmark_TableEvidence(t *testing.T) {
	for _, tc := range []struct {
		name                string
		band, repeat, valid bool
	}{
		{"single cell without evidence", false, false, false},
		{"headerless with evidence", true, false, true}, {"headerless without evidence", false, false, false}, {"repeated header", true, true, true}, {"repeated without evidence", false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := cisFixtureFields()
			p := &in.BBox[0]
			p.Blocks = append(p.Blocks, cisFixtureBlock(30, 570, 10, "Zone"), cisFixtureBlock(220, 570, 10, "Shade"), cisFixtureBlock(30, 600, 10, "East"), cisFixtureBlock(220, 600, 10, "Red"))
			in.Layout[0] = strings.Replace(in.Layout[0], "       Page 1", "  Zone             Shade\n  East             Red\n       Page 1", 1)
			f := cisFixtureText()
			band := cisTableBand{page: 2, vertical: cisBand{570, 610}, columns: cisBandSet{count: 2, slots: [10]cisBand{{30, 190}, {200, 300}}}, header: []string{"Zone", "Shade"}}
			f.tables = cisMeasuredSet[cisTableBand]{count: 1, slots: [10]cisTableBand{band}}
			p = &in.BBox[1]
			var top []pdftext.Block
			prefix := ""
			if tc.repeat {
				top = append(top, cisFixtureBlock(30, 20, 10, "Zone"), cisFixtureBlock(220, 20, 10, "Shade"))
				prefix = "  Zone             Shade\n"
			}
			top = append(top, cisFixtureBlock(30, 35, 10, "West"), cisFixtureBlock(220, 35, 10, "Green"))
			p.Blocks = append(top, p.Blocks[2:]...)
			in.Layout[1] = prefix + "  West             Green\n" + strings.TrimPrefix(in.Layout[1], "  Audit:\n\n    end\n")
			if tc.name == "single cell without evidence" {
				p.Blocks = append(p.Blocks[:1], p.Blocks[2:]...)
				in.Layout[1] = strings.Replace(in.Layout[1], "West             Green", "West", 1)
			}
			if tc.band {
				band.page = 3
				band.vertical = cisBand{20, 45}
				band.continued = true
				f.tables.slots[1] = band
				f.tables.count = 2
			}
			got, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), f)
			if (err == nil) != tc.valid || (tc.valid && (len(got) != 1 || !strings.Contains(got[0].Body, "Zone             Shade\nEast             Red\nWest             Green\n\nRemediation:"))) {
				t.Fatalf("wrong continuation ownership: %v", err)
			}
		})
	}
}

func TestCISBenchmark_SectionOwnership(t *testing.T) {
	for _, label := range []string{"Audit:", "References:", "CIS Controls:"} {
		p := cisFixturePage(2, cisFixtureBlock(30, 20, 20, "Recommendations"), cisFixtureBlock(30, 50, 14, "1 Branch"), cisFixtureBlock(30, 80, 10, label))
		in := PDFInputs{BBox: []pdftext.Page{p}, Layout: []string{"Recommendations\n1 Branch\n" + label + "\nPage 1"}}
		cisWantFieldFailure(t, in)
	}
}

func TestCISBenchmark_RowBounds(t *testing.T) {
	for _, tc := range []struct {
		name           string
		block, x, y, h int
		word           string
	}{
		{"mark crosses header", 18, 335, 265, 64, "X"}, {"mark touches header", 18, 335, 272, 50, "X"}, {"version crosses header", 16, 75, 265, 64, "v8"}, {"below span", 18, 335, 273, 48, "X"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := cisFixtureFields()
			in.BBox[1].Blocks[tc.block] = cisFixtureBlock(tc.x, tc.y, tc.h, tc.word)
			cisWantFieldFailure(t, in)
		})
	}
}

func TestCISBenchmark_WordIngestion(t *testing.T) {
	for _, control := range []string{"\n", "\r", "\t", "\x00", "\u0085", "\u2028", "\u2029"} {
		for _, page := range []int{0, 8, 10, 20} {
			in, p := cisFixtureDocument()
			line := &in.BBox[page].Blocks[0].Lines[0]
			if page == 8 {
				line = &in.BBox[page].Blocks[5].Lines[0]
				line.Words = line.Words[:1]
				line.Words[0].Text = "Before" + control + "1.1"
				in.Layout[8] = strings.Replace(in.Layout[8], "An invented", "Before 1.1", 1)
			} else {
				line.Words[0].Text += control
			}
			if got, err := cisBenchmarkPages(in, cisFixtureDigest, p); err == nil || got != nil {
				t.Errorf("accepted control %q on page %d", control, page+1)
			}
		}
	}
}

func TestCISBenchmark_FooterProbe(t *testing.T) {
	text := strings.Repeat("x ", 100000)
	if n := testing.AllocsPerRun(3, func() {
		if cisPageNumber(text) != "" {
			t.Fatal("accepted nonfooter")
		}
	}); n > 1 {
		t.Fatalf("footer probe allocated %.0f times", n)
	}
}

func TestCISBenchmark_LayoutTokenStorage(t *testing.T) {
	f := cisFixtureText()
	in := cisFixtureFields()
	lines, err := cisPageLines(in.BBox[0], 2, cisFixtureGeometry())
	if err != nil {
		t.Fatal(err)
	}
	allocated := func(n int) float64 {
		s := strings.Repeat("x ", n) + "\nPage 1"
		return testing.AllocsPerRun(3, func() {
			if _, err := f.align(lines, s); err == nil {
				t.Fatal("accepted invalid layout")
			}
		})
	}
	if allocated(100000) > allocated(1) {
		t.Error("agreement allocated per-token storage")
	}
}

func TestCISBenchmark_WordDecision(t *testing.T) {
	in := cisFixtureFields()
	g, m, f := cisFixtureGeometry(), cisFixtureMain(), cisFixtureText()
	pages, err := f.alignedPages(in, 2, g)
	if err != nil {
		t.Fatal(err)
	}
	in.BBox[0].Blocks[1].Lines[0].Words[0].Text = "Changed\n1.1"
	in.BBox[1].Blocks[1].Lines[0].Words[0].XMin = "NaN"
	got, err := cisPrepareFields(g, m, f, pages, nil)
	if err != nil || len(got) != 1 || got[0].ID != "1" || got[0].Body != cisFixtureBodyText {
		t.Fatalf("consumer reread unvalidated words: %v", err)
	}
}

func TestCISBenchmark_RowDecision(t *testing.T) {
	var cols [5][]cisLine
	for i, v := range []string{"1", "Blue (Manual)", "☐", "☐"} {
		cols[i] = []cisLine{{pciBox: pciBox{xmin: 125, ymin: 100, ymax: 110}, text: v, page: 8}}
	}
	rules := cisRowRules{rowStartLeft: cisBand{124, 126}, wrapLeft: cisBand{149, 151}, checklist: true, tolerance: 2}
	spans, err := cisRowSpans(cols, rules, nil)
	if err != nil {
		t.Fatal(err)
	}
	cols[1][0].text = "Changed (Automated)"
	cols[0][0].text = "2"
	cols[2][0].text = "Invalid"
	rows := cisChecklistRows(spans)
	if len(rows) != 1 || rows[0] != (cisChecklistRow{ID: "1", Page: 8, Title: "Blue", Assessment: "Manual"}) {
		t.Fatal("checklist conversion lost the owned anchors")
	}
	nodes, err := cisBenchmarkInventory(rows, []cisBodyHeading{{ID: "1", Title: "Blue", Page: 3, Profile: true, Assessment: "Manual"}}, cisFixtureDigest, cisExceptions{}, false)
	if err != nil || len(nodes) != 1 || nodes[0].Citation != "1" || nodes[0].Kind != "recommendation" {
		t.Fatalf("consumer reread row anchors: %v", err)
	}
	cols[0][0].text = "1"
	cols[2][0].text = "☐"
	for _, i := range []int{0, 2, 3} {
		original := cols[i][0].text
		cols[i][0].text = "invalid"
		if _, err := cisRowSpans(cols, rules, nil); err == nil {
			t.Errorf("unvalidated anchor in column %d", i)
		}
		cols[i][0].text = original
	}
}

func TestCISBenchmark_BlockDecision(t *testing.T) {
	in := cisFixtureFields()
	m := cisFixtureMain()
	f := cisFixtureText()
	in.BBox = append(in.BBox, cisFixturePage(4, cisFixtureTable(20)...))
	in.Layout = append(in.Layout, cisFixtureTableLayout+"\n  Page 3")
	lines, err := cisPageLines(in.BBox[0], 2, cisFixtureGeometry())
	if err != nil {
		t.Fatal(err)
	}
	lines, err = f.align(lines, in.Layout[0])
	if err != nil {
		t.Fatal(err)
	}
	lines = lines[1:]
	var state cisBlockState
	if err = state.ownBlocks(lines, m, &f, m.firstTop); err != nil {
		t.Fatal(err)
	}
	lines[1].ymax = lines[1].ymin + 7
	if state.opening == nil || state.opening.Title != "Round clock" {
		t.Errorf("walker recomputed heading style: %v", err)
	}
	pages, err := f.alignedPages(in, 2, cisFixtureGeometry())
	if err != nil {
		t.Fatal(err)
	}
	h, err := cisWalkPrepared(cisFixtureGeometry(), m, &f, pages)
	if err != nil {
		t.Fatal(err)
	}
	for i := range h[0].lines {
		l := &h[0].lines[i]
		if l.kind == cisLabel {
			l.text = "Changed:"
		}
		if l.kind == cisMappingRow {
			l.words = nil
			l.text = "Changed"
		}
	}
	body, err := f.fields(h[0], m, false)
	if err != nil || body != cisFixtureBodyText+"\n          Round\n  v8      blue               X           X\n          dial" {
		t.Fatalf("serializer reclassified owned lines: %v", err)
	}
}

func TestCISBenchmark_TableDecision(t *testing.T) {
	headers := cisBreakHeaders(t)
	fixture := cisBreakCase{widths: []int{1, 1}, cuts: []int{1}, gap: 10, mode: "between"}.table("valid")
	f := cisFixtureText()
	state := cisBlockState{pendingMapping: true}
	var previous *cisRowSpan
	for p, data := range fixture.pages {
		lines := append(slices.Clone(headers[2]), data...)
		for i := range lines {
			lines[i].page = p + 8
		}
		if err := state.ownBlocks(lines, cisFixtureMain(), &f, cisFixtureMain().top); err != nil {
			t.Fatal(err)
		}
		decisions := make([]cisOwnership, len(lines))
		for i, l := range lines {
			decisions[i] = l.cisOwnership
			role, reason := cisRowCell, ""
			if i < len(headers[2]) {
				role = cisHeader
				if p == 1 {
					role, reason = cisRepeatedHeader, "repeated Controls header"
				}
			}
			if l.role != role || l.exclusion != reason || l.kind != cisMappingRow {
				t.Fatalf("wrong ownership at %d/%d", p, i)
			}
		}
		for i := range headers[2] {
			lines[i].layout = &cisLayout{raw: "  Contradictory"}

			lines[i].words = nil
		}
		if _, err := f.mapping.rows(lines, previous); err != nil {
			t.Fatalf("table parser re-read owned header: %v", err)
		}
		previous = state.lastMapping()
		if p == 1 {
			got, err := f.render(lines, cisFixtureMain(), true)
			if err != nil || strings.Contains(got, "Contradictory") {
				t.Fatalf("lost repeated header exclusion: %v", err)
			}
		}
		for i, l := range lines {
			if l.cisOwnership != decisions[i] {
				t.Fatal("consumer rewrote table decision")
			}
		}
	}
}

func TestCISBenchmark_GenericTableDecision(t *testing.T) {
	f := cisFixtureText()
	band := cisTableBand{page: 2, vertical: cisBand{20, 55}, columns: cisBandSet{count: 2, slots: [10]cisBand{{30, 190}, {200, 300}}}, header: []string{"Zone", "Shade"}}
	state := cisBlockState{regions: make(map[int][]cisTableBand)}
	for p := 2; p <= 3; p++ {
		band.page = p
		band.continued, band.closed = p == 3, p == 3
		state.regions[p] = []cisTableBand{band}
		page := cisFixturePage(p, cisFixtureBlock(30, 20, 10, "Zone"), cisFixtureBlock(220, 20, 10, "Shade"), cisFixtureBlock(30, 40, 10, "East"), cisFixtureBlock(220, 40, 10, "Blue"))
		lines, err := cisPageLines(page, p, cisFixtureGeometry())
		if err != nil {
			t.Fatal(err)
		}
		lines, err = f.align(lines, "  Zone   Shade\n  East   Blue\nPage "+strconv.Itoa(p-1))
		if err != nil {
			t.Fatal(err)
		}
		if err = state.ownBlocks(lines, cisFixtureMain(), &f, cisFixtureMain().top); err != nil {
			t.Fatal(err)
		}
		role, reason, want := cisHeader, "", "Zone   Shade\nEast   Blue"
		if p == 3 {
			role, reason, want = cisRepeatedHeader, "repeated table header", "East   Blue"
		}
		if lines[0].role != role || lines[0].exclusion != reason || lines[1].role != cisRowCell || lines[1].exclusion != "" {
			t.Fatal("wrong generic table decision")
		}
		decision := lines[0].cisOwnership
		lines[0].words = nil
		lines[0].text = "Changed"
		lines[1].words = nil
		got, err := f.text(lines, cisFixtureMain())
		if err != nil || got != want || lines[0].cisOwnership != decision {
			t.Fatalf("generic table consumer changed ownership: %v", err)
		}
	}
}
