package parse

import (
	"strings"

	"danny.vn/trachuan/internal/pdftext"
)

type cisAzureBox struct {
	block, index int
	box          pciBox
}

type cisAzureRole uint8

const (
	cisDatabaseRole cisAzureRole = iota
	cisAzureHistoryOpener
	cisAzureHistoryHeader
	cisStorageProse
	cisStorageColon
	cisStorageNumbered
	cisStorageLargeWrap
	cisStorageContinuation
	cisStorageVersion
	cisStorageBullet
	cisStorageHyphen
	cisStorageAppendixOpener
	cisStorageAppendixHeader
	cisStorageAppendixEnd
	cisStorageHistoryEnd
	cisStorageSubhead
	cisStorageNeighbor
)

type cisAzurePosition struct {
	role         cisAzureRole
	page, layout int
	boxes        []cisAzureBox
}

func (b cisAzureBox) wordEdges(spans []cisBand) []pciBox {
	boxes := make([]pciBox, len(spans))
	for i, x := range spans {
		boxes[i] = pciBox{x.min, b.box.ymin, x.max, b.box.ymax}
	}
	return boxes
}

func (p cisAzurePosition) wordBoxes(i int) []pciBox {
	switch p.role {
	case cisAzureHistoryHeader:
		return []pciBox{p.boxes[i].box}
	case cisAzureHistoryOpener:
		return p.boxes[i].wordEdges([]cisBand{{72.024, 208.80432}, {216.66108, 319.1904}, {327.0192, 423.45324}})
	case cisDatabaseRole:
		return p.databaseWords(i)
	}
	return p.boxes[i].storageWords(p.page)
}

func cisAzureSubheads(positions []cisAzurePosition, witnesses []cisComputeWitness, head, neighbor cisAzureRole) []cisAzurePosition {
	for _, w := range witnesses {
		positions = append(positions,
			cisAzurePosition{neighbor, w.page, w.layout - 4, []cisAzureBox{{w.block - 1, w.previousLine, w.previous}}},
			cisAzurePosition{head, w.page, w.layout, []cisAzureBox{{w.block, 0, w.box}}},
			cisAzurePosition{neighbor, w.page, w.layout + 1, []cisAzureBox{{w.block + 1, 0, w.following}}},
		)
	}
	return positions
}

func cisAzureCoordinates(pages [][]cisLine, in PDFInputs, positions []cisAzurePosition, history int) bool {
	if len(in.BBox) != len(pages) {
		return false
	}
	expected := make(map[[2]int]cisAzurePosition, len(positions))
	last := make(map[int]int)
	for _, p := range positions {
		expected[[2]int{p.page, p.layout}] = p
		if p.page >= history || p.role == cisStorageBullet || p.role == cisStorageAppendixEnd {
			last[p.page] = max(last[p.page], p.layout)
		}
	}
	if len(expected) != len(positions) {
		return false
	}
	for i, lines := range pages {
		if end, ok := last[i+1]; ok && (len(lines) == 0 || lines[len(lines)-1].layout == nil || lines[len(lines)-1].layout.physical != end) {
			return false
		}
		for j, l := range lines {
			if l.layout == nil || l.page != i+1 || j > 0 && l.layout.physical <= lines[j-1].layout.physical {
				return false
			}
			key := [2]int{l.page, l.layout.physical}
			p, ok := expected[key]
			if !ok && l.page < history {
				continue
			}
			if !p.matches(l, in.BBox[i]) {
				return false
			}
			delete(expected, key)
		}
	}
	return len(expected) == 0
}

