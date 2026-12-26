package parse

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func cisComputeWalkSample(t *testing.T) (cisProfile, [][]cisLine, []cisChecklistRow) {
	t.Helper()
	p := cisAzureCompute201()
	var pages [][]cisLine
	var rows []cisChecklistRow
	for _, w := range cisComputeWitnesses() {
		var lines []cisLine
		if w.midpage() {
			lines = pages[len(pages)-1]
			pages = pages[:len(pages)-1]
		}
		if w.owner != "6" && !w.midpage() {
			title := "Shade " + w.owner
			rows = append(rows, cisChecklistRow{ID: w.owner, Page: 425, Title: title})
			box := pciBox{72.024, 54.5562, 200, 72.3516}
			if w.owner == "5" {
				box.xmax = 250.5366
			}
			if w.owner == "7" {
				box.xmax = 375.91176
			}
			l := cisComputeSample(w.page, 0, 0, box, w.owner+" "+title)
			lines = append(lines, l)
		}
		if w.owner == "5" && !w.midpage() {
			offset := 1
			for k, n := range []int{1, 3, 6, 4, 1} {
				for j := range n {
					y := 80 + float64(offset)*15 + float64(k)*5
					l := cisComputeSample(332, offset, k+1, pciBox{72.024, y, 150, y + 13.38}, "Cyan")
					l.index = j
					l.fragments[0].index = j
					l.fragments[0].count = n
					lines = append(lines, l)
					offset++
				}
			}
		}
		before := cisComputeSample(w.page, w.layout-4, w.block-1, w.previous, "Before")
		before.index = w.previousLine
		before.fragments[0].index = w.previousLine
		before.fragments[0].count = w.previousLine + 1
		l := cisComputeSample(w.page, w.layout, w.block, w.box, "Blue Violet")
		l.layout.blanks = 3
		if w.midpage() {
			rows = append(rows, cisChecklistRow{ID: "6", Page: 425, Title: "Plum Tree"})
			lines = append(lines, cisComputeSample(332, 23, 8, pciBox{72.024, 447, 200, 460.38}, "Elm"), cisComputeSample(332, 25, 9, pciBox{72.024, 473, 200, 486.38}, "Oak"))
			before = cisComputeSample(332, 27, 10, w.previous, "• Yellow")
			before.words[1].ymin = 498.49
			before.words[1].ymax = 511.87
			before.layout.blanks = 1
			l = cisComputeSample(332, 29, 11, w.box, "6 Plum Tree")
			l.layout.blanks = 1
		}
		after := cisComputeSample(w.page, w.layout+1, w.block+1, w.following, "After")
		lines = append(lines, before, l, after)
		pages = append(pages, lines)
	}
	for _, lines := range pages {
		if err := cisNewComputeOwners(lines, p); err != nil {
			t.Fatalf("sample page %d: %v", lines[0].page, err)
		}
	}
	banner := cisComputeSample(24, 0, 0, pciBox{72.024, 54.9962, 300, 86.1716}, "Recommendations")
	pages[0] = append([]cisLine{banner}, pages[0]...)
	return p, pages, rows
}

func cisNewComputeOwners(lines []cisLine, p cisProfile) error {
	state := cisNewBlockState(&p.text)
	if err := state.ownBlocks(lines, p.main, &p.text, p.main.top); err != nil {
		return err
	}
	lines[0].layout.decision = &cisPageDecision{state.opening, state.openingLines}
	return nil
}

