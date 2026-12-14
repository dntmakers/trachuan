package parse

import (
	"strconv"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func cisDatabaseRawPages(pages [][]cisLine) PDFInputs {
	number := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	in := PDFInputs{BBox: make([]pdftext.Page, len(pages))}
	for i, lines := range pages {
		page := &in.BBox[i]
		for _, l := range lines {
			words := l.words
			for _, part := range l.fragments {
				if part.words < 1 || part.words > len(words) {
					break
				}
				for len(page.Blocks) <= part.block {
					page.Blocks = append(page.Blocks, pdftext.Block{})
				}
				block := &page.Blocks[part.block]
				for len(block.Lines) <= part.index {
					block.Lines = append(block.Lines, pdftext.Line{})
				}
				box := words[0].pciBox
				for _, w := range words[:part.words] {
					box.xmax = w.xmax
					box.ymin = min(box.ymin, w.ymin)
					box.ymax = max(box.ymax, w.ymax)
				}
				block.Lines[part.index] = pdftext.Line{XMin: number(box.xmin), YMin: number(box.ymin), XMax: number(box.xmax), YMax: number(box.ymax)}
				words = words[part.words:]
			}
		}
	}
	return in
}

func TestCISBenchmark_AzureDatabaseRawRectangles(t *testing.T) {
	for _, change := range []string{"valid", "opener shortened", "last line moved", "description shortened", "description raw only", "header raw only", "subhead raw only", "grid fragment", "controls wrap", "omission split", "checklist", "missing raw line", "non-finite", "interior row displaced", "all rows displaced", "interior word", "joined columns", "two description lines"} {
		t.Run(change, func(t *testing.T) {
			pages := cisDatabaseRegions()
			switch change {
			case "opener shortened":
				l := &pages[215][0]
				l.xmax -= 0.2
				l.words[len(l.words)-1].xmax = l.xmax
			case "description shortened":
				l := &pages[216][1]
				l.xmax -= 0.02
				l.words[len(l.words)-1].xmax = l.xmax
			case "interior word":
				pages[216][1].words[0].ymin += 0.02
			case "joined columns":
				l := &pages[216][2]
				l.joined = false
				l.fragments = []cisFragment{{l.block, 0, 1, 2}}
			case "two description lines":
				l := &pages[216][1]
				l.joined = true
				l.fragments = []cisFragment{{l.block, 0, 1, 1}, {80, 0, 1, 1}}
			case "interior row displaced":
				for i := 4; i <= 6; i++ {
					cisDatabaseMove(&pages[216][i], 1)
				}
			case "all rows displaced":
				for i := 1; i < len(pages[216]); i++ {
					cisDatabaseMove(&pages[216][i], 1)
				}
			}
			in := cisDatabaseRawPages(pages)
			raw := func(page, block, line int) *pdftext.Line { return &in.BBox[page-1].Blocks[block].Lines[line] }
			switch change {
			case "last line moved":
				l := raw(220, 5, 1)
				l.YMin = "506.28"
				l.YMax = "519.66"
			case "description raw only":
				raw(217, 100, 0).XMax = "300"
			case "header raw only":
				raw(220, 2, 0).YMin = "59"
			case "subhead raw only":
				raw(53, 4, 0).YMax = "255.5985"
			case "grid fragment":
				raw(41, 5, 1).XMin = "191.423"
			case "controls wrap":
				raw(45, 10, 6).XMin = "153.021"
			case "omission split":
				raw(190, 16, 0).YMin = "356.02"
			case "checklist":
				raw(199, 58, 0).XMin = "486.09"
			case "missing raw line":
				in.BBox[219].Blocks[5].Lines = in.BBox[219].Blocks[5].Lines[:1]
			case "non-finite":
				raw(220, 5, 0).XMax = "NaN"
			}
			if err := cisAzureDatabase201().checkRegions(pages, in); (err == nil) != (change == "valid" || change == "description shortened" || change == "interior word") {
				t.Errorf("unexpected rectangle result: %v", err)
			}
		})
	}
}
