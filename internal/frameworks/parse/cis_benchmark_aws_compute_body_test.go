package parse

import (
	"strconv"
	"strings"
	"testing"
)

func cisAWSComputeGridDocument(audit func(*cisAWSComputePage)) (PDFInputs, cisProfile, func(...[5]uint32) string) {
	in, p := cisAWSComputeFixture(map[string][]string{"1.2": {"References:"}}, audit)
	page := uint32(p.regions.main + 5)
	first := uint32(0)
	for i, line := range strings.Split(in.Layout[page-1], "\n") {
		if line == "Look." {
			first = uint32(i + 1)
		}
	}
	blocks := uint32(0)
	for i, b := range in.BBox[page-1].Blocks {
		if b.Lines[0].Words[0].Text == "Look." {
			blocks = uint32(i + 1)
		}
	}
	return in, p, func(words ...[5]uint32) string {
		rows := make([][8]uint32, len(words))
		for i, w := range words {
			rows[i] = [8]uint32{page, first + w[0], blocks + w[1], w[2], 0, 1, w[3], w[4]}
		}
		return cisTestGridHash(rows...)
	}
}

func TestCISBenchmark_AWSComputeLiteralBoxes(t *testing.T) {
	const x, pitch = 83.424, 5.4
	word := func(p *cisAWSComputePage, column int, top float64, text string) {
		left := x + float64(column)*pitch
		p.cell(left, left+float64(len(text))*pitch, top, top+9.189, text)
	}
	audit := func(p *cisAWSComputePage) {
		word(p, 0, 300, "read")
		word(p, 8, 300, "dial")
		word(p, 20, 300, "now")
		word(p, 2, 315, "stop")
		p.lines = append(p.lines, "  read    dial        now", "    stop")
	}
	in, p, grid := cisAWSComputeGridDocument(audit)
	p.gridSHA = grid([5]uint32{0, 0, 0, 0, 2}, [5]uint32{0, 1, 0, 8, 10}, [5]uint32{0, 2, 0, 20, 22}, [5]uint32{1, 3, 0, 2, 4})
	nodes, err := cisBenchmarkPagesResolved(in, cisAWSCompute201SHA, p)
	if err != nil || len(nodes) != 8 {
		t.Fatalf("separate literal boxes rejected: %v", err)
	}
	if want := strings.Replace(cisAWSComputeBody(), "Look.", "Look.\n\n  read    dial        now\n    stop", 1); nodes[5].Body != want {
		t.Fatal("literal line lost its boxes, spacing or indentation")
	}
	for name, hash := range map[string]string{
		"missing box":  grid([5]uint32{0, 0, 0, 0, 2}, [5]uint32{0, 1, 0, 8, 10}, [5]uint32{1, 3, 0, 2, 4}),
		"moved column": grid([5]uint32{0, 0, 0, 0, 2}, [5]uint32{0, 1, 0, 9, 10}, [5]uint32{0, 2, 0, 20, 22}, [5]uint32{1, 3, 0, 2, 4}),
		"edition pin":  cisAWSCompute201().gridSHA,
	} {
		q := p
		q.gridSHA = hash
		if nodes, err := cisBenchmarkPagesResolved(in, cisAWSCompute201SHA, q); err == nil || nodes != nil || err.Error() != "invalid benchmark literal inventory" {
			t.Errorf("%s: %v", name, err)
		}
	}
	shifted, q, _ := cisAWSComputeGridDocument(func(p *cisAWSComputePage) {
		word(p, 0, 300, "read")
		p.cell(x+8*pitch+1, x+12*pitch+1, 300, 309.189, "dial")
		p.lines = append(p.lines, "  read    dial")
	})
	if nodes, err := cisBenchmarkPagesResolved(shifted, cisAWSCompute201SHA, q); err == nil || nodes != nil || err.Error() != "invalid benchmark literal grid" {
		t.Errorf("one shifted box accepted: %v", err)
	}
}

func TestCISBenchmark_AWSComputeNestedMarkers(t *testing.T) {
	item := func(p *cisAWSComputePage, x, top float64, marker, text string) {
		p.cell(x, x+5, top, top+14.652, marker)
		p.cell(x+18, x+80, top+0.6, top+13.98, text)
		p.lines = append(p.lines, strings.Repeat(" ", int(x/8))+marker+"   "+text)
	}
	audit := func(p *cisAWSComputePage) {
		for i, x := range []float64{93.4, 128.8, 128.8, 93.4} {
			item(p, x, 290+float64(i)*20, "•", "Fold "+strconv.Itoa(i+1))
		}
	}
	in, p, _ := cisAWSComputeGridDocument(audit)
	nodes, err := cisBenchmarkPagesResolved(in, cisAWSCompute201SHA, p)
	if err != nil || len(nodes) != 8 {
		t.Fatalf("nested markers rejected: %v", err)
	}
	if want := strings.Replace(cisAWSComputeBody(), "Look.", "Look.\n• Fold 1\n• Fold 2\n• Fold 3\n• Fold 4", 1); nodes[5].Body != want {
		t.Fatal("nested list items were joined or lost")
	}
}
