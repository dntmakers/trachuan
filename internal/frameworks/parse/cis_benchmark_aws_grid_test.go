package parse

import (
	"math"
	"strings"
	"testing"
)

func cisAWSGridSample() (cisText, cisLine) {
	f := cisFixtureText()
	f.aws = true
	f.origin = 83.424
	f.pitch = 5.4
	f.tolerance = 0.3
	l := cisLine{page: 304, block: 15, index: 1, layout: &cisLayout{physical: 29, raw: "  abcd、efg、hijk a b c d e f"}}
	for i, word := range strings.Fields(l.layout.raw) {
		x := f.origin + float64(16+2*i)*f.pitch
		b := pciBox{xmin: x, xmax: x + f.pitch, ymin: 522.493, ymax: 531.682}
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
	for _, name := range []string{"valid", "edition", "layout", "joined", "page", "block", "line", "first word", "left", "right", "top", "bottom", "short", "offset", "missing", "repeated", "leading spaces", "internal spaces", "trailing space", "later edge", "later width", "fewer words"} {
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
				l.layout.raw = strings.Replace(l.layout.raw, " a ", "  a ", 1)
			case "trailing space":
				l.layout.raw += " "
			case "later edge":
				l.words[5].xmin++
				l.words[5].xmax++
			case "later width":
				l.words[6].xmax++
			case "fewer words":
				l.words = l.words[:6]
			}
			if name == "short" || name == "offset" || name == "missing" || name == "repeated" {
				l.layout.raw = "  " + w.Text + " a b c d e f"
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
			if err != nil || got != l.layout.raw[2:] {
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
