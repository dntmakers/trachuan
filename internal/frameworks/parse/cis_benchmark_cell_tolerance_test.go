package parse

import (
	"math"
	"testing"
)

func TestCISBenchmark_GCPCellDrift(t *testing.T) {
	s := cisGCPFoundation501().summary
	s.id, s.title, s.yes, s.no = cisBand{10, 40}, cisBand{45, 200}, cisBand{210, 240}, cisBand{250, 280}
	for _, checked := range []bool{false, true} {
		for _, col := range []int{0, 2, 3} {
			if !checked && col > 0 {
				continue
			}
			for _, dy := range []float64{0, -1, 1} {
				title := "Blue"
				if checked {
					title += " (Manual)"
				}
				l := cisLine{page: 2, layout: &cisLayout{}}
				for j, x := range []float64{15, 50, 215, 255} {
					if j > 1 && !checked {
						break
					}
					top, bottom := 102., 108.
					if j == 1 {
						top, bottom = 100, 110
					}
					if j == col {
						top += dy
						bottom += dy
					}
					l.words = append(l.words, cisWord{pciBox{x, top, x + 4, bottom}, []string{"1", title, "☐", "☐"}[j]})
				}
				got, err := s.rows([]cisLine{l}, 50, nil)
				if (err == nil) != (dy == 0) || err == nil && len(got) != 1 {
					t.Errorf("checked=%t column=%d shift=%g: %v", checked, col, dy, err)
				}
			}
		}
	}
}

func TestCISBenchmark_GCPHeaderDrift(t *testing.T) {
	s := cisFixtureSummary()
	s.pageLocal = true
	s.headerTolerance = 0.25
	s.centerTolerance = 4
	for _, dy := range []float64{0, 2, -2} {
		l := cisLine{words: []cisWord{{pciBox{95, 20, 180, 30}, "CIS Benchmark Recommendation"}, {pciBox{370, 20, 450, 30}, "Set Correctly"}, {pciBox{380, 40, 390, 50}, "Yes"}, {pciBox{420, 40 + dy, 430, 50 + dy}, "No"}}}
		if s.validHeader([]cisLine{l}) != (dy == 0) {
			t.Errorf("header shift=%g", dy)
		}
	}
}

func TestCISBenchmark_CenterAndContainment(t *testing.T) {
	for _, checklist := range []bool{false, true} {
		for _, side := range []float64{-1, 1} {
			for _, fill := range []bool{false, true} {
				for _, edge := range []string{"center", "containment"} {
					for _, delta := range []float64{-0.125, 0, 0.125} {
						var cols [5][]cisLine
						layout := &cisLayout{}
						add := func(k int, text string, y1, y2 float64) {
							cols[k] = append(cols[k], cisLine{layout: layout, page: 3, text: text, pciBox: pciBox{xmin: 100, ymin: y1, xmax: 120, ymax: y2}})
						}
						title := "Branch"
						if fill && checklist {
							title += " (Manual)"
						}
						add(1, title, 100, 120)
						mid, half := 110., 8.
						if edge == "center" {
							mid += side * (1 + delta)
						} else {
							half = 12 + delta/2
							mid += side * delta / 2
						}
						if fill {
							add(0, "1", 104, 116)
							mark := "X"
							if checklist {
								mark = "☐"
							}
							add(2, mark, mid-half, mid+half)
							add(3, mark, 104, 116)
						} else {
							add(0, "1", mid-half, mid+half)
						}
						rules := cisRowRules{gaps: cisLocalSummary().gaps, checklist: checklist, tolerance: 1, containment: 2}
						got, err := cisRowSpans(cols, rules, nil)
						if (err == nil) != (delta <= 0) || err == nil && len(got) != 1 {
							t.Errorf("checklist=%t side=%g marks=%t edge=%s delta=%g: %v", checklist, side, fill, edge, delta, err)
						}
					}
				}
			}
		}
	}
}

func TestCISBenchmark_NonfiniteCellTolerance(t *testing.T) {
	for _, bad := range []float64{math.NaN(), math.Inf(1), -1} {
		for i := range 6 {
			p := cisGCPFoundation501()
			s, m := &p.summary, &p.text.mapping
			params := []*float64{&s.centerTolerance, &s.headerTolerance, &s.containmentTolerance, &m.centerTolerance, &m.headerTolerance, &m.containmentTolerance}
			*params[i] = bad
			if err := p.geometry.validate(&p.main, &p.text, &p.summary, &p.regions); err == nil {
				t.Errorf("invalid tolerance accepted in field %d", i)
			}
		}
	}
}

func TestCISBenchmark_IndependentHeaderThresholds(t *testing.T) {
	for _, direction := range []float64{-1, 1} {
		for _, shift := range []float64{0.875, 1, 1.125} {
			for _, local := range []bool{true, false} {
				m := cisFixtureText().mapping
				m.pageLocal = local
				m.headerTolerance = 0.5
				m.centerTolerance = 3
				row := cisTableLine{headerStyle: true, values: [5]string{"Controls Version", "Control", "IG 1", "IG 2", "IG 3"}}
				for k := range row.values {
					row.boxes[k] = pciBox{ymin: 100, ymax: 110}
				}
				row.boxes[2].ymin += direction * shift
				row.boxes[2].ymax += direction * shift
				if (m.header([]cisTableLine{row}) != 0) != (!local || shift <= 1) {
					t.Errorf("Controls header local=%t shift=%g", local, direction*shift)
				}
				s := cisFixtureSummary()
				s.pageLocal = local
				s.headerTolerance = 0.5
				s.centerTolerance = 3
				hdr := cisLine{words: []cisWord{{pciBox{95, 20, 180, 30}, "CIS Benchmark Recommendation"}, {pciBox{370, 20, 450, 30}, "Set Correctly"}, {pciBox{380, 100, 390, 110}, "Yes"}, {pciBox{420, 100 + direction*shift, 430, 110 + direction*shift}, "No"}}}
				if s.validHeader([]cisLine{hdr}) != (!local || shift <= 1) {
					t.Errorf("summary header local=%t shift=%g", local, direction*shift)
				}
			}
		}
	}
}

func TestCISBenchmark_FractionalMidpoints(t *testing.T) {
	cell := pciBox{ymin: 100.1, ymax: 110.2}
	span := cisBand{cell.ymin, cell.ymax}
	if !cisCentered(cell, span, 0) {
		t.Fatal("identical fractional endpoints missed exact center")
	}
	for _, shift := range []float64{-0.625, 0.625} {
		shifted := pciBox{ymin: cell.ymin + shift, ymax: cell.ymax + shift}
		limit := math.Abs(shift)
		if !cisCentered(shifted, span, limit) || cisCentered(shifted, span, math.Nextafter(limit, 0)) {
			t.Errorf("wrong inclusive fractional boundary for shift %g", shift)
		}
		if !cisCentered(cell, cisBand{shifted.ymin, shifted.ymax}, limit) || cisCentered(cell, cisBand{shifted.ymin, shifted.ymax}, math.Nextafter(limit, 0)) {
			t.Errorf("asymmetric fractional boundary for shift %g", shift)
		}
	}
}
