package parse

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func cisStoragePositionPages() [][]cisLine {
	pages := make([][]cisLine, 319)
	pages[0] = []cisLine{cisStorageSampleLine(1, 0, "v2.0.1 dated 12-10-2026")}
	for _, w := range cisStoragePositions() {
		l := cisLine{page: w.page, layout: &cisLayout{physical: w.layout}, joined: len(w.parts) > 1, block: w.parts[0].block, index: w.parts[0].index, pciBox: w.parts[0].box}
		var tokens []string
		for j, part := range w.parts {
			boxes := part.wordBoxes(w.page)
			n := len(boxes)
			l.fragments = append(l.fragments, cisFragment{part.block, part.index, part.index + 1, n})
			l.ymin = min(l.ymin, part.box.ymin)
			l.ymax = max(l.ymax, part.box.ymax)
			l.xmax = part.box.xmax
			for _, b := range boxes {
				word := "Jade"
				if w.page >= 315 && w.layout == 0 && w.page != 315 || w.page == 315 && w.layout == 1 {
					word = []string{"Date", "Version", "Description"}[j]
				}
				l.words = append(l.words, cisWord{b, word})
				tokens = append(tokens, word)
			}
		}
		switch w.page {
		case 56, 158:
			tokens[0] = "v7"
			l.kind = cisMappingRow
			l.role = cisRowCell
			l.layout.overOrdinary = true
			l.mappingCell = &cisTableLine{values: [5]string{"v7", "Jade"}}
		case 79:
			if w.layout == 35 {
				tokens[len(tokens)-1] = "Jade:"
			}
			l.style.proportional = true
		case 89, 154, 218:
			switch {
			case w.page == 89 && w.layout == 16:
				l.style.wrap = true
			case w.page == 218 && w.layout == 22:
				l.style.inline = true
				l.style.proportional = true
			default:
				tokens[0] = "8."
				l.list = true
				l.style.proportional = true
			}
		case 289:
			if w.layout == 30 {
				tokens[0] = "•"
				l.list = true
				l.style.marker = true
			}

		case 315:
			if w.layout == 0 {
				tokens = []string{"Appendix:", "Change", "History"}
			}
		}
		switch w.role {
		case cisStorageAppendixOpener:
			tokens = strings.Fields(cisStorageAppendixLabel(w.page, w.layout))
		case cisStorageAppendixHeader:
			offset := 0
			if slices.Contains([]int{297, 299, 302, 305, 307, 308, 310, 313}, w.page) {
				offset = 2
			}
			tokens = strings.Fields(cisStorageAppendixLabels()[w.layout-offset])
		case cisStorageAppendixEnd:
			if l.joined {
				tokens[0] = "1.1"
				tokens[len(tokens)-2] = "☐"
				tokens[len(tokens)-1] = "☐"
			}
		case cisStorageHyphen:
			tokens[len(tokens)-1] = "Mint-"
		}
		for i, h := range cisStorageWitnesses() {
			if w.page == h.page {
				switch w.layout {
				case h.layout:
					l.style.computeWitness = i + 1
					l.layout.blanks = 3
				case h.layout + 1, h.layout - 4:
					l.style.proportional = true
				}
			}
		}
		for i, word := range tokens {
			l.words[i].Text = word
		}
		l.text = strings.Join(tokens, " ")
		l.layout.raw = l.text
		pages[l.page-1] = append(pages[l.page-1], l)
	}
	for _, lines := range pages {
		slices.SortFunc(lines, func(a, b cisLine) int { return cmp.Compare(a.layout.physical, b.layout.physical) })
	}
	return pages
}

func cisStorageTestInput(pages [][]cisLine) PDFInputs {
	in := PDFInputs{Layout: make([]string, len(pages)), BBox: make([]pdftext.Page, len(pages))}
	for i, lines := range pages {
		in.BBox[i] = cisStorageTestBoxes(lines)
		var raw []string
		for _, l := range lines {
			for len(raw) <= l.layout.physical {
				raw = append(raw, "")
			}
			raw[l.layout.physical] = l.layout.raw
		}
		in.Layout[i] = strings.Join(raw, "\n")
	}
	return in
}

