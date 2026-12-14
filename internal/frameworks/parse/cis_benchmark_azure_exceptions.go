package parse

import (
	"fmt"
	"strconv"
	"strings"
)

const cisAzureFurniture = "verified Azure footer"

func (f cisText) azureFooter(boxes []cisLine, layout string, g cisGeometry, state *cisBlockState, previous []cisLine) (cisLine, error) {
	invalid := func() (cisLine, error) { return cisLine{}, fmt.Errorf("invalid benchmark footer-only page") }
	if !f.azure || !f.mapping.pageLocal || len(boxes) != 1 || boxes[0].page != 109 || state.pendingMapping || state.previous != nil || len(state.mapping) == 0 || len(previous) == 0 {
		return invalid()
	}
	last := previous[len(previous)-1]
	if last.page != 108 || last.kind != cisMappingRow || last.role != cisRowCell {
		return invalid()
	}
	footer, err := f.footerOnly(boxes, layout, g, 109)
	if err != nil {
		return invalid()
	}
	state.mapping = nil
	return footer, nil
}

func (f cisText) footerOnly(boxes []cisLine, layout string, g cisGeometry, page int) (cisLine, error) {
	invalid := func() (cisLine, error) { return cisLine{}, fmt.Errorf("invalid benchmark footer-only page") }
	text := strings.Trim(layout, " \n")
	if len(boxes) != 1 || boxes[0].page != page || cisPageNumber(text) != strconv.Itoa(page-1) || strings.Contains(text, "\n") {
		return invalid()
	}
	ls, err := f.alignLines(boxes, []cisLayout{{raw: text}})
	if err != nil || len(ls) != 1 || !g.validFooter(ls[0], page) {
		return invalid()
	}
	ls[0].exclusion = cisAzureFurniture
	return ls[0], nil
}

func (f cisText) omissionIndex(rows []cisChecklistRow, headings []cisBodyHeading) (int, error) {
	if !f.azure {
		return -1, nil
	}
	invalid := func() (int, error) { return -1, fmt.Errorf("invalid benchmark field evidence") }
	if len(rows) != len(headings) {
		return invalid()
	}
	found := -1
	for i, h := range headings {
		if rows[i].ID != h.ID || rows[i].Assessment != h.Assessment {
			return invalid()
		}
		if h.ID != "5.3.4" {
			continue
		}
		if found != -1 || i == 0 || i+1 >= len(headings) || h.Page != 59 || !h.Profile || h.Assessment == "" || len(h.lines) == 0 {
			return invalid()
		}
		left, right := headings[i-1], headings[i+1]
		if left.ID != "5.3.3" || left.Page != 55 || right.ID != "5.3.5" || right.Page != 61 {
			return invalid()
		}
		last := h.lines[len(h.lines)-1]
		if last.page != 60 || last.kind != cisMappingRow || last.role != cisRowCell {
			return invalid()
		}
		found = i
	}
	if found < 0 {
		return invalid()
	}
	return found, nil
}
