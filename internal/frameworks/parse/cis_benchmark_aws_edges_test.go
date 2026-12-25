package parse

import (
	"math"
	"strings"
	"testing"
)

type cisAWSEdges struct {
	contentX, contentY, footerX, footerY cisBand
	top, prose, code, header             cisBand
	headings                             []cisBand
	checklist                            [4]cisBand
	controls                             [5]cisBand
	layout                               [2]cisBand
	ordinary, split                      float64
}

func cisTestAWSEdges(t *testing.T, p cisProfile, want cisAWSEdges) {
	t.Helper()
	t.Run("content and footer", func(t *testing.T) { cisAWSPageEdges(t, p.geometry, want) })
	t.Run("line styles", func(t *testing.T) { cisAWSStyleEdges(t, p, want) })
	t.Run("opening", func(t *testing.T) { cisAWSOpeningEdges(t, p.main, want.top) })
	t.Run("columns", func(t *testing.T) {
		cisAWSColumnEdges(t, want.checklist[:], []string{"1", "Fern (Manual)", "☐", "☐"}, func(l cisLine) error {
			_, err := p.summary.rows(cisAzureBoundRow(l, p.summary), 10, nil)
			return err
		})
		cisAWSColumnEdges(t, want.controls[:], []string{"v8", "Fern", "●", "●", "●"}, func(l cisLine) error {
			_, err := p.text.mapping.project(l)
			return err
		})
	})
	t.Run("Layout columns", func(t *testing.T) { cisAWSLayoutEdges(t, p, want.layout) })
	t.Run("alignment", func(t *testing.T) { cisAWSAlignmentEdges(t, p, want) })
	t.Run("conflicts", func(t *testing.T) { cisAWSConflicts(t, p, want) })
}

func cisAWSPageEdges(t *testing.T, g cisGeometry, want cisAWSEdges) {
	content := func(b pciBox) bool { return g.contentLine(cisLine{text: "Fern", words: []cisWord{{b, "Fern"}}}) }
	footer := func(b pciBox) bool {
		return g.validFooter(cisLine{text: "Page 19", words: []cisWord{{b, "Page 19"}}}, 20)
	}
	for _, tc := range []struct {
		name   string
		x, y   cisBand
		accept func(pciBox) bool
	}{
		{"content", want.contentX, want.contentY, content},
		{"footer", want.footerX, want.footerY, footer},
	} {
		box := pciBox{tc.x.min, tc.y.min, tc.x.max, tc.y.max}
		if !tc.accept(box) {
			t.Errorf("rejected the full %s region", tc.name)
		}
		for name, edge := range map[string]func(*pciBox){
			"left":   func(b *pciBox) { b.xmin = math.Nextafter(b.xmin, math.Inf(-1)) },
			"top":    func(b *pciBox) { b.ymin = math.Nextafter(b.ymin, math.Inf(-1)) },
			"right":  func(b *pciBox) { b.xmax = math.Nextafter(b.xmax, math.Inf(1)) },
			"bottom": func(b *pciBox) { b.ymax = math.Nextafter(b.ymax, math.Inf(1)) },
		} {
			moved := box
			edge(&moved)
			if tc.accept(moved) {
				t.Errorf("accepted %s past its %s edge", tc.name, name)
			}
		}
	}
}

func cisAWSStyleEdges(t *testing.T, p cisProfile, want cisAWSEdges) {
	style := func(height float64) (cisStyle, error) {
		return cisStyleKind(cisLine{words: []cisWord{{pciBox{90, 0, 120, height}, "Fern"}}}, p.main, &p.text)
	}
	check := func(band cisBand, kind cisBlockKind) {
		for i, height := range cisComputeEdges(band) {
			got, err := style(height)
			if (err == nil) != (i != 0 && i != 4) || err == nil && got.kind != kind {
				t.Errorf("height %g: %v", height, err)
			}
		}
	}
	check(want.code, cisLiteral)
	check(want.prose, cisProse)
	for _, band := range want.headings {
		check(band, cisHeading)
	}
	for i, height := range cisComputeEdges(want.header) {
		if got, err := style(height); err != nil || got.header != (i != 0 && i != 4) {
			t.Errorf("Controls header height %g: %v", height, err)
		}
	}
}

func cisAWSOpeningEdges(t *testing.T, m cisMain, band cisBand) {
	for i, top := range cisComputeEdges(band) {
		l := cisLine{page: 20, kind: cisHeading, words: []cisWord{{pciBox{72.024, top, 80, top + 17}, "2"}, {pciBox{84, top, 120, top + 17}, "Fern"}}}
		if h, _, err := m.heading([]cisLine{l}, m.top); (err == nil) != (i != 0 && i != 4) || err == nil && h.Title != "Fern" || err != nil && strings.Contains(err.Error(), "Fern") {
			t.Errorf("opening at %g: %v", top, err)
		}
	}
}

func cisAWSColumnEdges(t *testing.T, bands []cisBand, cells []string, parse func(cisLine) error) {
	for col := range bands {
		for _, side := range []int{-1, 0, 1} {
			l := cisLine{page: 3, layout: &cisLayout{}}
			for i, b := range bands {
				if i == col && side < 0 {
					b.min = math.Nextafter(b.min, math.Inf(-1))
				}
				if i == col && side > 0 {
					b.max = math.Nextafter(b.max, math.Inf(1))
				}
				l.words = append(l.words, cisWord{pciBox{b.min, 25, b.max, 35}, cells[i]})
			}
			if err := parse(l); (err == nil) != (side == 0) {
				t.Errorf("column %d of %d, edge %d: %v", col, len(bands), side, err)
			}
		}
	}
}

