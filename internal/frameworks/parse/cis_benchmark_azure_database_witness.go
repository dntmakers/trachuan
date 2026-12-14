package parse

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
	switch page {
	case 45:
		return cisAzureBlanksAt(raw, 15)
	case 190:
		return cisAzureBlanksAt(raw, 3, 5, 9, 11, 15, 19)
	case 216, 217, 218, 219:
		return cisAzureEmptyBlanks(raw)
	case 220:
		return cisAzureBlanksAt(raw, 1)
	default:
		return cisAzureSubheadBlanks(page, raw, cisDatabaseWitnesses())
	}
}
