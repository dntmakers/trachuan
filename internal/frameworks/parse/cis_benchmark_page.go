package parse

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"danny.vn/trachuan/internal/pdftext"
)

type cisBand struct{ min, max float64 }

func (b cisBand) has(v float64) bool               { return b.min <= v && v <= b.max }
func (b cisBand) contains(start, end float64) bool { return b.has(start) && b.has(end) }

type cisWord struct {
	pciBox
	Text string
}

type cisLine struct {
	blockSize int
	fragments []cisFragment
	joined    bool
	cisOwnership
	pciBox
	page, block, index int
	words              []cisWord
	text               string
	layout             *cisLayout
}

func (g cisGeometry) opener(l cisLine, label string) bool {
	return l.text == label && g.regionTop.position(l, cisTop) == cisInside && g.regionLeft.position(l, cisLeft) == cisInside && g.regionHeight.position(l, cisHeight) == cisInside
}

func cisAllowedCharacters(text string) bool {
	for _, r := range text {
		if !unicode.IsPrint(r) {
			return false
		}
	}
	return utf8.ValidString(text)
}

func cisValidateLayout(pages []string) error {
	for _, page := range pages {
		for line := range strings.SplitSeq(page, "\n") {
			if !cisAllowedCharacters(line) {
				return fmt.Errorf("invalid benchmark layout character")
			}
		}
	}
	return nil
}

func cisBoxLines(p pdftext.Page, number int, g cisGeometry) ([]cisLine, error) {
	width, errW := strconv.ParseFloat(p.Width, 64)
	height, errH := strconv.ParseFloat(p.Height, 64)
	if errW != nil || errH != nil || width != g.width || height != g.height || number < 1 {
		return nil, fmt.Errorf("invalid benchmark page")
	}
	var lines []cisLine
	for bi, b := range p.Blocks {
		for li, raw := range b.Lines {
			line := cisLine{page: number, block: bi, index: li, words: make([]cisWord, len(raw.Words))}
			line.blockSize = len(b.Lines)
			var text []string
			var commonTop, commonBottom float64
			for i, w := range raw.Words {
				box, err := pciWordBox(w)
				if err != nil || box.xmin >= box.xmax || box.ymin >= box.ymax || box.xmin < 0 || box.xmax > width || box.ymin < 0 || box.ymax > height || strings.TrimSpace(w.Text) == "" || !cisAllowedCharacters(w.Text) {
					return nil, fmt.Errorf("invalid benchmark word")
				}
				line.words[i] = cisWord{box, w.Text}
				if i == 0 {
					line.pciBox = box
					commonTop, commonBottom = box.ymin, box.ymax
				} else {
					commonTop, commonBottom = max(commonTop, box.ymin), min(commonBottom, box.ymax)
					if box.xmin < line.xmax || commonTop >= commonBottom || max(line.ymax, box.ymax)-commonBottom > g.baselineTolerance {
						return nil, fmt.Errorf("ambiguous benchmark line")
					}
					line.xmax = box.xmax
					line.ymin = min(line.ymin, box.ymin)
					line.ymax = max(line.ymax, box.ymax)
				}
				text = append(text, w.Text)
			}
			if len(text) == 0 {
				return nil, fmt.Errorf("empty benchmark line")
			}
			line.text = strings.Join(text, " ")
			lines = append(lines, line)
		}
	}
	if len(lines) == 0 || cisIntersections(lines, g.lineOverlap) {
		return nil, fmt.Errorf("missing or intersecting benchmark lines")
	}
	cisOrderLines(lines)
	return lines, nil
}

func cisOrderLines(lines []cisLine) {
	slices.SortStableFunc(lines, func(a, b cisLine) int {
		if n := cmp.Compare(a.ymin+a.ymax, b.ymin+b.ymax); n != 0 {
			return n
		}
		return cmp.Compare(a.xmin, b.xmin)
	})
}

func (f cisText) alignedPages(in PDFInputs, first int, g cisGeometry) ([][]cisLine, error) {
	return f.documentPages(in, first, g, first, first+len(in.Layout), cisMain{})
}

func (f cisText) documentPages(in PDFInputs, first int, g cisGeometry, main, summary int, m cisMain) ([][]cisLine, error) {
	return f.regionPages(in, first, g, cisRegions{main: main, summary: summary}, m)
}

