package parse

import (
	"strings"
	"testing"
)

func TestCISBenchmark_AzureAIMLLabelWidths(t *testing.T) {
	p := cisAzureAIML100()
	for i, field := range cisFields() {
		for j, width := range append(p.main.labelWidths.active(), cisBand{89, 89}) {
			words := strings.Fields(field.label)
			l := cisLine{page: 40, layout: &cisLayout{raw: field.label}, text: field.label, fragments: []cisFragment{{0, 0, 1, len(words)}}}
			for k, w := range words {
				x := 72.024 + float64(k)*8
				l.words = append(l.words, cisWord{pciBox{x, 0, x + 5, 13.38}, w})
			}
			l.words[len(words)-1].xmax = 72.024 + width.min
			if ok := cisAzureOwn(&l, p.main, p.text); ok != (i == j) || ok && l.kind != cisLabel {
				t.Errorf("field %d at width %d", i, j)
			}
		}
	}
}

func TestCISBenchmark_AzureAIMLFragmentAnchor(t *testing.T) {
	for _, tc := range []struct {
		name          string
		first, second float64
		valid         bool
	}{
		{"Foundations tail", 12.252, 13.38, false}, {"Foundations two prose", 13.38, 13.38, false}, {"tail anchor", 12.252, 13.38, true}, {"two prose fragments", 13.38, 13.38, true}, {"unanchored tail", 13.38, 12.252, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := cisAzureAIML100()
			if strings.HasPrefix(tc.name, "Foundations") {
				p = cisAzureFoundations700()
			}
			a := cisAzureLine(30, 2, 3, "First second", tc.first, tc.second)
			a.joined = true
			a.fragments = []cisFragment{{3, 0, 1, 1}, {4, 0, 3, 1}}
			b := cisAzureLine(30, 3, 4, "third", 12.252)
			b.index = 1
			b.fragments[0] = cisFragment{4, 1, 3, 1}
			b.ymin = 1
			b.ymax = 13
			c := cisAzureLine(30, 4, 4, "fourth", 12.252)
			c.index = 2
			c.fragments[0] = cisFragment{4, 2, 3, 1}
			c.ymin = 14
			c.ymax = 26
			lines := []cisLine{a, b, c}
			for i := range lines {
				if !cisAzureOwn(&lines[i], p.main, p.text) {
					t.Fatal("unexpected line rejection")
				}
			}
			if p.text.azureBands.validPage(lines, p.main) != tc.valid {
				t.Fatal("wrong anchor decision")
			}
			if tc.valid {
				got, err := p.text.text(lines, p.main)
				if err != nil || got != "First second third fourth" {
					t.Fatalf("lost wrap join: %q %v", got, err)
				}
			}
		})
	}
}

func cisAIMLHeading(t *testing.T, id string, marked bool) cisBodyHeading {
	t.Helper()
	in, f := cisLocalFixture()
	cisChangeText(&in, 1, 16, "v8", "v7")
	if !marked {
		in.Layout[1] = strings.Replace(in.Layout[1], "blue               X           X", "blue", 1)
		blocks := in.BBox[1].Blocks
		in.BBox[1].Blocks = append(blocks[:18], blocks[20:]...)
	}
	heads, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), f)
	if err != nil {
		t.Fatal(err)
	}
	h := heads[0]
	h.ID = id
	h.Title = "Blue clock"
	return h
}

