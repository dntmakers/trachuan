package parse

func cisDatabaseHistoryRules(bottom float64) cisRowRules {
	return cisRowRules{headerBottom: bottom, skipContainment: true, tolerance: 0.12000000000000455, gaps: cisBandSet{count: 2, slots: [10]cisBand{
		{2.2199999999999704, 2.4899999999999807},
		{18.420000000000016, 18.569999999999993},
	}}}
}

func (r cisRegions) databaseHistory(page int, lines []cisLine) bool {
	if page != 216 {
		r.historyTop = cisBand{60.66, 60.66}
	}
	height := cisBand{13.379999999999967, 13.380000000000052}
	if len(lines) < 2 || height.position(lines[0], cisHeight) != cisInside || lines[1].layout.blanks != 1 || !r.historyHeader(lines[:1]) || !cisAzureTokens(lines[0]) {
		return false
	}
	header := lines[0]
	columns := [3]cisBand{{78.144, 138.276}, {213.05, 534.11}, {153.02, 179.708}}
	var cols [5][]cisLine
	prev := header.layout.physical
	for _, l := range lines[1:] {
		if l.page != page || l.layout.physical != prev+1+l.layout.blanks || l.layout.blanks > 1 || !cisAzureTokens(l) || len(l.fragments) == 0 {
			return false
		}
		prev = l.layout.physical
		var cells [3]cisLine
		words := l.words
		for _, fragment := range l.fragments {
			if fragment.words < 1 || fragment.words > len(words) {
				return false
			}
			box := cisDatabaseUnion(words[:fragment.words])
			words = words[fragment.words:]
			if !height.has(box.ymax - box.ymin) {
				return false
			}
			col := -1
			for i, b := range columns {
				if b.contains(box.xmin, box.xmax) {
					col = i
					break
				}
			}
			if col < 0 || cells[col].layout != nil {
				return false
			}
			cells[col] = cisLine{pciBox: box, page: page, layout: l.layout}
		}
		if len(words) != 0 {
			return false
		}
		if (cells[0].layout == nil) != (cells[2].layout == nil) {
			return false
		}
		for i, c := range cells {
			if c.layout != nil {
				cols[i] = append(cols[i], c)
			}
		}
	}
	if len(cols[1]) == 0 || !(cisBand{16.500000000000014, 16.519999999999996}).has(cols[1][0].ymin-header.ymax) {
		return false
	}
	partition, err := cisPartitionRows(cols, cisDatabaseHistoryRules(header.ymax))
	if err != nil {
		return false
	}
	for _, row := range partition.rows {
		if len(row.values[0]) != 1 || len(row.values[2]) != 1 {
			return false
		}
	}
	return true
}
