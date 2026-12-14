package parse

import (
	"math"
	"strings"
	"testing"
)

func cisStorageSampleLine(page, index int, text string) cisLine {
	return cisComputeSample(page, index, index, pciBox{80, 100, 400, 110}, text)
}

func TestCISBenchmark_AzureStorageClosure(t *testing.T) {
	p := cisAzureStorage201()
	for _, name := range []string{"valid", "cover edge", "cover width", "cover date", "cover version", "cover bottom", "outside cover", "history tail", "history extra", "history header", "history empty", "appendix tail"} {
		pages := cisStoragePositionPages()
		cover := pages[0][0]
		cover.words[0].xmin = 43.2
		switch name {
		case "cover edge":
			cover.words[0].xmin = math.Nextafter(43.2, 0)
		case "cover width":
			cover.words[2].xmax = math.Nextafter(540.184, 600)
		case "cover date":
			pages[0][0] = cisStorageSampleLine(1, 0, "v2.0.1 – 12-11-2026")
		case "cover version":
			pages[0][0] = cisStorageSampleLine(1, 0, "v2.0.2 – 12-10-2026")
		case "cover bottom":
			cover.words[0].ymax = math.Nextafter(747.936, 800)
		case "outside cover":
			pages[0][0].words[0].xmin = 42
		case "history tail":
			pages[318][len(pages[318])-1].layout.physical--
		case "history extra":
			pages[318] = append(pages[318], cisStorageSampleLine(319, 33, "Drop"))
		case "history header":
			pages[317][0].text = "Changed"
		case "history empty":
			pages[316] = pages[316][:1]
		case "appendix tail":
			pages[313][len(pages[313])-1].layout.physical--
		}
		if (p.storageCover(pages[0]) && cisStorageCoordinates(pages, cisStorageTestInput(pages))) != (name == "valid") {
			t.Errorf("closure %s", name)
		}
	}
	for _, b := range []cisBand{{72.024, 540.184}, {54.255, 747.936}} {
		for i, x := range cisComputeEdges(b) {
			l := cisStorageSampleLine(2, 1, "Sky")
			if b.min == 72.024 {
				l.words[0].xmin = x
				l.words[0].xmax = x
			} else {
				l.words[0].ymin = x
				l.words[0].ymax = x
			}
			if p.geometry.contentLine(l) != (i > 0 && i < 4) {
				t.Errorf("noncover edge %g", x)
			}
		}
	}
	for _, side := range []float64{-1, 0, 1} {
		l := cisLine{}
		for i, b := range []cisBand{{96.504, 122.508}, {154.94, 199.064}, {340.63, 406.738}} {
			if side < 0 {
				b.min = math.Nextafter(b.min, 0)
			}
			if side > 0 {
				b.max = math.Nextafter(b.max, 500)
			}
			l.words = append(l.words, cisWord{pciBox{b.min, 107.36, b.max, 120}, []string{"Date", "Version", "Description"}[i]})
		}
		if p.regions.historyHeader([]cisLine{l}) != (side == 0) {
			t.Errorf("history column side %g", side)
		}
	}
}

func cisStorageAppendixPage(page int, first bool, rows ...string) []cisLine {
	var lines []cisLine
	if first {
		lines = append(lines, cisStorageSampleLine(page, 0, "Heading"), cisStorageSampleLine(page, 1, "Second"))
	}
	for _, s := range []string{"Set", "Recommendation Correctly", "Yes No"} {
		lines = append(lines, cisStorageSampleLine(page, len(lines), s))
	}
	y := 140.0
	for i := 0; i < len(rows); {
		n := 1
		mid := y
		if !strings.HasSuffix(rows[i], "☐") {
			n = 3
			mid += 6.91
		}
		for j := range n {
			text := rows[i+j]
			parts := strings.Fields(text)
			k := len(lines)
			l := cisLine{page: page, layout: &cisLayout{physical: k, order: k, raw: text}, text: text}
			if strings.HasSuffix(text, "☐") {
				l.words = append(l.words, cisWord{pciBox{77.184, mid, 110.568, mid + 13.38}, parts[0]})
				if len(parts) > 3 {
					l.words = append(l.words, cisWord{pciBox{161.42, y, 467.312, y + 13.38}, parts[1]})
				}
				l.words = append(l.words, cisWord{pciBox{485.98, mid, 496.312, mid + 13.38}, "☐"}, cisWord{pciBox{518.62, mid, 528.952, mid + 13.38}, "☐"})
			} else {
				top := y + float64(j)*6.91
				l.words = []cisWord{{pciBox{161.42, top, 467.312, top + 13.38}, text}}
			}
			lines = append(lines, l)
		}
		i += n
		y += float64(n-1)*6.91 + 13.38 + 7
	}
	return lines
}

