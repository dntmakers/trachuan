package parse

import (
	"math"
	"strconv"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func cisStorageHistoryPage(lines []cisLine, raw pdftext.Page) bool {
	if len(lines) == 0 {
		return false
	}
	for i, l := range lines[1:] {
		l.layout.order = i + 1
		if !(cisAzurePosition{}).matches(l, raw) {
			return false
		}
	}
	return cisStorageHistory().page(lines[0].page, lines)
}

func TestCISBenchmark_AzureStorageHistoryRows(t *testing.T) {
	for _, change := range []string{"valid", "first gap", "second gap", "other page", "other position", "missing date", "duplicate version", "no description", "shifted date", "wrong column", "wrong height", "misaligned word", "empty page", "header only", "split description", "shared block"} {
		page := cisStorageTestHistory(315)
		raw := cisStorageTestBoxes(page)
		switch change {
		case "first gap":
			page[0].ymax += 0.125
		case "second gap":
			page[4].words[0].ymin++
			page[4].words[0].ymax++
		case "other page":
			for i := range page {
				page[i].page++
			}
		case "other position":
			page[4].layout.physical--
		case "missing date":
			page[2].fragments = page[2].fragments[1:]
			page[2].words = page[2].words[1:]
		case "duplicate version":
			page[2].words[0].pciBox = page[2].words[1].pciBox
		case "no description":
			page = append(page[:1], page[2:]...)
		case "shifted date":
			page[2].words[0].ymin++
			page[2].words[0].ymax++
		case "wrong column":
			page[1].words[0].xmin = 200
		case "wrong height":
			page[1].words[0].ymax++
		case "misaligned word":
			w := page[1].words[0]
			w.ymin += 0.125
			page[1].words = append(page[1].words, w)
			page[1].fragments[0].words++
		case "empty page":
			page = nil
		case "header only":
			page = page[:1]
		case "split description":
			page[3].block, page[3].index = 98, 0
			page[3].fragments[0] = cisFragment{98, 0, 1, 1}
			raw = cisStorageTestBoxes(page)
		case "shared block":
			for j, index := range []int{1, 3, 4, 6} {
				page[index].block, page[index].index = 98, j
				page[index].fragments[0] = cisFragment{98, j, 4, 1}
			}
			raw = cisStorageTestBoxes(page)
		}
		if cisStorageHistoryPage(page, raw) != (change == "valid" || change == "split description" || change == "shared block") {
			t.Errorf("history %s", change)
		}
	}
}

func TestCISBenchmark_AzureStorageHistoryBounds(t *testing.T) {
	for _, tc := range []struct {
		page, row int
		band      cisBand
	}{
		{316, 0, cisBand{16.500000000000014, 16.519999999999996}},
		{315, 1, cisBand{50.46000000000001, 50.46000000000001}},
		{315, 2, cisBand{18.41599999999994, 18.57000000000002}},
		{316, 1, cisBand{18.41599999999994, 18.57000000000002}},
	} {
		for i, d := range cisComputeEdges(tc.band) {
			if cisStorageHistory().startGap(tc.page, tc.row, d) != (i > 0 && i < 4) {
				t.Errorf("row %d/%d gap %g", tc.page, tc.row, d)
			}
		}
	}
	for i, d := range cisComputeEdges(cisBand{2.2199999999999704, 2.4600000000000364}) {
		var cols [5][]cisLine
		cols[1] = []cisLine{{layout: &cisLayout{}, pciBox: pciBox{213, -14, 300, 0}}, {layout: &cisLayout{order: 1}, pciBox: pciBox{213, d, 300, d + 13.38}}}
		partition, err := cisPartitionRows(cols, cisStorageHistory().rules(-20))
		if (err == nil && len(partition.rows) == 1) != (i > 0 && i < 4) {
			t.Errorf("wrap gap %g", d)
		}
	}
	for col, x := range []cisBand{{77.544, 138.276}, {212.45, 533.302}, {152.42, 179.708}} {
		for i, d := range cisComputeEdges(x) {
			for j, h := range cisComputeEdges(cisBand{13.379999999999995, 13.38000000000011}) {
				box := pciBox{d, 0, d, h}
				got := cisStorageHistory().column(box, []cisWord{{box, "Leaf"}})
				if (got == col) != (i > 0 && i < 4 && j > 0 && j < 4) {
					t.Errorf("history column %d x %g height %g", col, d, h)
				}
			}
		}
	}
	const center = 0.12000000000000455
	for _, dir := range []float64{-1, 1} {
		for _, d := range []float64{math.Nextafter(center, 0), center, math.Nextafter(center, 1)} {
			span, cell := cisOCICenteredBoxes(t, dir*d)
			for _, i := range []int{0, 2} {
				var cols [5][]cisLine
				layout := &cisLayout{}
				for _, col := range []int{0, 1, 2} {
					cols[col] = []cisLine{{layout: layout, pciBox: span}}
				}
				cols[i][0].pciBox = cell
				if cisStorageHistory().complete(cols, 0, true) != (d <= center) {
					t.Errorf("history center %d at %g", i, dir*d)
				}
			}
		}
	}
}

func TestCISBenchmark_AzureStorageHistoryOwnership(t *testing.T) {
	for _, name := range []string{"valid", "interior row", "all rows", "leading blank", "moved page", "extra fragment", "missing date", "shifted header", "line only", "raw line", "raw ulp", "empty fragment", "different block"} {
		t.Run(name, func(t *testing.T) {
			lines := cisStorageTestHistory(316)
			raw := cisStorageTestBoxes(lines)
			shift := func(l *cisLine) {
				l.ymin += 1
				l.ymax += 1
				for i := range l.words {
					l.words[i].ymin++
					l.words[i].ymax++
				}
			}
			switch name {
			case "interior row":
				for i := 4; i < 7; i++ {
					shift(&lines[i])
				}
			case "all rows":
				for i := 1; i < len(lines); i++ {
					shift(&lines[i])
				}
			case "leading blank":
				for i := range lines {
					lines[i].layout.physical++
				}
			case "moved page":
				lines[2].page++
			case "extra fragment":
				lines[2].fragments = append(lines[2].fragments, cisFragment{99, 0, 1, 1})
			case "missing date":
				lines[2].fragments = lines[2].fragments[1:]
				lines[2].words = lines[2].words[1:]
			case "shifted header":
				shift(&lines[0])
			case "raw line":
				line := &raw.Blocks[60].Lines[0]
				line.YMin = "490.56"
				line.YMax = "503.94"
			case "raw ulp":
				raw.Blocks[60].Lines[0].XMax = strconv.FormatFloat(math.Nextafter(lines[1].xmax, 0), 'f', -1, 64)
			case "line only":
				lines[1].ymax++
			case "empty fragment":
				lines[3].fragments = nil
			case "different block":
				lines[3].block, lines[3].index = 95, 0
				lines[3].fragments[0].block = 95
				lines[3].fragments[0].index = 0
				raw = cisStorageTestBoxes(lines)
			}
			if name == "interior row" || name == "all rows" {
				raw = cisStorageTestBoxes(lines)
			}
			if cisStorageHistoryPage(lines, raw) != (name == "valid" || name == "different block") {
				t.Errorf("history ownership %s", name)
			}
		})
	}
}

func TestCISBenchmark_AzureStorageSingleDescription(t *testing.T) {
	for _, which := range []string{"one line", "another row", "overlap", "missing version", "extra date"} {
		lines := cisStorageTestHistory(316)[:1]
		for i, top := range []float64{90.56, 122.48} {
			if i == 1 && which == "one line" {
				break
			}
			if i == 1 && which == "overlap" {
				top = 110
			}
			l := cisComputeSample(316, 2+i*2, 42+i, pciBox{80, top, 350, top + 13.38}, "Leaf Sand Rose")
			l.joined = true
			l.layout.blanks = 1
			l.fragments = []cisFragment{{42 + i, 0, 1, 1}, {51 + i, 0, 1, 1}, {73 + i, 0, 1, 1}}
			l.words[0].xmax = 125
			l.words[1].xmin = 154
			l.words[1].xmax = 175
			l.words[2].xmin = 215
			if i == 1 && which == "missing version" {
				l.fragments = append(l.fragments[:1], l.fragments[2:]...)
				l.words = append(l.words[:1], l.words[2:]...)
				l.layout.raw = "Leaf Rose"
			}
			lines = append(lines, l)
			if i == 1 && which == "extra date" {
				lines = append(lines, cisComputeSample(316, 5, 77, pciBox{80, top, 120, top + 13.38}, "Leaf"))
			}
		}
		if cisStorageHistoryPage(lines, cisStorageTestBoxes(lines)) != (which == "one line" || which == "another row") {
			t.Errorf("history %s", which)
		}
	}
}

func TestCISBenchmark_AzureStorageHistorySeparators(t *testing.T) {
	for _, change := range []string{"no four blanks", "in description", "no separator", "extra separator", "header gap"} {
		n := 319
		if change == "no four blanks" {
			n = 315
		}
		lines := cisStorageTestHistory(n)
		switch change {
		case "no four blanks":
			for i := 4; i < len(lines); i++ {
				lines[i].layout.physical -= 4
			}
			lines[4].layout.blanks = 0
		case "in description":
			lines[4].layout.physical--
			lines[4].layout.blanks = 0
			lines[5].layout.blanks = 1
		case "no separator":
			lines[4].layout.blanks = 0
		case "extra separator":
			lines[4].layout.blanks = 2
		case "header gap":
			lines[1].layout.blanks = 0
		}
		if cisStorageHistoryPage(lines, cisStorageTestBoxes(lines)) {
			t.Errorf("accepted %s", change)
		}
	}
}

func TestCISBenchmark_AzureStorageMissingHistoryEnd(t *testing.T) {
	for n := 316; n <= 318; n++ {
		pages := cisStoragePositionPages()
		header, end := pages[n-1][0], pages[n-1][1]
		row := cisStorageTestHistory(n)[1:4]
		for i := range row {
			row[i].layout.physical = end.layout.physical - 2 + i
		}
		row[2] = end
		pages[n-1] = append([]cisLine{header}, row...)
		if !cisStorageCoordinates(pages, cisStorageTestInput(pages)) {
			t.Fatalf("missing history end fixture %d", n)
		}
		pages[n-1] = pages[n-1][:1]
		if cisStorageCoordinates(pages, cisStorageTestInput(pages)) {
			t.Errorf("accepted missing final row on %d", n)
		}
	}
}

func cisStorageTestHistory(page int) []cisLine {
	top, headerBottom, offset := 90.56, 74.04, 0
	if page == 315 {
		top, headerBottom, offset = 137.24, 120.74, 1
	}
	header := cisComputeSample(page, offset, 0, pciBox{96, headerBottom - 13.38, 406, headerBottom}, "Date Version Description")
	lines := []cisLine{header}
	for i, n := range [...]int{2, 2, 3, 4} {
		blanks := 1
		if page == 315 && i == 1 {
			blanks = 4
			top = 216.8
		}
		block := 60 + i*3
		last := top + float64(n-1)*15.72
		mid := (top + last) / 2
		offset += blanks
		for j := 0; j < n; j++ {
			if j == n/2 {
				offset++
				l := cisComputeSample(page, offset, block+1, pciBox{80, mid, 110, mid + 13.38}, "Fern")
				l.joined = true
				l.xmax = 174
				l.words = append(l.words, cisWord{pciBox{155, mid, 174, mid + 13.38}, "Dawn"})
				l.fragments = append(l.fragments, cisFragment{block + 2, 0, 1, 1})
				l.text = "Fern Dawn"
				if n%2 == 1 {
					l.xmax = 380
					l.words = append(l.words, cisWord{pciBox{215, mid, 380, mid + 13.38}, "Lily"})
					l.fragments = append(l.fragments, cisFragment{block, j, n, 1})
					l.text += " Lily"
				}
				l.layout.raw = l.text
				lines = append(lines, l)
				if n%2 == 1 {
					continue
				}
			}
			offset++
			y := top + float64(j)*15.72
			l := cisComputeSample(page, offset, block, pciBox{215, y, 380, y + 13.38}, "Moss")
			l.index = j
			l.fragments[0] = cisFragment{block, j, n, 1}
			if j == 0 {
				l.layout.blanks = blanks
			}
			lines = append(lines, l)
		}
		top = last + 31.92
	}
	return lines
}

func TestCISBenchmark_AzureStorageHistoryPositionsOnly(t *testing.T) {
	pages := cisStoragePositionPages()
	if !cisStorageCoordinates(pages, cisStorageTestInput(pages)) {
		t.Fatal("missing stated history positions")
	}
	for n := 315; n <= 319; n++ {
		want := 2
		if n == 315 {
			want++
		}
		if len(pages[n-1]) != want {
			t.Errorf("history fixture contains unstated interior rows on %d", n)
		}
	}
}
