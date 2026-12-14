package parse

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"testing"
)

func cisDatabaseRegions() [][]cisLine {
	p := cisAzureDatabase201()
	pages := make([][]cisLine, 220)
	for i := range pages {
		pages[i] = []cisLine{cisComputeSample(i+1, 0, 0, pciBox{72, 100, 160, 114}, "Mint")}
	}
	for i, a := range p.regions.anchors() {
		box := pciBox{72.024, 54.9962, 300, 86.1716}
		if i >= 3 && i <= 6 {
			box = pciBox{72.024, 54.5562, 300, 72.3516}
		}
		lines := []cisLine{cisComputeSample(a.page, 0, 0, box, a.label)}
		if a.second != "" {
			lines = append(lines, cisComputeSample(a.page, 1, 0, pciBox{72.024, 91.7162, 300, 122.8916}, a.second))
		}
		pages[a.page-1] = lines
	}
	for i := 216; i < 220; i++ {
		pages[i] = nil
	}
	pages[194][0].layout.decision = &cisPageDecision{opening: &cisBodyHeading{ID: "14", Page: 195}, openingLines: 1}
	a := cisComputeSample(190, 0, 0, pciBox{72.024, 54.5562, 300, 72.31968}, "9.9 Pink")
	a.kind = cisHeading
	a.fragments[0].count = 2
	b := cisComputeSample(190, 1, 0, pciBox{72.024, 75.5762, 280, 93.33968}, "Petal (Automated)")
	b.kind = cisHeading
	b.index = 1
	b.fragments[0] = cisFragment{0, 1, 2, 2}
	_, heads := cisDatabaseSequence()
	a.layout.decision = &cisPageDecision{opening: &heads[1], openingLines: 2}
	pages[189] = append([]cisLine{a, b}, heads[1].lines...)
	for _, pos := range cisDatabasePositions() {
		lines := pages[pos.page-1]
		i := slices.IndexFunc(lines, func(l cisLine) bool { return l.layout.physical == pos.layout })
		if i < 0 {
			lines = append(lines, cisLine{page: pos.page, layout: &cisLayout{physical: pos.layout}})
			i = len(lines) - 1
		}
		l := &lines[i]
		l.block, l.index = pos.boxes[0].block, pos.boxes[0].index
		l.pciBox = pos.boxes[0].box
		l.joined = len(pos.boxes) > 1
		if pos.page == 45 {
			l.kind = cisMappingRow
			l.role = cisRowCell
			if pos.layout == 16 {
				l.layout.blanks = 1
			}
		}
		l.fragments = nil
		l.words = nil
		var tokens []string
		for j, b := range pos.boxes {
			v := "Mint"
			if pos.page == 216 && pos.layout == 1 || pos.page >= 217 && pos.layout == 0 {
				v = []string{"Date", "Version", "Description"}[j]
			} else if pos.page == 220 && b.box.xmin < 210 {
				v = []string{"Jun", "v2"}[j]
			} else if pos.page == 190 && pos.layout == 4 {
				v = "• Level 1"
			} else if len(pos.boxes) == 1 && l.text != "" {
				v = l.text
			}
			if sample := cisDatabaseSampleRole(l, pos, j); sample != "" {
				v = sample
			}
			boxes := pos.wordBoxes(j)
			fields := strings.Fields(v)
			if extra := len(boxes) - len(fields); extra > 0 {
				at := 1
				if strings.HasSuffix(v, ":") {
					at = 0
				}
				fields = slices.Insert(fields, at, slices.Repeat([]string{"Elm"}, extra)...)
			}
			tokens = append(tokens, strings.Join(fields, " "))
			for k, box := range boxes {
				l.words = append(l.words, cisWord{box, fields[k]})
			}
			count := b.index + 1
			if pos.page == 190 && b.block == 0 {
				count = 2
			}
			l.fragments = append(l.fragments, cisFragment{b.block, b.index, count, len(boxes)})
			l.xmax = b.box.xmax
			l.ymin = min(l.ymin, b.box.ymin)
			l.ymax = max(l.ymax, b.box.ymax)
		}
		l.text = strings.Join(tokens, " ")
		l.layout.raw = l.text
		if l.layout.second != nil {
			l.layout.raw = strings.Join(tokens[:2], " ")
			l.layout.second.raw = strings.Join(tokens[2:], " ")
		}
		pages[pos.page-1] = lines
	}
	for page := 216; page <= 219; page++ {
		lines := pages[page-1]
		pages[page-1] = cisDatabaseHistorySample(lines[:len(lines)-1], lines[len(lines)-1])
	}
	for _, lines := range pages {
		slices.SortFunc(lines, func(a, b cisLine) int { return cmp.Compare(a.layout.physical, b.layout.physical) })
		for i, l := range lines {
			l.layout.order = i
			if i > 0 && l.page >= 216 {
				l.layout.blanks = l.layout.physical - lines[i-1].layout.physical - 1
			}
		}
	}
	return pages
}

