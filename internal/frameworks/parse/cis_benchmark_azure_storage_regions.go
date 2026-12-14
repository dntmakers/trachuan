package parse

import "strings"

func (p cisProfile) storageClosure(pages [][]cisLine, in PDFInputs) bool {
	if !p.storageCover(pages[0]) || !cisStorageCoordinates(pages, in) {
		return false
	}
	for i, lines := range pages[p.regions.history-1:] {
		if i == 0 {
			lines = lines[1:]
		}
		if !cisStorageHistoryPage(lines, in.BBox[p.regions.history-1+i]) {
			return false
		}
	}
	return true
}

func (p cisProfile) storageCover(lines []cisLine) bool {
	g := p.geometry
	g.contentX.min = 43.2
	dated := false
	for _, l := range lines {
		if !g.contentLine(l) {
			return false
		}
		if strings.HasPrefix(l.text, "v2.0.1 ") {
			if dated || !strings.HasSuffix(l.text, " 12-10-2026") || !cisAzureTokens(l) {
				return false
			}
			dated = true
		}
	}
	return dated
}

type cisStorageRow struct{ id, title string }

type cisStorageWrap struct {
	page, layout int
	id           string
}

type cisStorageAppendix struct {
	rows  []cisStorageRow
	wraps []cisStorageWrap
}

func (p cisProfile) storageAppendices(pages [][]cisLine, headings []cisBodyHeading) bool {
	var lists [8][]cisStorageRow
	for _, h := range headings {
		if !h.Profile {
			continue
		}
		found := false
		for _, l := range h.lines {
			if l.kind != cisMappingRow || l.role != cisHeader || l.layout.header == nil {
				continue
			}
			if found {
				return false
			}
			found = true
			for i, member := range l.layout.header.groups {
				if member {
					lists[i] = append(lists[i], cisStorageRow{h.ID, h.Title})
				}
			}
		}
		if !found {
			return false
		}
	}
	a := cisStorageAppendix{wraps: []cisStorageWrap{
		{299, 37, "4.1"}, {302, 37, "4.1"}, {305, 17, "7.2.2"}, {310, 23, "4.1"}, {313, 31, "7.2.2"},
	}}
	for i, start := range p.regions.appendices {
		end := p.regions.history
		if i+1 < len(lists) {
			end = p.regions.appendices[i+1]
		}
		a.rows = lists[i]
		for page := start; page < end; page++ {
			lines := pages[page-1]
			if page == start {
				if len(lines) < 2 {
					return false
				}
				lines = lines[2:]
			}
			if !a.page(lines) {
				return false
			}
		}
		if len(a.rows) > 0 {
			return false
		}
	}
	return len(a.wraps) == 0
}

func cisStorageAppendixLabels() [3]string {
	return [...]string{"Set", "Recommendation Correctly", "Yes No"}
}

func (a *cisStorageAppendix) page(lines []cisLine) bool {
	header := cisStorageAppendixLabels()
	if len(lines) <= len(header) {
		return false
	}
	offset := cisStorageAppendixOffset(lines[0].page)
	for i, label := range header {
		if lines[i].text != label || !cisAzureTokens(lines[i]) || lines[i].layout.physical != offset+i || lines[i].layout.blanks != 0 {
			return false
		}
	}
	data := lines[len(header):]
	if data[0].layout == nil || data[0].layout.physical != offset+len(header) || data[0].layout.blanks != 0 {
		return false
	}
	for _, l := range data {
		if l.page != lines[0].page || len(l.words) == 0 || !cisAzureTokens(l) {
			return false
		}
	}
	profile := cisStorageAppendixGeometry()
	cols, err := profile.columns(data)
	if err != nil {
		return false
	}
	rows, err := cisRowSpans(cols, cisRowRules{gaps: profile.gaps, headerBottom: lines[len(header)-1].ymax, tolerance: profile.centerTolerance, containment: profile.containmentTolerance, noBlankRows: true}, nil)
	if err != nil || len(rows) == 0 || len(rows) > len(a.rows) {
		return false
	}
	titles := cols[1]
	for i, row := range rows {
		expected := a.rows[0]
		cells := row.values
		if cells[0][0].text != expected.id || len(cells[2]) != 1 || cells[2][0].text != "☐" || len(cells[3]) != 1 || cells[3][0].text != "☐" {
			return false
		}
		n := len(cells[1])
		if !a.title(titles[:n], expected, cols[0][i].layout, cols[2][i].layout, cols[3][i].layout) {
			return false
		}
		titles = titles[n:]
		a.rows = a.rows[1:]
	}
	return len(titles) == 0
}

func cisStorageAppendixGeometry() cisSummary {
	return cisSummary{
		id: cisBand{77.184, 110.568}, title: cisBand{161.42, 467.312}, yes: cisBand{485.98, 496.312}, no: cisBand{518.62, 528.952},
		centerTolerance: 0.5059999999999718, containmentTolerance: 1.4880000000000564,
		gaps: cisBandSet{count: 2, slots: [10]cisBand{{0.41599999999994, 0.4500000000000455}, {6.655999999999949, 8.819999999999993}}},
	}
}

func (a *cisStorageAppendix) title(lines []cisLine, row cisStorageRow, id, yes, no *cisLayout) bool {
	var title strings.Builder
	for i, l := range lines {
		text := strings.Trim(l.layout.raw, " ")
		if l.layout == id {
			text = strings.TrimLeft(strings.TrimPrefix(text, row.id), " ")
		}
		for _, mark := range []*cisLayout{no, yes} {
			if l.layout == mark {
				text = strings.TrimRight(strings.TrimSuffix(text, "☐"), " ")
			}
		}
		title.WriteString(text)
		if i == len(lines)-1 {
			break
		}
		if !strings.HasSuffix(text, "-") {
			title.WriteByte(' ')
			continue
		}
		if len(a.wraps) == 0 || !strings.HasSuffix(l.layout.raw, "-") {
			return false
		}
		w := a.wraps[0]
		if w.id != row.id || w.page != l.page || w.layout != l.layout.physical {
			return false
		}
		a.wraps = a.wraps[1:]
	}
	return title.String() == row.title
}
