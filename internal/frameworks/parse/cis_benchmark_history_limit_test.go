package parse

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func cisHistoryFixture(offset float64) (PDFInputs, cisProfile) {
	in, p := cisFixtureDocument()
	page := &in.BBox[p.regions.history-1]
	at := func(x int, y float64, text string) pdftext.Block {
		b := cisFixtureBlock(x, 0, 10, text)
		for i := range b.Lines[0].Words {
			w := &b.Lines[0].Words[i]
			w.YMin, w.YMax = strconv.FormatFloat(y, 'g', -1, 64), strconv.FormatFloat(y+10, 'g', -1, 64)
		}
		return b
	}
	footer := page.Blocks[len(page.Blocks)-1]
	page.Blocks = append(page.Blocks[:len(page.Blocks)-1:len(page.Blocks)-1],
		at(250, 100, "First wrapped"), at(30, 100+offset, "Noon"), at(145, 100+offset, "Two"), at(250, 112, "second line"), footer)
	in.Layout[p.regions.history-1] = "Appendix: Change History\nDate   Version   Description\nNoon   Two   First wrapped\n             second line\n Page 19"
	p.regions.historyLimit = offset / 2
	return in, p
}

func TestCISBenchmark_HistoryBaseline(t *testing.T) {
	const pin, baseline = "invalid benchmark history limit", "ambiguous benchmark baseline"
	for _, tc := range []struct {
		name, fails string
		offset      float64
		change      func(*PDFInputs, *cisProfile)
	}{
		{"between wrapped lines", "", 5, nil},
		{"no pin", baseline, 5, func(_ *PDFInputs, p *cisProfile) { p.regions.historyLimit = 0 }},
		{"next larger deviation", baseline, 5, func(_ *PDFInputs, p *cisProfile) { p.regions.historyLimit = math.Nextafter(2.5, 2) }},
		{"looser than the source", pin, 5, func(_ *PDFInputs, p *cisProfile) { p.regions.historyLimit = math.Nextafter(2.5, 3) }},
		{"not needed", pin, 0, func(_ *PDFInputs, p *cisProfile) { p.regions.historyLimit = 2.5 }},
		{"merged lines", baseline, 5, func(_ *PDFInputs, p *cisProfile) { p.regions.historyLimit = 6 }},
		{"page before history", baseline, 5, func(in *PDFInputs, p *cisProfile) {
			blocks := in.BBox[p.regions.history-1].Blocks
			front := &in.BBox[4]
			footer := front.Blocks[len(front.Blocks)-1]
			front.Blocks = append(front.Blocks[:len(front.Blocks)-1:len(front.Blocks)-1], append(blocks[4:8:8], footer)...)
			in.Layout[4] = "Consensus Guidance\nNoon   Two   First wrapped\n             second line\n Page 4"
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in, p := cisHistoryFixture(tc.offset)
			if tc.change != nil {
				tc.change(&in, &p)
			}
			nodes, err := cisBenchmarkPagesResolved(in, cisFixtureDigest, p)
			if tc.fails == "" {
				if err != nil || len(nodes) != 1 || strings.Contains(nodes[0].Body, "Noon") {
					t.Fatalf("pinned history rejected: %v", err)
				}
				return
			}
			if err == nil || nodes != nil || err.Error() != tc.fails {
				t.Fatalf("wrong result: %v", err)
			}
		})
	}
	t.Run("later history page", func(t *testing.T) {
		in, p := cisHistoryFixture(5)
		i := p.regions.history
		footer := in.BBox[i].Blocks[len(in.BBox[i].Blocks)-1]
		in.BBox[i].Blocks = append(in.BBox[i-1].Blocks[4:8:8], footer)
		in.Layout[i] = "Noon   Two   First wrapped\n             second line\n Page 20"
		if _, err := cisBenchmarkPagesResolved(in, cisFixtureDigest, p); err != nil {
			t.Fatalf("limit stopped after the opener: %v", err)
		}
	})
}

func TestCISBenchmark_HistoryLimitPin(t *testing.T) {
	for name, limit := range map[string]float64{"ordinary": 2, "below ordinary": 1, "negative": -3, "infinite": math.Inf(1), "not a number": math.NaN()} {
		t.Run(name, func(t *testing.T) {
			in, p := cisHistoryFixture(5)
			in.Layout[0] = "InventedPrivateSentinel"
			p.regions.historyLimit = limit
			if nodes, err := cisBenchmarkPagesResolved(in, cisFixtureDigest, p); err == nil || nodes != nil || err.Error() != "invalid benchmark history limit" {
				t.Fatalf("malformed limit reached the pages: %v", err)
			}
		})
	}
	p := cisAzureAIML100()
	p.regions.historyLimit = 5
	if err := p.geometry.validate(&p.main, &p.text, &p.summary, &p.regions); err == nil || err.Error() != "invalid benchmark history limit" {
		t.Fatalf("accepted a limit without a history region: %v", err)
	}
}
