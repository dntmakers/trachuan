package parse

import (
	"math"
	"testing"
)

func TestCISBenchmark_AzureStorageSubheads(t *testing.T) {
	p := cisAzureStorage201()
	for _, change := range []string{"valid", "owner", "marked", "previous block", "previous line", "previous layout", "previous box", "following block", "following line", "following layout", "following box", "joined", "marker", "different page", "prior blank", "next blank", "proportional", "tokens", "list", "table", "literal", "position", "height", "moved", "fragment", "alone", "collision", "numeric", "assessment", "label", "single", "other"} {
		t.Run(change, func(t *testing.T) {
			a := cisComputeSample(24, 11, 3, pciBox{72.024, 227.72, 136.092, 241.1}, "First leaf")
			a.index = 3
			a.fragments[0] = cisFragment{3, 3, 4, 2}
			title := "Apricot tree"
			switch change {
			case "numeric":
				title = "4a tree"
			case "assessment":
				title = "Tree (Manual)"
			case "label":
				title = "Tree label:"
			case "single":
				title = "Tree"
			case "list":
				title = "- Tree"
			}
			l := cisComputeSample(24, 15, 4, pciBox{72.024, 274.1438, 277.40112, 289.7984}, title)
			l.layout.blanks = 3
			b := cisComputeSample(24, 16, 5, pciBox{72.024, 300.59, 189.476, 313.97}, "Last leaf")
			h := cisBodyHeading{ID: "2", Page: 24, Title: "Flower"}
			r := cisChecklistRow{ID: "2", Title: "Flower"}
			profile := p
			switch change {
			case "owner":
				h.ID = "3"
				r.ID = "3"
			case "marked":
				h.Assessment = "Manual"
				r.Assessment = "Manual"
			case "previous block":
				a.block--
				a.fragments[0].block--
			case "previous line":
				a.index--
				a.fragments[0].index--
			case "previous layout":
				a.layout.physical--
			case "previous box":
				a.xmax++
			case "following block":
				b.block++
				b.fragments[0].block++
			case "following line":
				b.index++
				b.fragments[0].index++
			case "following layout":
				b.layout.physical++
			case "following box":
				b.xmax++
			case "joined":
				a.joined = true
			case "marker":
				b.text = "- White"
				b.layout.raw = b.text
				b.words[0].Text = "-"
				b.words[1].Text = "White"
			case "different page":
				a.page--
			case "prior blank":
				l.layout.blanks--
			case "next blank":
				b.layout.blanks++
			case "proportional":
				a.words[0].ymax = a.words[0].ymin + 12.252
			case "tokens":
				l.layout.raw = "Apricottree"
			case "position":
				l.block++
				l.fragments[0].block++
			case "height":
				l.words[0].ymax = math.Nextafter(l.ymax, 0)
			case "moved":
				l.layout.physical++
			case "fragment":
				l.joined = true
				l.fragments = append(l.fragments, cisFragment{})
			case "alone":
				l.fragments[0].count++
			case "collision":
				r.Title = "Apricot   tree"
			case "other":
				profile = cisAzureCompute201()
			}
			lines := []cisLine{a, l, b}
			ok := true
			for i := range lines {
				ok = ok && cisAzureOwn(&lines[i], profile.main, profile.text)
			}
			if change == "literal" {
				lines[1].kind = cisLiteral
			}
			if change == "table" {
				lines[1].kind = cisMappingRow
			}
			if ok && lines[1].style.computeWitness == 1 {
				w := cisComputeWitness{"2", 24, 15, 4, 3, pciBox{72.024, 274.1438, 277.40112, 289.7984}, pciBox{72.024, 227.72, 136.092, 241.1}, pciBox{72.024, 300.59, 189.476, 313.97}}
				_, err := w.consume(lines, 1, &h, profile.main)
				h.lines = lines
				ok = err == nil && profile.text.sectionOwners([]cisChecklistRow{r}, []cisBodyHeading{h})
			} else {
				ok = false
			}
			if ok != (change == "valid") {
				t.Fatal("wrong subhead ownership")
			}
			if ok {
				body, err := profile.text.text(lines, profile.main)
				if err != nil || body != "First leaf\n\nApricot tree\n\nLast leaf" {
					t.Errorf("paragraph %q: %v", body, err)
				}
			}
		})
	}
}

func TestCISBenchmark_AzureStorageSectionWalk(t *testing.T) {
	p := cisAzureStorage201()
	for _, change := range []string{"valid", "missing", "repeated", "extra", "reordered", "nested owner", "nested row", "midpage"} {
		var pages [][]cisLine
		var rows []cisChecklistRow
		opener := cisComputeSample(17, 0, 0, pciBox{72.024, 54.9962, 240, 86.1716}, "Recommendations")
		first := cisComputeSample(17, 1, 1, pciBox{72.024, 103.2962, 150, 121.0916}, "1 First")
		pages = append(pages, []cisLine{opener, first})
		rows = append(rows, cisChecklistRow{ID: "1", Title: "First"})
		for i, w := range cisStorageWitnesses() {
			id := []string{"2", "3", "3.1", "3.2", "4", "5", "6", "7", "8", "9", "10", "11", "12", "13", "14", "15", "16", "17", "18", "19"}[i]
			if change == "nested owner" && id == "3.2" {
				id = "3.3"
			}
			h := cisComputeSample(w.page, 0, 0, pciBox{72.024, 54.5562, 160, 72.3516}, id+" Bloom")
			a := cisComputeSample(w.page, w.layout-4, w.block-1, w.previous, "Soft leaf")
			a.index = w.previousLine
			a.fragments[0] = cisFragment{w.block - 1, w.previousLine, w.previousLine + 1, 2}
			l := cisComputeSample(w.page, w.layout, w.block, w.box, "Warm breeze")
			l.layout.blanks = 3
			b := cisComputeSample(w.page, w.layout+1, w.block+1, w.following, "Green leaf")
			page := []cisLine{h, a, l, b}
			if i == 2 {
				switch change {
				case "missing":
					page = []cisLine{h, a, b}
				case "repeated":
					page = append(page, a, l, b)
				case "extra":
					l.layout.physical++
					page = append(page, l)
				case "midpage":
					page = append(page, cisComputeSample(332, 29, 11, pciBox{72.024, 524.3062, 302.9652, 542.1016}, "6 Apple"))
				}
			}
			pages = append(pages, page)
			if change != "nested row" || id != "3.1" {
				rows = append(rows, cisChecklistRow{ID: id, Title: "Bloom"})
			}
		}
		if change == "reordered" {
			pages[2], pages[3] = pages[3], pages[2]
		}
		got, err := cisPrepareFields(p.geometry, p.main, p.text, pages, rows)
		if (err == nil) != (change == "valid") || err == nil && (len(got) != len(rows) || got[3].Body != "Soft leaf\n\nWarm breeze\n\nGreen leaf") {
			t.Errorf("%s: %v", change, err)
		}
	}
}
