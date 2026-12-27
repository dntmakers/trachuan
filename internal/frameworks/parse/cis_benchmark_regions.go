package parse

import (
	"fmt"
	"math"
	"strconv"
)

type cisRegions struct {
	introTop                                          cisBandSet
	contents, overview, main, summary, history, pages int
	intro                                             [4]int
	appendices                                        [8]int
	introHeight, secondTop, historyTop                cisBand
	historyColumns                                    cisBandSet
	historyLimit                                      float64
}

func (r cisRegions) validateHistoryLimit(ordinary float64) error {
	if r.historyLimit != 0 && (r.history == 0 || !(r.historyLimit > ordinary && r.historyLimit < math.Inf(1))) {
		return fmt.Errorf("invalid benchmark history limit")
	}
	return nil
}

type cisProfile struct {
	gridSHA     string
	titleTokens bool
	geometry    cisGeometry
	main        cisMain
	summary     cisSummary
	text        cisText
	regions     cisRegions
	exceptions  cisExceptions
}

func cisWithinBudget(in PDFInputs) bool {
	const limit = 50_000_000
	remaining := limit
	consume := func(parts ...string) bool {
		for _, part := range parts {
			if len(part) > remaining {
				return false
			}
			remaining -= len(part)
		}
		return true
	}
	for _, page := range in.Layout {
		if !consume(page) {
			return false
		}
	}
	remaining = limit
	for _, p := range in.BBox {
		if !consume(p.Width, p.Height) {
			return false
		}
		for _, b := range p.Blocks {
			if !consume(b.XMin, b.XMax, b.YMin, b.YMax) {
				return false
			}
			for _, l := range b.Lines {
				if !consume(l.XMin, l.XMax, l.YMin, l.YMax) {
					return false
				}
				for _, w := range l.Words {
					if !consume(w.XMin, w.XMax, w.YMin, w.YMax, w.Text) {
						return false
					}
				}
			}
		}
	}
	return true
}

func cisBenchmarkPages(in PDFInputs, sourceSHA string, p cisProfile) ([]Node, error) {
	if !cisBenchmarkProfileMatches(sourceSHA, p) {
		return nil, fmt.Errorf("source fingerprint mismatch")
	}
	return cisBenchmarkPagesResolved(in, sourceSHA, p)
}

func cisBenchmarkPagesResolved(in PDFInputs, sourceSHA string, p cisProfile) ([]Node, error) {
	if err := p.geometry.validate(&p.main, &p.text, &p.summary, &p.regions); err != nil {
		return nil, err
	}
	if !cisWithinBudget(in) {
		return nil, fmt.Errorf("benchmark input limit exceeded")
	}
	r := p.regions
	if len(in.BBox) != r.pages || r.pages < r.history || in.Replacements != 0 {
		return nil, fmt.Errorf("invalid benchmark document")
	}
	if p.text.oci && !cisOCIAuditBlock(in) {
		return nil, fmt.Errorf("invalid benchmark audit block")
	}
	pages, err := p.text.regionPages(in, 1, p.geometry, r, p.main)
	if err != nil {
		return nil, err
	}
	if err = p.checkRegions(pages, in); err != nil {
		return nil, err
	}
	if p.text.storage && !p.storageClosure(pages, in) {
		return nil, fmt.Errorf("invalid benchmark region closure")
	}
	rows, err := cisChecklist(pages[r.summary-1:r.appendices[0]-1], p.geometry, p.summary)
	if err != nil {
		return nil, err
	}
	body := pages[r.main-1 : r.summary-1]
	if p.text.azure && (r.main != 18 || r.summary != 639 || len(body[109-r.main]) != 1 || body[109-r.main][0].exclusion != cisAzureFurniture || !cisAzureInventory(body, cisAzureMarkers, cisAzureWide, cisAzureLiterals())) {
		return nil, fmt.Errorf("invalid benchmark style inventory")
	}
	if p.text.compute && (r.main != 17 || r.summary != 420 || !cisAzureInventory(body, cisComputeMarkers, cisComputeWide, nil)) {
		return nil, fmt.Errorf("invalid benchmark style inventory")
	}
	if p.text.storage && (r.main != 17 || r.summary != 290 || !cisStorageUnmarked(body) || !cisAzureInventory(body, cisStorageMarkers, cisStorageWide, nil)) {
		return nil, fmt.Errorf("invalid benchmark style inventory")
	}
	if p.text.database && (r.main != 16 || r.summary != 196 || !cisAzureInventory(body, cisDatabaseMarkers, cisDatabaseWide, nil)) {
		return nil, fmt.Errorf("invalid benchmark style inventory")
	}
	if p.text.aiml && !cisAzureInventory(body, cisAIMLMarkers, cisAIMLWide, nil) {
		return nil, fmt.Errorf("invalid benchmark marker inventory")
	}
	headings, err := cisPrepareFields(p.geometry, p.main, p.text, body, rows)
	if err != nil {
		return nil, err
	}
	if p.text.storage && !p.storageAppendices(pages, headings) {
		return nil, fmt.Errorf("invalid benchmark appendix rows")
	}
	if p.text.aiml && !cisAIMLAppendixMatches(pages[547:551], headings) {
		return nil, fmt.Errorf("invalid benchmark appendix closure")
	}
	if !cisGridInventory(headings, p.gridSHA) || p.text.aws && !cisAWSLiteralInventory(headings) {
		return nil, fmt.Errorf("invalid benchmark literal inventory")
	}
	nodes, err := cisBenchmarkInventory(rows, headings, sourceSHA, p.exceptions, p.titleTokens)
	if err != nil {
		return nil, err
	}
	if p.text.fieldSHA != "" && !cisFieldInventory(headings, p.text.fieldSHA) {
		return nil, fmt.Errorf("invalid benchmark field inventory")
	}
	if !p.text.labelLines.inventory(headings, p.main) {
		return nil, fmt.Errorf("invalid benchmark label inventory")
	}
	return nodes, nil
}

