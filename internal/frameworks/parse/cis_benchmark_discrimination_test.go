package parse

import "testing"

func TestCISBenchmark_FragmentExtent(t *testing.T) {
	for _, summary := range []bool{false, true} {
		for _, col := range []int{0, 2, 3} {
			for _, shift := range []float64{-1, 1} {
				var cols [5][]cisLine
				words := []string{"v8", "Wrap", "X", "X"}
				if summary {
					words = []string{"1", "Wrap (Manual)", "☐", "☐"}
				}
				for c, word := range words {
					y := 101.0
					if c == col {
						y += shift
					}
					cols[c] = []cisLine{{pciBox: pciBox{xmin: 150, ymin: y, ymax: y + 10}, text: word, page: 8}}
				}
				top, bottom := min(101, 101+shift), max(111, 111+shift)
				rules := cisRowRules{rowStartLeft: cisBand{124, 126}, wrapLeft: cisBand{149, 151}, bottom: cisBand{599, 601}, continuation: cisBand{top, top}, gap: 6, tolerance: 2, checklist: summary}
				prior := cisFixturePrior("", "First")
				got, err := cisRowSpans(cols, rules, &prior)
				if err != nil || len(got) != 1 || got[0].top != top || got[0].bottom != bottom {
					t.Errorf("summary=%v col=%d shift=%g: lost extent, %v", summary, col, shift, err)
				}
			}
		}
	}
}

func TestCISBenchmark_MarksOnlyExtent(t *testing.T) {
	for _, y := range []float64{100, 102} {
		var cols [5][]cisLine
		for i, top := range []float64{y, 202 - y} {
			cols[2+i] = []cisLine{{pciBox: pciBox{ymin: top, ymax: top + 10}, text: "☐", page: 8}}
		}
		for i, text := range []string{"2", "Next"} {
			cols[i] = []cisLine{{pciBox: pciBox{xmin: 125, ymin: 113, ymax: 123}, text: text, page: 8}}
		}
		prior := cisFixturePrior("1", "First (Manual)")
		rules := cisRowRules{rowStartLeft: cisBand{124, 126}, wrapLeft: cisBand{149, 151}, bottom: cisBand{599, 601}, continuation: cisBand{100, 100}, tolerance: 2, checklist: true}
		got, err := cisRowSpans(cols, rules, &prior)
		if err != nil || len(got) != 2 || got[0].top != 100 || got[0].bottom != 112 {
			t.Errorf("first mark at %g: %v", y, err)
		}
		cols[0], cols[1] = nil, nil
		cols[3][0].ymin, cols[3][0].ymax = 150, 160
		rules.continuation = cisBand{99, 103}
		if bad, err := cisRowSpans(cols, rules, &prior); err == nil || bad != nil {
			t.Fatal("accepted separated marks as a single leading cell pair")
		}
	}
}

func TestCISBenchmark_DisjointBands(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*cisProfile)
	}{
		{"summary missing start", func(p *cisProfile) { p.summary.rowStartLeft = cisBand{} }},
		{"mapping missing start", func(p *cisProfile) { p.text.mapping.rowStartLeft = cisBand{} }},
		{"summary start touches wrap", func(p *cisProfile) { p.summary.rowStartLeft.max = p.summary.wrapLeft.min }},
		{"mapping start touches wrap", func(p *cisProfile) { p.text.mapping.rowStartLeft.max = p.text.mapping.wrapLeft.min }},
		{"summary indent", func(p *cisProfile) { p.summary.wrapLeft = cisBand{95, 149} }},
		{"mapping indent", func(p *cisProfile) { p.text.mapping.wrapLeft = cisBand{125, 149} }},
		{"heading ends touch", func(p *cisProfile) { p.main.heights.slots[1].min = 15 }},
		{"nonadjacent heading", func(p *cisProfile) { p.main.heights.slots[1] = cisBand{12.5, 13.25} }},
		{"literal and prose", func(p *cisProfile) { p.text.codeHeight.max = 9 }},
		{"heading and prose", func(p *cisProfile) { p.text.proseHeight.max = 13 }},
		{"history columns", func(p *cisProfile) { p.regions.historyColumns.slots[0].max = 130 }},
		{"summary columns", func(p *cisProfile) { p.summary.id.max = 90 }},
		{"mapping columns", func(p *cisProfile) { p.text.mapping.columns.slots[0].max = 120 }},
		{"label widths", func(p *cisProfile) {
			p.main.labelWidths = cisBandSet{count: 3, slots: [10]cisBand{{1, 200}, {250, 300}, {180, 185}}}
		}},
		{"table columns", func(p *cisProfile) {
			p.text.tables = cisMeasuredSet[cisTableBand]{count: 1, slots: [10]cisTableBand{{page: 9, header: []string{"A", "B"}, vertical: cisBand{50, 90}, columns: cisBandSet{count: 2, slots: [10]cisBand{{30, 100}, {100, 200}}}}}}
		}},
		{"tables", func(p *cisProfile) {
			p.text.tables.count = 2
			for i, top := range []float64{100, 110} {
				p.text.tables.slots[i] = cisTableBand{page: 9, header: []string{"A", "B"}, vertical: cisBand{top, top + 10}, columns: cisBandSet{count: 2, slots: [10]cisBand{{30, 90}, {100, 200}}}}
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in, p := cisFixtureDocument()
			tc.change(&p)
			in.Layout[0] = "\t"
			if nodes, err := cisBenchmarkPages(in, cisFixtureDigest, p); err == nil || err.Error() == "invalid benchmark layout character" || nodes != nil {
				t.Fatalf("accepted overlapping profile: %v", err)
			}
		})
	}
}

func TestCISBenchmark_UnknownIndent(t *testing.T) {
	for _, summary := range []bool{false, true} {
		c := cisBreakCase{widths: []int{1, 2}, cuts: []int{1}, gap: 10, mode: "between", summary: summary}
		for _, index := range []int{0, 1} {
			f := c.table("valid")
			var n int
			for i := range f.pages[1] {
				l := &f.pages[1][i]
				if l.xmin != 95 && l.xmin != 125 && l.xmin != 150 {
					continue
				}
				if n == index {
					l.words[0].xmin = 135
					l.words[0].xmax = 143
					break
				}
				n++
			}
			if _, err := f.parse(cisBreakHeaders(t), summary, false, false); err == nil || err.Error() != "unknown benchmark row indentation" {
				t.Errorf("summary=%v line=%d: %v", summary, index, err)
			}
		}
	}
}
