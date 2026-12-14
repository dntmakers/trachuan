package parse

func cisOCIAuditBlock(in PDFInputs) bool {
	return len(in.BBox) >= 73 && len(in.BBox[72].Blocks) > 18 && len(in.BBox[72].Blocks[18].Lines) == 1
}

func cisOCIAuditLine(l cisLine) bool {
	if l.page != 73 || l.block != 18 || l.index != 0 || l.joined || len(l.words) != 2 || l.layout == nil || l.layout.physical != 40 || l.layout.blanks != 1 || l.layout.raw != l.text {
		return false
	}
	for _, field := range cisFields() {
		if l.text == field.label {
			return false
		}
	}
	first, second := l.words[0], l.words[1]
	if first.pciBox != (pciBox{xmin: 72.024, ymin: 652.36, xmax: 106.02, ymax: 665.74}) || second.pciBox != (pciBox{xmin: 109.32, ymin: 652.36, xmax: 148.716, ymax: 665.74}) {
		return false
	}
	title := func(s string) bool {
		if len(s) != 5 || s[0] < 'A' || s[0] > 'Z' {
			return false
		}
		for i := 1; i < len(s); i++ {
			if s[i] < 'a' || s[i] > 'z' {
				return false
			}
		}
		return true
	}
	return title(first.Text) && len(second.Text) == 6 && second.Text[5] == ':' && title(second.Text[:5]) && l.text == first.Text+" "+second.Text
}

func cisOCIAuditInventory(headings []cisBodyHeading) bool {
	seen := false
	for i, h := range headings {
		field := ""
		for j, l := range h.lines {
			if l.kind == cisLabel {
				field = l.label
			}
			if !l.ociAudit {
				continue
			}
			if seen || i == 0 || i+1 == len(headings) || field != "Audit:" || !cisOCIAuditContext(h.lines, j) {
				return false
			}
			before, after := headings[i-1], headings[i+1]
			if !before.Profile || before.ID != "2.2" || before.Page != 68 || !h.Profile || h.ID != "2.3" || h.Page != 72 || !after.Profile || after.ID != "2.4" || after.Page != 77 {
				return false
			}
			seen = true
		}
	}
	return seen
}

func cisOCIAuditContext(lines []cisLine, at int) bool {
	if at == 0 || at+1 >= len(lines) || lines[at].kind != cisProse {
		return false
	}
	prev, next := lines[at-1], lines[at+1]
	if prev.page != 73 || prev.kind != cisLiteral || prev.block != 17 || prev.index != 1 || prev.joined || next.page != 73 || next.kind != cisProse || next.block != 19 || next.index != 0 || next.joined || next.layout == nil || next.layout.blanks != 0 {
		return false
	}
	remediation := false
	for i := at + 1; i < len(lines); i++ {
		l := lines[i]
		if l.kind != cisLabel {
			continue
		}
		if !remediation {
			if l.label != "Remediation:" || l.page != 75 {
				return false
			}
			remediation = true
		} else if l.label == "CIS Controls:" {
			return l.page == 76 && i+1 < len(lines) && lines[i+1].page == 76 && lines[i+1].kind == cisMappingRow && lines[i+1].role == cisHeader && lines[len(lines)-1].page == 76
		}
	}
	return false
}
