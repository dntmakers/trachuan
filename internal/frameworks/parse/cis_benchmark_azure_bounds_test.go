package parse

import (
	"math"
	"strings"
	"testing"
)

func cisAzureShift(b pciBox, d, direction float64, outside bool) pciBox {
	sum := b.ymin + b.ymax + direction*2*d
	if outside {
		sum = math.Nextafter(sum, math.Copysign(math.Inf(1), direction))
	}
	if direction > 0 {
		b.ymin = sum - b.ymax
	} else {
		b.ymax = sum - b.ymin
	}
	return b
}

func TestCISBenchmark_AzureTableEdges(t *testing.T) {
	t.Run("Foundations", func(t *testing.T) { cisTestAzureTableEdges(t, cisAzureFoundations700()) })
	t.Run("Compute", func(t *testing.T) { cisTestAzureTableEdges(t, cisAzureCompute201()) })
}

func cisTestAzureTableEdges(t *testing.T, p cisProfile) {
	t.Helper()

	s, m := p.summary, p.text.mapping
	for _, checklist := range []bool{true, false} {
		center, header, containment := m.centerTolerance, m.headerTolerance, m.containmentTolerance
		if checklist {
			center, header, containment = s.centerTolerance, s.headerTolerance, s.containmentTolerance
		}
		for _, side := range []float64{-1, 1} {
			for _, outside := range []bool{false, true} {
				box := pciBox{ymin: 8, ymax: 18}
				moved := cisAzureShift(box, header, side, outside)
				var ok bool
				if checklist {
					words := []cisWord{{pciBox{s.id.min, 0, s.title.max, 1}, "CIS Benchmark Recommendation"}, {pciBox{s.yes.min, 0, s.no.max, 1}, "Set Correctly"}, {pciBox{s.yes.min, box.ymin, s.yes.max, box.ymax}, "Yes"}, {pciBox{s.no.min, moved.ymin, s.no.max, moved.ymax}, "No"}}
					ok = s.validHeader([]cisLine{{words: words}})
				} else {
					row := cisTableLine{headerStyle: true, values: [5]string{"Controls Version", "Control", "IG 1", "IG 2", "IG 3"}}
					for i := range row.boxes {
						row.boxes[i] = box
					}
					row.boxes[2] = moved
					ok = m.header([]cisTableLine{row}) == 1
				}
				if ok == outside {
					t.Errorf("header checklist=%t side=%g outside=%t", checklist, side, outside)
				}
				for _, edge := range []string{"center", "containment"} {
					cell := cisAzureShift(box, center, side, outside)
					if edge == "containment" {
						cell = box
						cell.ymin -= containment
						cell.ymax += containment
						if outside {
							if side < 0 {
								cell.ymin = math.Nextafter(cell.ymin, math.Inf(-1))
							} else {
								cell.ymax = math.Nextafter(cell.ymax, math.Inf(1))
							}
						}
					}
					for i := range 5 {
						if i == 1 || checklist && i == 4 {
							continue
						}
						layout := &cisLayout{}
						var err error
						if checklist {
							l := cisLine{page: 3, layout: layout}
							for j, col := range []cisBand{s.id, s.title, s.yes, s.no} {
								b := box
								if j == i {
									b = cell
								}
								b.xmin, b.xmax = col.min, col.max
								l.words = append(l.words, cisWord{b, []string{"1", "Violet (Manual)", "☐", "☐"}[j]})
							}
							cisAzureChecklistTokens(&l)
							_, err = s.rows([]cisLine{l}, 0, nil)
						} else {
							var cols [5][]cisLine
							for j, col := range m.columns.active() {
								b := box
								if j == i {
									b = cell
								}
								b.xmin, b.xmax = col.min, col.max
								cols[j] = []cisLine{{pciBox: b, layout: layout, page: 3, text: []string{"v8", "Violet", "●", "●", "●"}[j]}}
							}
							_, err = m.localRows(cols, 1, nil)
						}
						if (err == nil) == outside {
							t.Errorf("%s checklist=%t column=%d side=%g outside=%t: %v", edge, checklist, i, side, outside, err)
						}
					}
				}
			}
		}
	}
}

func TestCISBenchmark_AzureIGOffsets(t *testing.T) {
	t.Run("Foundations", func(t *testing.T) { cisTestAzureIGOffsets(t, cisAzureFoundations700()) })
	t.Run("Compute", func(t *testing.T) { cisTestAzureIGOffsets(t, cisAzureCompute201()) })
}

