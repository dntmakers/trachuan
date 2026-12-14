package parse

import (
	"fmt"
	"slices"
	"strings"
)

type cisBlockKind uint8

const (
	cisProse cisBlockKind = iota
	cisHeading
	cisLabel
	cisLiteral
	cisTableRow
	cisMappingRow
)

type cisTableRole uint8

const (
	cisNoTable cisTableRole = iota
	cisHeader
	cisRepeatedHeader
	cisRowCell
)

type cisOwnership struct {
	kind        cisBlockKind
	style       cisStyle
	label       string
	list        bool
	role        cisTableRole
	exclusion   string
	mappingCell *cisTableLine
}

type cisTableMatch struct {
	band             *cisTableBand
	start            bool
	mapping          *cisTableLine
	header, repeated bool
}

type cisBlockState struct {
	opening        *cisBodyHeading
	openingLines   int
	pendingMapping bool
	mapping        []cisRowSpan
	previous       *cisTableBand
	regions        map[int][]cisTableBand
}

func (s *cisBlockState) lastMapping() *cisRowSpan {
	if len(s.mapping) == 0 {
		return nil
	}
	return &s.mapping[len(s.mapping)-1]
}

func (s *cisBlockState) finishMapping(f *cisText) error {
	if last := s.lastMapping(); last != nil && f.mapping.bottom.has(last.bottom) {
		return cisValidateRow(last, false)
	}
	return nil
}

func cisOwnLine(l *cisLine, style cisStyle, f *cisText, match cisTableMatch, listBlock *int) error {
	table, mapping := match.band != nil, match.mapping != nil
	ordinary := !table && !mapping
	result := cisOwnership{style: style, mappingCell: match.mapping}
	if ordinary && style.kind == cisProse {
		result.list = cisListItem(l.text)
		if result.list {
			*listBlock = l.block
		}
	}
	label := ordinary && style.label && l.block != *listBlock && strings.HasSuffix(l.text, ":") && (l.index == 0 || f == nil)
	choices := [...]bool{
		cisHeading:    style.kind == cisHeading,
		cisTableRow:   table,
		cisMappingRow: mapping,
		cisLiteral:    ordinary && style.kind == cisLiteral,
		cisLabel:      label,
		cisProse:      ordinary && style.kind == cisProse && !label,
	}
	var kind cisBlockKind
	count := 0
	for k, match := range choices {
		if match {
			kind = cisBlockKind(k)
			count++
		}
	}
	if count != 1 {
		return fmt.Errorf("ambiguous benchmark line ownership")
	}
	if kind == cisLiteral {
		if err := f.checkGrid(*l); err != nil {
			return err
		}
	}
	if kind == cisLabel {
		result.label = l.text
	}
	if table {
		columns, ok := match.band.project(*l)
		if !ok {
			return fmt.Errorf("invalid benchmark table cell")
		}
		match.header = slices.Equal(columns, match.band.header)
		match.repeated = match.band.continued
		if match.header && !match.start || !match.header && match.start && !match.repeated {
			return fmt.Errorf("invalid benchmark table header")
		}
	}
	switch {
	case match.header && match.repeated:
		result.role = cisRepeatedHeader
		result.exclusion = "repeated table header"
		if mapping {
			result.exclusion = "repeated Controls header"
		}
	case match.header:
		result.role = cisHeader
	case table || mapping:
		result.role = cisRowCell
	}
	result.kind = kind
	l.cisOwnership = result
	return nil
}

func (s *cisBlockState) ownBlocks(lines []cisLine, m cisMain, f *cisText, top cisBand) error {
	s.opening = nil
	page := lines[0].page
	bands := s.regions[page]
	delete(s.regions, page)
	listBlock, mappingStart := -1, -1
	previous := s.previous
	s.previous = nil
	var active *cisTableBand
	var data bool
	styles := make([]cisStyle, len(lines))
	for i := range lines {
		style, err := cisStyleKind(lines[i], m, f)
		if err != nil {
			return err
		}
		styles[i] = style
	}
	var mapping []cisTableLine
	var headerLines int
	var repeated bool
	for i := range lines {
		l, style := &lines[i], styles[i]
		opener := i == 0 && style.kind == cisHeading
		if i == 0 && previous != nil && !opener {
			if len(bands) == 0 || !bands[0].continued || previous.page+1 != page || bands[0].vertical.position(*l, cisVertical) != cisInside || previous.columns != bands[0].columns || !slices.Equal(previous.header, bands[0].header) {
				return fmt.Errorf("missing benchmark continuation evidence")
			}
		}
		if active != nil && active.vertical.position(*l, cisVertical) == cisAfter {
			if !data {
				return fmt.Errorf("empty benchmark table")
			}
			active = nil
		}
		start := false
		if active == nil && len(bands) > 0 && bands[0].vertical.position(*l, cisVertical) != cisBefore {
			active = &bands[0]
			bands = bands[1:]
			if active.continued && (i != 0 || previous == nil) {
				return fmt.Errorf("unverified benchmark table continuation")
			}
			start, data = true, false
		}
		if active != nil && active.vertical.position(*l, cisVertical) != cisInside {
			return fmt.Errorf("straddling benchmark table line")
		}
		if mappingStart < 0 && f != nil && (i == 0 && (s.pendingMapping || s.mapping != nil && !opener) || i > 0 && lines[i-1].label == "CIS Controls:") {
			mappingStart = i
			repeated = i == 0 && s.mapping != nil
			var err error
			mapping, headerLines, err = f.mapping.classify(lines[i:], styles[i:], repeated)
			if err != nil {
				return err
			}
		}
		match := cisTableMatch{band: active, start: start}
		if mappingStart >= 0 {
			match.mapping = &mapping[i-mappingStart]
			match.header = i-mappingStart < headerLines
			match.repeated = repeated
		}
		if err := cisOwnLine(l, style, f, match, &listBlock); err != nil {
			return err
		}
		if l.kind == cisTableRow && l.role == cisRowCell {
			data = true
		}
	}
	if active != nil {
		if !data {
			return fmt.Errorf("empty benchmark table")
		}
		if !active.closed {
			s.previous = active
		}
	}
	if len(bands) != 0 {
		return fmt.Errorf("unmatched benchmark table band")
	}
	if lines[0].kind == cisHeading {
		h, n, err := m.heading(lines, top)
		if err != nil {
			return err
		}
		if err := s.finishMapping(f); err != nil {
			return err
		}
		s.opening, s.openingLines = &h, n
		s.mapping = nil
	}
	if mappingStart >= 0 {
		rows, err := f.mapping.rows(lines[mappingStart:], s.lastMapping())
		if err != nil {
			return err
		}
		s.mapping = rows
	}
	s.pendingMapping = lines[len(lines)-1].label == "CIS Controls:"
	return nil
}

func (b cisTableBand) project(l cisLine) ([]string, bool) {
	bands := b.columns.active()
	if len(bands) < 2 || len(b.header) != len(bands) || slices.Contains(b.header, "") {
		return nil, false
	}
	words := make([][]string, len(bands))
	for _, w := range l.words {
		index, ok := slices.BinarySearchFunc(bands, w.xmin, func(band cisBand, x float64) int {
			if band.max < x {
				return -1
			}
			if band.min > x {
				return 1
			}
			return 0
		})
		if !ok || !bands[index].has(w.xmax) {
			return nil, false
		}
		words[index] = append(words[index], w.Text)
	}
	values := make([]string, len(words))
	for i, v := range words {
		values[i] = strings.Join(v, " ")
	}
	return values, true
}
