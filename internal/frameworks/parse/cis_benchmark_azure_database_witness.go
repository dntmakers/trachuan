package parse

import (
	"strings"

	"danny.vn/trachuan/internal/pdftext"
)

func cisDatabaseCoordinates(pages [][]cisLine, in PDFInputs) bool {
	if len(in.BBox) != len(pages) {
		return false
	}
	expected := make(map[[2]int]cisDatabasePosition)
	var last [5]int
	for _, p := range cisDatabasePositions() {
		expected[[2]int{p.page, p.layout}] = p
		if p.page >= 216 {
			last[p.page-216] = max(last[p.page-216], p.layout)
		}
	}
	for i, lines := range pages {
		if i >= 215 && (len(lines) == 0 || lines[len(lines)-1].layout.physical != last[i-215]) {
			return false
		}
		for _, l := range lines {
			key := [2]int{i + 1, l.layout.physical}
			p, pinned := expected[key]
			if !pinned && i+1 < 216 {
				continue
			}
			if l.page != i+1 || !p.matches(l, in.BBox[i]) {
				return false
			}
			delete(expected, key)
		}
	}
	return len(expected) == 0
}

func cisDatabaseUnion(words []cisWord) pciBox {
	box := words[0].pciBox
	for _, w := range words[1:] {
		box.xmin = min(box.xmin, w.xmin)
		box.xmax = max(box.xmax, w.xmax)
		box.ymin = min(box.ymin, w.ymin)
		box.ymax = max(box.ymax, w.ymax)
	}
	return box
}

func (p cisDatabasePosition) matches(l cisLine, source pdftext.Page) bool {
	if len(l.fragments) == 0 || l.joined != (len(l.fragments) > 1) || l.block != l.fragments[0].block || l.index != l.fragments[0].index {
		return false
	}
	if p.boxes != nil && (l.page != p.page || l.layout.physical != p.layout || len(l.fragments) != len(p.boxes)) {
		return false
	}
	if p.boxes != nil && !p.validRole(l) {
		return false
	}
	words := l.words
	var full pciBox
	for i, f := range l.fragments {
		if f.block < 0 || f.block >= len(source.Blocks) || f.index < 0 || f.index >= len(source.Blocks[f.block].Lines) || f.words < 1 || f.words > len(words) {
			return false
		}
		raw := source.Blocks[f.block].Lines[f.index]
		box, err := pciBoxOf(raw.XMin, raw.YMin, raw.XMax, raw.YMax)
		if err != nil {
			return false
		}
		if p.boxes != nil && p.boxes[i] != (cisDatabaseBox{f.block, f.index, box}) {
			return false
		}
		part := words[:f.words]
		words = words[f.words:]
		if cisDatabaseUnion(part) != box {
			return false
		}
		if p.boxes != nil {
			expected := p.wordBoxes(i)
			if len(expected) != len(part) {
				return false
			}
			for j, w := range part {
				if w.pciBox != expected[j] {
					return false
				}
			}
		}
		if i == 0 {
			full = box
		} else {
			full.xmax = box.xmax
			full.ymin = min(full.ymin, box.ymin)
			full.ymax = max(full.ymax, box.ymax)
		}
	}
	return len(words) == 0 && l.pciBox == full
}

func cisDatabaseControlPosition(l *cisLayout, n int) bool {
	return l.physical == n && (n == 14 && l.blanks == 0 || n == 16 && l.blanks == 1)
}

func cisDatabaseWrap(controls []cisLine, owners map[*cisLayout]int) bool {
	for i := 1; i < len(controls); i++ {
		prev, next := controls[i-1].layout, controls[i].layout
		if owners[prev] == 0 && owners[next] == 1 {
			return i > 1 && cisDatabaseControlPosition(prev, 14) && cisDatabaseControlPosition(next, 16)
		}
	}
	return false
}

func cisDatabaseBlanks(page int, raw string) bool {
	var blanks []int
	switch page {
	case 45:
		blanks = []int{15}
	case 190:
		blanks = []int{3, 5, 9, 11, 15, 19}
	case 216, 217, 218, 219:
		for line := range strings.SplitSeq(raw, "\n") {
			if line != "" && strings.Trim(line, " ") == "" {
				return false
			}
		}
		return true
	case 220:
		blanks = []int{1}
	default:
		for _, w := range cisDatabaseWitnesses() {
			if w.page == page {
				blanks = []int{w.layout - 3, w.layout - 2, w.layout - 1}
				break
			}
		}
	}
	if len(blanks) == 0 {
		return true
	}
	n := 0
	for line := range strings.SplitSeq(raw, "\n") {
		if n == blanks[0] {
			if line != "" {
				return false
			}
			blanks = blanks[1:]
			if len(blanks) == 0 {
				return true
			}
		}
		n++
	}
	return false
}
