package parse

import (
	"fmt"
	"math"
	"strings"
	"unicode"
)

func cisCentered(cell pciBox, span cisBand, tolerance float64) bool {
	return math.Abs((cell.ymin+cell.ymax)-(span.min+span.max))/2 <= tolerance
}

type cisRowSpan struct {
	top, bottom float64
	values      [5][]cisRowValue
	row         cisChecklistRow
}

func (s *cisRowSpan) add(col int, l cisLine) {
	s.top = min(s.top, l.ymin)
	s.bottom = max(s.bottom, l.ymax)
	s.values[col] = append(s.values[col], cisRowValue{l.text, l.page})
}

type cisRowValue struct {
	text string
	page int
}

type cisRowPage struct {
	leading *cisRowSpan
	rows    []cisRowSpan
}

type cisRowRules struct {
	skipContainment        bool
	owners                 map[*cisLayout]int
	containment            float64
	gaps                   cisBandSet
	splitTolerance         float64
	headerless             bool
	noBlankRows            bool
	rowStartLeft, wrapLeft cisBand
	headerBottom           float64
	checklist              bool
	gap, tolerance         float64
	bottom, continuation   cisBand
}

func cisRowSpans(cols [5][]cisLine, rules cisRowRules, previous *cisRowSpan) ([]cisRowSpan, error) {
	fragments, err := cisPartitionRows(cols, rules)
	if err != nil {
		return nil, err
	}
	rows, err := cisAssembleRows(previous, fragments, rules)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		if i == len(rows)-1 && rules.bottom.has(rows[i].bottom) {
			break
		}
		if err := cisValidateRow(&rows[i], rules.checklist); err != nil {
			return nil, err
		}
	}
	return rows, nil
}

func cisPartitionRows(cols [5][]cisLine, rules cisRowRules) (cisRowPage, error) {
	fail := func() (cisRowPage, error) { return cisRowPage{}, fmt.Errorf("ambiguous benchmark row ownership") }
	local := rules.gaps.count == 2
	if !local && !cisDisjoint(false, rules.rowStartLeft, rules.wrapLeft) {
		return fail()
	}
	var bounds []cisBand
	owners := rules.owners
	if owners == nil {
		owners = make(map[*cisLayout]int)
	}
	leading := false
	for i, l := range cols[1] {
		if i > 0 && l.ymin <= cols[1][i-1].ymax {
			return fail()
		}
		if local {
			if l.layout == nil {
				return fail()
			}
			start := i == 0
			if i > 0 {
				prev := cols[1][i-1]
				gap := l.ymin - prev.ymax
				span := cisBand{prev.ymin, l.ymax}
				start = rules.gaps.slots[1].has(gap)
				if start == rules.gaps.slots[0].has(gap) || cisCentered(prev.pciBox, span, rules.splitTolerance) && cisCentered(l.pciBox, span, rules.splitTolerance) {
					return fail()
				}
			}
			if start {
				bounds = append(bounds, cisBand{l.ymin, l.ymax})
			} else {
				bounds[len(bounds)-1].max = l.ymax
			}

			continue
		}
		switch {
		case rules.rowStartLeft.has(l.xmin):
			bounds = append(bounds, cisBand{l.ymin, l.ymax})
		case rules.wrapLeft.has(l.xmin):
			if i == 0 {
				leading = true
				bounds = append(bounds, cisBand{l.ymin, l.ymax})
				continue
			}
			last := &bounds[len(bounds)-1]
			if l.ymin-last.max > rules.gap {
				return fail()
			}
			last.max = l.ymax
		default:
			return cisRowPage{}, fmt.Errorf("unknown benchmark row indentation")
		}
	}
	var page cisRowPage
	var prefix cisRowSpan
	prefix.top = math.Inf(1)
	var marks []pciBox
	own := func(l cisLine, id int) bool {
		if l.layout == nil {
			return !local
		}
		if !local && l.layout.second == nil {
			return true
		}
		if prev, exists := owners[l.layout]; exists {
			return prev == id
		}
		owners[l.layout] = id
		return true
	}
	if !leading && !local {
		for col, lines := range cols {
			for len(lines) > 0 && (len(bounds) == 0 || lines[0].ymax < bounds[0].min) {
				l := lines[0]
				if l.ymin <= rules.headerBottom || l.ymin >= l.ymax {
					return fail()
				}
				marks = append(marks, l.pciBox)
				if !own(l, -1) {
					return fail()
				}
				prefix.add(col, l)
				lines = lines[1:]
			}
			cols[col] = lines
		}
		if prefix.bottom > 0 {
			for _, mark := range marks {
				if !cisCentered(mark, cisBand{prefix.top, prefix.bottom}, rules.tolerance) {
					return fail()
				}
			}
			for _, lines := range cols {
				if len(bounds) > 0 && len(lines) > 0 && lines[0].ymin-prefix.bottom <= bounds[0].min-lines[0].ymin {
					return cisRowPage{}, fmt.Errorf("crossing benchmark row boundary")
				}
			}
			page.leading = &prefix
		}
	}
	if len(bounds) == 0 && page.leading == nil {
		return fail()
	}
	spans := make([]cisRowSpan, len(bounds))
	for i := range spans {
		spans[i].top = math.Inf(1)
	}
	for col, lines := range cols {
		i := 0
		for j, l := range lines {
			if l.ymin <= rules.headerBottom || l.ymin >= l.ymax || j > 0 && l.ymin < lines[j-1].ymin {
				return fail()
			}
			for i+1 < len(bounds) && l.ymin-bounds[i].max > bounds[i+1].min-l.ymin {
				i++
			}
			band := bounds[i]
			if i+1 < len(bounds) && l.ymax-band.max >= bounds[i+1].min-l.ymax {
				return cisRowPage{}, fmt.Errorf("crossing benchmark row boundary")
			}
			contained := band.min-rules.tolerance <= l.ymin && l.ymax <= band.max+rules.tolerance
			if local {
				contained = rules.skipContainment || max(band.min-l.ymin, l.ymax-band.max) <= rules.containment
			}
			if !contained || col != 1 && !cisCentered(l.pciBox, band, rules.tolerance) {
				return fail()
			}
			if !own(l, i) {
				return fail()
			}
			spans[i].add(col, l)
		}
	}
	if local {
		first := make([]*cisLayout, len(spans))
		for l, id := range owners {
			if first[id] == nil || l.order < first[id].order {
				first[id] = l
			}
		}
		for l, id := range owners {
			if l == first[id] {
				if id > 0 && (l.blanks == 0) != rules.noBlankRows {
					return fail()
				}
			} else if l.blanks > 0 {
				return fail()
			}
		}
	}
	page.rows = spans
	if leading {
		page.leading = &spans[0]
		page.rows = spans[1:]
	}
	return page, nil
}