func (w cisAzurePosition) matches(l cisLine, raw pdftext.Page) bool {
	if l.layout == nil || len(l.fragments) == 0 || l.joined != (len(l.fragments) > 1) || l.block != l.fragments[0].block || l.index != l.fragments[0].index {
		return false
	}
	if w.boxes != nil && (l.page != w.page || l.layout.physical != w.layout || len(l.fragments) != len(w.boxes)) {
		return false
	}
	words := l.words
	var full pciBox
	for i, f := range l.fragments {
		box, ok := cisAzureFragment(raw, f, words)
		if !ok {
			return false
		}
		if w.boxes != nil {
			if w.boxes[i] != (cisAzureBox{f.block, f.index, box}) {
				return false
			}
			boxes := w.wordBoxes(i)
			if len(boxes) != f.words {
				return false
			}
			for j, b := range boxes {
				if words[j].pciBox != b {
					return false
				}
			}
		}
		words = words[f.words:]
		if i == 0 {
			full = box
		} else {
			full.xmax = box.xmax
			full.ymin = min(full.ymin, box.ymin)
			full.ymax = max(full.ymax, box.ymax)
		}
	}
	return len(words) == 0 && full == l.pciBox && (w.boxes == nil || w.validRole(l))
}

func (p cisAzurePosition) validRole(l cisLine) bool {
	if len(l.words) == 0 || l.exclusion != "" {
		return false
	}
	if p.role == cisDatabaseRole && p.page == 190 && p.layout == 22 {
		if l.layout.second == nil || l.layout.second.physical != 23 || strings.Join(strings.Fields(l.layout.second.raw), " ") != "● ●" {
			return false
		}
		l.layout = &cisLayout{raw: l.layout.raw + " " + l.layout.second.raw}
	}
	if !cisAzureTokens(l) {
		return false
	}
	switch p.role {
	case cisAzureHistoryOpener:
		return l.text == "Appendix: Change History"
	case cisAzureHistoryHeader:
		return l.text == "Date Version Description"
	case cisDatabaseRole:
		return p.databaseRole(l)
	default:
		return p.role.storageRole(l)
	}
}

func cisAzureNumberedMarker(token string) bool {
	number, dot := strings.CutSuffix(token, ".")
	return dot && isoPageNumber(number)
}

func cisAzureNumbered(l cisLine) bool {
	return l.kind == cisProse && l.list && len(l.words) > 1 && cisAzureNumberedMarker(l.words[0].Text)
}

func cisAzureFragment(raw pdftext.Page, fragment cisFragment, words []cisWord) (pciBox, bool) {
	if fragment.block < 0 || fragment.block >= len(raw.Blocks) || fragment.words < 1 || fragment.words > len(words) {
		return pciBox{}, false
	}
	lines := raw.Blocks[fragment.block].Lines
	if fragment.index < 0 || fragment.index >= len(lines) {
		return pciBox{}, false
	}
	return cisAzureRawLine(lines[fragment.index], words[:fragment.words])
}

func cisAzureRawLine(l pdftext.Line, words []cisWord) (pciBox, bool) {
	declared, err := pciBoxOf(l.XMin, l.YMin, l.XMax, l.YMax)
	if err != nil || len(words) == 0 {
		return pciBox{}, false
	}
	return declared, declared == cisAzureUnion(words)
}

func cisAzureUnion(words []cisWord) pciBox {
	union := words[0].pciBox
	for _, w := range words[1:] {
		union.xmin = min(union.xmin, w.xmin)
		union.ymin = min(union.ymin, w.ymin)
		union.xmax = max(union.xmax, w.xmax)
		union.ymax = max(union.ymax, w.ymax)
	}
	return union
}

func cisAzureEmptyBlanks(raw string) bool {
	for line := range strings.SplitSeq(raw, "\n") {
		if line != "" && strings.Trim(line, " ") == "" {
			return false
		}
	}
	return true
}

func cisAzureBlanksAt(raw string, indices ...int) bool {
	lines := strings.Split(raw, "\n")
	for _, i := range indices {
		if i < 0 || i >= len(lines) || lines[i] != "" {
			return false
		}
	}
	return true
}

func cisAzureSubheadBlanks(page int, raw string, witnesses []cisComputeWitness) bool {
	for _, w := range witnesses {
		if w.page == page && (strings.Count(raw, "\n") < w.layout || !cisAzureBlanksAt(raw, w.layout-3, w.layout-2, w.layout-1)) {
			return false
		}
	}
	return true
}
