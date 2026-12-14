package parse

import (
	"fmt"
	"strings"
)

type cisMapping struct {
	singleTolerance                       float64
	headerTolerance, containmentTolerance float64
	pageLocal                             bool
	gaps, offsets                         cisBandSet
	splitTolerance, adjacentMinimum       float64
	mark                                  rune
	layoutColumns                         cisBandSet
	rowStartLeft, wrapLeft                cisBand
	columns                               cisBandSet
	headerHeight, bottom, continuation    cisBand
	headerGap, rowGap, centerTolerance    float64
}

type cisTableLine struct {
	top         float64
	headerStyle bool
	values      [5]string
	boxes       [5]pciBox
}

func (m cisMapping) project(line cisLine) (cisTableLine, error) {
	row := cisTableLine{top: line.ymin}
	var words [5][]string
	for _, w := range line.words {
		box := w.pciBox
		index := -1
		for i, band := range m.columns.active() {
			if band.contains(box.xmin, box.xmax) {
				if index != -1 {
					return row, fmt.Errorf("ambiguous benchmark column")
				}
				index = i
			}
		}
		if index < 0 {
			return row, fmt.Errorf("crossing benchmark cell")
		}
		if len(words[index]) == 0 {
			row.boxes[index] = box
		} else {
			b := &row.boxes[index]
			b.xmax = box.xmax
			b.ymin = min(b.ymin, box.ymin)
			b.ymax = max(b.ymax, box.ymax)
		}
		words[index] = append(words[index], w.Text)
	}
	for i, parts := range words {
		row.values[i] = strings.Join(parts, " ")
	}
	return row, nil
}

func (m cisMapping) header(lines []cisTableLine) int {
	want := [5]string{"Controls Version", "Control", "IG 1", "IG 2", "IG 3"}
	var got [5]string
	var cells [5]pciBox
	var bottom float64
	for i, l := range lines {
		if !l.headerStyle || (i > 0 && l.top-bottom > m.headerGap) {
			break
		}
		for j, v := range l.values {
			if v == "" {
				continue
			}
			b := l.boxes[j]
			bottom = max(bottom, b.ymax)
			if got[j] != "" {
				if j != 0 || b.ymin < cells[j].ymax || b.ymin-cells[j].ymax > m.headerGap {
					return 0
				}
				v = got[j] + " " + v
				cells[j].ymax = b.ymax
			} else {
				cells[j] = b
			}
			if v != want[j] && (j != 0 || v != "Controls") {
				return 0
			}
			got[j] = v
		}
		if got == want {
			span := cisBand{cells[0].ymin, cells[0].ymax}
			for _, b := range cells[1:] {
				span.min = min(span.min, b.ymin)
				span.max = max(span.max, b.ymax)
			}
			tolerance := m.centerTolerance
			if m.pageLocal {
				tolerance = m.headerTolerance
			}
			for _, b := range cells {
				if !cisCentered(b, span, tolerance) {
					return 0
				}
			}
			return i + 1
		}
	}
	return 0
}

func (m cisMapping) classify(lines []cisLine, styles []cisStyle, repeated bool) ([]cisTableLine, int, error) {
	page := make([]cisTableLine, len(lines))
	n := 0
	if m.pageLocal {
		if len(lines) == 0 || lines[0].layout == nil || lines[0].layout.header == nil {
			return nil, 0, fmt.Errorf("missing benchmark table evidence")
		}
		header := lines[0].layout.header
		n = len(header.lines)
		if n == 0 || n > len(lines) {
			return nil, 0, fmt.Errorf("invalid benchmark table header")
		}
		for _, style := range styles[:n] {
			if !style.header {
				return nil, 0, fmt.Errorf("invalid benchmark table header")
			}
		}
		copy(page, header.lines)

	}
	for i := n; i < len(lines); i++ {
		row, err := m.project(lines[i])
		if err != nil {
			return nil, 0, err
		}
		row.headerStyle = styles[i].header
		page[i] = row
	}
	if !m.pageLocal {
		n = m.header(page)
	}
	if n == 0 && (!repeated || styles[0].kind != cisProse || styles[0].label && page[0].values[1] == "") {
		return nil, 0, fmt.Errorf("missing benchmark table evidence")
	}
	return page, n, nil
}

func (m cisMapping) rows(lines []cisLine, previous *cisRowSpan) ([]cisRowSpan, error) {
	var headerBottom float64
	var cols [5][]cisLine
	for _, line := range lines {
		l := line.mappingCell
		if line.kind != cisMappingRow || l == nil {
			return nil, fmt.Errorf("missing benchmark mapping owner")
		}
		switch line.role {
		case cisHeader, cisRepeatedHeader:
			for _, box := range l.boxes {
				headerBottom = max(headerBottom, box.ymax)
			}
		case cisRowCell:
			l.appendColumns(&cols, line.page, line.layout)
		default:
			return nil, fmt.Errorf("unknown benchmark mapping role")
		}
	}
	var rows []cisRowSpan
	var err error
	if m.pageLocal {
		if len(lines) == 0 || lines[0].layout == nil || lines[0].layout.header == nil {
			return nil, fmt.Errorf("missing benchmark table evidence")
		}
		m.layoutColumns = lines[0].layout.header.columns
		rows, err = m.localRows(cols, headerBottom, nil)
	} else {
		rows, err = cisRowSpans(cols, cisRowRules{headerless: headerBottom == 0, rowStartLeft: m.rowStartLeft, wrapLeft: m.wrapLeft, headerBottom: headerBottom, gap: m.rowGap, tolerance: m.centerTolerance, bottom: m.bottom, continuation: m.continuation}, previous)
	}
	if err != nil {
		return nil, err
	}
	for _, l := range lines {
		if l.role == cisRowCell {
			if err := m.agree(l.layout, l.mappingCell); err != nil {
				return nil, err
			}
		}
	}
	return rows, nil
}

func (l *cisTableLine) appendColumns(cols *[5][]cisLine, page int, layout *cisLayout) {
	for col, text := range l.values {
		if text != "" {
			cols[col] = append(cols[col], cisLine{pciBox: l.boxes[col], text: text, page: page, layout: layout})
		}
	}
}
