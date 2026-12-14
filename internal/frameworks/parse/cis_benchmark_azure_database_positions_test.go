package parse

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func cisDatabaseMove(l *cisLine, shift float64) {
	l.ymin += shift
	l.ymax += shift
	for i := range l.words {
		l.words[i].ymin += shift
		l.words[i].ymax += shift
	}
}

func TestCISBenchmark_AzureDatabasePinnedCoordinates(t *testing.T) {
	p := cisAzureDatabase201()
	for _, test := range []struct {
		page   int
		layout []int
	}{
		{41, []int{2, 3, 4, 5, 7, 8, 12}}, {45, []int{14, 16}}, {53, []int{7, 11, 12}},
		{190, []int{0, 1, 2, 4, 6, 7, 8, 10, 12, 13, 14, 16, 17, 18, 20, 21, 22, 24}},
		{195, []int{33}}, {199, []int{51, 52, 53, 55, 56, 57}}, {200, []int{3}}, {215, []int{25}}, {216, []int{0, 1, 49}}, {217, []int{0, 44}}, {218, []int{0, 52}}, {219, []int{0, 48}}, {220, []int{0, 2, 3, 4}},
	} {
		for _, n := range test.layout {
			t.Run(fmt.Sprintf("page%d_layout%d", test.page, n), func(t *testing.T) {
				for _, change := range []string{"vertical", "height", "left", "right", "block", "index", "leading blank", "lost fragment"} {
					pages := cisDatabaseRegions()
					lines := pages[test.page-1]
					i := slices.IndexFunc(lines, func(l cisLine) bool { return l.layout.physical == n })
					if i < 0 {
						t.Fatal("missing test line")
					}
					l := &lines[i]
					switch change {
					case "vertical":
						cisDatabaseMove(l, 400)
					case "height":
						l.words[0].ymax = math.Nextafter(l.words[0].ymax, 0)
					case "left":
						l.words[0].xmin = math.Nextafter(l.words[0].xmin, 0)
					case "right":
						l.words[len(l.words)-1].xmax = math.Nextafter(l.words[len(l.words)-1].xmax, 0)
					case "block":
						l.fragments[len(l.fragments)-1].block++
					case "index":
						l.fragments[len(l.fragments)-1].index++
					case "leading blank":
						for _, line := range lines {
							line.layout.physical++
						}
					case "lost fragment":
						l.fragments = l.fragments[:len(l.fragments)-1]
					}
					if p.checkRegions(pages, cisDatabaseRawPages(pages)) == nil {
						t.Errorf("accepted %s", change)
					}
				}
			})
		}
	}
}

func TestCISBenchmark_AzureDatabaseHistoryRows(t *testing.T) {
	p := cisAzureDatabase201()
	for page := 216; page <= 219; page++ {
		for _, change := range []string{"valid", "shift", "height", "wrap", "center", "missing version", "missing row", "missing date", "extra column", "gap", "missing blank", "leading blank", "order", "moved block", "moved within band", "extra row"} {
			t.Run(fmt.Sprintf("page%d_%s", page, change), func(t *testing.T) {
				pages := cisDatabaseRegions()
				lines := pages[page-1]
				i := len(lines) - 3
				switch change {
				case "shift":
					for j := len(lines) - 9; j < len(lines); j++ {
						cisDatabaseMove(&lines[j], 30)
					}
				case "height":
					lines[i].words[0].ymax++
					lines[i].ymax++
				case "wrap":
					cisDatabaseMove(&lines[i+2], 400)
				case "center":
					cisDatabaseMove(&lines[i+1], 2)
				case "missing version":
					lines[i+1].words = lines[i+1].words[:1]
					lines[i+1].layout.raw = "Jun"
				case "missing row":
					pages[page-1] = slices.Delete(lines, i-3, i)
				case "missing date":
					lines[i+1].words = lines[i+1].words[1:]
					lines[i+1].layout.raw = "v2"
				case "extra column":
					lines[i+1].words = append(lines[i+1].words, lines[i+1].words[1])
					lines[i+1].layout.raw += " v2"
				case "gap":
					for j := i; j < len(lines); j++ {
						cisDatabaseMove(&lines[j], 10)
					}
				case "missing blank":
					lines[i].layout.blanks = 0
				case "leading blank":
					for _, line := range lines {
						line.layout.physical++
					}
				case "moved block":
					i = 2
					if page == 216 {
						i++
					}
					lines[i].fragments[0].block += 200
					lines[i].block += 200
				case "moved within band":
					i = 2
					if page == 216 {
						i++
					}
					lines[i].words[len(lines[i].words)-1].xmax -= 0.01
					lines[i].xmax -= 0.01
				case "extra row":
					for _, line := range lines[i:] {
						l := line
						l.words = slices.Clone(l.words)
						l.fragments = slices.Clone(l.fragments)
						l.block += 3
						for k := range l.fragments {
							l.fragments[k].block += 3
						}
						layout := *l.layout
						layout.physical += 4
						layout.order += 3
						l.layout = &layout
						cisDatabaseMove(&l, 47.64)
						pages[page-1] = append(pages[page-1], l)
					}
				case "order":
					lines[i], lines[i+2] = lines[i+2], lines[i]
				}
				want := change == "valid" || change == "moved block" || change == "moved within band"
				if (p.checkRegions(pages, cisDatabaseRawPages(pages)) == nil) != want {
					t.Fatal("incorrect history row validation")
				}
			})
		}
	}
}