func cisAWSAnchored(t *testing.T, p cisProfile) cisMapping {
	t.Helper()
	header := cisTableLine{headerStyle: true, values: [5]string{"Controls Version", "Control", "IG 1", "IG 2", "IG 3"}}
	raw := "Controls Version Control" + strings.Repeat(" ", 76) + "IG 1       IG 2       IG 3"
	m := p.text.mapping
	columns, ok := m.anchors([]cisLine{{layout: &cisLayout{raw: raw}}}, []cisTableLine{header})
	if !ok || strings.Index(raw, "IG 1") != 100 {
		t.Fatal("invented header lost its columns")
	}
	m.layoutColumns = columns
	return m
}

func cisAWSLayoutEdges(t *testing.T, p cisProfile, want [2]cisBand) {
	m := cisAWSAnchored(t, p)
	for col, band := range want {
		for _, at := range []float64{band.min - 1, band.min, band.max, band.max + 1} {
			var cell cisTableLine
			cell.values[col] = "f"
			err := m.agree(&cisLayout{raw: strings.Repeat(" ", int(at)) + "f"}, &cell)
			if (err == nil) != band.has(at) {
				t.Errorf("Layout column %d at %g: %v", col, at, err)
			}
		}
	}
}

func cisAWSAlignmentEdges(t *testing.T, p cisProfile, want cisAWSEdges) {
	f := p.text
	f.mapping = cisAWSAnchored(t, p)
	pad := func(text string, at int) string { return text + strings.Repeat(" ", at-len(text)) }
	row := pad(pad("", int(want.layout[0].min))+"v8", int(want.layout[1].min)) + "Blue"
	for _, tc := range []struct {
		name  string
		limit float64
		cells []string
		raw   []cisLayout
	}{
		{"marked", want.ordinary, []string{"v8", "Blue", "●"}, []cisLayout{{raw: pad(row, 101) + "●"}}},
		{"unmarked", want.ordinary, []string{"v8", "Blue"}, []cisLayout{{raw: row}}},
		{"split", want.split, []string{"v8", "Blue", "●"}, []cisLayout{{raw: row}, {raw: pad("", 101) + "●"}}},
	} {
		for _, dir := range []float64{-1, 1} {
			for _, d := range []float64{math.Nextafter(tc.limit, 0), tc.limit, math.Nextafter(tc.limit, math.Inf(1))} {
				span, moved := cisOCICenteredBoxes(t, dir*d)
				for _, part := range []string{"cell", "word", "line"} {
					var cells []cisLine
					for i, text := range tc.cells {
						line, word := span, span
						if i == 0 && part != "word" {
							line = moved
						}
						if i == 0 && part != "line" {
							word = moved
						}
						x := want.controls[i]
						line.xmin, line.xmax, word.xmin, word.xmax = x.min, x.max, x.min, x.max
						cells = append(cells, cisLine{pciBox: line, text: text, words: []cisWord{{word, text}}})
					}
					if (f.projectCandidate(cells, cisBand{span.ymin, span.ymax}, tc.raw) != nil) != (d <= tc.limit) {
						t.Errorf("%s row, %s deviation %g", tc.name, part, dir*d)
					}
				}
			}
		}
	}
}

func cisAWSConflicts(t *testing.T, p cisProfile, want cisAWSEdges) {
	for _, tc := range []struct {
		name, fails string
		change      func(*cisProfile)
	}{
		{"none", "", func(*cisProfile) {}},
		{"single-line limit", "invalid benchmark mapping geometry", func(p *cisProfile) { p.text.mapping.singleTolerance = math.SmallestNonzeroFloat64 }},
		{"header touches content", "invalid benchmark page geometry", func(p *cisProfile) { p.geometry.headerY.max = want.contentY.min }},
		{"title touches Yes", "invalid benchmark summary geometry", func(p *cisProfile) { p.summary.title.max = want.checklist[2].min }},
	} {
		q := p
		tc.change(&q)
		got := ""
		if err := q.geometry.validate(&q.main, &q.text, &q.summary, &q.regions); err != nil {
			got = err.Error()
		}
		if got != tc.fails {
			t.Errorf("%s: %q", tc.name, got)
		}
	}
}

func cisTestAWSUnusedPin(t *testing.T, sha string, in PDFInputs, p cisProfile, fails string, set func(*cisProfile)) {
	t.Helper()
	if _, err := cisBenchmarkPagesResolved(in, sha, p); err != nil {
		t.Fatalf("invented document failed: %v", err)
	}
	set(&p)
	if nodes, err := cisBenchmarkPagesResolved(in, sha, p); err == nil || nodes != nil || err.Error() != fails {
		t.Errorf("accepted a pin the document does not need: %v", err)
	}
}

func cisTestAWSUnusedHeaderBands(t *testing.T, sha string, in PDFInputs, p cisProfile) {
	t.Helper()
	cisTestAWSUnusedPin(t, sha, in, p, "invalid benchmark header bands", func(p *cisProfile) {
		p.summary.yesHeader, p.summary.noHeader = cisBand{465, 505}, cisBand{510, 535}
	})
}

func cisTestAWSUnusedHistoryLimit(t *testing.T, sha string, in PDFInputs, p cisProfile) {
	t.Helper()
	cisTestAWSUnusedPin(t, sha, in, p, "invalid benchmark history limit", func(p *cisProfile) { p.regions.historyLimit = 3 })
}
