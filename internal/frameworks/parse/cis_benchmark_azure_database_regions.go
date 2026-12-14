package parse

func (r cisRegions) databaseClosure(pages [][]cisLine, in PDFInputs) bool {
	if len(pages) != 220 || !cisAzureCoordinates(pages, in, cisDatabasePositions(), r.history) {
		return false
	}
	main, appendix, history := pages[194], pages[214], pages[219]
	if len(main) < 2 || len(appendix) == 0 || len(history) != 4 {
		return false
	}
	section := main[0].layout.decision
	if section == nil || section.opening == nil || section.opening.ID != "14" || section.opening.Assessment != "" || section.opening.Page != 195 {
		return false
	}
	end := main[len(main)-1]
	if end.layout.physical != 33 || end.block != 12 || end.index != 1 || end.kind != cisProse || end.joined || appendix[len(appendix)-1].layout.physical != 25 {
		return false
	}
	for page := 216; page <= 220; page++ {
		lines := pages[page-1]
		if page == 216 {
			lines = lines[1:]
		}
		if !r.databaseHistory(page, lines) {
			return false
		}
	}
	return true
}

func cisDatabaseOpening(lines []cisLine) bool {
	if len(lines) < 2 {
		return false
	}
	d := lines[0].layout.decision
	if d == nil || d.opening == nil || d.opening.ID != "9.9" || d.openingLines != 2 {
		return false
	}
	for i, l := range lines[:2] {
		if l.kind != cisHeading || l.layout.physical != i || l.layout.blanks != 0 || l.block != 0 || l.index != i || l.joined || len(l.fragments) != 1 || l.fragments[0] != (cisFragment{0, i, 2, len(l.words)}) {
			return false
		}
	}
	return true
}
