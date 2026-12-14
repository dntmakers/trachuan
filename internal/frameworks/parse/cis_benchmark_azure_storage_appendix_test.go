package parse

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestCISBenchmark_AzureStorageAppendixCheckCells(t *testing.T) {
	for _, col := range []int{2, 3} {
		for _, change := range []string{"valid", "missing", "wrong word", "second word", "second line"} {
			lines := cisStorageAppendixPage(298, false, "1.1 Iris ☐ ☐")
			l := &lines[3]
			mark := l.words[col]
			switch change {
			case "missing":
				l.words = slices.Delete(l.words, col, col+1)
			case "wrong word":
				l.words[col].Text = "X"
			case "second word":
				l.words[col].xmax = mark.xmin + 4
				mark.xmin += 5
				l.words = slices.Insert(l.words, col+1, mark)
			case "second line":
				more := cisLine{page: 298, layout: &cisLayout{order: 4, physical: 4, raw: mark.Text}, text: mark.Text, words: []cisWord{mark}}
				lines = append(lines, more)
			}
			l = &lines[3]
			l.text = ""
			for i, word := range l.words {
				if i > 0 {
					l.text += " "
				}
				l.text += word.Text
			}
			l.layout.raw = l.text
			a := cisStorageAppendix{rows: []cisStorageRow{{"1.1", "Iris"}}}
			if a.page(lines) != (change == "valid") {
				t.Errorf("column %d, %s", col, change)
			}
		}
	}
}

func TestCISBenchmark_AzureStorageAppendixColumns(t *testing.T) {
	for col, band := range []cisBand{{77.184, 110.568}, {161.42, 467.312}, {485.98, 496.312}, {518.62, 528.952}} {
		for i, x := range cisComputeEdges(band) {
			lines := cisStorageAppendixPage(298, false, "1.1 Iris ☐ ☐")
			w := &lines[3].words[col]
			if x <= band.min {
				w.xmin = x
			} else {
				w.xmax = x
			}
			a := cisStorageAppendix{rows: []cisStorageRow{{"1.1", "Iris"}}}
			if a.page(lines) != (i > 0 && i < 4) {
				t.Errorf("column %d x %g", col, x)
			}
		}
	}
}

func TestCISBenchmark_AzureStorageAppendixAlignment(t *testing.T) {
	for _, col := range []int{0, 2, 3} {
		for _, dir := range []float64{-1, 1} {
			for i, limit := range []float64{0.5059999999999718, 1.4880000000000564} {
				for _, d := range []float64{math.Nextafter(limit, 0), limit, math.Nextafter(limit, 2)} {
					var span, cell pciBox
					if i == 0 {
						span, cell = cisOCICenteredBoxes(t, dir*d)
					} else {
						span, cell = cisOCIContainmentBoxes(t, dir, d)
						if dir > 0 {
							cell.ymin = 0.001
							span.ymin = 0.49
						}
					}
					lines := cisStorageAppendixPage(298, false, "1.1 Iris ☐ ☐")
					lines[2].ymax = 0
					for j := range lines[3].words {
						box := span
						if j == col {
							box = cell
						}
						lines[3].words[j].ymin = box.ymin
						lines[3].words[j].ymax = box.ymax
					}
					a := cisStorageAppendix{rows: []cisStorageRow{{"1.1", "Iris"}}}
					if a.page(lines) != (d <= limit) {
						t.Errorf("column %d direction %g limit %g at %g", col, dir, limit, d)
					}
				}
			}
		}
	}
}

func TestCISBenchmark_AzureStorageAppendixGaps(t *testing.T) {
	for k, band := range []cisBand{{0.41599999999994, 0.4500000000000455}, {6.655999999999949, 8.819999999999993}} {
		for i, d := range cisComputeEdges(band) {
			var lines []cisLine
			var rows []cisStorageRow
			if k == 0 {
				lines = cisStorageAppendixPage(298, false, "Sea", "1.1 ☐ ☐", "Mist")
				rows = []cisStorageRow{{"1.1", "Sea Mist"}}
				lines[3].words[0].ymin = -12
				lines[3].words[0].ymax = 0
				lines[5].words[0].ymin = d
				lines[5].words[0].ymax = d + 12
				for j := range lines[4].words {
					lines[4].words[j].ymin = d/2 - 4
					lines[4].words[j].ymax = d/2 + 4
				}
			} else {
				lines = cisStorageAppendixPage(298, false, "1.1 Sea ☐ ☐", "1.2 Mist ☐ ☐")
				rows = []cisStorageRow{{"1.1", "Sea"}, {"1.2", "Mist"}}
				for j := range lines[3].words {
					lines[3].words[j].ymin = -12
					lines[3].words[j].ymax = 0
					lines[4].words[j].ymin = d
					lines[4].words[j].ymax = d + 12
				}
			}
			lines[2].ymax = -20
			a := cisStorageAppendix{rows: rows}
			if a.page(lines) != (i > 0 && i < 4) {
				t.Errorf("gap %d at %g", k, d)
			}
		}
	}
}