func TestCISBenchmark_AzureStoragePositions(t *testing.T) {
	pages := cisStoragePositionPages()
	in := cisStorageTestInput(pages)
	if !cisStorageCoordinates(pages, in) {
		t.Fatal("valid positions")
	}
	for _, key := range [][2]int{{289, 30}, {314, 30}, {315, 1}, {315, 0}, {316, 0}, {317, 0}, {318, 0}, {319, 0}, {315, 48}, {316, 48}, {317, 42}, {318, 46}, {319, 32}, {79, 34}, {79, 35}, {89, 15}, {89, 16}, {218, 21}, {218, 22}, {154, 17}, {154, 18}, {56, 31}, {158, 24}, {299, 37}, {302, 37}, {305, 17}, {310, 23}, {313, 31}, {24, 11}, {24, 15}, {24, 16}, {26, 9}} {
		t.Run(fmt.Sprintf("page%d_layout%d", key[0], key[1]), func(t *testing.T) {
			lines := pages[key[0]-1]
			i := slices.IndexFunc(lines, func(l cisLine) bool { return l.layout.physical == key[1] })
			if i < 0 {
				t.Fatal("missing witness")
			}
			l := &lines[i]
			original := *l
			for _, change := range []string{"blank", "page", "block", "line", "height", "vertical", "left", "right", "missing fragment", "extra fragment", "split"} {
				for j := range original.fragments {
					*l = original
					raw := *original.layout
					l.layout = &raw
					l.fragments = slices.Clone(original.fragments)
					l.words = slices.Clone(original.words)
					start := 0
					for _, f := range l.fragments[:j] {
						start += f.words
					}
					words := l.words[start : start+l.fragments[j].words]
					switch change {
					case "blank":
						l.layout.physical++
					case "page":
						l.page++
					case "block":
						l.fragments[j].block++
						if j == 0 {
							l.block++
						}
					case "line":
						l.fragments[j].index++
						if j == 0 {
							l.index++
						}
					case "height":
						words[len(words)/2].ymax = math.Nextafter(words[len(words)/2].ymax, math.Inf(1))
					case "vertical":
						for k := range words {
							words[k].ymin += 0.125
							words[k].ymax += 0.125
						}
						if len(l.fragments) == 1 {
							l.ymin += 0.125
							l.ymax += 0.125
						}
					case "left":
						words[0].xmin = math.Nextafter(words[0].xmin, 0)
					case "right":
						last := &words[len(words)-1]
						last.xmax = math.Nextafter(last.xmax, math.Inf(1))
					case "missing fragment":
						l.fragments = l.fragments[1:]
					case "extra fragment":
						l.fragments = append(l.fragments, l.fragments[j])
					case "split":
						l.layout.second = &cisLayout{raw: "Leaf"}
					}
					if cisStorageCoordinates(pages, in) {
						t.Errorf("accepted %s fragment %d", change, j)
						break
					}
				}
			}
			*l = original
		})
	}
}

func TestCISBenchmark_AzureStorageMainEnd(t *testing.T) {
	pages := cisStoragePositionPages()
	pages[288] = append(pages[288], cisStorageSampleLine(289, 31, "Extra"))
	if cisStorageCoordinates(pages, cisStorageTestInput(pages)) {
		t.Fatal("extra non-footer after main end")
	}
}

func TestCISBenchmark_AzureStorageRawEvidence(t *testing.T) {
	for _, name := range []string{"valid", "raw line bottom", "raw line left", "word bottom", "bad number", "empty", "history space", "subhead space", "subhead missing"} {
		raw := pdftext.Line{XMin: "80", YMin: "90.56", XMax: "120", YMax: "103.94"}
		words := []cisWord{{pciBox{80, 90.56, 90, 103.94}, "Oak"}, {pciBox{100, 90.56, 120, 103.94}, "Elm"}}
		header := "Oak\n\nElm"
		subhead := strings.Repeat("Leaf\n", 12) + "\n\n\nMaple"
		switch name {
		case "raw line bottom":
			raw.YMax = "104"
		case "raw line left":
			raw.XMin = "79"
		case "word bottom":
			words[1].ymax = 104
		case "bad number":
			raw.XMax = "inf"
		case "empty":
			words = nil
		case "history space":
			header = "Oak\n \nElm"
		case "subhead space":
			subhead = strings.Replace(subhead, "\n\n", "\n \n", 1)
		case "subhead missing":
			subhead = strings.Replace(subhead, "\n\n", "\nElm\n", 1)
		}
		_, valid := cisStorageRawLine(raw, words)
		ok := valid && cisStorageBlanks(316, header) && cisStorageBlanks(24, subhead)
		if ok != (name == "valid") {
			t.Errorf("raw evidence %s", name)
		}
	}
}

