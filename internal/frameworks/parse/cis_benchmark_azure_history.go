package parse

type cisAzureHistory struct {
	firstPage           int
	height, wrap, row   cisBand
	columns             [3]cisBand
	wordHeights, paired bool
	secondGap           float64
	firstEnd, separator int
}

func (h cisAzureHistory) rules(bottom float64) cisRowRules {
	return cisRowRules{headerBottom: bottom, skipContainment: true, tolerance: 0.12000000000000455, gaps: cisBandSet{count: 2, slots: [10]cisBand{h.wrap, h.row}}}
}

func (h cisAzureHistory) startGap(page, row int, gap float64) bool {
	if row == 0 {
		return (cisBand{16.500000000000014, 16.519999999999996}).has(gap)
	}
	if page == h.firstPage && row == 1 && h.secondGap != 0 {
		return gap == h.secondGap
	}
	return h.row.has(gap)
}

func (h cisAzureHistory) column(box pciBox, words []cisWord) int {
	if !h.height.has(box.ymax - box.ymin) {
		return -1
	}
	if h.wordHeights {
		for _, w := range words {
			if !h.height.has(w.ymax - w.ymin) {
				return -1
			}
		}
	}
	for i, b := range h.columns {
		if b.contains(box.xmin, box.xmax) {
			return i
		}
	}
	return -1
}

func (h cisAzureHistory) page(page int, lines []cisLine) bool {
	if len(lines) < 2 || lines[0].layout == nil || lines[0].text != "Date Version Description" || !cisAzureTokens(lines[0]) {
		return false
	}
	previous := 0
	if page == h.firstPage {
		previous = 1
	}
	if lines[0].layout.physical != previous || lines[1].layout == nil || lines[1].layout.blanks != 1 {
		return false
	}
	var cols [5][]cisLine
	bottom := lines[0].ymax
	special := page == h.firstPage && h.secondGap != 0
	row := 0
	for _, l := range lines[1:] {
		if l.page != page || len(l.fragments) == 0 || !cisAzureTokens(l) || l.layout.physical != previous+1+l.layout.blanks {
			return false
		}
		if special && previous == h.firstEnd {
			if l.layout.blanks != h.separator || len(cols[1]) == 0 || !h.complete(cols, bottom, true) {
				return false
			}
			bottom = cols[1][len(cols[1])-1].ymax
			cols = [5][]cisLine{}
			row = 1
		} else if l.layout.blanks > 1 {
			return false
		}
		previous = l.layout.physical
		words := l.words
		var seen [3]bool
		for _, f := range l.fragments {
			if f.words < 1 || f.words > len(words) {
				return false
			}
			part := words[:f.words]
			words = words[f.words:]
			box := cisAzureUnion(part)
			col := h.column(box, part)
			if col < 0 || seen[col] {
				return false
			}
			seen[col] = true
			if col == 1 && len(cols[1]) == 0 && !h.startGap(page, row, box.ymin-bottom) {
				return false
			}
			cols[col] = append(cols[col], cisLine{pciBox: box, page: page, layout: l.layout})
		}
		if len(words) != 0 || h.paired && seen[0] != seen[2] {
			return false
		}
	}
	return (!special || row == 1) && h.complete(cols, bottom, false)
}

func (h cisAzureHistory) complete(cols [5][]cisLine, bottom float64, single bool) bool {
	partition, err := cisPartitionRows(cols, h.rules(bottom))
	if err != nil || len(partition.rows) == 0 || single && len(partition.rows) != 1 {
		return false
	}
	for _, r := range partition.rows {
		if len(r.values[0]) != 1 || len(r.values[2]) != 1 {
			return false
		}
	}
	return true
}