func TestCISBenchmark_AzureDatabaseRegions(t *testing.T) {
	p := cisAzureDatabase201()
	r := p.regions
	if r.contents != 3 || r.overview != 6 || r.intro != [4]int{10, 11, 14, 15} || r.main != 16 || r.summary != 196 || r.appendices != [8]int{201, 202, 205, 208, 209, 210, 212, 215} || r.history != 216 || r.pages != 220 {
		t.Fatal("unexpected page regions")
	}
	for _, change := range []string{"valid", "cover", "owner", "assessed", "last block", "last line", "last layout", "extra body", "appendix", "extra appendix", "header", "header column", "missing column", "moved column", "crossing", "history layout", "missing history", "extra history", "heading block", "heading index", "heading layout", "heading length", "heading kind", "heading owner", "heading split"} {
		t.Run(change, func(t *testing.T) {
			pages := cisDatabaseRegions()
			body := pages[194]
			hist := pages[219]
			opening := pages[189]
			switch change {
			case "cover":
				pages[0][0].words[0].xmin = 43
			case "owner":
				body[0].layout.decision.opening.ID = "15"
			case "assessed":
				body[0].layout.decision.opening.Assessment = "Manual"
			case "last block":
				body[len(body)-1].block++
			case "last line":
				body[len(body)-1].index++
			case "last layout":
				body[len(body)-1].layout.physical++
			case "extra body":
				pages[194] = append(body, pages[0][0])
			case "appendix":
				pages[214][2].layout.physical++
			case "extra appendix":
				pages[214] = append(pages[214], pages[0][0])
			case "header":
				hist[0].words[0].Text = "Other"
			case "header column":
				hist[0].words[2].xmin--
			case "missing column":
				hist[2].words = hist[2].words[:1]
				hist[2].layout.raw = "Jun"
			case "moved column":
				hist[2].words[1].xmin = 80
			case "crossing":
				hist[2].words[0].xmax = 154
			case "history layout":
				hist[2].layout.physical++
			case "missing history":
				pages[219] = hist[:3]
			case "extra history":
				pages[219] = append(hist, hist[3])
			case "heading block":
				opening[1].block++
			case "heading index":
				opening[1].index++
			case "heading layout":
				opening[0].layout.physical++
			case "heading length":
				opening[0].layout.decision.openingLines = 1
			case "heading kind":
				opening[1].kind = cisProse
			case "heading owner":
				opening[0].layout.decision.opening.ID = "9.8"
			case "heading split":
				opening[1].fragments = append(opening[1].fragments, cisFragment{})
			}
			if err := p.checkRegions(pages, cisDatabaseRawPages(pages)); (err == nil) != (change == "valid") {
				t.Errorf("unexpected closure: %v", err)
			}
		})
	}
}