func TestCISBenchmark_AzureAIMLClosingRow(t *testing.T) {
	p, pages := cisAIMLRegionFixture(t)
	for _, mutation := range []string{"valid", "missing", "truncated", "different citation", "extra", "earlier", "marked", "shifted", "missing mark", "moved title", "different title", "added token", "wrong layout", "duplicate", "no target", "later v7 marked", "v8 only", "short gap", "blank before row", "blank inside row"} {
		t.Run(mutation, func(t *testing.T) {
			headings := []cisBodyHeading{cisAIMLHeading(t, "1", false), cisAIMLHeading(t, "2", mutation == "earlier" || mutation == "marked")}
			if mutation == "no target" {
				headings[0] = cisAIMLHeading(t, "1", true)
				headings[1] = cisAIMLHeading(t, "2", true)
			}
			if mutation == "later v7 marked" {
				headings[1].lines = append(headings[1].lines, cisAIMLHeading(t, "2", true).lines...)
			}
			if mutation == "v8 only" {
				in, f := cisLocalFixture()
				hs, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), f)
				if err != nil {
					t.Fatal(err)
				}
				headings[1].lines = hs[0].lines
			}
			first := cisAIMLTestHeadings()[:6:6]
			if mutation == "earlier" {
				first = append(first, cisBodyHeading{ID: "3", Title: "Previous", Assessment: "Manual"})
			} else {
				headings[0].Title = "Previous"
			}
			headings = append(first, headings...)
			id := "2"
			if mutation == "earlier" || mutation == "different citation" {
				id = "1"
			}
			line := func(idx int, text string, x, y float64) cisLine {
				box := pciBox{x, y, x + 10, y + 13.38}
				return cisLine{page: 551, layout: &cisLayout{physical: idx, order: idx, raw: text}, words: []cisWord{{box, text}}, text: text, pciBox: box}
			}
			a := line(1, "Blue", 161.42, 100)
			b := line(2, id, 77.184, 106.9)
			c := line(3, "clock", 161.42, 113.8)
			b.words = append(b.words, line(2, "☐", 485.98, 106.9).words[0], line(2, "☐", 518.62, 106.9).words[0])
			b.text = id + " ☐ ☐"
			b.layout.raw = b.text
			top := 79.62
			if mutation == "short gap" {
				top = 80
			}
			prevID := "1"
			if mutation == "earlier" {
				prevID = "3"
			}
			previous := cisAIMLTestRow(prevID, "Previous", pciBox{ymin: top, ymax: top + 13.38})
			lines := []cisLine{previous, a, b, c}
			switch mutation {
			case "blank before row":
				lines[1].layout.blanks = 1
			case "blank inside row":
				lines[2].layout.blanks = 1
			case "duplicate":
				lines[0] = cisAIMLTestRow(id, "Previous", pciBox{ymin: top, ymax: top + 13.38})
			case "missing":
				lines = lines[:1]
			case "truncated":
				lines = lines[:3]
			case "extra":
				lines = append(lines, line(4, "Extra", 161.42, 127.6))
			case "shifted":
				lines[2].words[0].xmin = 150
			case "missing mark":
				lines[2].words = lines[2].words[:2]
				lines[2].layout.raw = id + " ☐"
			case "moved title":
				lines[3].words[0].ymin++
				lines[3].words[0].ymax++
			case "different title":
				lines[3] = line(3, "Dial", 161.42, 113.8)
			case "added token":
				lines[1].words = append(lines[1].words, line(1, "New", 190, 100).words[0])
				lines[1].layout.raw += " New"
			case "wrong layout":
				lines[3].layout.raw = "cl ock"
			}
			appendix := cisAIMLTestPages()
			appendix[3] = cisAIMLTestAppendix(551, lines...)
			valid := p.checkRegions(pages, PDFInputs{}) == nil && cisAIMLAppendixMatches(appendix, headings)
			if valid != (mutation == "valid" || mutation == "earlier" || mutation == "v8 only") {
				t.Fatal("incorrect appendix closure")
			}
		})
	}
}

func TestCISBenchmark_AzureAIMLLabelGeometry(t *testing.T) {
	p := cisAzureAIML100()
	for i, field := range cisFields() {
		t.Run(field.label, func(t *testing.T) {
			for _, mutation := range []string{"valid", "left", "height", "small prose", "large", "mixed", "continuation", "list"} {
				words := strings.Fields(field.label)
				l := cisLine{page: 49, block: 1, text: field.label, layout: &cisLayout{raw: field.label}, fragments: []cisFragment{{1, 0, 1, len(words)}}}
				left, height := 72.024, 13.38
				list := -1
				switch mutation {
				case "left":
					left++
				case "height":
					height = 13.356
				case "small prose":
					height = 10.035
				case "large":
					height = 12.252
				case "continuation":
					height = 13.356
					l.index = 1
				case "list":
					height = 13.356
					list = 1
				}
				for j, word := range words {
					x := left + float64(j)*10
					if mutation == "mixed" && j == 0 {
						height = 13.356
					} else if mutation == "mixed" {
						height = 13.38
					}
					l.words = append(l.words, cisWord{pciBox{x, 0, x + 5, height}, word})
				}
				l.words[len(words)-1].xmax = left + p.main.labelWidths.slots[i].min
				style, err := cisStyleKind(l, p.main, &p.text)
				if err != nil {
					t.Fatalf("%s before eligibility: %v", mutation, err)
				}
				err = cisOwnLine(&l, style, &p.text, cisTableMatch{}, &list)
				switch mutation {
				case "valid":
					if err != nil || l.kind != cisLabel {
						t.Errorf("valid field: %v", err)
					}
				case "continuation", "list":
					if err != nil || l.kind != cisProse {
						t.Errorf("%s: %v", mutation, err)
					}
				default:
					if err == nil {
						t.Errorf("accepted %s", mutation)
					}
				}
			}
		})
	}
}