func cisAssembleRows(previous *cisRowSpan, page cisRowPage, rules cisRowRules) ([]cisRowSpan, error) {
	if previous == nil || !rules.bottom.has(previous.bottom) {
		previous = nil
	}
	if rules.headerless && page.leading == nil && (previous == nil || !rules.continuation.has(page.rows[0].top)) {
		return nil, fmt.Errorf("missing benchmark table evidence")
	}
	if page.leading != nil {
		if previous == nil || !rules.continuation.has(page.leading.top) {
			return nil, fmt.Errorf("missing benchmark row continuation evidence")
		}
		combined := *page.leading
		for col, values := range previous.values {
			combined.values[col] = append(values, combined.values[col]...)
		}
		previous = &combined
	}
	if previous == nil {
		return page.rows, nil
	}
	return append([]cisRowSpan{*previous}, page.rows...), nil
}

func cisValidateRow(span *cisRowSpan, checklist bool) error {
	fail := func() error { return fmt.Errorf("invalid assembled benchmark row") }
	cells := span.values
	if len(cells[0]) == 0 {
		return fmt.Errorf("missing benchmark row identifier")
	}
	if len(cells[1]) == 0 {
		return fail()
	}
	for col, values := range cells {
		if col == 1 || len(values) == 0 {
			continue
		}
		if len(values) > 1 {
			return fmt.Errorf("duplicate benchmark row cell")
		}
		if !cisAnchorToken(values[0].text) {
			return fail()
		}
		if checklist && col >= 2 && (col == 4 || values[0].text != "☐") {
			return fail()
		}
	}
	if !checklist {
		return nil
	}
	id := cells[0][0]
	if !cisCitation(id.text) {
		return fail()
	}
	parts := make([]string, 0, len(cells[1]))
	for _, v := range cells[1] {
		parts = append(parts, v.text)
	}
	row := cisChecklistRow{ID: id.text, Page: id.page, Title: strings.Join(parts, " ")}
	for _, kind := range []cisAssessment{"Manual", "Automated"} {
		if title, ok := strings.CutSuffix(row.Title, " ("+string(kind)+")"); ok {
			row.Title, row.Assessment = title, kind
			break
		}
	}
	marked := row.Assessment != ""
	if (len(cells[2]) == 1) != marked || (len(cells[3]) == 1) != marked {
		return fmt.Errorf("incomplete benchmark mark pair")
	}
	if strings.TrimSpace(row.Title) == "" || strings.Contains(row.Title, "☐") || strings.Contains(row.Title, "(Manual)") || strings.Contains(row.Title, "(Automated)") {
		return fail()
	}
	span.row = row
	return nil
}

func cisAnchorToken(text string) bool {
	return text != "" && text != "Version" && text != "Controls" && strings.IndexFunc(text, unicode.IsSpace) < 0
}