func cisStorageTestBoxes(lines []cisLine) pdftext.Page {
	var page pdftext.Page
	number := func(x float64) string { return strconv.FormatFloat(x, 'f', -1, 64) }
	for _, l := range lines {
		words := l.words
		for _, f := range l.fragments {
			for len(page.Blocks) <= f.block {
				page.Blocks = append(page.Blocks, pdftext.Block{})
			}
			b := &page.Blocks[f.block]
			for len(b.Lines) <= f.index {
				b.Lines = append(b.Lines, pdftext.Line{})
			}
			box := words[0].pciBox
			for _, w := range words[:f.words] {
				box.ymin = min(box.ymin, w.ymin)
				box.ymax = max(box.ymax, w.ymax)
				box.xmax = w.xmax
			}
			b.Lines[f.index] = pdftext.Line{XMin: number(box.xmin), YMin: number(box.ymin), XMax: number(box.xmax), YMax: number(box.ymax)}
			words = words[f.words:]
		}
	}
	return page
}

func TestCISBenchmark_AzureStorageOpenerAndRawHistory(t *testing.T) {
	for _, name := range []string{"valid", "shrink opener", "shrink word and box", "raw header", "unrelated blank", "second fragment"} {
		t.Run(name, func(t *testing.T) {
			pages := cisStoragePositionPages()
			header := pages[314][0]
			in := cisStorageTestInput(pages)
			raw := in.BBox[315]
			switch name {
			case "shrink opener", "shrink word and box":
				header.words[2].xmax -= 0.2
				pages[314][0].xmax = header.words[2].xmax
				if name == "shrink word and box" {
					in.BBox[314] = cisStorageTestBoxes(pages[314])
				}
			case "raw header":
				line := &raw.Blocks[1].Lines[0]
				line.YMin = "460.66"
				line.YMax = "474.04"
			case "second fragment":
				line := &pages[88][0]
				line.words[len(line.words)-1].xmax -= 0.2
				line.xmax -= 0.2
				in = cisStorageTestInput(pages)
			case "unrelated blank":
				pages[78] = append([]cisLine{cisStorageSampleLine(79, 5, "Juniper")}, pages[78]...)
				in = cisStorageTestInput(pages)
			}
			if cisStorageCoordinates(pages, in) != (name == "valid" || name == "unrelated blank") {
				t.Errorf("accepted %s", name)
			}
		})
	}
}

