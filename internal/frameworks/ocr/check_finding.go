package ocr

import (
	"encoding/json"
	"errors"
	"strings"
)

func decodeCheckFinding(raw json.RawMessage, pages []Page) (checkFinding, error) {
	invalid := func() (checkFinding, error) { return checkFinding{}, errors.New("invalid checker finding") }
	fields, err := exactCheckObject(raw, "page", "kind", "ocr", "pdf", "note", "affects_structure")
	if err != nil {
		return invalid()
	}
	page, e1 := readCheckValue[int](fields["page"])
	kind, e2 := readCheckValue[string](fields["kind"])
	ocr, e3 := readCheckValue[string](fields["ocr"])
	pdf, e4 := readCheckValue[string](fields["pdf"])
	note, e5 := readCheckValue[string](fields["note"])
	structure, e6 := readCheckValue[string](fields["affects_structure"])
	if e1 != nil || e2 != nil || e3 != nil || e4 != nil || e5 != nil || e6 != nil || page < 1 || page > len(pages) {
		return invalid()
	}
	for _, value := range []string{kind, ocr, pdf, note, structure} {
		if !validCheckString(value) {
			return invalid()
		}
	}
	ocrCollapsed, pdfCollapsed := collapseCheck(ocr), collapseCheck(pdf)
	switch kind {
	case "document_number", "date", "article_label", "amount":
		if ocrCollapsed == "" || pdfCollapsed == "" || structure != "not_applicable" {
			return invalid()
		}
	case "extra_text":
		if ocrCollapsed == "" || pdfCollapsed != "" || (structure != "yes" && structure != "no" && structure != "uncertain") {
			return invalid()
		}
	case "missing_text":
		if ocrCollapsed != "" || pdfCollapsed == "" || (structure != "yes" && structure != "no" && structure != "uncertain") {
			return invalid()
		}
	default:
		return invalid()
	}
	if ocrCollapsed != "" && !strings.Contains(strings.Join(strings.Fields(pages[page-1].Text), " "), strings.Join(strings.Fields(ocr), " ")) {
		return invalid()
	}
	return checkFinding{Page: page, Kind: kind, OCR: ocr, PDF: pdf, Note: note, AffectsStructure: structure}, nil
}
