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
	grid        *cisGridLine
	kind        cisBlockKind
	style       cisStyle
	label       string
	list        bool
	ociAudit    bool
	v7Marked    bool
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
	if l.layout != nil && l.layout.second != nil && (!mapping || match.header) {
		return fmt.Errorf("unexpected benchmark split")
	}
	ordinary := !table && !mapping
	if !ordinary && (style.marker || style.inline || style.wrap || style.isolated) {
		return fmt.Errorf("unexpected benchmark table style")
	}
	if style.marker && len(l.fragments) == 2 {
		payload := l.fragments[1]
		l.block, l.index = payload.block, payload.index
	}
	result := cisOwnership{style: style, mappingCell: match.mapping}
	if ordinary && style.kind == cisProse {
		result.list = cisListItem(l.text)
		if result.list {
			*listBlock = l.block
		}
	}
	eligible := ordinary && l.block != *listBlock && strings.HasSuffix(l.text, ":") && (l.index == 0 || f == nil)
	if eligible && style.labelConflict {
		return fmt.Errorf("mixed benchmark label style")
	}
	label := eligible && style.label
	if label && f != nil && f.oci && cisOCIAuditLine(*l) {
		result.ociAudit = true
		label = false
	}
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
	if f != nil && f.azureWords() && kind == cisProse && !cisAzureTokens(*l) {
		return fmt.Errorf("invalid benchmark prose tokens")
	}
	if (style.marker || style.inline || style.wrap) && (kind != cisProse || style.wrap && result.list) {
		return fmt.Errorf("invalid benchmark inline owner")
	}
	if style.isolated {
		if kind != cisLiteral || !cisAzureLargeGrid().validLine(*l) {
			return fmt.Errorf("invalid benchmark large literal")
		}
	} else if kind == cisLiteral {
		var ok bool
		result.grid, ok = f.grid.match(*l, f.aws)
		if !ok {
			return fmt.Errorf("invalid benchmark literal grid")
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

type cisBlockPage struct {
	geometry                cisGeometry
	checkedRows             []cisRowSpan
	state                   *cisBlockState
	m                       cisMain
	f                       *cisText
	bands                   []cisTableBand
	previous, active        *cisTableBand
	listBlock, mappingStart int
	data                    bool
	repeated                bool
	scan                    cisHeaderScan
}

func (s *cisBlockState) begin(page int, m cisMain, f *cisText) *cisBlockPage {
	b := &cisBlockPage{state: s, m: m, f: f, bands: s.regions[page], previous: s.previous, listBlock: -1, mappingStart: -1}
	s.opening = nil
	s.openingLines = 0
	s.previous = nil
	delete(s.regions, page)
	return b
}

func (b *cisBlockPage) advance(lines []cisLine) error {
	i := len(lines) - 1
	l := &lines[i]
	style, err := cisStyleKind(*l, b.m, b.f)
	if err != nil {
		return err
	}
	opener := i == 0 && style.kind == cisHeading
	if i == 0 && b.previous != nil && !opener {
		if len(b.bands) == 0 || !b.bands[0].continued || b.previous.page+1 != l.page || b.bands[0].vertical.position(*l, cisVertical) != cisInside || b.previous.columns != b.bands[0].columns || !slices.Equal(b.previous.header, b.bands[0].header) {
			return fmt.Errorf("missing benchmark continuation evidence")
		}
	}
	if b.active != nil && b.active.vertical.position(*l, cisVertical) == cisAfter {
		if !b.data {
			return fmt.Errorf("empty benchmark table")
		}
		b.active = nil
	}
	start := false
	if b.active == nil && len(b.bands) > 0 && b.bands[0].vertical.position(*l, cisVertical) != cisBefore {
		b.active = &b.bands[0]
		b.bands = b.bands[1:]
		if b.active.continued && (i != 0 || b.previous == nil) {
			return fmt.Errorf("unverified benchmark table continuation")
		}
		start, b.data = true, false
	}
	if b.active != nil && b.active.vertical.position(*l, cisVertical) != cisInside {
		return fmt.Errorf("straddling benchmark table line")
	}
	if b.mappingStart < 0 && b.f != nil && (i == 0 && (b.state.pendingMapping || b.state.mapping != nil && !opener) || i > 0 && lines[i-1].label == "CIS Controls:") {
		b.mappingStart = i
		b.repeated = i == 0 && b.state.mapping != nil
	}
	if b.mappingStart >= 0 {
		if b.active != nil || style.kind == cisHeading {
			return fmt.Errorf("ambiguous benchmark line ownership")
		}
		b.scan.styles = append(b.scan.styles, style)
		if b.f.mapping.pageLocal && b.f.mapping.layoutColumns.count == 2 {
			b.scan.advance(lines[b.mappingStart:], b.f)
		}
		return nil
	}
	if err = cisOwnLine(l, style, b.f, cisTableMatch{band: b.active, start: start}, &b.listBlock); err != nil {
		return err
	}
	if l.kind == cisTableRow && l.role == cisRowCell {
		b.data = true
	}
	return nil
}

func (s *cisBlockState) ownBlocks(lines []cisLine, m cisMain, f *cisText, top cisBand) error {
	b := s.begin(lines[0].page, m, f)
	for i := range lines {
		if err := b.advance(lines[:i+1]); err != nil {
			return err
		}
	}
	return b.finish(lines, top)
}

func (b *cisBlockPage) finish(lines []cisLine, top cisBand) error {
	s, m, f, mappingStart := b.state, b.m, b.f, b.mappingStart
	if mappingStart >= 0 {
		data := lines[mappingStart:]
		if b.checkedRows != nil {
			data = data[:len(b.scan.pending)]
		}
		mapping, n, err := f.mapping.classify(data, b.scan.styles, b.repeated)
		if err != nil {
			return err
		}
		for i := range data {
			match := cisTableMatch{mapping: &mapping[i], header: i < n, repeated: b.repeated}
			if err := cisOwnLine(&data[i], b.scan.styles[i], f, match, &b.listBlock); err != nil {
				return err
			}
		}
	}
	if b.active != nil {
		if !b.data {
			return fmt.Errorf("empty benchmark table")
		}
		if !b.active.closed {
			s.previous = b.active
		}
	}
	if len(b.bands) != 0 {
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
		rows := b.checkedRows
		if rows == nil {
			var err error
			rows, err = f.mapping.rows(lines[mappingStart:], s.lastMapping())
			if err != nil {
				return err
			}
		}
		if f.storage {
			groups, ok := cisStorageMembership(rows, lines[mappingStart].page)
			if !ok || b.repeated {
				return fmt.Errorf("invalid benchmark Controls versions")
			}
			lines[mappingStart].layout.header.groups = groups
		}
		if f.mapping.pageLocal {
			lines[mappingStart].v7Marked = cisV7Marked(rows)
		}
		s.mapping = rows
	}
	if f != nil && f.azureWords() && !f.azureBands.validPage(lines, m) {
		return fmt.Errorf("invalid benchmark style continuation")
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
