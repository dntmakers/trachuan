package parse

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"
)

type cisLocalHeader struct {
	groups  [8]bool
	columns cisBandSet
	lines   []cisTableLine
}

type cisHeaderScan struct {
	styles  []cisStyle
	pending []cisTableLine
}

func (s *cisHeaderScan) advance(lines []cisLine, f *cisText) {
	i := len(lines) - 1
	l := lines[i]
	if i != len(s.pending) || len(s.pending) >= 6 || l.layout.second != nil || f.mapping.headerHeight.position(l, cisHeight) != cisInside {
		return
	}
	row, err := f.mapping.project(l)
	if err != nil {
		return
	}
	row.headerStyle = true
	s.pending = append(s.pending, row)
	if f.mapping.header(s.pending) == 0 {
		return
	}
	header := lines
	columns, ok := f.mapping.anchors(header, s.pending)
	if !ok {
		return
	}
	header[0].layout.header = &cisLocalHeader{columns: columns, lines: s.pending}
	f.mapping.layoutColumns = columns
}

func (m cisMapping) anchors(lines []cisLine, projected []cisTableLine) (cisBandSet, bool) {
	columns := m.layoutColumns
	if columns.count != 2 || m.offsets.count != 3 {
		return cisBandSet{}, false
	}
	for i, l := range lines {
		tokens := strings.Fields(l.layout.raw)
		cursor := 0
		index := 0
		for col, value := range projected[i].values {
			if value == "" {
				continue
			}
			for j, word := range strings.Fields(value) {
				if index >= len(tokens) || tokens[index] != word {
					return cisBandSet{}, false
				}
				offset := strings.Index(l.layout.raw[cursor:], word)
				if offset < 0 {
					return cisBandSet{}, false
				}
				cursor += offset
				if col >= 2 && j == 0 {
					base := float64(utf8.RuneCountInString(l.layout.raw[:cursor])) - 1
					delta := m.offsets.slots[col-2]
					columns.slots[col] = cisBand{base + delta.min, base + delta.max}
				}
				cursor += len(word)
				index++
			}
		}
		if index != len(tokens) {
			return cisBandSet{}, false
		}
	}
	columns.count = 5
	columns.slots[1].max = min(columns.slots[1].max, columns.slots[2].min-1)
	return columns, cisDisjoint(true, columns.active()...)
}

func (f cisText) unmarkedOverride() bool { return f.aws || f.azure || f.aiml || f.storage }

func (m cisMapping) validLocal(f cisText) bool {
	if f.unmarkedOverride() {
		if !m.pageLocal || !(m.singleTolerance > 0 && m.singleTolerance < m.adjacentMinimum) {
			return false
		}
	} else if m.singleTolerance != 0 {
		return false
	}
	if !m.pageLocal {
		return m.gaps == (cisBandSet{}) && m.offsets == (cisBandSet{}) && m.splitTolerance == 0 && m.adjacentMinimum == 0
	}
	if !(m.splitTolerance > 0 && m.splitTolerance < m.adjacentMinimum && f.baseline >= 0 && f.baseline < m.adjacentMinimum && m.adjacentMinimum < math.Inf(1)) {
		return false
	}
	if m.rowStartLeft != (cisBand{}) || m.wrapLeft != (cisBand{}) || m.bottom != (cisBand{}) || m.continuation != (cisBand{}) || m.rowGap != 0 {
		return false
	}
	for _, b := range m.offsets.active() {
		if b.min < 1 || b.max > 4 || math.Trunc(b.min) != b.min || math.Trunc(b.max) != b.max {
			return false
		}
	}
	return true
}

func (m cisMapping) localRows(cols [5][]cisLine, headerBottom float64, owners map[*cisLayout]int) ([]cisRowSpan, error) {
	if headerBottom <= 0 || len(cols[1]) == 0 {
		return nil, fmt.Errorf("missing benchmark table evidence")
	}
	return cisRowSpans(cols, cisRowRules{owners: owners, headerBottom: headerBottom, tolerance: m.centerTolerance, containment: m.containmentTolerance, gaps: m.gaps, splitTolerance: m.splitTolerance}, nil)
}