func (f cisText) regionPages(in PDFInputs, first int, g cisGeometry, r cisRegions, m cisMain) ([][]cisLine, error) {
	main, summary := r.main, r.summary
	if len(in.Layout) != len(in.BBox) || len(in.BBox) == 0 {
		return nil, fmt.Errorf("incomplete benchmark input")
	}
	if err := cisValidateLayout(in.Layout); err != nil {
		return nil, err
	}
	pages := make([][]cisLine, len(in.BBox))
	state := cisNewBlockState(&f)
	deviation := 0.0
	for i, page := range in.BBox {
		number := first + i
		if f.database && !cisDatabaseBlanks(number, in.Layout[i]) {
			return nil, fmt.Errorf("invalid benchmark blank line")
		}
		boxes, err := cisBoxLines(page, number, g)
		if err != nil {
			return nil, err
		}
		body := number >= main && number < summary
		if f.aiml && number == 552 {
			if body || i == 0 || i != len(in.Layout)-1 || len(pages[i-1]) == 0 {
				return nil, fmt.Errorf("invalid terminal benchmark page")
			}
			footer, footerErr := f.footerOnly(boxes, in.Layout[i], g, number)
			if footerErr != nil {
				return nil, footerErr
			}
			pages[i] = []cisLine{footer}
			continue
		}
		if body && f.azure && number == 109 {
			if i == 0 || i+1 >= len(in.Layout) || number+1 >= summary {
				return nil, fmt.Errorf("missing benchmark footer neighbors")
			}
			footer, footerErr := f.azureFooter(boxes, in.Layout[i], g, &state, pages[i-1])
			if footerErr != nil {
				return nil, footerErr
			}
			pages[i] = []cisLine{footer}
			continue
		}
		limit := len(boxes)
		if body {
			limit *= 2
		}
		raw, err := cisLayoutContent(in.Layout[i], number, limit)
		if err != nil {
			return nil, err
		}
		var owner *cisBlockPage
		skip, top := 0, m.top
		if body && f.mapping.pageLocal {
			owner = state.begin(number, m, &f)
			owner.geometry = g
			if number == main {
				skip, top = 1, m.firstTop
			}
		}
		aligner := f
		pinned := r.historyLimit != 0 && number >= r.history
		if pinned {
			aligner.baseline = r.historyLimit
		}
		lines, err := aligner.alignOwned(boxes, raw, body, owner, skip)
		if err != nil {
			return nil, err
		}
		if pinned {
			for _, l := range lines {
				deviation = max(deviation, l.layout.deviation)
			}
		}
		if number != 1 {
			if lines[len(lines)-1].layout.second != nil || number == main && lines[0].layout.second != nil {
				return nil, fmt.Errorf("unexpected benchmark split")
			}
			lines, err = cisPageContent(lines, number, g)
			if err != nil {
				return nil, err
			}
		}
		if owner != nil {
			if len(lines) <= skip {
				return nil, fmt.Errorf("missing benchmark body content")
			}
			if err := owner.finish(lines[skip:], top); err != nil {
				return nil, err
			}
			if f.azure && number == 110 && (state.opening == nil || state.opening.ID != "6" || state.opening.Assessment != "") {
				return nil, fmt.Errorf("missing benchmark opening after footer")
			}
			lines[skip].layout.decision = &cisPageDecision{state.opening, state.openingLines}
		}
		pages[i] = lines
	}
	if deviation != r.historyLimit {
		return nil, fmt.Errorf("invalid benchmark history limit")
	}
	if f.mapping.pageLocal && (len(state.regions) != 0 || state.previous != nil || state.pendingMapping) {
		return nil, fmt.Errorf("incomplete benchmark body")
	}
	return pages, nil
}

func cisPageContent(lines []cisLine, number int, g cisGeometry) ([]cisLine, error) {
	if number < 2 || len(lines) < 2 {
		return nil, fmt.Errorf("missing benchmark content or footer")
	}
	footer := lines[len(lines)-1]
	if !g.validFooter(footer, number) {
		return nil, fmt.Errorf("invalid benchmark footer")
	}
	lines = lines[:len(lines)-1]
	for _, l := range lines {
		if !g.contentLine(l) {
			return nil, fmt.Errorf("unexpected benchmark furniture")
		}
	}
	return lines, nil
}

func (g cisGeometry) validFooter(footer cisLine, number int) bool {
	return g.footerX.position(footer, cisHorizontal) == cisInside && g.footerY.position(footer, cisVertical) == cisInside && cisPageNumber(footer.text) == strconv.Itoa(number-1)
}

func (g cisGeometry) contentLine(l cisLine) bool {
	return g.contentX.position(l, cisHorizontal) == cisInside && g.contentY.position(l, cisVertical) == cisInside && cisPageNumber(l.text) == ""
}

func cisPageNumber(text string) string {
	rest, ok := strings.CutPrefix(strings.TrimLeft(text, " \t"), "Page")
	if !ok || len(rest) == 0 || (rest[0] != ' ' && rest[0] != '\t') {
		return ""
	}
	number := strings.Trim(rest, " \t")
	if !isoPageNumber(number) {
		return ""
	}
	return number
}

func cisIntersections(lines []cisLine, tolerance float64) bool {
	type edge struct {
		x, bottom float64
		index     int
	}
	order := make([]int, len(lines))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(a, b int) int { return cmp.Compare(lines[a].ymin, lines[b].ymin) })
	edges := make([]edge, 0, 2*len(lines))
	for i, index := range order {
		l := lines[index]
		if tolerance < 0 || tolerance >= (l.ymax-l.ymin)/2 {
			return true
		}
		edges = append(edges, edge{l.xmin, l.ymax - tolerance, i}, edge{l.xmax, 0, i})
	}
	slices.SortFunc(edges, func(a, b edge) int {
		if n := cmp.Compare(a.x, b.x); n != 0 {
			return n
		}
		return cmp.Compare(a.bottom, b.bottom)
	})
	bottoms := make([]float64, 2*len(lines))
	for _, e := range edges {
		if e.bottom != 0 {
			end, _ := slices.BinarySearchFunc(order, e.bottom, func(index int, y float64) int { return cmp.Compare(lines[index].ymin, y) })
			for lo, hi := len(lines), len(lines)+end; lo < hi; lo, hi = (lo+1)/2, hi/2 {
				if (lo%2 == 1 && bottoms[lo] > lines[order[e.index]].ymin) || (hi%2 == 1 && bottoms[hi-1] > lines[order[e.index]].ymin) {
					return true
				}
			}
		}
		pos := len(lines) + e.index
		bottoms[pos] = e.bottom
		for pos > 1 {
			pos /= 2
			bottoms[pos] = max(bottoms[2*pos], bottoms[2*pos+1])
		}
	}
	return false
}