type cisAnchor struct {
	page          int
	label, second string
}

func (r cisRegions) anchors() []cisAnchor {
	anchors := []cisAnchor{{2, "Terms of Use", ""}, {r.contents, "Table of Contents", ""}, {r.overview, "Overview", ""},
		{r.intro[0], "Consensus Guidance", ""}, {r.intro[1], "Typographical Conventions", ""}, {r.intro[2], "Profile Definitions", ""}, {r.intro[3], "Acknowledgements", ""},
		{r.main, "Recommendations", ""}, {r.summary, "Appendix: Summary Table", ""}}
	for i, page := range r.appendices {
		label := "Appendix: CIS Controls v" + strconv.Itoa(8-i/4)
		second := "Unmapped Recommendations"
		if i%4 < 3 {
			label += " IG " + strconv.Itoa(i%4+1)
			second = "Mapped Recommendations"
		}
		anchors = append(anchors, cisAnchor{page, label, second})
	}
	if r.history != 0 {
		anchors = append(anchors, cisAnchor{r.history, "Appendix: Change History", ""})
	}
	return anchors
}

func (p cisProfile) checkRegions(pages [][]cisLine, in PDFInputs) error {
	r := p.regions
	if len(pages) != r.pages || (r.history == 0) != p.text.aiml {
		return fmt.Errorf("invalid benchmark region closure")
	}
	if p.text.database && (!r.databaseClosure(pages, in) || !cisDatabaseOpening(pages[189])) {
		return fmt.Errorf("invalid benchmark Database page evidence")
	}
	anchors := r.anchors()
	for i := 1; i < len(anchors); i++ {
		if anchors[i].page < anchors[i-1].page || (anchors[i].page == anchors[i-1].page && (i < 3 || i > 6)) {
			return fmt.Errorf("invalid benchmark region order")
		}
	}
	cover := pages[0]
	for _, line := range cover {
		if p.text.database && !p.geometry.contentLine(line) || cisPageNumber(line.text) != "" || p.geometry.footerY.position(line, cisVertical) != cisBefore {
			return fmt.Errorf("numbered benchmark cover")
		}
	}
	last := r.pages
	if p.text.aiml {
		last--
		if len(pages[last]) != 1 || pages[last][0].exclusion != cisAzureFurniture || pages[last][0].page != r.pages {
			return fmt.Errorf("missing terminal benchmark footer")
		}
		for _, lines := range pages[:last] {
			for _, line := range lines {
				if line.text == "Appendix: Change History" {
					return fmt.Errorf("unexpected benchmark history")
				}
			}
		}
	}
	for i := 1; i < last; i++ {
		page := i + 1
		if page >= r.main && page < r.appendices[0] {
			continue
		}
		lines := pages[i]
		introIndex := 0
		for j, a := range anchors {
			if j >= 3 && j <= 6 {
				k := j - 3
				top := r.introTop.slots[k]

				found := false
				for pos, l := range lines {
					if l.text != a.label {
						continue
					}
					if page != a.page || found || pos < introIndex || top.position(l, cisTop) != cisInside || p.geometry.regionLeft.position(l, cisLeft) != cisInside || r.introHeight.position(l, cisHeight) != cisInside {
						return fmt.Errorf("invalid benchmark introduction")
					}
					found = true
					introIndex = pos + 1
				}
				if found != (page == a.page) {
					return fmt.Errorf("missing benchmark introduction")
				}
				continue
			}
			if page != a.page {
				if lines[0].text == a.label {
					return fmt.Errorf("unexpected benchmark region")
				}
				continue
			}
			g := p.geometry
			if !g.opener(lines[0], a.label) {
				return fmt.Errorf("invalid benchmark region opener")
			}
			if a.second != "" && (len(lines) < 2 || r.secondTop.position(lines[1], cisTop) != cisInside || g.regionLeft.position(lines[1], cisLeft) != cisInside || g.regionHeight.position(lines[1], cisHeight) != cisInside || lines[1].text != a.second) {
				return fmt.Errorf("invalid benchmark appendix")
			}
		}
		if page == r.history && !r.historyHeader(lines[1:]) {
			return fmt.Errorf("invalid benchmark history header")
		}
	}
	return nil
}

func (r cisRegions) historyHeader(lines []cisLine) bool {
	var values [3]string
	for _, l := range lines {
		if r.historyTop.position(l, cisTop) == cisAfter {
			break
		}
		if r.historyTop.position(l, cisTop) != cisInside {
			return false
		}
		for _, w := range l.words {
			b := w.pciBox
			found := false
			for j, col := range r.historyColumns.active() {
				if col.contains(b.xmin, b.xmax) {
					if found || values[j] != "" {
						return false
					}
					found = true
					values[j] = w.Text
				}
			}
			if !found {
				return false
			}
		}
	}
	return values == [3]string{"Date", "Version", "Description"}
}
