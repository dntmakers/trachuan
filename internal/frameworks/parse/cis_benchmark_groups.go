package parse

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

type cisLayoutCells [5]string

func (m cisMapping) slots(raw string) (cisLayoutCells, bool) {
	var cells cisLayoutCells
	bands := m.layoutColumns.active()
	if len(bands) != len(cells) {
		return cells, false
	}
	var starts [5]int
	slot, pos, previous := 0, 0, -1
	for i, r := range raw {
		if r == ' ' {
			previous = -1
			pos++
			continue
		}
		for slot < len(bands) && float64(pos) > bands[slot].max {
			slot++
		}
		if slot == len(bands) || !bands[slot].has(float64(pos)) || previous >= 0 && previous != slot {
			return cells, false
		}
		if slot >= 2 && (r != m.mark || cells[slot] != "") {
			return cells, false
		}
		if cells[slot] == "" {
			starts[slot] = i
		}
		cells[slot] = raw[starts[slot] : i+utf8.RuneLen(r)]
		previous = slot
		pos++
	}
	return cells, true
}

func (m cisMapping) splitShape(first, second cisLayout) bool {
	if second.blanks != 0 {
		return false
	}
	a, ok := m.slots(first.raw)
	if !ok || a[1] == "" || a[2] != "" || a[3] != "" || a[4] != "" {
		return false
	}
	b, ok := m.slots(second.raw)
	return ok && b[0] == "" && b[1] == "" && (b[2] != "" || b[3] != "" || b[4] != "")
}

func (m cisMapping) agree(layout *cisLayout, cell *cisTableLine) error {
	invalid := func() error { return fmt.Errorf("invalid benchmark Controls layout") }
	if layout == nil {
		return invalid()
	}
	cells, ok := m.slots(layout.raw)
	if !ok {
		return invalid()
	}
	if second := layout.second; second != nil {
		marks, ok := m.slots(second.raw)
		if !ok {
			return invalid()
		}
		copy(cells[2:], marks[2:])
	}
	for i, text := range cell.values {
		if i >= 2 && text != "" && text != string(m.mark) || !cisSameCharacters(cells[i], text) {
			return invalid()
		}
	}
	return nil
}

func cisGroup(lines []cisLine, remaining int) ([]cisLine, cisBand) {
	var span cisBand
	n := 0
	for n < len(lines) && remaining > 0 {
		c := lines[n]
		if n == 0 {
			span = cisBand{c.ymin, c.ymax}
		} else {
			span.min = min(span.min, c.ymin)
			span.max = max(span.max, c.ymax)
		}
		remaining -= len(c.text) - strings.Count(c.text, " ")
		n++
	}
	if remaining != 0 || n == 0 {
		return nil, cisBand{}
	}
	return lines[:n:n], span
}

func (f cisText) common(cells []cisLine, span cisBand) bool {
	for _, c := range cells {
		if !cisCentered(c.pciBox, span, f.baseline) {
			return false
		}
	}
	return len(cells) > 0
}

func (f cisText) splitLimit() float64 {
	if f.mapping.pageLocal {
		return f.mapping.splitTolerance
	}
	return f.baseline
}

func (f cisText) controlCandidate(cells []cisLine, span cisBand, raw []cisLayout) bool {
	if len(cells) == 0 {
		return false
	}
	layout := cisLayout{raw: raw[0].raw}
	combined := layout.raw
	if len(raw) == 2 {
		f.baseline = f.splitLimit()
		layout.second = &raw[1]
		combined += " " + raw[1].raw
	} else if f.aws {
		slots, ok := f.mapping.slots(layout.raw)
		if !ok {
			return false
		}
		if slots[0] != "" && slots[1] != "" && slots[2] == "" && slots[3] == "" && slots[4] == "" {
			f.baseline = f.mapping.singleTolerance
		}
	}
	for _, c := range cells {
		for _, w := range c.words {
			if !cisCentered(w.pciBox, span, f.baseline) {
				return false
			}
		}
	}
	merged, err := f.alignLines(cells, []cisLayout{{raw: combined}})
	if err != nil || len(merged) != 1 {
		return false
	}
	projected, err := f.mapping.project(merged[0])
	return err == nil && f.mapping.agree(&layout, &projected) == nil
}

func (f cisText) group(lines []cisLine, raw []cisLayout, body, controls bool) ([]cisLine, cisBand, int) {
	size := len(raw[0].raw) - strings.Count(raw[0].raw, " ")
	one, first := cisGroup(lines, size)
	if body && (!f.mapping.pageLocal || controls) && len(raw) > 1 && f.mapping.splitShape(raw[0], raw[1]) {
		cells, span := cisGroup(lines, size+len(raw[1].raw)-strings.Count(raw[1].raw, " "))
		if f.controlCandidate(cells, span, raw[:2]) {
			if len(one) > 0 && !f.common(cells, span) && f.controlCandidate(one, first, raw[:1]) {
				rest, second := cisGroup(cells[len(one):], len(raw[1].raw)-strings.Count(raw[1].raw, " "))
				if f.controlCandidate(rest, second, raw[1:2]) {
					return nil, cisBand{}, 0
				}
			}
			return cells, span, 2
		}
	}
	if controls && !f.controlCandidate(one, first, raw[:1]) {
		return nil, cisBand{}, 0
	}
	return one, first, 1
}
