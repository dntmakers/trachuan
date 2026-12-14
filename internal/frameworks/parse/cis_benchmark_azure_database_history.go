package parse

func cisDatabaseHistory() cisAzureHistory {
	return cisAzureHistory{
		firstPage: 216, paired: true,
		columns: [3]cisBand{{78.144, 138.276}, {213.05, 534.11}, {153.02, 179.708}},
		height:  cisBand{13.379999999999967, 13.380000000000052},
		wrap:    cisBand{2.2199999999999704, 2.4899999999999807},
		row:     cisBand{18.420000000000016, 18.569999999999993},
	}
}

func (r cisRegions) databaseHistory(page int, lines []cisLine) bool {
	h := cisDatabaseHistory()
	if page != h.firstPage {
		r.historyTop = cisBand{60.66, 60.66}
	}
	return len(lines) >= 2 && h.height.position(lines[0], cisHeight) == cisInside && r.historyHeader(lines[:1]) && h.page(page, lines)
}
