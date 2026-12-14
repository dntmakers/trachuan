package parse

import (
	"math"
	"strconv"
	"strings"
	"testing"
)

func cisAIMLTestRow(id, title string, box pciBox) cisLine {
	l := cisLine{page: 551, layout: &cisLayout{}, pciBox: box}
	for j, x := range []float64{80, 180, 486, 519} {
		word := []string{id, title, "☐", "☐"}[j]
		l.words = append(l.words, cisWord{pciBox{x, box.ymin, x + 5, box.ymax}, word})
	}
	l.text = id + " " + title + " ☐ ☐"
	l.layout.raw = l.text
	return l
}

func cisAIMLNear(b cisBand) []float64 {
	return []float64{math.Nextafter(b.min, math.Inf(-1)), b.min, math.Nextafter(b.min, b.max), math.Nextafter(b.max, b.min), b.max, math.Nextafter(b.max, math.Inf(1))}
}

func TestCISBenchmark_AzureAIMLAppendixGaps(t *testing.T) {
	for kind, b := range []cisBand{{0.41600000000005366, 0.45000000000001705}, {6.656000000000063, 7.740000000000009}} {
		for _, gap := range append(cisAIMLNear(b), 6.62) {
			const bottom = 1.0 / 1024
			top := bottom + gap
			if top-bottom != gap {
				t.Fatal("fixture rounded the gap")
			}
			a := cisAIMLTestRow("1", "Blue", pciBox{ymin: bottom / 2, ymax: bottom})
			second := cisAIMLTestRow("2", "Clock", pciBox{ymin: top, ymax: top + 12})
			second.layout.order = 1
			if kind == 0 {
				second.words = second.words[1:2]
				second.layout.raw = "Clock"
				second.text = "Clock"
				for _, j := range []int{0, 2, 3} {
					a.words[j].ymax = top + 12
				}
			}
			rows, err := cisAIMLAppendixRows([]cisLine{a, second}, bottom/4)
			if (err == nil) != (b.min <= gap && gap <= b.max) || err == nil && len(rows) != kind+1 {
				t.Errorf("kind %d gap %g: %v", kind, gap, err)
			}
			second.layout.blanks = 1
			if _, err = cisAIMLAppendixRows([]cisLine{a, second}, bottom/4); err == nil {
				t.Errorf("blank accepted at %g", gap)
			}
		}
	}
}

func TestCISBenchmark_AzureAIMLAppendixColumns(t *testing.T) {
	for j, b := range []cisBand{{77.184, 113.916}, {161.42, 469.4}, {485.98, 496.312}, {518.62, 528.952}} {
		for _, v := range cisAIMLNear(b) {
			l := cisAIMLTestRow("1", "Blue", pciBox{ymin: 10, ymax: 20})
			l.words[j].xmin, l.words[j].xmax = b.min, b.max
			if v < (b.min+b.max)/2 {
				l.words[j].xmin = v
			} else {
				l.words[j].xmax = v
			}
			_, err := cisAIMLAppendixRows([]cisLine{l}, 1)
			if (err == nil) != (b.min <= v && v <= b.max) {
				t.Errorf("column %d edge %g: %v", j, v, err)
			}
		}
	}
}

func TestCISBenchmark_AzureAIMLAppendixCells(t *testing.T) {
	for _, side := range []float64{-1, 1} {
		for _, col := range []int{0, 2, 3} {
			for edge, limit := range []float64{0.5040000000001328, 1.4880000000000564} {
				for _, d := range []float64{math.Nextafter(limit, 0), limit, math.Nextafter(limit, math.Inf(1))} {
					var span, cell pciBox
					if edge == 0 {
						span, cell = cisOCICenteredBoxes(t, side*d)
					} else {
						if side < 0 {
							span = pciBox{ymin: 2, ymax: 3}
							cell = pciBox{ymin: 2 - d, ymax: 4}
						} else {
							span = pciBox{ymin: 0.499, ymax: 0.5}
							cell = pciBox{ymin: 0.001, ymax: 0.5 + d}
						}
						if max(span.ymin-cell.ymin, cell.ymax-span.ymax) != d {
							t.Fatal("fixture rounded containment")
						}
					}
					l := cisAIMLTestRow("1", "Clock", span)
					l.words[col].ymin, l.words[col].ymax = cell.ymin, cell.ymax
					_, err := cisAIMLAppendixRows([]cisLine{l}, 0)
					if (err == nil) != (d <= limit) {
						t.Errorf("column %d edge %d delta %g: %v", col, edge, side*d, err)
					}
				}
			}
		}
	}
}

func cisAIMLTestAppendix(page int, data ...cisLine) []cisLine {
	var lines []cisLine
	if page == 548 {
		lines = []cisLine{{page: page}, {page: page}}
	}
	for i, text := range []string{"Set", "Recommendation Correctly", "Yes No"} {
		y := float64(5 + i*10)
		l := cisLine{page: page, text: text, pciBox: pciBox{ymin: y, ymax: y + 5}, layout: &cisLayout{raw: text}}
		for _, token := range strings.Fields(text) {
			l.words = append(l.words, cisWord{pciBox{180, y, 185, y + 5}, token})
		}
		lines = append(lines, l)
	}
	for _, l := range data {
		l.page = page
		lines = append(lines, l)
	}
	return lines
}

