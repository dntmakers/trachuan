package parse

import (
	"strings"
	"time"
)

func (p cisDatabasePosition) validRole(l cisLine) bool {
	if len(l.words) == 0 || l.exclusion != "" {
		return false
	}
	n := p.layout
	if p.page == 190 && n == 22 {
		if l.layout.second == nil || l.layout.second.physical != 23 || strings.Join(strings.Fields(l.layout.second.raw), " ") != "● ●" {
			return false
		}
		l.layout = &cisLayout{raw: l.layout.raw + " " + l.layout.second.raw}
	}
	if !cisAzureTokens(l) {
		return false
	}
	first := l.words[0].Text
	if p.page == 190 {
		return cisDatabaseFieldRole(l, n)
	}
	switch p.page {
	case 41:
		return l.kind == cisLiteral && l.grid != nil && l.grid.origin == 1 && !l.style.isolated && cisDatabasePlain(l, false)
	case 45:
		return l.kind == cisMappingRow && l.role == cisRowCell && cisDatabaseControlPosition(l.layout, n) && cisDatabaseControlRole(l, n == 16)
	case 199:
		switch n {
		case 52:
			return l.text == "9.8 ☐ ☐"
		case 56:
			return l.text == "9.9 ☐ ☐"
		case 53, 57:
			return cisDatabaseAssessment(l)
		default:
			return cisDatabasePlain(l, false)
		}
	case 200:
		return first == "10" && len(l.words) > 1 && !cisDatabaseAssessment(l) && !strings.Contains(l.text, "☐")
	case 215:
		return cisCitation(first) && len(l.words) > 3 && strings.HasSuffix(l.text, " ☐ ☐") && strings.Count(l.text, "☐") == 2
	case 216, 217, 218, 219, 220:
		switch {
		case p.page == 216 && n == 0:
			return l.text == "Appendix: Change History"
		case n < 2:
			return l.text == "Date Version Description"
		case n == 3:
			if len(l.words) != 2 {
				return false
			}
			_, err := time.Parse("2-Jan-06", first)
			version := strings.Split(l.words[1].Text, ".")
			return err == nil && len(version) == 3 && isoPageNumber(version[0]) && isoPageNumber(version[1]) && isoPageNumber(version[2])
		default:
			return cisDatabasePlain(l, false)
		}
	}
	if l.kind != cisProse || l.list || l.role != cisNoTable {
		return false
	}
	if p.page == 195 && n == 33 {
		return l.style.proportional && cisDatabasePlain(l, false)
	}
	for i, w := range cisDatabaseWitnesses() {
		if p.page != w.page {
			continue
		}
		if n == w.layout {
			return l.style.computeWitness == i+1 && cisDatabasePlain(l, false)
		}
		return l.style.proportional && !l.style.inline && cisDatabasePlain(l, n == w.layout+1)
	}
	return false
}

func cisDatabaseAssessment(l cisLine) bool {
	last := l.words[len(l.words)-1].Text
	return last == "(Manual)" || last == "(Automated)"
}

func cisDatabaseNumberedMarker(token string) bool {
	number, dot := strings.CutSuffix(token, ".")
	return dot && isoPageNumber(number)
}

func cisDatabasePlain(l cisLine, colon bool) bool {
	if cisDatabaseNumberedMarker(l.words[0].Text) || cisListItem(l.text) || strings.ContainsAny(l.text, "☐●•") {
		return false
	}
	return !cisDatabaseAssessment(l) && strings.HasSuffix(l.text, ":") == colon
}

func cisDatabaseControlRole(l cisLine, start bool) bool {
	id := l.words[0].Text
	return cisDatabasePlain(l, false) && (cisCitation(id) && strings.Contains(id, ".")) == start
}

func cisDatabaseFieldRole(l cisLine, n int) bool {
	first := l.words[0].Text
	switch n {
	case 0:
		return l.kind == cisHeading && first == "9.9"
	case 1:
		return l.kind == cisHeading && cisDatabaseAssessment(l)
	case 2, 6, 10:
		labels := cisFields()
		index := [...]int{2: 0, 6: 7, 10: 9}[n]
		return l.kind == cisLabel && l.label == labels[index].label && l.text == l.label
	case 4:
		return l.kind == cisProse && l.list && l.style.marker && (l.text == "• Level 1" || l.text == "• Level 2")
	case 7, 8:
		return l.kind == cisProse && l.list && len(l.words) > 1 && cisDatabaseNumberedMarker(first)
	}
	if l.kind != cisMappingRow {
		return false
	}
	if n >= 12 && n <= 14 {
		return l.role == cisHeader && l.text == [3]string{"Controls", "Control IG 1 IG 2 IG 3", "Version"}[n-12]
	}
	if l.role != cisRowCell {
		return false
	}
	switch n {
	case 17, 22:
		version := "v8"
		if n == 22 {
			version = "v7"
		}
		return first == version && strings.HasSuffix(l.text, " ● ●") && strings.Count(l.text, "●") == 2
	default:
		return cisDatabaseControlRole(l, n == 16 || n == 20)
	}
}