func TestCISBenchmark_AzureDatabaseRowPositions(t *testing.T) {
	p := cisAzureDatabase201()
	for _, change := range []string{"valid", "leading blank", "wrap", "start", "separator", "wrong owner", "another edition"} {
		t.Run(change, func(t *testing.T) {
			f := p.text
			if change == "another edition" {
				f = cisAzureCompute201().text
			}
			m := &f.mapping
			m.layoutColumns.count = 5
			for j := 2; j < 5; j++ {
				x := float64(100 + j*5)
				m.layoutColumns.slots[j] = cisBand{x, x}
			}
			var boxes []cisLine
			var raw []cisLayout
			for i, n := range []int{12, 13, 14, 16} {
				y := 100 + 13.8*float64(i)
				blanks := 0
				if i == 3 {
					y += 8.14
					blanks = 1
				}
				if change == "wrong owner" {
					y += 22
					if i == 0 {
						boxes = append(boxes, cisComputeSample(45, 10, 1, pciBox{100, 100, 112, 113.38}, "v8"), cisComputeSample(45, 10, 2, pciBox{160, 100, 212, 113.38}, "Pine"))
						raw = append(raw, cisLayout{raw: "     v8         Pine", physical: 10})
						blanks = 1
					}
				}
				line := strings.Repeat(" ", 16) + "Mint"
				if i == 1 || i == 3 {
					boxes = append(boxes, cisComputeSample(45, n, 3, pciBox{100, y, 112, y + 13.38}, "v8"))
					line = "     v8         Mint"
				}
				boxes = append(boxes, cisComputeSample(45, n, 4, pciBox{160, y, 212, y + 13.38}, "Mint"))
				if change == "leading blank" || change == "another edition" || change == "wrap" && n == 14 || change == "start" && n == 16 {
					n++
				}
				if change == "separator" && i == 3 {
					blanks = 2
				}
				raw = append(raw, cisLayout{raw: line, physical: n, blanks: blanks})
			}
			boxes = append(boxes, cisComputeSample(45, 20, 8, pciBox{505, 760, 539, 769}, "Page 44"))
			raw = append(raw, cisLayout{raw: "Page 44"})
			planner := cisControlPlanner{cisText: f, main: p.main, geometry: p.geometry}
			_, _, err := planner.controlPlan(boxes, raw, cisBaseline{}, []cisTableLine{{boxes: [5]pciBox{{ymax: 90}}}})
			if (err == nil) != (change == "valid" || change == "another edition") {
				t.Errorf("incorrect row positions: %v", err)
			}
		})
	}
}

func TestCISBenchmark_AzureDatabaseWrapRequiresTable(t *testing.T) {
	p := cisAzureDatabase201()
	for _, n := range []int{14, 16} {
		for _, change := range []string{"prose", "header", "separator"} {
			pages := cisDatabaseRegions()
			for i, l := range pages[44] {
				if l.layout.physical == n {
					switch change {
					case "prose":
						pages[44][i].kind = cisProse
					case "header":
						pages[44][i].role = cisHeader
					case "separator":
						l.layout.blanks++
					}
				}
			}
			if p.checkRegions(pages, cisDatabaseRawPages(pages)) == nil {
				t.Errorf("accepted %s at %d", change, n)
			}
		}
	}
}

func TestCISBenchmark_AzureDatabaseEmptyLayout(t *testing.T) {
	p := cisAzureDatabase201()
	for _, tc := range []struct {
		page   int
		blanks []int
	}{
		{45, []int{15}}, {53, []int{8, 9, 10}}, {190, []int{3, 5, 9, 11, 15, 19}},
		{216, []int{2, 6, 10, 14, 18, 22, 26, 30, 34, 38, 42, 46}},
		{217, []int{1, 5, 9, 13, 17, 21, 25, 29, 33, 37, 41}},
		{218, []int{1, 5, 9, 15, 21, 25, 29, 33, 37, 43, 49}},
		{219, []int{1, 5, 9, 13, 19, 25, 29, 33, 37, 41, 45}}, {220, []int{1}},
	} {
		for _, i := range tc.blanks {
			for _, space := range []string{"", " "} {
				lines := make([]string, tc.blanks[len(tc.blanks)-1]+2)
				lines[0] = "Fern"
				lines[i] = space
				lines[len(lines)-1] = "Elm"
				layout := strings.Join(lines, "\n") + fmt.Sprintf("\nPage %d", tc.page-1)
				page := cisFixturePage(tc.page, cisFixtureBlock(40, 30, 10, "Fern"), cisFixtureBlock(40, 80, 10, "Elm"))
				in := PDFInputs{Layout: []string{layout}, BBox: []pdftext.Page{page}}
				for _, f := range []cisText{p.text, cisAzureCompute201().text} {
					if _, err := f.documentPages(in, tc.page, cisFixtureGeometry(), 300, 400, p.main); (err == nil) != (space == "" || !f.database) {
						t.Errorf("page %d layout %d space %q Database %v: %v", tc.page, i, space, f.database, err)
					}
				}
			}
		}
	}
}

