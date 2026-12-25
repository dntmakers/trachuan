package parse

import (
	"math"
	"strings"
	"testing"
)

func cisComputeSample(page, layout, block int, box pciBox, text string) cisLine {
	words := strings.Fields(text)
	l := cisLine{page: page, layout: &cisLayout{raw: text, physical: layout}, block: block, blockSize: 1, fragments: []cisFragment{{block, 0, 1, len(words)}}, pciBox: box, text: text}
	width := (box.xmax - box.xmin) / float64(len(words))
	for i, token := range words {
		b := box
		b.xmin += float64(i) * width
		if i < len(words)-1 {
			b.xmax = b.xmin + width - 1
		}
		l.words = append(l.words, cisWord{b, token})
	}
	return l
}

func TestCISBenchmark_AzureComputeSubhead(t *testing.T) {
	cisTestComputeSubhead(t, cisAzureCompute201(), 24, pciBox{72.024, 239.9438, 251.04804, 255.5984})
}

func cisTestComputeSubhead(t *testing.T, p cisProfile, page int, box pciBox) {
	t.Helper()
	for _, tc := range []struct {
		name   string
		change func(*cisLine)
		ok     bool
	}{
		{"direct prose", func(*cisLine) {}, true},
		{"page", func(l *cisLine) { l.page++ }, false},
		{"position", func(l *cisLine) { l.layout.physical++ }, false},
		{"block", func(l *cisLine) { l.block++ }, false},
		{"line", func(l *cisLine) { l.index++ }, false},
		{"joined", func(l *cisLine) { l.joined = true }, false},
		{"split", func(l *cisLine) { l.fragments = append(l.fragments, cisFragment{}) }, false},
		{"not alone", func(l *cisLine) { l.fragments[0].count++ }, false},
		{"offset", func(l *cisLine) { l.xmax = math.Nextafter(l.xmax, math.Inf(1)) }, false},
		{"word height", func(l *cisLine) { l.words[1].ymax = math.Nextafter(l.ymax, math.Inf(1)) }, false},
		{"numeric", func(l *cisLine) { l.words[0].Text = "4a"; l.text = "4a Violet"; l.layout.raw = l.text }, false},
		{"label", func(l *cisLine) { l.words[1].Text = "Violet:"; l.text += ":"; l.layout.raw = l.text }, false},
		{"assessment", func(l *cisLine) { l.words[1].Text = "(Manual)"; l.text = "Blue (Manual)"; l.layout.raw = l.text }, false},
		{"list", func(l *cisLine) { l.words[0].Text = "-"; l.text = "- Violet"; l.layout.raw = l.text }, false},
		{"missing space", func(l *cisLine) { l.layout.raw = "BlueViolet" }, false},
		{"one word", func(l *cisLine) {
			l.words = l.words[:1]
			l.text = "Blue"
			l.layout.raw = l.text
			l.fragments[0].words = 1
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := cisComputeSample(page, 11, 4, box, "Blue Violet")
			l.layout.blanks = 3
			tc.change(&l)
			if (cisAzureOwn(&l, p.main, p.text) && l.kind == cisProse && !l.list) != tc.ok {
				t.Error("wrong subhead ownership")
			}
			other := cisAzureFoundations700()
			if tc.ok && cisAzureOwn(&l, other.main, other.text) && l.kind == cisProse {
				t.Error("subhead exception leaked")
			}
		})
	}
}

func TestCISBenchmark_AzureComputeSectionSequence(t *testing.T) {
	for _, tc := range []struct {
		name   string
		sha    string
		change func([]cisBodyHeading)
		ok     bool
	}{
		{"same page", cisComputeTestSHA, func([]cisBodyHeading) {}, true},
		{"another source", cisAzureFoundations700SHA, func([]cisBodyHeading) {}, false},
		{"other page", cisComputeTestSHA, func(h []cisBodyHeading) { h[4].Page = 331; h[5].Page = 331 }, false},
		{"other pair", cisComputeTestSHA, func(h []cisBodyHeading) { h[3].Page = 332 }, false},
		{"missing neighbor", cisComputeTestSHA, func(h []cisBodyHeading) { h[6].Page = 335 }, false},
		{"marked", cisComputeTestSHA, func(h []cisBodyHeading) { h[5].Assessment = "Manual"; h[5].Profile = true }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var rows []cisChecklistRow
			var heads []cisBodyHeading
			for j, page := range []int{17, 24, 319, 329, 332, 332, 334} {
				id := string(rune('1' + j))
				heads = append(heads, cisBodyHeading{ID: id, Page: page, Title: "Shade " + id})
			}
			tc.change(heads)
			for _, h := range heads {
				rows = append(rows, cisChecklistRow{ID: h.ID, Page: 425, Title: h.Title, Assessment: h.Assessment})
			}
			got, err := cisBenchmarkInventory(rows, heads, tc.sha, cisExceptions{}, tc.sha == cisComputeTestSHA)
			if (err == nil) != tc.ok || tc.ok && len(got) != 7 {
				t.Errorf("wrong sequence: %v", err)
			}
		})
	}
}

func TestCISBenchmark_AzureComputeOpeningProof(t *testing.T) {
	p := cisAzureCompute201()
	for _, tc := range []struct {
		page, layout, block, blanks int
		box                         pciBox
		title                       string
	}{
		{332, 0, 0, 0, pciBox{72.024, 54.5562, 250.5366, 72.3516}, "5 Lemon"},
		{332, 29, 11, 1, pciBox{72.024, 524.3062, 302.9652, 542.1016}, "6 Apple"},
		{334, 0, 0, 0, pciBox{72.024, 54.5562, 375.91176, 72.3516}, "7 Peach"},
	} {
		for _, change := range []string{"valid", "leading blank", "layout", "block", "index", "joined", "word", "box", "id", "space"} {
			l := cisComputeSample(tc.page, tc.layout, tc.block, tc.box, tc.title)
			l.layout.blanks = tc.blanks
			switch change {
			case "leading blank":
				l.layout.blanks++
			case "layout":
				l.layout.physical++
			case "block":
				l.block++
			case "index":
				l.index++
			case "joined":
				l.joined = true
			case "word":
				l.words[0].ymax = math.Nextafter(l.ymax, 0)
			case "box":
				l.xmax = math.Nextafter(l.xmax, 0)
			case "id":
				l.words[0].Text = "8"
				l.text = "8" + l.text[1:]
				l.layout.raw = l.text
			case "space":
				l.layout.raw = l.text[:1] + l.text[2:]
			}
			if (cisNewComputeOwners([]cisLine{l}, p) == nil) != (change == "valid" && tc.block == 0) {
				t.Errorf("opening page %d layout %d %s", tc.page, tc.layout, change)
			}
			if tc.block == 11 && cisAzureOwn(&l, p.main, p.text) != (change == "valid") {
				t.Errorf("midpage %s", change)
			}
		}
	}
}
