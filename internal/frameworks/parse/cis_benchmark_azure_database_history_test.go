package parse

import (
	"fmt"
	"math"
	"testing"
)

func TestCISBenchmark_AzureDatabaseHistoryEdges(t *testing.T) {
	p := cisAzureDatabase201()
	for i, band := range []cisBand{{2.2199999999999704, 2.4899999999999807}, {18.420000000000016, 18.569999999999993}} {
		for _, gap := range cisComputeEdges(band) {
			var cols [5][]cisLine
			cols[1] = []cisLine{{layout: &cisLayout{}, pciBox: pciBox{ymin: -13.38, ymax: 0}}, {layout: &cisLayout{blanks: i, order: 1}, pciBox: pciBox{ymin: gap, ymax: gap + 13.38}}}
			partition, err := cisPartitionRows(cols, cisDatabaseHistory().rules(-20))
			if (err == nil) != band.has(gap) || err == nil && len(partition.rows) != i+1 {
				t.Errorf("incorrect history gap %g", gap)
			}
		}
	}
	for _, sign := range []float64{-1, 1} {
		const maxDeviation = 0.12000000000000455
		for _, d := range []float64{math.Nextafter(maxDeviation, 0), maxDeviation, math.Nextafter(maxDeviation, 1)} {
			span, cell := cisOCICenteredBoxes(t, sign*d)
			for _, col := range []int{0, 2} {
				var cols [5][]cisLine
				l := &cisLayout{}
				cols[1] = []cisLine{{layout: l, pciBox: span}}
				cols[col] = []cisLine{{layout: l, pciBox: cell}}
				if _, err := cisPartitionRows(cols, cisDatabaseHistory().rules(0)); (err == nil) != (d <= maxDeviation) {
					t.Errorf("center at %g", sign*d)
				}
			}
		}
	}
	for _, tc := range []struct {
		index, word int
		band        cisBand
	}{{2, 0, cisBand{78.144, 138.276}}, {2, 1, cisBand{153.02, 179.708}}, {1, 0, cisBand{213.05, 534.11}}} {
		for _, side := range []int{-1, 0, 1} {
			lines := cisDatabaseRegions()[216]
			left, right := &lines[tc.index].words[tc.word], &lines[tc.index].words[tc.word]
			if tc.index == 1 {
				right = &lines[tc.index].words[1]
			}
			left.xmin, right.xmax = tc.band.min, tc.band.max
			if side < 0 {
				left.xmin = math.Nextafter(left.xmin, 0)
			} else if side > 0 {
				right.xmax = math.Nextafter(right.xmax, math.Inf(1))
			}
			if p.regions.databaseHistory(217, lines) != (side == 0) {
				t.Errorf("column %v side %d", tc.band, side)
			}
		}
	}
	for _, page := range []int{216, 217} {
		lines := cisDatabaseRegions()[page-1]
		if page == 216 {
			lines = lines[1:]
		}
		if !p.regions.databaseHistory(page, lines) {
			t.Fatal("invalid history fixture")
		}
		direction := 0.
		if page == 217 {
			direction = math.Inf(1)
		}
		first := &lines[1].words[0]
		delta := math.Nextafter(first.ymin, direction) - first.ymin
		for i := 1; i < len(lines); i++ {
			cisDatabaseMove(&lines[i], delta)
		}
		if p.regions.databaseHistory(page, lines) {
			t.Errorf("header gap outside page %d", page)
		}
	}
	for _, height := range []float64{13.379999999999967, 13.380000000000052} {
		lines := cisDatabaseRegions()[216]
		w := &lines[2].words[1]
		w.ymax = w.ymin + height
		if w.ymax-w.ymin != height || !p.regions.databaseHistory(217, lines) {
			t.Errorf("height endpoint %g", height)
		}
		direction := 0.
		if height > 13.38 {
			direction = math.Inf(1)
		}
		w.ymax = math.Nextafter(w.ymax, direction)
		if p.regions.databaseHistory(217, lines) {
			t.Errorf("outside height %g", height)
		}
	}
}

func TestCISBenchmark_AzureDatabaseHistoryCenterWithoutContainment(t *testing.T) {
	p := cisAzureDatabase201()
	for _, shift := range []float64{-0.13, -0.05, 0, 0.05, 0.13} {
		t.Run(fmt.Sprintf("shift_%g", shift), func(t *testing.T) {
			pages := cisDatabaseRegions()
			l := cisComputeSample(217, 2, 3, pciBox{78.144, 90.56, 330, 103.94}, "Jun v2 Mint")
			l.layout.blanks = 1
			l.layout.order = 1
			l.joined = true
			l.fragments = []cisFragment{{3, 0, 1, 1}, {4, 0, 1, 1}, {5, 0, 1, 1}}
			l.words[0].pciBox = pciBox{78.144, 90.56 + shift, 134.252, 103.94 + shift}
			l.words[1].pciBox = pciBox{153.02, 90.56 + shift, 179.708, 103.94 + shift}
			l.words[2].pciBox = pciBox{213.05, 90.56, 330, 103.94}
			l.ymin = min(l.ymin, l.words[0].ymin)
			l.ymax = max(l.ymax, l.words[0].ymax)
			pages[216] = []cisLine{pages[216][0], l}
			if p.regions.databaseHistory(217, pages[216]) != (math.Abs(shift) <= 0.12000000000000455) {
				t.Errorf("shift %g", shift)
			}
		})
	}
}

func TestCISBenchmark_AzureDatabaseHistorySeparators(t *testing.T) {
	p := cisAzureDatabase201()
	for page := 216; page <= 220; page++ {
		for _, where := range []string{"after opener", "after header", "between rows", "inside row"} {
			if page != 216 && where == "after opener" || page == 220 && where == "between rows" {
				continue
			}
			for _, blanks := range []int{0, 1, 2} {
				t.Run(fmt.Sprintf("page%d_%s_%d", page, where, blanks), func(t *testing.T) {
					pages := cisDatabaseRegions()
					lines := pages[page-1]
					index := 1
					if page == 216 {
						index++
					}
					want := 1
					switch where {
					case "after opener":
						index = 1
						want = 0
					case "between rows":
						index += 3
					case "inside row":
						index++
						want = 0
					}
					delta := blanks - lines[index].layout.blanks
					lines[index].layout.blanks = blanks
					for _, l := range lines[index:] {
						l.layout.physical += delta
					}
					if err := p.checkRegions(pages, cisDatabaseRawPages(pages)); (err == nil) != (blanks == want) {
						t.Errorf("separator: %v", err)
					}
				})
			}
		}
	}
}
