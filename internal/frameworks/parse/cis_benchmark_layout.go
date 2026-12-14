package parse

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type cisLayout struct {
	physical int
	decision *cisPageDecision
	order    int
	header   *cisLocalHeader
	second   *cisLayout
	raw      string
	blanks   int
	starts   []string
}

func cisLayoutContent(page string, number, maxLines int) ([]cisLayout, error) {
	if err := cisValidateLayout([]string{page}); err != nil {
		return nil, err
	}
	page = strings.TrimRight(page, " \n")
	end := len(page)
	if number != 1 {
		end = strings.LastIndexByte(page, '\n')
		if end < 0 || cisPageNumber(page[end+1:]) != strconv.Itoa(number-1) {
			return nil, fmt.Errorf("invalid benchmark layout footer")
		}
	}
	var result []cisLayout
	blanks := 0
	physical := -1
	for text := range strings.SplitSeq(page[:end], "\n") {
		physical++
		if strings.Trim(text, " \t") == "" {
			if len(result) > 0 {
				blanks++
			}
			continue
		}
		if len(result) >= maxLines || cisPageNumber(text) != "" {
			return nil, fmt.Errorf("unexpected benchmark layout line")
		}
		result = append(result, cisLayout{raw: text, blanks: blanks, physical: physical})
		blanks = 0
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("empty benchmark layout page")
	}
	if number != 1 {
		if len(result) >= maxLines {
			return nil, fmt.Errorf("missing benchmark footer boxes")
		}
		result = append(result, cisLayout{raw: page[end+1:]})
	}
	return result, nil
}

func (f cisText) alignLines(lines []cisLine, raw []cisLayout) ([]cisLine, error) {
	return f.alignPage(lines, raw, false)
}

func (f cisText) alignPage(lines []cisLine, raw []cisLayout, body bool) ([]cisLine, error) {
	return f.alignOwned(lines, raw, body, nil, 0)
}

func (f cisText) alignOwned(lines []cisLine, raw []cisLayout, body bool, owner *cisBlockPage, skip int) ([]cisLine, error) {
	if owner != nil {
		owner.f = &f
	}
	cisOrderLines(lines)
	var result []cisLine
	var previous cisBand
	var previousCells []cisLine

	for i := 0; i < len(raw); {
		text := raw[i].raw
		if owner != nil && owner.mappingStart >= 0 && f.mapping.layoutColumns.count == 5 && i < len(raw)-1 {
			planner := cisControlPlanner{cisText: f, main: owner.m, geometry: owner.geometry}
			for k := skip; k < len(result) && result[k].kind == cisHeading; k++ {
				planner.heading = &result[k]
			}
			plan, rows, err := planner.controlPlan(lines, raw[i:], cisBaseline{previousCells, previous}, owner.scan.pending)
			if err != nil {
				return nil, err
			}
			owner.checkedRows = rows
			for len(plan) > 0 {
				selected := plan[0]
				result = append(result, *selected.line)
				previous, previousCells = selected.span, selected.cells
				lines = lines[len(selected.cells):]
				plan = plan[selected.used:]
				i += selected.used
			}
			continue
		}
		cells, span, used := f.group(lines, raw[i:], body)
		n := len(cells)
		if n == 0 {
			return nil, fmt.Errorf("unmatched benchmark layout")
		}
		if used == 2 {
			raw[i].second = &raw[i+1]
		} else if !f.common(cells, span) {
			return nil, fmt.Errorf("ambiguous benchmark baseline")
		}
		if n > 1 {
			cells = slices.Clone(cells)
		}
		if i > 0 && !f.separated(cisBaseline{previousCells, previous}, cisBaseline{cells, span}) {
			return nil, fmt.Errorf("ambiguous benchmark baseline")
		}
		previous, previousCells = span, cells
		lines = lines[n:]
		slices.SortFunc(cells, func(a, b cisLine) int { return cmp.Compare(a.xmin, b.xmin) })
		line := cells[0]
		if f.azure {
			line.fragments = make([]cisFragment, len(cells))
			for k, cell := range cells {
				line.fragments[k] = cisFragment{cell.block, cell.index, cell.blockSize, len(cell.words)}
			}
		}
		line.joined = n > 1
		line.words = slices.Clone(line.words)
		var parts []string
		for j, c := range cells {
			if j > 0 && cells[j-1].xmax > c.xmin {
				return nil, fmt.Errorf("overlapping benchmark layout cells")
			}
			if j > 0 {
				line.words = append(line.words, c.words...)
				line.xmax = c.xmax
				line.ymin = min(line.ymin, c.ymin)
				line.ymax = max(line.ymax, c.ymax)
			}
			parts = append(parts, c.text)
			for first := range strings.FieldsSeq(c.words[0].Text) {
				raw[i].starts = append(raw[i].starts, first)
				break
			}
		}
		line.text = strings.Join(parts, " ")
		if used == 1 && !cisSameCharacters(text, line.text) {
			return nil, fmt.Errorf("benchmark layout mismatch")
		}
		for _, part := range raw[i : i+used] {
			for first := range strings.FieldsSeq(part.raw) {
				raw[i].starts = append(raw[i].starts, first)
				break
			}
		}
		raw[i].order = i
		line.layout = &raw[i]
		i += used
		result = append(result, line)
		if owner != nil && len(result) > skip && i < len(raw) {
			if err := owner.advance(result[skip:]); err != nil {
				return nil, err
			}
		}
	}
	if len(lines) != 0 || len(result) == 0 {
		return nil, fmt.Errorf("unmatched benchmark boxes")
	}
	return result, nil
}

func (f cisText) unindent(l cisLine) (string, error) {
	raw := l.layout.raw
	if f.margin < 0 || f.margin > len(raw) || strings.Trim(raw[:f.margin], " ") != "" {
		return "", fmt.Errorf("invalid benchmark layout margin")
	}
	return raw[f.margin:], nil
}

func (f cisText) checkGrid(line cisLine) error {
	if f.pitch <= 0 || f.tolerance < 0 || f.tolerance >= f.pitch/2 {
		return fmt.Errorf("invalid benchmark literal style")
	}
	mixed := f.aws && cisAWSGridPosition(line)
	if mixed && !cisAWSGridEvidence(line) {
		return fmt.Errorf("invalid benchmark literal evidence")
	}
	for i, w := range line.words {
		width := float64(utf8.RuneCountInString(w.Text)) * f.pitch
		if mixed && i == 0 {
			width = 11*f.pitch + 2*9
		} else if f.aws && strings.ContainsRune(w.Text, '\u3001') {
			return fmt.Errorf("unexpected benchmark literal evidence")
		}
		b := w.pciBox
		delta := b.xmin - f.origin
		columns := math.Round(delta / f.pitch)
		if columns < 0 || math.Abs(delta-columns*f.pitch) > f.tolerance || math.Abs(b.xmax-b.xmin-width) > f.tolerance {
			return fmt.Errorf("invalid benchmark literal grid")
		}
	}
	return nil
}

func cisSameCharacters(a, b string) bool {
	for _, c := range a {
		if unicode.IsSpace(c) {
			continue
		}
		b = strings.TrimLeftFunc(b, unicode.IsSpace)
		if b == "" {
			return false
		}
		d, size := utf8.DecodeRuneInString(b)
		if d != c {
			return false
		}
		b = b[size:]
	}
	return strings.TrimSpace(b) == ""
}