func TestCISBenchmark_AzureDatabaseLastRowAndFragments(t *testing.T) {
	p := cisAzureDatabase201()
	for _, page := range []int{216, 217, 218, 219} {
		for _, change := range []string{"delete row and blank", "move blank inside wrap", "shorten last line"} {
			t.Run(fmt.Sprintf("page%d_%s", page, change), func(t *testing.T) {
				pages := cisDatabaseRegions()
				lines := pages[page-1]
				i := len(lines) - 3
				switch change {
				case "delete row and blank":
					pages[page-1] = lines[:i]
				case "move blank inside wrap":
					lines[i].layout.blanks = 0
					lines[i].layout.physical--
					lines[i+1].layout.blanks = 1
				case "shorten last line":
					l := &lines[i+2]
					l.xmax -= 0.02
					l.words[len(l.words)-1].xmax = l.xmax
				}
				if p.checkRegions(pages, cisDatabaseRawPages(pages)) == nil {
					t.Error("accepted invalid history end")
				}
			})
		}
	}
	for _, pos := range cisDatabasePositions() {
		if len(pos.boxes) < 2 {
			continue
		}
		t.Run(fmt.Sprintf("second_fragment_%d_%d", pos.page, pos.layout), func(t *testing.T) {
			pages := cisDatabaseRegions()
			lines := pages[pos.page-1]
			index := slices.IndexFunc(lines, func(l cisLine) bool { return l.layout.physical == pos.layout })
			l := &lines[index]
			word := &l.words[l.fragments[0].words]
			word.xmin = math.Nextafter(word.xmin, math.Inf(1))
			if p.checkRegions(pages, cisDatabaseRawPages(pages)) == nil {
				t.Error("accepted changed second fragment")
			}
		})
	}
}

func TestCISBenchmark_AzureDatabaseWordBoxes(t *testing.T) {
	p := cisAzureDatabase201()
	for _, tc := range []struct{ page, layout, fragment, word int }{{53, 11, 0, 0}, {190, 7, 0, 1}, {190, 17, 1, 0}, {217, 0, 1, 0}} {
		t.Run(fmt.Sprintf("page%d_layout%d_fragment%d", tc.page, tc.layout, tc.fragment), func(t *testing.T) {
			pages := cisDatabaseRegions()
			lines := pages[tc.page-1]
			i := slices.IndexFunc(lines, func(l cisLine) bool { return l.layout.physical == tc.layout })
			l := &lines[i]
			f := &l.fragments[tc.fragment]
			j := tc.word
			for _, prev := range l.fragments[:tc.fragment] {
				j += prev.words
			}
			left, right := l.words[j], l.words[j]
			left.Text, right.Text = left.Text[:1], right.Text[1:]
			mid := (left.xmin + left.xmax) / 2
			left.xmax, right.xmin = mid-0.1, mid+0.1
			l.words = slices.Replace(l.words, j, j+1, left, right)
			f.words++
			var tokens []string
			for _, word := range l.words {
				tokens = append(tokens, word.Text)
			}
			l.text = strings.Join(tokens, " ")
			l.layout.raw = l.text
			if !cisAzureTokens(*l) || p.checkRegions(pages, cisDatabaseRawPages(pages)) == nil {
				t.Error("accepted aligned word split")
			}
		})
	}
	for _, pos := range cisDatabasePositions() {
		for k := range pos.boxes {
			t.Run(fmt.Sprintf("page%d_layout%d_fragment%d_edges", pos.page, pos.layout, k), func(t *testing.T) {
				pages := cisDatabaseRegions()
				lines := pages[pos.page-1]
				i := slices.IndexFunc(lines, func(l cisLine) bool { return l.layout.physical == pos.layout })
				l := lines[i]
				start := 0
				for _, prev := range l.fragments[:k] {
					start += prev.words
				}
				words := l.words[start : start+l.fragments[k].words]
				source := cisDatabaseRawPages(pages).BBox[pos.page-1]
				if !pos.matches(l, source) {
					t.Fatal("invalid reference line")
				}
				for j := range words {
					w := &words[j]
					box := w.pciBox
					for _, edge := range []*float64{&w.xmin, &w.xmax, &w.ymin, &w.ymax} {
						*edge = math.Nextafter(*edge, math.Inf(1))
						if pos.matches(l, source) {
							t.Fatalf("accepted changed word box at %d", j)
						}
						w.pciBox = box
					}
				}
			})
		}
	}
}