func TestCISBenchmark_AzureStorageRoles(t *testing.T) {
	for _, tc := range []struct {
		page, index int
		replacement string
	}{
		{79, 34, "-"}, {79, 35, "Jade"}, {89, 15, "Leaf"}, {89, 16, "-"}, {154, 17, "-"}, {154, 18, "Leaf"}, {218, 21, "Leaf"}, {218, 22, "1."}, {289, 30, "-"}, {56, 31, "v8"}, {158, 24, "v8"}, {299, 37, "Jade"}, {302, 37, "Jade"}, {305, 17, "Jade"}, {310, 23, "Jade"}, {313, 31, "Jade"}, {315, 0, "Other"}, {316, 0, "Other"}, {24, 15, "2"},
	} {
		pages := cisStoragePositionPages()
		lines := pages[tc.page-1]
		i := slices.IndexFunc(lines, func(l cisLine) bool { return l.layout.physical == tc.index })
		l := &lines[i]
		index := 0
		if tc.page == 79 && tc.index == 35 || tc.page >= 299 && tc.page <= 313 {
			index = len(l.words) - 1
		}
		l.words[index].Text = tc.replacement
		var changed []string
		for _, word := range l.words {
			changed = append(changed, word.Text)
		}
		l.text = strings.Join(changed, " ")
		l.layout.raw = l.text
		l.list = cisListItem(l.text)
		if cisStorageCoordinates(pages, cisStorageTestInput(pages)) {
			t.Errorf("accepted changed token %d/%d", tc.page, tc.index)
		}
	}
	for _, tc := range []struct {
		page, index int
		change      func(*cisLine)
	}{
		{79, 34, func(l *cisLine) { l.kind = cisLabel }}, {79, 35, func(l *cisLine) { l.kind = cisLabel }}, {89, 16, func(l *cisLine) { l.style.wrap = false }}, {154, 18, func(l *cisLine) { l.list = false }}, {218, 22, func(l *cisLine) { l.list = true }}, {56, 31, func(l *cisLine) { l.role = cisHeader }}, {158, 24, func(l *cisLine) { l.layout.overOrdinary = false }}, {289, 30, func(l *cisLine) { l.style.marker = false }}, {24, 15, func(l *cisLine) { l.style.computeWitness = 0 }}, {24, 11, func(l *cisLine) { l.list = true }}, {24, 16, func(l *cisLine) { l.style.inline = true }},
	} {
		pages := cisStoragePositionPages()
		lines := pages[tc.page-1]
		i := slices.IndexFunc(lines, func(l cisLine) bool { return l.layout.physical == tc.index })
		tc.change(&lines[i])
		if cisStorageCoordinates(pages, cisStorageTestInput(pages)) {
			t.Errorf("accepted changed role %d/%d", tc.page, tc.index)
		}
	}
}

func TestCISBenchmark_AzureStorageNumberedMarkers(t *testing.T) {
	for _, key := range [][2]int{{89, 15}, {154, 17}, {154, 18}, {218, 21}} {
		for _, marker := range []string{"12.", "27.", "27)", "12)", "12", "12..", ".", "A.", "•", "-", "Fig"} {
			pages := cisStoragePositionPages()
			lines := pages[key[0]-1]
			i := slices.IndexFunc(lines, func(l cisLine) bool { return l.layout.physical == key[1] })
			l := &lines[i]
			l.text = strings.Replace(l.text, l.words[0].Text, marker, 1)
			l.words[0].Text = marker
			l.layout.raw = l.text
			l.list = cisListItem(l.text)
			if cisStorageCoordinates(pages, cisStorageTestInput(pages)) != (marker == "12." || marker == "27.") {
				t.Errorf("marker %q at %v", marker, key)
			}
		}
	}
}

func TestCISBenchmark_AzureStorageWordBoxes(t *testing.T) {
	pages := cisStoragePositionPages()
	for _, w := range cisStoragePositions() {
		lines := pages[w.page-1]
		i := slices.IndexFunc(lines, func(l cisLine) bool { return l.layout.physical == w.layout })
		l := lines[i]
		if !w.matches(l, cisStorageTestBoxes([]cisLine{l})) {
			t.Fatalf("invalid %d/%d", w.page, w.layout)
		}
		start := 0
		for j, f := range l.fragments {
			changed := l
			changed.words = slices.Clone(l.words)
			changed.fragments = slices.Clone(l.fragments)
			layout := *l.layout
			changed.layout = &layout
			word := l.words[start]
			a, b := word, word
			mid := (word.xmin + word.xmax) / 2
			a.xmax = mid - .01
			b.xmin = mid + .01
			a.Text = "Ja"
			b.Text = "de"
			changed.words = slices.Replace(changed.words, start, start+1, a, b)
			changed.fragments[j].words++
			parts := strings.Fields(l.text)
			changed.text = strings.Join(slices.Replace(parts, start, start+1, "Ja", "de"), " ")
			changed.layout.raw = changed.text
			if w.matches(changed, cisStorageTestBoxes([]cisLine{changed})) {
				t.Errorf("accepted split at %d/%d fragment %d", w.page, w.layout, j)
			}
			for k := start; k < start+f.words-1; k++ {
				changed = l
				changed.words = slices.Clone(l.words)
				changed.words[k].xmax = math.Nextafter(changed.words[k].xmax, 0)
				if w.matches(changed, cisStorageTestBoxes([]cisLine{changed})) {
					t.Errorf("accepted inner edge at %d/%d fragment %d word %d", w.page, w.layout, j, k-start)
					break
				}
			}
			start += f.words
		}
	}
}
