package docx

func allowedElement(parent, name string) bool {
	switch parent {
	case "":
		return name == "document"
	case "document":
		return name == "body"
	case "body":
		return oneOf(name, "p", "tbl", "sectPr")
	case "tbl":
		return oneOf(name, "tblPr", "tblGrid", "tr")
	case "tblGrid":
		return name == "gridCol"
	case "tr":
		return oneOf(name, "trPr", "tc")
	case "tc":
		return oneOf(name, "tcPr", "p")
	case "p":
		return oneOf(name, "pPr", "r", "hyperlink")
	case "hyperlink":
		return name == "r"
	case "r":
		return oneOf(name, "rPr", "t", "tab", "br")
	case "pPr":
		return oneOf(name, "pStyle", "jc", "spacing", "ind", "keepNext", "keepLines", "pageBreakBefore", "widowControl", "contextualSpacing", "rPr")
	case "rPr":
		return oneOf(name, "rStyle", "rFonts", "b", "bCs", "i", "iCs", "u", "sz", "szCs", "color", "highlight", "lang", "vertAlign", "strike", "caps", "smallCaps", "spacing", "kern", "noProof")
	case "tblPr":
		return oneOf(name, "tblStyle", "tblW", "jc", "tblLayout", "tblInd", "tblLook", "tblBorders", "tblCellMar")
	case "trPr":
		return oneOf(name, "trHeight", "cantSplit", "tblHeader", "jc")
	case "tcPr":
		return oneOf(name, "tcW", "vAlign", "shd", "tcBorders", "tcMar", "textDirection", "noWrap")
	case "tblBorders", "tcBorders":
		return oneOf(name, "top", "left", "bottom", "right", "insideH", "insideV", "start", "end")
	case "tblCellMar", "tcMar":
		return oneOf(name, "top", "left", "bottom", "right", "start", "end")
	case "sectPr":
		return oneOf(name, "pgSz", "pgMar", "cols", "docGrid", "headerReference", "footerReference", "type", "titlePg", "pgNumType")
	}
	return false
}

func oneOf(value string, values ...string) bool {
	for _, v := range values {
		if value == v {
			return true
		}
	}
	return false
}
