package parse

import (
	"math"
	"strings"
	"testing"
)

func cisAWSGridSample() (cisText, cisLine) {
	f := cisAWSFoundations710().text
	l := cisLine{page: 304, block: 15, index: 1, blockSize: 2, fragments: []cisFragment{{15, 1, 2, 7}}, layout: &cisLayout{physical: 29, raw: "  abcd、efg、hijk aa bb ccccc ddddd eeeee f"}}
	for i, word := range strings.Fields(l.layout.raw) {
		x := []float64{83.424, 166.22, 182.42, 209.45, 247.25, 285.05, 322.85}[i]
		b := pciBox{xmin: x, xmax: x + float64(len(word))*5.4, ymin: 522.493, ymax: 531.682}
		if i == 0 {
			b.xmin = 83.424
			b.xmax = 160.82
		}
		l.words = append(l.words, cisWord{pciBox: b, Text: word})
	}
	l.text = l.layout.raw[2:]
	l.pciBox = l.words[0].pciBox
	l.xmax = l.words[6].xmax
	return f, l
}

func TestCISBenchmark_AWSGrid(t *testing.T) {
	for _, name := range []string{"valid", "edition", "layout", "joined", "page", "block", "line", "first word", "left", "right", "top", "bottom", "short", "offset", "missing", "repeated", "leading spaces", "internal spaces", "trailing space", "later edge", "later column", "later width", "fewer words"} {
		t.Run(name, func(t *testing.T) {
			f, l := cisAWSGridSample()
			w := &l.words[0]
			switch name {
			case "edition":
				f.aws = false
			case "layout":
				l.layout.physical++
			case "joined":
				l.joined = true
			case "page":
				l.page++
			case "block":
				l.block++
			case "line":
				l.index++
			case "first word":
				l.words[0], l.words[1] = l.words[1], l.words[0]
			case "left":
				w.xmin = math.Nextafter(w.xmin, 0)
			case "right":
				w.xmax = math.Nextafter(w.xmax, 0)
			case "top":
				w.ymin = math.Nextafter(w.ymin, 0)
			case "bottom":
				w.ymax = math.Nextafter(w.ymax, 0)
			case "short":
				w.Text = "abc、efg、hijk"
			case "offset":
				w.Text = "abc、defg、hijk"
			case "missing":
				w.Text = "abcd、efgxhijk"
			case "repeated":
				w.Text = "abcd、efg、hi、k"
			case "leading spaces":
				l.layout.raw = " " + l.layout.raw
			case "internal spaces":
				l.layout.raw = strings.Replace(l.layout.raw, " aa ", "  aa ", 1)
			case "trailing space":
				l.layout.raw += " "
			case "later edge":
				l.words[5].xmin++
				l.words[5].xmax++
			case "later column":
				l.words[6].xmin += 5.4
				l.words[6].xmax += 5.4
			case "later width":
				l.words[6].xmax++
			case "fewer words":
				l.words = l.words[:6]
			}
			if name == "short" || name == "offset" || name == "missing" || name == "repeated" {
				l.layout.raw = "  " + w.Text + " aa bb ccccc ddddd eeeee f"
			}
			list := -1
			err := cisOwnLine(&l, cisStyle{kind: cisLiteral}, &f, cisTableMatch{}, &list)
			if name != "valid" {
				if err == nil {
					t.Fatal("invalid grid evidence accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := f.text([]cisLine{l}, cisFixtureMain())
			if err != nil || got != l.layout.raw {
				t.Fatal("literal spacing changed")
			}
		})
	}
}

func TestCISBenchmark_AWSLiteralInventory(t *testing.T) {
	_, l := cisAWSGridSample()
	l.kind = cisLiteral
	wrong := l
	wrong.kind = cisProse
	for _, tc := range []struct {
		lines []cisLine
		valid bool
	}{{nil, false}, {[]cisLine{l}, true}, {[]cisLine{l, l}, false}, {[]cisLine{wrong}, false}} {
		if cisAWSLiteralInventory([]cisBodyHeading{{lines: tc.lines}}) != tc.valid {
			t.Fatal("incorrect witness cardinality or ownership")
		}
	}
	in, p := cisFixtureDocument()
	p.text.aws = true
	if got, err := cisBenchmarkPages(in, cisFixtureDigest, p); err == nil || err.Error() != "source fingerprint mismatch" || got != nil {
		t.Fatal("AWS geometry not pinned to source")
	}
}

func TestCISBenchmark_AWSGridAdvances(t *testing.T) {
	for i, want := range []int{0, 14, 17, 22, 29, 36, 43} {
		f, l := cisAWSGridSample()
		grid, ok := f.grid.match(l, true)
		if !ok || grid.origin != 1 || grid.words[i].column != want {
			t.Fatal("incorrect corrected column")
		}
		if i == 0 {
			continue
		}
		for _, delta := range []float64{5.4, -7.2} {
			f, l = cisAWSGridSample()
			l.words[i].xmin += delta
			l.words[i].xmax += delta
			if _, ok := f.grid.match(l, true); ok {
				t.Fatalf("altered advance accepted at %d", i)
			}
		}
	}
}