func cisAIMLTestPages() [][]cisLine {
	var pages [][]cisLine
	for page := 548; page <= 551; page++ {
		a := cisAIMLTestRow(strconv.Itoa(2*page), "Clock", pciBox{ymin: 50, ymax: 60})
		b := cisAIMLTestRow(strconv.Itoa(2*page+1), "Dial", pciBox{ymin: 67, ymax: 77})
		b.layout.order = 1
		pages = append(pages, cisAIMLTestAppendix(page, a, b))
	}
	return pages
}

func TestCISBenchmark_AzureAIMLAppendixPages(t *testing.T) {
	hs := cisAIMLTestHeadings()
	for i := range 4 {
		for _, mutation := range []string{"valid", "missing header", "missing data", "between", "wrong gap", "crossing", "missing mark", "same owner"} {
			pages := cisAIMLTestPages()
			ls := pages[i]
			first := len(ls) - 2
			switch mutation {
			case "missing header":
				pages[i] = ls[1:]
			case "missing data":
				pages[i] = ls[:first]
			case "between":
				ls[first+1].layout.blanks = 1
			case "wrong gap":
				ls[first+1].words[1].ymin = 66.62
			case "crossing":
				ls[first].words[2].ymax = 63.5
			case "missing mark":
				ls[first].words = ls[first].words[:3]
				ls[first].layout.raw = "4 Clock ☐"
			case "same owner":
				ls[first+1].layout = ls[first].layout
			}
			if cisAIMLAppendixMatches(pages, hs) != (mutation == "valid") {
				t.Errorf("page %d: %s", 548+i, mutation)
			}
		}
	}
}

func cisAIMLTestHeadings() []cisBodyHeading {
	var headings []cisBodyHeading
	for i, id := range []string{"1096", "1097", "1098", "1099", "1100", "1101", "1102", "1103"} {
		headings = append(headings, cisBodyHeading{ID: id, Title: []string{"Clock", "Dial"}[i%2], Assessment: "Manual", Profile: true})
	}
	return headings
}

func TestCISBenchmark_AzureAIMLAppendixOrder(t *testing.T) {
	for _, mutation := range []string{"complete", "first row missing", "extra row", "swapped", "moved to later page", "order preserved", "wrapped", "lost wrap", "extra after last", "unmatched body", "changed title", "marked in middle"} {
		t.Run(mutation, func(t *testing.T) {
			pages, hs := cisAIMLTestPages(), cisAIMLTestHeadings()
			row := func(page, idx int, id, title string) cisLine {
				top := 50 + 17*float64(idx)
				l := cisAIMLTestRow(id, title, pciBox{ymin: top, ymax: top + 10})
				l.page = page
				l.layout.order = idx
				return l
			}
			switch mutation {
			case "complete":
				hs = append(hs[:2:2], append([]cisBodyHeading{{ID: "7", Title: "Section"}, cisAIMLHeading(t, "8", true)}, hs[2:]...)...)
			case "first row missing":
				pages[1] = append(pages[1][:3], pages[1][4:]...)
			case "extra row":
				pages[1] = append(pages[1], row(549, 2, "9", "New"))
			case "swapped":
				pages[1][3], pages[1][4] = row(549, 0, "1099", "Dial"), row(549, 1, "1098", "Clock")
			case "moved to later page":
				pages[1] = pages[1][:4]
				pages[2] = append(pages[2], row(550, 2, "1099", "Dial"))
			case "order preserved":
				pages[1] = append(pages[1][:3], pages[1][4:]...)
				pages[0] = append(pages[0], row(548, 2, "1098", "Clock"))
			case "wrapped", "lost wrap":
				hs[3].Title = "Dial face"
				if mutation == "wrapped" {
					for _, j := range []int{0, 2, 3} {
						pages[1][4].words[j].ymin += 5.21
						pages[1][4].words[j].ymax += 5.21
					}
					box := pciBox{170, 77.42, 185, 87.42}
					pages[1] = append(pages[1], cisLine{page: 549, pciBox: box, words: []cisWord{{box, "face"}}, text: "face", layout: &cisLayout{raw: "face", order: 2}})
				}
			case "extra after last":
				pages[3] = append(pages[3], row(551, 2, "10", "Extra"))
			case "unmatched body":
				hs = append(hs, cisBodyHeading{ID: "1104", Title: "Missing", Assessment: "Manual"})
			case "changed title":
				pages[2][3] = row(550, 0, "1100", "Other")
			case "marked in middle":
				hs[2] = cisAIMLHeading(t, "1098", true)
			}
			for i, lines := range pages {
				first := 3
				if i == 0 {
					first += 2
				}
				if _, err := cisAIMLAppendixRows(lines[first:], 30); err != nil {
					t.Fatalf("invalid fixture geometry: %v", err)
				}
			}
			valid := mutation == "complete" || mutation == "wrapped" || mutation == "order preserved"
			if cisAIMLAppendixMatches(pages, hs) != valid {
				t.Fatal("incorrect ordered appendix comparison")
			}
		})
	}
}
