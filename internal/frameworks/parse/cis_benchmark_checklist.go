package parse

import (
	"fmt"
	"strings"
)

type cisSummary struct {
	compute, database, storage            bool
	adjacentMinimum                       float64
	headerTolerance, containmentTolerance float64
	pageLocal                             bool
	gaps                                  cisBandSet
	rowStartLeft, wrapLeft                cisBand
	bottom, continuation                  cisBand
	id, title, yes, no                    cisBand
	yesHeader, noHeader                   cisBand
	firstHeader, header                   cisBand
	centerTolerance, wrapGap              float64
}

func cisChecklist(pages [][]cisLine, g cisGeometry, s cisSummary) ([]cisChecklistRow, error) {
	if len(pages) == 0 {
		return nil, fmt.Errorf("invalid benchmark summary region")
	}
	var result []cisRowSpan
	crossing := false
	for i, lines := range pages {
		band := s.header
		if i == 0 {
			if !g.opener(lines[0], "Appendix: Summary Table") {
				return nil, fmt.Errorf("missing benchmark summary")
			}
			lines = lines[1:]
			band = s.firstHeader
		}
		n := 0
		for n < len(lines) && band.position(lines[n], cisVertical) == cisInside {
			n++
		}
		if s.ambiguousHeader(lines[:n]) {
			return nil, fmt.Errorf("invalid benchmark header bands")
		}
		if !s.validHeader(lines[:n]) {
			return nil, fmt.Errorf("invalid benchmark summary header")
		}
		var previous *cisRowSpan
		if !s.pageLocal && len(result) > 0 {
			previous = &result[len(result)-1]
		}
		spans, err := s.rows(lines[n:], band.max, previous)
		if err != nil {
			return nil, err
		}
		if previous != nil && s.bottom.has(previous.bottom) {
			result = result[:len(result)-1]
		}
		result = append(result, spans...)
		crossing = crossing || s.crossesHeader(lines[n:])
	}
	if s.headerPinned() && !crossing {
		return nil, fmt.Errorf("invalid benchmark header bands")
	}
	last := &result[len(result)-1]
	if s.bottom.has(last.bottom) {
		if err := cisValidateRow(last, true); err != nil {
			return nil, err
		}
	}
	rows := cisChecklistRows(result)
	seen := make(map[string]bool)
	for _, row := range rows {
		if seen[row.ID] {
			return nil, fmt.Errorf("duplicate benchmark checklist row")
		}
		seen[row.ID] = true
	}
	return rows, nil
}

func (s cisSummary) headerPinned() bool {
	return s.yesHeader != (cisBand{}) || s.noHeader != (cisBand{})
}

func (s cisSummary) validateHeaderBands() error {
	if s.headerPinned() && (s.database || !s.yesHeader.contains(s.yes.min, s.yes.max) || !s.noHeader.contains(s.no.min, s.no.max)) {
		return fmt.Errorf("invalid benchmark header bands")
	}
	return nil
}

func (s cisSummary) ambiguousHeader(lines []cisLine) bool {
	if !s.headerPinned() {
		return false
	}
	for _, l := range lines {
		for _, w := range l.words {
			if w.xmin >= s.id.min && w.xmax <= s.title.max && w.xmin >= s.yesHeader.min && w.xmax <= s.noHeader.max {
				return true
			}
		}
	}
	return false
}

func (s cisSummary) crossesHeader(lines []cisLine) bool {
	for _, l := range lines {
		for _, w := range l.words {
			if s.title.contains(w.xmin, w.xmax) && w.xmax > s.yesHeader.min {
				return true
			}
		}
	}
	return false
}

func (s cisSummary) validHeader(lines []cisLine) bool {
	var left, right []string
	if s.headerPinned() {
		s.yes, s.no = s.yesHeader, s.noHeader
	}
	rightEdge := s.no.max
	if s.database {
		rightEdge = cisDatabaseChecklistRight
	}
	var yes, no pciBox
	var above float64
	for _, l := range lines {
		for _, w := range l.words {
			box := w.pciBox
			switch {
			case box.xmin >= s.id.min && box.xmax <= s.title.max:
				left = append(left, w.Text)
			case w.Text == "Yes" && yes.ymax == 0 && s.yes.contains(box.xmin, box.xmax):
				yes = box
			case w.Text == "No" && no.ymax == 0 && s.no.contains(box.xmin, box.xmax):
				no = box
			case box.xmin >= s.yes.min && box.xmax <= rightEdge:
				right = append(right, w.Text)
				above = max(above, box.ymax)
			default:
				return false
			}
		}
	}
	span := cisBand{min(yes.ymin, no.ymin), max(yes.ymax, no.ymax)}
	tolerance := s.centerTolerance
	if s.pageLocal {
		tolerance = s.headerTolerance
	}
	return strings.Join(left, " ") == "CIS Benchmark Recommendation" && strings.Join(right, " ") == "Set Correctly" && above <= span.min && cisCentered(yes, span, tolerance) && cisCentered(no, span, tolerance)
}

func (s cisSummary) columns(lines []cisLine) ([5][]cisLine, error) {
	var cols [5][]cisLine
	for _, l := range lines {
		var cells [4]cisLine
		var parts [4][]string
		for _, word := range l.words {
			box := word.pciBox
			col := -1
			for j, band := range [...]cisBand{s.id, s.title, s.yes, s.no} {
				if band.contains(box.xmin, box.xmax) {
					col = j
					break
				}
			}
			if col < 0 {
				return cols, fmt.Errorf("crossing benchmark checklist cell")
			}
			cell := &cells[col]
			if len(parts[col]) == 0 {
				*cell = cisLine{pciBox: box, page: l.page, layout: l.layout}
			} else {
				cell.xmax = box.xmax
				cell.ymin = min(cell.ymin, box.ymin)
				cell.ymax = max(cell.ymax, box.ymax)
			}
			parts[col] = append(parts[col], word.Text)
		}
		for j, words := range parts {
			if len(words) == 0 {
				continue
			}
			cell := cells[j]
			cell.text = strings.Join(words, " ")
			cols[j] = append(cols[j], cell)
		}
	}
	return cols, nil
}

func (s cisSummary) rows(lines []cisLine, headerBottom float64, previous *cisRowSpan) ([]cisRowSpan, error) {
	cols, err := s.columns(lines)
	if err != nil {
		return nil, err
	}
	if s.pageLocal {
		var owners map[*cisLayout]int
		if s.database {
			owners = make(map[*cisLayout]int, len(lines))
		}
		spans, err := cisRowSpans(cols, cisRowRules{owners: owners, gaps: s.gaps, checklist: true, headerBottom: headerBottom, tolerance: s.centerTolerance, containment: s.containmentTolerance}, nil)
		if err == nil && ((s.compute || s.storage) && !s.witnessedChecklist(lines, cols, spans) || s.database && !cisDatabaseChecklist(lines, spans, owners)) {
			return nil, fmt.Errorf("invalid benchmark checklist evidence")
		}
		return spans, err
	}
	return cisRowSpans(cols, cisRowRules{rowStartLeft: s.rowStartLeft, wrapLeft: s.wrapLeft, checklist: true, headerBottom: headerBottom, gap: s.wrapGap, tolerance: s.centerTolerance, bottom: s.bottom, continuation: s.continuation}, previous)
}

func cisChecklistRows(spans []cisRowSpan) []cisChecklistRow {
	rows := make([]cisChecklistRow, len(spans))
	for i, span := range spans {
		rows[i] = span.row
	}
	return rows
}