func cisTestAzureIGOffsets(t *testing.T, p cisProfile) {
	t.Helper()
	m := p.text.mapping
	header := cisTableLine{headerStyle: true, values: [5]string{"Controls Version", "Control", "IG 1", "IG 2", "IG 3"}}
	const left = "Controls Version     Control"
	anchors := [3]int{100, 111, 128}
	raw := left
	for i, pos := range anchors {
		raw += strings.Repeat(" ", pos-len(raw)) + header.values[i+2]
	}
	cols, ok := m.anchors([]cisLine{{layout: &cisLayout{raw: raw}}}, []cisTableLine{header})
	if !ok {
		t.Fatal("invalid synthetic header")
	}
	expected := [3]cisBand{{2, 2}, {2, 2}, {3, 3}}
	m.layoutColumns = cols
	for i, pos := range anchors {
		if m.offsets.slots[i] != expected[i] {
			t.Fatalf("unexpected IG %d offset", i+1)
		}
		for _, delta := range []float64{expected[i].min - 1, expected[i].min, expected[i].max, expected[i].max + 1} {
			x := pos - 1 + int(delta)
			data := strings.Repeat(" ", x) + "●"
			projected := cisTableLine{}
			projected.values[i+2] = "●"
			if (m.agree(&cisLayout{raw: data}, &projected) == nil) != expected[i].has(delta) {
				t.Errorf("IG %d shifted slot", i+1)
			}
		}
		changed := raw[:pos] + " " + raw[pos:]
		if i < 2 {
			next := anchors[i+1]
			changed = changed[:next] + changed[next+1:]
		}
		shifted, ok := p.text.mapping.anchors([]cisLine{{layout: &cisLayout{raw: changed}}}, []cisTableLine{header})
		if !ok {
			t.Fatal("shifted header")
		}
		for j := range anchors {
			d := 0.
			if j == i {
				d = 1
			}
			if shifted.slots[j+2].min != cols.slots[j+2].min+d || shifted.slots[j+2].max != cols.slots[j+2].max+d {
				t.Error("IG slots share an anchor")
			}
		}
	}
}

func TestCISBenchmark_AzureMeasuredGaps(t *testing.T) {
	t.Run("Foundations", func(t *testing.T) { cisTestAzureMeasuredGaps(t, cisAzureFoundations700()) })
	t.Run("Compute", func(t *testing.T) { cisTestAzureMeasuredGaps(t, cisAzureCompute201()) })
}

func cisTestAzureMeasuredGaps(t *testing.T, p cisProfile) {
	t.Helper()

	for _, checklist := range []bool{false, true} {
		gaps, split := p.text.mapping.gaps, p.text.mapping.splitTolerance
		if checklist {
			gaps, split = p.summary.gaps, 0
		}
		for kind, b := range gaps.active() {
			for _, d := range []float64{b.min, b.max, math.Nextafter(b.min, math.Inf(-1)), math.Nextafter(b.max, math.Inf(1))} {
				first, second := &cisLayout{}, &cisLayout{order: 1, blanks: kind}
				var cols [5][]cisLine
				cols[1] = []cisLine{{layout: first, pciBox: pciBox{ymin: -15, ymax: 0}}, {layout: second, pciBox: pciBox{ymin: d, ymax: d + 15}}}
				_, err := cisPartitionRows(cols, cisRowRules{gaps: gaps, headerBottom: -20, splitTolerance: split, checklist: checklist})
				if (err == nil) != b.has(d) {
					t.Errorf("checklist=%t gap=%d: %v", checklist, kind, err)
				}
			}
		}
	}
}

func TestCISBenchmark_AzureMeasuredAlignment(t *testing.T) {
	t.Run("Foundations", func(t *testing.T) { cisTestAzureMeasuredAlignment(t, cisAzureFoundations700()) })
	t.Run("Compute", func(t *testing.T) { cisTestAzureMeasuredAlignment(t, cisAzureCompute201()) })
}

