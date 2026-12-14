package parse

import "strings"

func cisAWSGridPosition(l cisLine) bool {
	return l.page == 304 && l.block == 15 && l.index == 1
}

func cisAWSGridEvidence(l cisLine) bool {
	if l.joined || l.layout == nil || l.layout.physical != 29 || len(l.words) != 7 || l.words[0].pciBox != (pciBox{xmin: 83.424, ymin: 522.493, xmax: 160.82, ymax: 531.682}) {
		return false
	}
	offset := 0
	for _, r := range l.words[0].Text {
		if (r == '、') != (offset == 4 || offset == 8) {
			return false
		}
		offset++
	}
	if offset != 13 {
		return false
	}
	var expected strings.Builder
	expected.WriteByte(' ')
	for _, w := range l.words {
		if strings.ContainsRune(w.Text, ' ') {
			return false
		}
		expected.WriteByte(' ')
		expected.WriteString(w.Text)
	}
	return l.layout.raw == expected.String()
}

func cisAWSLiteralInventory(headings []cisBodyHeading) bool {
	seen := false
	for _, h := range headings {
		for _, l := range h.lines {
			if cisAWSGridPosition(l) {
				if seen || l.kind != cisLiteral {
					return false
				}
				seen = true
			}
		}
	}
	return seen
}
