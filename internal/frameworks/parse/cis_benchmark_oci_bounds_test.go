package parse

import (
	"math"
	"strconv"
	"strings"
	"testing"
)

func cisOCICenteredBoxes(t *testing.T, delta float64) (pciBox, pciBox) {
	t.Helper()
	unit := 1.0 / 1024
	if math.Abs(delta) <= math.SmallestNonzeroFloat64 {
		unit = 4 * math.SmallestNonzeroFloat64
	}
	span := pciBox{ymin: unit, ymax: 2*unit + 2*math.Abs(delta)}
	cell := pciBox{ymin: span.ymin + unit/4, ymax: span.ymax - unit/4}
	if delta < 0 {
		cell.ymax += 2 * delta
	} else {
		cell.ymin += 2 * delta
	}
	if (cell.ymin+cell.ymax)-(span.ymin+span.ymax) != 2*delta || !(span.ymin < cell.ymin && cell.ymin < cell.ymax && cell.ymax < span.ymax) {
		t.Fatal("fixture lost the exact centered deviation")
	}
	return span, cell
}

func TestCISBenchmark_OCITableHeaders(t *testing.T) {
	p := cisOCIFoundations312()
	for _, dir := range []float64{-1, 1} {
		for _, d := range []float64{0, math.SmallestNonzeroFloat64} {
			span, mark := cisOCICenteredBoxes(t, dir*d)
			span.xmin, span.xmax = 481, 500
			mark.xmin, mark.xmax = 516, 530
			u := math.SmallestNonzeroFloat64
			header := cisLine{words: []cisWord{
				{pciBox{100, u, 350, 2 * u}, "CIS Benchmark Recommendation"},
				{pciBox{481, u, 530, 2 * u}, "Set Correctly"}, {span, "Yes"}, {mark, "No"},
			}}
			if p.summary.validHeader([]cisLine{header}) != (d == 0) {
				t.Errorf("summary header deviation %g", dir*d)
			}
		}
		const limit = 0.060000000000172804
		for _, d := range []float64{limit, math.Nextafter(limit, math.Inf(1))} {
			span, mark := cisOCICenteredBoxes(t, dir*d)
			for i := range 5 {
				header := cisTableLine{headerStyle: true, values: [5]string{"Controls Version", "Control", "IG 1", "IG 2", "IG 3"}}
				for j := range header.boxes {
					header.boxes[j] = span
				}
				header.boxes[i] = mark
				if (p.text.mapping.header([]cisTableLine{header}) == 1) != (d == limit) {
					t.Errorf("Controls header cell %d deviation %g", i, dir*d)
				}
			}
		}
	}
}

func TestCISBenchmark_OCIControlsHeaderBands(t *testing.T) {
	p := cisOCIFoundations312()
	const low, high = 13.379999999999967, 13.380000000000052
	for _, height := range []float64{math.Nextafter(low, 0), low, high, math.Nextafter(high, math.Inf(1))} {
		line := cisLine{words: []cisWord{{pciBox{85, 0, 125, height}, "Controls"}}}
		style, err := cisStyleKind(line, p.main, &p.text)
		if err != nil || style.header != (height == low || height == high) {
			t.Errorf("Controls header height %g: %v", height, err)
		}
	}
	const limit = 0.4499999999999318
	for _, gap := range []float64{limit, math.Nextafter(limit, math.Inf(1))} {
		const bottom = 1.0 / 1024
		top := bottom + gap
		if top-bottom != gap {
			t.Fatal("fixture lost the exact header gap")
		}
		header := []cisTableLine{
			{headerStyle: true, values: [5]string{"Controls"}, boxes: [5]pciBox{{ymax: bottom}}},
			{headerStyle: true, values: [5]string{"", "Control", "IG 1", "IG 2", "IG 3"}},
			{headerStyle: true, top: top, values: [5]string{"Version"}, boxes: [5]pciBox{{ymin: top, ymax: top + bottom}}},
		}
		for i := 1; i < 5; i++ {
			header[1].boxes[i] = pciBox{ymin: gap / 2, ymax: gap/2 + 2*bottom}
		}
		if (p.text.mapping.header(header) == 3) != (gap == limit) {
			t.Errorf("Controls wrapped header gap %g", gap)
		}
	}
}

func cisOCITableRows(t *testing.T, summary bool, lines []cisLine, bottom float64) ([]cisRowSpan, error) {
	t.Helper()
	p := cisOCIFoundations312()
	if summary {
		return p.summary.rows(lines, bottom, nil)
	}
	m := p.text.mapping
	var cols [5][]cisLine
	for _, line := range lines {
		row, err := m.project(line)
		if err != nil {
			t.Fatal(err)
		}
		row.appendColumns(&cols, line.page, line.layout)
	}
	return m.localRows(cols, bottom, nil)
}

