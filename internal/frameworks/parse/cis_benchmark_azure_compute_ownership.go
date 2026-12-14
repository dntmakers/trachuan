package parse

import "fmt"

func (s cisSummary) witnessedChecklist(lines []cisLine, cols [5][]cisLine, spans []cisRowSpan) bool {
	if len(lines) == 0 {
		return false
	}
	for _, l := range lines {
		if !cisAzureTokens(l) || l.page != lines[0].page {
			return false
		}
	}
	if s.storage {
		for _, span := range spans {
			if span.row.Assessment != "" && len(span.values[1]) < 2 {
				return false
			}
		}
		return true
	}
	if lines[0].page != 425 {
		return true
	}
	if len(spans) < 17 || len(cols[0]) < 17 {
		return false
	}
	for i, w := range []struct {
		id                 string
		layout             int
		top, bottom, right float64
	}{
		{"5", 53, 667.48, 680.86, 284.408},
		{"6", 55, 696.396, 709.776, 323.876},
		{"7", 57, 725.196, 738.576, 378.536},
	} {
		span := spans[14+i]
		id := cols[0][14+i]
		if span.row.ID != w.id || span.row.Assessment != "" || len(span.values[1]) != 1 || id.text != w.id || id.layout.physical != w.layout || id.pciBox != (pciBox{76.224, w.top, 82.896, w.bottom}) {
			return false
		}
		found := false
		for _, title := range cols[1] {
			if title.layout == id.layout && title.pciBox == (pciBox{160.46, w.top, w.right, w.bottom}) {
				found = true
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func (w cisComputeWitness) neighbors(lines []cisLine, i int) bool {
	if i < 1 || i+1 >= len(lines) {
		return false
	}
	prev, l, next := lines[i-1], lines[i], lines[i+1]
	blanks := 3
	if w.midpage() {
		blanks = 1
	}
	if l.layout.blanks != blanks || prev.layout.physical != w.layout-blanks-1 || next.layout.physical != w.layout+1 || next.layout.blanks != 0 {
		return false
	}
	if prev.pciBox != w.previous || prev.block != w.block-1 || prev.index != w.previousLine || next.pciBox != w.following || next.block != w.block+1 || next.index != 0 {
		return false
	}
	for _, line := range []cisLine{prev, next} {
		if line.page != w.page || line.kind != cisProse || !line.style.proportional || line.style.inline || line.joined || len(line.fragments) != 1 || line.fragments[0].block != line.block || line.fragments[0].index != line.index || !cisAzureTokens(line) {
			return false
		}
	}
	if next.list || prev.list != w.midpage() || prev.style.marker != w.midpage() || prev.style.wide {
		return false
	}
	return !w.midpage() || prev.fragments[0].count == 1 && len(prev.words) == 2 && prev.words[1].ymin == 498.49 && prev.words[1].ymax == 511.87
}

func cisComputeSectionFive(lines []cisLine) bool {
	pos := 0
	for block, count := range []int{1, 3, 6, 4, 2, 1, 1, 1, 1, 1} {
		for index := range count {
			if pos == len(lines) {
				return false
			}
			l := lines[pos]
			layout := [...]int{1, 2, 5, 11, 15, 20, 21, 23, 25, 27}[block] + index
			if l.page != 332 || l.block != block+1 || l.index != index || l.kind != cisProse || l.layout.physical != layout {
				return false
			}
			pos++
		}
	}
	return pos == len(lines)
}

func (w cisComputeWitness) consume(lines []cisLine, i int, owner *cisBodyHeading, m cisMain) (*cisBodyHeading, error) {
	invalid := func() (*cisBodyHeading, error) { return nil, fmt.Errorf("invalid benchmark heading owner") }
	l := lines[i]
	if owner.ID != w.owner || owner.Assessment != "" || owner.Profile || l.page != w.page || l.layout.physical != w.layout || !w.neighbors(lines, i) {
		return invalid()
	}
	if !w.midpage() {
		if l.kind != cisProse || l.list {
			return invalid()
		}
		return nil, nil
	}
	if owner.Page != 332 || !cisComputeSectionFive(owner.lines) {
		return invalid()
	}
	h, n, err := m.heading(lines[i:], cisBand{w.box.ymin, w.box.ymin})
	if err != nil || n != 1 || h.ID != "6" || h.Assessment != "" {
		return invalid()
	}
	return &h, nil
}

func (f cisText) sectionOwners(rows []cisChecklistRow, heads []cisBodyHeading) bool {
	if len(rows) != len(heads) {
		return false
	}
	titles := make(map[string]bool, len(rows))
	for _, r := range rows {
		titles[cisComputeTitle(r.Title)] = true
	}
	found := false
	for i, h := range heads {
		if rows[i].ID != h.ID || rows[i].Assessment != h.Assessment {
			return false
		}
		if f.compute && h.ID == "6" {
			if found || !cisComputeSequence(heads, i) || len(h.lines) == 0 || h.lines[len(h.lines)-1].page != 333 {
				return false
			}
			found = true
		}
		for _, l := range h.lines {
			if l.style.computeWitness != 0 && (rows[i].Assessment != "" || titles[cisComputeTitle(l.text)]) {
				return false
			}
		}
	}
	return !f.compute || found
}
