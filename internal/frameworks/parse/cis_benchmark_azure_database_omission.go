package parse

import "strings"

func cisDatabaseChecklist(lines []cisLine, spans []cisRowSpan, owners map[*cisLayout]int) bool {
	if len(lines) == 0 {
		return false
	}
	page := lines[0].page
	for _, l := range lines {
		if l.page != page || !cisAzureTokens(l) {
			return false
		}
	}
	for _, w := range [...]struct {
		page, row, first, last int
		id                     string
		assessed               bool
	}{
		{199, 14, 51, 53, "9.8", true}, {199, 15, 55, 57, "9.9", true}, {200, 0, 3, 3, "10", false},
	} {
		if page != w.page {
			for _, span := range spans {
				if span.row.ID == w.id {
					return false
				}
			}
			continue
		}
		if w.row >= len(spans) {
			return false
		}
		row := spans[w.row].row
		if row.ID != w.id || row.Page != w.page || (row.Assessment != "") != w.assessed {
			return false
		}
		next := w.first
		for _, l := range lines {
			if owners[l.layout] == w.row {
				if l.layout.physical != next {
					return false
				}
				next++
			}
		}
		if next != w.last+1 {
			return false
		}
	}
	return true
}

func cisDatabaseOmission(rows []cisChecklistRow, heads []cisBodyHeading) bool {
	for i, id := range [...]string{"9.8", "9.9", "10"} {
		h, r := heads[i], rows[i]
		if h.ID != id || h.Page != [3]int{186, 190, 191}[i] || r.Page != [3]int{199, 199, 200}[i] || h.Profile != (i < 2) || (h.Assessment != "") != h.Profile {
			return false
		}
	}
	lines := heads[1].lines
	positions := [...]int{2, 4, 6, 7, 8, 10, 12, 13, 14, 16, 17, 18, 20, 21, 22, 24}
	if len(lines) != len(positions) {
		return false
	}
	for i, n := range positions {
		l := lines[i]
		if l.page != 190 || l.layout == nil || l.layout.physical != n || l.exclusion != "" || strings.TrimSpace(l.text) == "" {
			return false
		}
		blanks := 0
		if i > 0 && n != 24 {
			blanks = n - positions[i-1] - 1
		}
		if l.layout.blanks != blanks {
			return false
		}
		second := l.layout.second
		if (second != nil) != (n == 22) || second != nil && (second.physical != 23 || second.blanks != 0 || second.second != nil || strings.TrimSpace(second.raw) == "") {
			return false
		}
		if n >= 12 {
			role := cisRowCell
			if n <= 14 {
				role = cisHeader
			}
			if l.kind != cisMappingRow || l.role != role {
				return false
			}
			continue
		}
		block, index, count := [6]int{1, 2, 3, 4, 4, 5}[i], 0, 1
		if block == 4 {
			index, count = n-7, 2
		}
		if l.block != block || l.index != index || l.joined || len(l.fragments) != 1 || l.fragments[0] != (cisFragment{block, index, count, len(l.words)}) || l.role != cisNoTable || !cisAzureTokens(l) {
			return false
		}
		switch n {
		case 4:
			if l.kind != cisProse || !l.list || !l.style.marker || l.style.wide {
				return false
			}
		case 7, 8:
			if l.kind != cisProse || !l.list || !l.style.proportional {
				return false
			}
		default:
			if l.kind != cisLabel {
				return false
			}
		}
	}
	return true
}
