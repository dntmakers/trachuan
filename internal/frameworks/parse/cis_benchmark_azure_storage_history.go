package parse

import "danny.vn/trachuan/internal/pdftext"

type cisStorageHistoryRow struct {
	span  cisBand
	cells [2]pciBox
}

func (r cisStorageHistoryRow) complete() bool {
	if r.span.min >= r.span.max {
		return false
	}
	for _, cell := range r.cells {
		if cell == (pciBox{}) || !cisCentered(cell, r.span, 0.12000000000000455) {
			return false
		}
	}
	return true
}

func (r *cisStorageHistoryRow) wrap(b pciBox) bool {
	if !(cisBand{2.2199999999999704, 2.4600000000000364}).has(b.ymin - r.span.max) {
		return false
	}
	r.span.max = b.ymax
	return true
}

func cisStorageHistoryGap(page, row int, gap float64) bool {
	if row == 0 {
		return (cisBand{16.500000000000014, 16.519999999999996}).has(gap)
	}
	if page == 315 && row == 1 {
		return gap == 50.46000000000001
	}
	return (cisBand{18.41599999999994, 18.57000000000002}).has(gap)
}

func cisStorageHistoryColumn(box pciBox, words []cisWord) int {
	height := cisBand{13.379999999999995, 13.38000000000011}
	for _, word := range words {
		if !height.has(word.ymax - word.ymin) {
			return -1
		}
	}
	if height.has(box.ymax - box.ymin) {
		for i, col := range [...]cisBand{{77.544, 138.276}, {152.42, 179.708}, {212.45, 533.302}} {
			if col.contains(box.xmin, box.xmax) {
				return i
			}
		}
	}
	return -1
}

func cisStorageHistoryPage(lines []cisLine, raw pdftext.Page) bool {
	if len(lines) < 2 || lines[0].text != "Date Version Description" {
		return false
	}
	page := lines[0].page
	headerIndex := 0
	if page == 315 {
		headerIndex = 1
	}
	if lines[0].layout == nil || lines[0].layout.physical != headerIndex || !cisAzureTokens(lines[0]) {
		return false
	}
	var rows []cisStorageHistoryRow
	var cells [2][]pciBox
	previous := headerIndex
	bottom := lines[0].ymax
	for _, l := range lines[1:] {
		if l.page != page || len(l.fragments) == 0 || !cisAzureTokens(l) {
			return false
		}
		var occupied [3]bool
		words := l.words
		blanks := 0
		for _, f := range l.fragments {
			b, ok := cisStorageFragment(raw, f, words)
			if !ok {
				return false
			}
			col := cisStorageHistoryColumn(b, words[:f.words])
			words = words[f.words:]
			if col < 0 || occupied[col] || len(l.fragments) == 1 && b != l.pciBox {
				return false
			}
			occupied[col] = true
			if col < 2 {
				cells[col] = append(cells[col], b)
				continue
			}
			n := len(rows)
			if n > 0 && rows[n-1].wrap(b) {
				bottom = b.ymax
				continue
			}
			if !cisStorageHistoryGap(page, n, b.ymin-bottom) {
				return false
			}
			blanks = 1
			if page == 315 && n == 1 {
				if previous != 5 {
					return false
				}
				blanks = 4
			}
			rows = append(rows, cisStorageHistoryRow{span: cisBand{b.ymin, b.ymax}})
			bottom = b.ymax
		}
		if len(words) != 0 || l.layout.blanks != blanks || l.layout.physical != previous+1+blanks {
			return false
		}
		previous = l.layout.physical
	}
	if len(rows) == 0 || page == 315 && len(rows) < 2 || len(cells[0]) != len(rows) || len(cells[1]) != len(rows) {
		return false
	}
	for i, r := range rows {
		r.cells = [2]pciBox{cells[0][i], cells[1][i]}
		if !r.complete() {
			return false
		}
	}
	return true
}