func cisTestAzureMeasuredAlignment(t *testing.T, p cisProfile) {
	t.Helper()
	f := p.text
	header := cisTableLine{headerStyle: true, values: [5]string{"Controls Version", "Control", "IG 1", "IG 2", "IG 3"}}
	raw := "Controls Version Control" + strings.Repeat(" ", 76) + "IG 1       IG 2       IG 3"
	cols, ok := f.mapping.anchors([]cisLine{{layout: &cisLayout{raw: raw}}}, []cisTableLine{header})
	if !ok {
		t.Fatal("anchors")
	}
	f.mapping.layoutColumns = cols
	version := strings.Repeat(" ", int(cols.slots[0].min)) + "v8"
	first := version + strings.Repeat(" ", int(cols.slots[1].min)-len(version)) + "Blue"
	second := strings.Repeat(" ", int(cols.slots[2].min)) + "●"
	for _, tc := range []struct {
		name  string
		limit float64
		raw   []cisLayout
	}{
		{"ordinary", f.baseline, []cisLayout{{raw: first + second[len(first):]}}},
		{"single", max(f.baseline, f.mapping.singleTolerance), []cisLayout{{raw: first}}},
		{"split", f.mapping.splitTolerance, []cisLayout{{raw: first}, {raw: second}}},
	} {
		for _, dir := range []float64{-1, 1} {
			for _, outside := range []bool{false, true} {
				var cells []cisLine
				for j, word := range []string{"v8", "Blue", "●"} {
					if j == 2 && tc.name == "single" {
						continue
					}
					col := f.mapping.columns.slots[j]
					box := pciBox{xmin: col.min, xmax: col.max, ymin: 8, ymax: 32}
					if j == 0 {
						box = cisAzureShift(box, tc.limit, dir, outside)
					}
					cells = append(cells, cisLine{pciBox: box, text: word, words: []cisWord{{box, word}}})
				}
				for _, wordOnly := range []bool{false, true} {
					if wordOnly {
						cells[0].ymin, cells[0].ymax = 8, 32
					}
					if (f.projectCandidate(cells, cisBand{8, 32}, tc.raw) != nil) == outside {
						t.Errorf("%s side=%g outside=%t word=%t", tc.name, dir, outside, wordOnly)
					}
				}
			}
		}
	}
}

func TestCISBenchmark_AzurePhysicalColumns(t *testing.T) {
	t.Run("Foundations", func(t *testing.T) { cisTestAzurePhysicalColumns(t, cisAzureFoundations700()) })
	t.Run("Compute", func(t *testing.T) { cisTestAzurePhysicalColumns(t, cisAzureCompute201()) })
}

func cisTestAzurePhysicalColumns(t *testing.T, p cisProfile) {
	t.Helper()

	s, m := p.summary, p.text.mapping
	for _, checklist := range []bool{false, true} {
		bands := m.columns.active()
		labels := []string{"v8", "Indigo", "●", "●", "●"}
		if checklist {
			bands = []cisBand{s.id, s.title, s.yes, s.no}
			labels = []string{"1", "Indigo (Manual)", "☐", "☐"}
		}
		for k := range bands {
			for _, side := range []int{-1, 0, 1} {
				l := cisLine{page: 3, layout: &cisLayout{}}
				for j, b := range bands {
					if j == k {
						if side < 0 {
							b.min = math.Nextafter(b.min, math.Inf(-1))
						} else if side > 0 {
							b.max = math.Nextafter(b.max, math.Inf(1))
						}
					}
					l.words = append(l.words, cisWord{pciBox{b.min, 25, b.max, 35}, labels[j]})
				}
				var err error
				if checklist {
					cisAzureChecklistTokens(&l)
					_, err = s.rows([]cisLine{l}, 10, nil)
				} else {
					_, err = m.project(l)
				}
				if (err == nil) != (side == 0) {
					t.Errorf("column %d edge %d checklist=%t: %v", k, side, checklist, err)
				}
			}
		}
	}
}

func cisAzureChecklistTokens(l *cisLine) {
	words := l.words
	l.words = nil
	var tokens []string
	for _, w := range words {
		parts := strings.Fields(w.Text)
		tokens = append(tokens, parts...)
		if len(parts) == 1 {
			l.words = append(l.words, w)
			continue
		}
		a, b := w, w
		a.Text, b.Text = parts[0], parts[1]
		a.xmax = (w.xmin + w.xmax) / 2
		b.xmin = a.xmax + 1
		l.words = append(l.words, a, b)
	}
	l.layout.raw = strings.Join(tokens, " ")
}