func TestCISBenchmark_AzureDatabaseSubheadInventory(t *testing.T) {
	p := cisAzureDatabase201()
	for _, change := range []string{"valid", "other edition", "missing", "repeat", "order", "wrong owner", "marked", "collision", "neighbor", "prior block", "following block", "following blank", "prior blank", "prior literal", "next list"} {
		t.Run(change, func(t *testing.T) {
			var pages [][]cisLine
			var rows []cisChecklistRow
			for _, w := range cisDatabaseWitnesses() {
				h := cisComputeSample(w.page, 0, 0, pciBox{72.024, 54.5562, 280, 72.3516}, w.owner+" Fern")
				before := cisComputeSample(w.page, w.layout-4, w.block-1, w.previous, "Before")
				before.index = w.previousLine
				before.fragments[0].index = w.previousLine
				before.fragments[0].count = w.previousLine + 1
				sub := cisComputeSample(w.page, w.layout, w.block, w.box, "Blue Violet")
				sub.layout.blanks = 3
				after := cisComputeSample(w.page, w.layout+1, w.block+1, w.following, "After")
				lines := []cisLine{h, before, sub, after}
				if err := cisNewComputeOwners(lines, p); err != nil {
					t.Fatal(err)
				}
				pages = append(pages, lines)
				rows = append(rows, cisChecklistRow{ID: w.owner, Title: "Fern"})
			}
			pages[0] = slices.Insert(pages[0], 0, cisComputeSample(23, 0, 0, pciBox{72.024, 54.9962, 300, 86.1716}, "Recommendations"))
			f := p.text
			switch change {
			case "other edition":
				f = cisAzureCompute201().text
			case "missing":
				pages = pages[:len(pages)-1]
				rows = rows[:len(rows)-1]
			case "repeat":
				pages = slices.Insert(pages, 2, pages[1])
				rows = slices.Insert(rows, 2, rows[1])
			case "order":
				pages[1], pages[2] = pages[2], pages[1]
			case "wrong owner":
				pages[1][0].layout.decision.opening.ID = "8"
				rows[1].ID = "8"
			case "marked":
				rows[1].Assessment = "Manual"
			case "collision":
				rows[0].Title = "Blue   Violet"
			case "neighbor":
				pages[1][1].xmax++
			case "prior block":
				pages[1][1].block++
			case "following block":
				pages[1][3].block++
			case "following blank":
				pages[1][3].layout.blanks++
			case "prior blank":
				pages[1][2].layout.blanks--
			case "prior literal":
				pages[1][1].kind = cisLiteral
			case "next list":
				pages[1][3].list = true
			}
			hs, err := cisWalkPrepared(p.geometry, p.main, &f, pages)
			if (err == nil && f.computeOwners(rows, hs)) != (change == "valid") {
				t.Fatalf("unexpected ownership: %v", err)
			}
			if change == "valid" {
				for _, h := range hs {
					if body, e := f.text(h.lines, p.main); e != nil || body != "Before\n\nBlue Violet\n\nAfter" {
						t.Fatal("subhead not separate direct prose")
					}
				}
			}
		})
	}
}

func cisDatabaseHistorySample(lines []cisLine, end cisLine) []cisLine {
	header := lines[len(lines)-1]
	start := 90.56
	if end.page == 216 {
		start = 137.24
	}
	n := header.layout.physical + 2
	groups := min(11, (end.layout.physical-n+2)/4)
	if end.page == 216 {
		groups++
	}
	extraLines := (end.layout.physical - n + 2 - 4*groups) / 2
	wraps := int(math.Round((end.ymin - start - 31.9*float64(groups-1)) / 15.73))
	triple := wraps - groups - 2*extraLines
	step := (end.ymin - start - 31.9*float64(groups-1)) / float64(wraps)
	top := start
	for group := 0; group < groups; group++ {
		size := 2
		if group == groups-1 {
			size = end.index + 1
		} else if group > 0 && group <= extraLines {
			size = 4
		} else if group > extraLines && group <= extraLines+triple-(end.index-1) {
			size = 3
		}
		block := 100 + 3*group
		if group == groups-1 {
			block = end.block
		}
		span := float64(size-1) * step
		for i := 0; i < size; i++ {
			y := math.Round((top+float64(i)*step)*1000) / 1000
			line := cisComputeSample(end.page, n, block, pciBox{213.05, y, 350, y + 13.38}, "Birch Fern")
			line.index = i
			line.fragments = []cisFragment{{block, i, size, len(line.words)}}
			if group == groups-1 && i == size-1 {
				line = end
			}
			if i == size/2 {
				cy := math.Round((top+span/2)*1000) / 1000
				mid := cisComputeSample(end.page, n, block+1, pciBox{78.144, cy, 179.708, cy + 13.38}, "Jun v2")
				mid.words[0].xmax = 134.252
				mid.words[1].xmin = 153.02
				mid.joined = true
				mid.fragments = []cisFragment{{block + 1, 0, 1, 1}, {block + 2, 0, 1, 1}}
				if size%2 == 0 {
					lines = append(lines, mid)
					n++
					line.layout.physical = n
				} else {
					mid.words = append(mid.words, line.words...)
					mid.fragments = append(mid.fragments, line.fragments...)
					mid.xmax = line.xmax
					mid.text += " " + line.text
					mid.layout.raw = mid.text
					line = mid
				}
			}
			lines = append(lines, line)
			n++
		}
		top += span + 31.9
		n++
	}
	return lines
}