func TestCISBenchmark_AzureComputeDirectOwnership(t *testing.T) {
	for _, change := range []string{"valid", "missing", "repeat", "order", "extra", "wrong section", "marked", "title collision", "previous box", "next box", "previous line", "following block", "previous block", "next blank", "previous list", "following literal", "following field", "missing marker", "wide marker", "missing blank", "open table", "wrong next page", "prior content"} {
		t.Run(change, func(t *testing.T) {
			p, pages, rows := cisComputeWalkSample(t)
			mid := pages[3]
			marker := &mid[len(mid)-3]
			sub := pages[1]
			i := len(sub) - 2
			switch change {
			case "missing":
				pages = pages[:len(pages)-1]
				rows = rows[:len(rows)-1]
			case "repeat":
				pages = slices.Insert(pages, 2, pages[1])
			case "order":
				pages[1], pages[2] = pages[2], pages[1]
			case "extra":
				pages[1] = append(sub, sub[i])
			case "wrong section":
				sub[0].layout.decision.opening.ID = "30"
			case "marked":
				rows[1].Assessment = "Manual"
			case "title collision":
				rows[0].Title = "Blue   Violet"
			case "previous box":
				sub[i-1].ymin = math.Nextafter(sub[i-1].ymin, 0)
			case "next box":
				sub[i+1].xmax = math.Nextafter(sub[i+1].xmax, 0)
			case "previous line":
				sub[i-1].index++
			case "following block":
				sub[i+1].block++
			case "previous block":
				sub[i-1].block++
			case "next blank":
				sub[i+1].layout.blanks++
			case "previous list":
				sub[i-1].list = true
			case "following literal":
				sub[i+1].kind = cisLiteral
			case "following field":
				sub[i+1].kind = cisLabel
			case "missing marker":
				marker.style.marker = false
			case "wide marker":
				marker.style.wide = true
			case "missing blank":
				mid[len(mid)-2].layout.blanks = 0
			case "open table":
				marker.kind = cisTableRow
			case "wrong next page":
				pages[5][0].layout.decision.opening.Page++
			case "prior content":
				pages[3] = slices.Delete(mid, 2, 3)
			}
			heads, err := cisPrepareFields(p.geometry, p.main, p.text, pages, rows)
			if (err == nil) != (change == "valid") {
				t.Fatalf("unexpected result: %v", err)
			}
			if err != nil {
				return
			}
			if len(heads) != len(rows) || heads[4].ID != "6" || heads[4].Title != "Plum Tree" || heads[4].Body != "After Before\n\nBlue Violet\n\nAfter" || !strings.HasSuffix(heads[3].Body, "Before\n\nBlue Violet\n\nAfter\n\nElm\n\nOak\n• Yellow") {
				t.Fatal("incorrect boundary or paragraph serialization")
			}
			for _, h := range heads {
				if strings.Count(h.Body, "Blue Violet") != 1 {
					t.Fatal("lost or repeated prose")
				}
			}
		})
	}
}

func TestCISBenchmark_AzureComputeChecklistProof(t *testing.T) {
	p := cisAzureCompute201()
	for _, change := range []string{"valid", "misplaced row", "layout", "identifier", "box", "title column", "page", "tokens", "missing"} {
		t.Run(change, func(t *testing.T) {
			var lines []cisLine
			for i := range 17 {
				y := 667.48 - float64(14-i)*29
				bottom := y + 13.38
				right := 225.
				if i >= 14 {
					y = []float64{667.48, 696.396, 725.196}[i-14]
					bottom = []float64{680.86, 709.776, 738.576}[i-14]
					right = []float64{284.408, 323.876, 378.536}[i-14]
				}
				id := strconv.Itoa(i + 20)
				if i >= 14 {
					id = strconv.Itoa(i - 9)
				}
				raw := id + "   Fern"
				l := cisLine{page: 425, layout: &cisLayout{physical: 25 + i*2, raw: raw, blanks: 1, order: i}, words: []cisWord{{pciBox{76.224, y, 82.896, bottom}, id}, {pciBox{160.46, y, right, bottom}, "Fern"}}}
				lines = append(lines, l)
			}
			switch change {
			case "misplaced row":
				lines = lines[1:]
			case "layout":
				lines[15].layout.physical++
			case "identifier":
				lines[15].words[0].Text = "9"
				lines[15].layout.raw = "9   Fern"
			case "box":
				lines[16].words[0].xmax += 0.01
			case "title column":
				lines[14].words[1].xmin += 0.01
			case "page":
				lines[15].page++
			case "tokens":
				lines[15].layout.raw = "6   F ern"
			case "missing":
				lines = lines[:16]
			}
			_, err := p.summary.rows(lines, 100, nil)
			if (err == nil) != (change == "valid") {
				t.Errorf("wrong checklist result: %v", err)
			}
		})
	}
}