func TestCISBenchmark_AzureStorageAppendices(t *testing.T) {
	p := cisAzureStorage201()
	for _, name := range []string{"valid", "missing wrap", "extra wrap", "inline hyphen", "unwrapped", "space", "moved", "wrong id", "changed title", "lost character", "case", "extra row", "missing row", "reordered", "header", "mark", "duplicate mark", "split row", "wrong membership", "second table", "missing table", "tokens", "shifted yes", "shifted no", "missing yes", "missing no", "double yes", "wrong mark", "blank between", "blank inside", "shifted ID", "shifted title", "stray row"} {
		t.Run(name, func(t *testing.T) {
			var heads []cisBodyHeading
			makeHead := func(id, title string, members ...int) cisBodyHeading {
				h := cisBodyHeading{ID: id, Title: title, Assessment: "Manual", Profile: true}
				l := cisStorageSampleLine(42, 4, "Table")
				l.kind = cisMappingRow
				l.role = cisHeader
				l.layout.header = &cisLocalHeader{}
				for _, k := range members {
					l.layout.header.groups[k] = true
				}
				h.lines = []cisLine{l}
				return h
			}
			heads = append(heads, cisBodyHeading{ID: "1", Title: "Flora"}, makeHead("1.1", "Iris", 0, 1, 2, 3, 4, 5, 6, 7), makeHead("4.1", "Rain-drop", 1, 2, 6), makeHead("7.2.2", "Rose-bud", 3, 7), makeHead("8.1", "Palm", 1, 2, 6), makeHead("9.1", "Warm mist", 0, 1, 2, 3, 4, 5, 6, 7))
			pages := make([][]cisLine, 319)
			for group, start := range p.regions.appendices {
				end := 315
				if group < 7 {
					end = p.regions.appendices[group+1]
				}
				for n := start; n < end; n++ {
					var rows []string
					if n == start {
						rows = append(rows, "1.1 Iris ☐ ☐")
						switch group {
						case 1, 2, 6:
							rows = append(rows, "Rain-", "4.1 ☐ ☐", "drop")
						case 3, 7:
							rows = append(rows, "Rose-", "7.2.2 ☐ ☐", "bud")
						}
					}
					if n > start && n < end-1 {
						rows = append(rows, "8.1 Palm ☐ ☐")
					}
					if n == end-1 {
						rows = append(rows, "Warm", "9.1 ☐ ☐", "mist")
					}
					pages[n-1] = cisStorageAppendixPage(n, n == start, rows...)
				}
			}
			for n, index := range map[int]int{299: 37, 302: 37, 305: 17, 310: 23, 313: 31} {
				for j := range 3 {
					pages[n-1][6+j].layout.physical = index + j
				}
			}
			replace := func(n, i int, text string) {
				l := &pages[n-1][i]
				words := strings.Fields(text)
				if len(words) != len(l.words) {
					*l = cisStorageSampleLine(n, l.layout.physical, text)
					return
				}
				l.text = text
				l.layout.raw = text
				for j, word := range words {
					l.words[j].Text = word
				}
			}
			switch name {
			case "missing wrap":
				replace(299, 6, "Rain")
				replace(299, 8, "drop")
			case "extra wrap":
				replace(298, 3, "Warm-")
				heads[5].Title = "Warm-mist"
			case "inline hyphen":
				replace(299, 6, "4.1 Rain- ☐ ☐")
				pages[298] = append(pages[298][:7], pages[298][8:]...)
			case "unwrapped":
				replace(313, 6, "7.2.2 Rose-bud ☐ ☐")
				pages[312] = pages[312][:7]
			case "space":
				heads[2].Title = "Rain- drop"
			case "moved":
				pages[298][6].layout.physical++
			case "wrong id":
				replace(299, 7, "4.2 ☐ ☐")
			case "changed title":
				replace(299, 8, "drip")
			case "lost character":
				replace(299, 8, "dro")
			case "case":
				replace(297, 5, "1.1 iris ☐ ☐")
			case "extra row":
				pages[296] = append(pages[296], pages[296][5])
			case "missing row":
				pages[296] = pages[296][:5]
			case "reordered":
				heads[1], heads[2] = heads[2], heads[1]
			case "header":
				replace(301, 1, "Incorrect")
			case "mark":
				replace(299, 7, "4.1 ☐")
			case "duplicate mark":
				replace(299, 7, "4.1 ☐ ☐ ☐")
			case "split row":
				pages[297] = append(pages[297][:3], pages[297][4:]...)
				pages[296] = append(pages[296], cisStorageSampleLine(297, 6, "Warm"))
			case "wrong membership":
				heads[2].lines[0].layout.header.groups[1] = false
			case "second table":
				heads[1].lines = append(heads[1].lines, heads[1].lines[0])
			case "missing table":
				heads[1].lines = nil
			case "shifted yes":
				mark := &pages[296][5].words[2]
				mark.xmin -= 55
				mark.xmax -= 55
			case "shifted no":
				pages[296][5].words[3].xmax = math.Nextafter(528.952, 600)
			case "missing yes":
				pages[296][5].words[2].xmin = 518.62
				pages[296][5].words[2].xmax = 528.952
			case "missing no":
				pages[296][5].words[3].xmin = 485.98
				pages[296][5].words[3].xmax = 496.312
			case "double yes":
				pages[296][5].words[2].Text = "☐☐"
				pages[296][5].layout.raw = "1.1 Iris ☐☐ ☐"
			case "wrong mark":
				pages[296][5].words[2].Text = "●"
				pages[296][5].layout.raw = "1.1 Iris ● ☐"
			case "blank between":
				pages[298][6].layout.blanks = 1
			case "blank inside":
				pages[298][7].layout.blanks = 1
			case "shifted ID":
				pages[296][5].words[0].ymin++
				pages[296][5].words[0].ymax++
			case "shifted title":
				pages[298][8].words[0].ymin++
			case "stray row":
				pages[298][8].words[0].ymin += 10
				pages[298][8].words[0].ymax += 10
			case "tokens":
				pages[296][5].layout.raw = strings.ReplaceAll(pages[296][5].layout.raw, "Iris", "Ir is")
			}
			if p.storageAppendices(pages, heads) != (name == "valid") {
				t.Error("wrong appendix closure")
			}
		})
	}
}