func TestCISBenchmark_OCITableCells(t *testing.T) {
	for _, table := range []struct {
		name                string
		center, containment float64
		x                   []float64
		text                []string
	}{
		{"summary", 0.5190000000000055, 1.4879999999999995, []float64{77, 165, 481, 516}, []string{"1", "Paper (Manual)", "☐", "☐"}},
		{"controls", 0.15000000000009095, 0, []float64{88, 165, 436, 473, 511}, []string{"v8", "Paper", "●", "●", "●"}},
	} {
		for _, edge := range []string{"center", "containment"} {
			t.Run(table.name+"/"+edge, func(t *testing.T) {
				limit := table.center
				if edge == "containment" {
					limit = table.containment
				}
				for _, dir := range []float64{-1, 1} {
					for _, d := range []float64{limit, math.Nextafter(limit, math.Inf(1))} {
						var span, cell pciBox
						if edge == "center" {
							span, cell = cisOCICenteredBoxes(t, dir*d)
						} else {
							span, cell = cisOCIContainmentBoxes(t, dir, d)
						}
						for col := range table.x {
							if col == 1 {
								continue
							}
							line := cisLine{page: 1, layout: &cisLayout{}}
							for j, x := range table.x {
								b := span
								if j == col {
									b = cell
								}
								b.xmin, b.xmax = x, x+4
								line.words = append(line.words, cisWord{b, table.text[j]})
							}
							rows, err := cisOCITableRows(t, table.name == "summary", []cisLine{line}, math.SmallestNonzeroFloat64)
							if (err == nil) != (d == limit) || err == nil && len(rows) != 1 {
								t.Errorf("column %d deviation %g: %v", col, dir*d, err)
							}
						}
					}
				}
			})
		}
	}
}

func cisOCIContainmentBoxes(t *testing.T, dir, d float64) (pciBox, pciBox) {
	t.Helper()
	u := math.SmallestNonzeroFloat64
	span := pciBox{ymin: 4 * u, ymax: 12 * u}
	cell := span
	switch {
	case d <= u && dir < 0:
		cell.ymin -= d
	case d <= u:
		cell.ymax += d
	case dir < 0:
		span = pciBox{ymin: 1.75, ymax: 2}
		cell = pciBox{ymin: 1.75 - d, ymax: 2.5}
	default:
		span = pciBox{ymin: 0.48, ymax: 0.5}
		cell = pciBox{ymin: 0.01, ymax: 0.5 + d}
	}
	if max(span.ymin-cell.ymin, cell.ymax-span.ymax) != d {
		t.Fatal("fixture lost the exact containment deviation")
	}
	return span, cell
}

func TestCISBenchmark_OCITableGaps(t *testing.T) {
	for _, tc := range []struct {
		name          string
		summary, wrap bool
		low, high     float64
	}{
		{"summary wrap", true, true, 0.4199999999999591, 0.4500000000000455},
		{"summary start", true, false, 15.41599999999994, 16.62000000000006},
		{"controls wrap", false, true, 0.25099999999997635, 0.5600000000000023},
		{"controls start", false, false, 8.486000000000104, 8.639999999999986},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, gap := range []float64{math.Nextafter(tc.low, math.Inf(-1)), tc.low, tc.high, math.Nextafter(tc.high, math.Inf(1))} {
				const bottom = 1.0 / 1024
				top := bottom + gap
				if top-bottom != gap {
					t.Fatal("fixture lost the exact row gap")
				}
				lines := []cisLine{
					{page: 1, layout: &cisLayout{}, words: []cisWord{{pciBox{165, bottom / 2, 180, bottom}, "Paper"}}},
					{page: 1, layout: &cisLayout{order: 1}, words: []cisWord{{pciBox{165, top, 180, top + 12}, "Clock"}}},
				}
				first, last, x := "v8", "v7", 90.0
				if tc.summary {
					first, last, x = "1", "2", 77
				}
				end, want := bottom, 2
				if tc.wrap {
					end, want = top+12, 1
				} else {
					lines[1].layout.blanks = 1
					lines[1].words = append(lines[1].words, cisWord{pciBox{x, top, x + 4, top + 12}, last})
				}
				lines[0].words = append(lines[0].words, cisWord{pciBox{x, bottom / 2, x + 4, end}, first})
				rows, err := cisOCITableRows(t, tc.summary, lines, bottom/4)
				if (err == nil) != (gap == tc.low || gap == tc.high) || err == nil && len(rows) != want {
					t.Errorf("row gap %g: %v", gap, err)
				}
			}
		})
	}
}

func TestCISBenchmark_OCIIGOffsets(t *testing.T) {
	for slot, x := range []int{436, 473, 511} {
		for _, delta := range []int{-1, 0, 1} {
			in := cisOCIFixture()
			mark := &in.BBox[75].Blocks[10].Lines[0].Words[0]
			mark.XMin, mark.XMax = strconv.Itoa(x), strconv.Itoa(x+10)
			prefix := "     v8         Blue"
			header := "                Control      IG 1  IG 2  IG 3"
			base := strings.Index(header, "IG "+strconv.Itoa(slot+1)) - 1
			position := base + []int{2, 2, 3}[slot] + delta
			line := prefix + strings.Repeat(" ", position-len(prefix)) + "●"
			in.Layout[75] = strings.Replace(in.Layout[75], "     v8         Blue                       ●", line, 1)
			nodes, err := cisBenchmarkPagesResolved(in, cisOCIFoundations312SHA, cisOCIGridFixture())
			if (err == nil) != (delta == 0) || err == nil && (len(nodes) != 7 || !strings.HasSuffix(nodes[4].Body, line)) {
				t.Errorf("IG %d offset change %d: %v", slot+1, delta, err)
			}
		}
	}
}

func TestCISBenchmark_OCILabelLines(t *testing.T) {
	cisTestLabelLines(t, cisOCIFoundations312(), cisLabelLines{10.379999999999995, 9.810000000000002, "02b5f7f98ca884b9c5259cce618bd533b99a54cb42b19ae9d389f74c093bd0ce"})
}
