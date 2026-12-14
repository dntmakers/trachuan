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
	raw    string
	blanks int
	starts []string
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
	for text := range strings.SplitSeq(page[:end], "\n") {
		if strings.Trim(text, " \t") == "" {
			if len(result) > 0 {
				blanks++
			}
			continue
		}
		if len(result) >= maxLines || cisPageNumber(text) != "" {
			return nil, fmt.Errorf("unexpected benchmark layout line")
		}
		result = append(result, cisLayout{raw: text, blanks: blanks})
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
	cisOrderLines(lines)
	var result []cisLine
	var previous cisBand
	var previousCells []cisLine
	for i := range raw {
		text := raw[i].raw
		if len(lines) == 0 {
			return nil, fmt.Errorf("unmatched benchmark layout")
		}
		remaining := len(text) - strings.Count(text, " ")
		n := 0
		span := cisBand{lines[0].ymin, lines[0].ymax}
		for n < len(lines) && remaining > 0 {
			cell := lines[n]
			span.min = min(span.min, cell.ymin)
			span.max = max(span.max, cell.ymax)
			remaining -= len(cell.text) - strings.Count(cell.text, " ")
			n++
		}
		if remaining != 0 || n == 0 {
			return nil, fmt.Errorf("unmatched benchmark layout")
		}
		cells := lines[:n:n]
		if n > 1 {
			cells = slices.Clone(cells)
		}
		if i > 0 {
			shared := cisBand{min(previous.min, span.min), max(previous.max, span.max)}
			outside := func(c cisLine) bool { return !cisCentered(c.pciBox, shared, f.baseline) }
			if !slices.ContainsFunc(previousCells, outside) && !slices.ContainsFunc(cells, outside) {
				return nil, fmt.Errorf("ambiguous benchmark baseline")
			}
		}
		previous, previousCells = span, cells
		lines = lines[n:]
		slices.SortFunc(cells, func(a, b cisLine) int { return cmp.Compare(a.xmin, b.xmin) })
		line := cells[0]
		line.words = slices.Clone(line.words)
		var parts []string
		for j, c := range cells {
			if !cisCentered(c.pciBox, span, f.baseline) {
				return nil, fmt.Errorf("ambiguous benchmark baseline")
			}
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
		if !cisSameCharacters(text, line.text) {
			return nil, fmt.Errorf("benchmark layout mismatch")
		}
		for first := range strings.FieldsSeq(text) {
			raw[i].starts = append(raw[i].starts, first)
			break
		}
		line.layout = &raw[i]
		result = append(result, line)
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
	for _, w := range line.words {
		b := w.pciBox
		delta := b.xmin - f.origin
		columns := math.Round(delta / f.pitch)
		if columns < 0 || math.Abs(delta-columns*f.pitch) > f.tolerance || math.Abs(b.xmax-b.xmin-float64(utf8.RuneCountInString(w.Text))*f.pitch) > f.tolerance {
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