func TestCISBenchmark_AzureStorageAppendixTitleSpacing(t *testing.T) {
	for _, tc := range []struct {
		raw, body string
		ok        bool
	}{
		{"1.1    Sea Mist      ☐  ☐", "Sea Mist", true},
		{"1.1    Sea  Mist      ☐  ☐", "Sea Mist", false},
		{"1.1    Sea Mist      ☐  ☐", "Sea  Mist", false},
		{"1.1    Sea  Mist      ☐  ☐", "Sea  Mist", true},
	} {
		lines := cisStorageAppendixPage(298, false, "1.1 Sea ☐ ☐")
		l := &lines[3]
		l.layout.raw = tc.raw
		l.text = "1.1 Sea Mist ☐ ☐"
		word := l.words[1]
		word.Text = "Mist"
		word.xmin = 250
		l.words[1].xmax = 210
		l.words = slices.Insert(l.words, 2, word)
		a := cisStorageAppendix{rows: []cisStorageRow{{"1.1", tc.body}}}
		if a.page(lines) != tc.ok {
			t.Errorf("raw %q body %q", tc.raw, tc.body)
		}
	}
	for _, body := range []string{"Sea Mist", "Sea  Mist", "SeaMist", "Sea\nMist"} {
		lines := cisStorageAppendixPage(298, false, "Sea", "1.1 ☐ ☐", "Mist")
		a := cisStorageAppendix{rows: []cisStorageRow{{"1.1", body}}}
		if a.page(lines) != (body == "Sea Mist") {
			t.Errorf("wrap %q", body)
		}
	}
}

func TestCISBenchmark_AzureStorageAppendixFirstRow(t *testing.T) {
	for _, page := range []int{297, 298} {
		for _, change := range []string{"valid", "blank", "missing header", "stray", "trailing blank"} {
			lines := cisStorageAppendixPage(page, page == 297, "1.1 Iris ☐ ☐")
			if page == 297 {
				lines = lines[2:]
			}
			switch change {
			case "blank":
				lines[3].layout.blanks++
				lines[3].layout.physical++
			case "missing header":
				lines = lines[1:]
			case "stray":
				lines = append(lines, cisStorageSampleLine(page, lines[3].layout.physical+1, "Oak"))
			case "trailing blank":
				var texts []string
				for _, l := range lines {
					texts = append(texts, l.layout.raw)
				}
				input := strings.Join(texts, "\n") + "\n\n\nPage " + strconv.Itoa(page-1)
				content, err := cisLayoutContent(input, page, 20)
				if err != nil || len(content) != len(lines)+1 {
					t.Fatal("trailing blank", err)
				}
			}
			a := cisStorageAppendix{rows: []cisStorageRow{{"1.1", "Iris"}}}
			if a.page(lines) != (change == "valid" || change == "trailing blank") {
				t.Errorf("page %d %s", page, change)
			}
		}
	}
}

func TestCISBenchmark_AzureStorageAppendixPositions(t *testing.T) {
	pages := cisStoragePositionPages()
	ends := []int{51, 15, 48, 57, 16, 48, 57, 25, 52, 14, 41, 52, 34, 52, 57, 6, 51, 30}
	for i, end := range ends {
		page := 297 + i
		lines := pages[page-1]
		headerEnd := 2
		if slices.Contains([]int{297, 299, 302, 305, 307, 308, 310, 313}, page) {
			headerEnd = 4
		}
		for j := 0; j <= headerEnd+1; j++ {
			layout := j
			if j > headerEnd {
				layout = end
			}
			at := slices.IndexFunc(lines, func(l cisLine) bool { return l.layout.physical == layout })
			if at < 0 {
				t.Errorf("missing %d/%d", page, layout)
				continue
			}
			l := &lines[at]
			for _, f := range l.fragments {
				in := cisStorageTestInput(pages)
				raw := &in.BBox[page-1].Blocks[f.block].Lines[f.index]
				raw.XMax = "550"
				if cisStorageCoordinates(pages, in) {
					t.Errorf("raw rectangle %d/%d", page, layout)
				}
			}
			if j <= headerEnd {
				original := *l
				raw := *l.layout
				l.layout = &raw
				l.words = slices.Clone(l.words)
				l.text = strings.Replace(l.text, l.words[0].Text, "Fig", 1)
				l.words[0].Text = "Fig"
				l.layout.raw = l.text
				if cisStorageCoordinates(pages, cisStorageTestInput(pages)) {
					t.Errorf("accepted token %d/%d", page, layout)
				}
				*l = original
			}
		}
		pages[page-1] = append(lines, cisStorageSampleLine(page, end+1, "Lotus"))
		if cisStorageCoordinates(pages, cisStorageTestInput(pages)) {
			t.Errorf("accepted extra text %d", page)
		}
		pages[page-1] = lines
	}
}

func TestCISBenchmark_AzureStorageAppendixFooterBlanks(t *testing.T) {
	for _, gap := range []string{"", "\n", "\n\n\n", " \n"} {
		raw := "Iris\n" + gap + "Page 297\n"
		if cisStorageBlanks(298, raw) == strings.Contains(gap, " ") {
			t.Errorf("footer gap %q", gap)
		}
	}
}
