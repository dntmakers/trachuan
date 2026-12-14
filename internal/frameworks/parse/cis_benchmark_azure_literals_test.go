package parse

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func TestCISBenchmark_AzureGrid(t *testing.T) {
	g := cisAzureGrid{pitch: 4, origin: 30, left: 0.25, width: 0.125, tail: 0.5}
	l := cisAzureLine(26, 3, 2, "  Éè   tea", 11, 11)
	l.words[1].xmin, l.words[1].xmax = 50, 62
	for _, name := range []string{"valid", "column", "width", "tail", "tokenization", "word", "wrong indent", "extra", "bad threshold", "half", "infinite"} {
		t.Run(name, func(t *testing.T) {
			b := l
			b.words = append([]cisWord{}, l.words...)
			raw := *l.layout
			b.layout = &raw
			test := g
			switch name {
			case "column":
				b.words[1].xmin += 4
				b.words[1].xmax += 4
			case "width":
				b.words[0].xmax += 0.25
			case "tail":
				b.words[1].Text = "te."
				raw.raw = "  Éè   te."
				b.words[1].xmax -= 0.5
			case "tokenization":
				raw.raw = "  Éè   te a"
			case "word":
				raw.raw = "  Éè   TeA"
			case "wrong indent":
				raw.raw = " Éè   tea"
			case "extra":
				raw.raw += " glass"
			case "bad threshold":
				test.width = test.tail
			case "half":
				test.left = test.pitch / 2
			case "infinite":
				test.width = math.Inf(1)
			}
			if test.check(b, 2) != (name == "valid") {
				t.Error("wrong grid result")
			}
		})
	}
	for _, sign := range []float64{-1, 1} {
		for _, d := range []float64{g.left, math.Nextafter(g.left, math.Inf(1))} {
			if g.accept(sign*d, 0) != (d == g.left) {
				t.Error("left edge")
			}
		}
		for _, d := range []float64{g.width, math.Nextafter(g.width, math.Inf(1))} {
			if g.accept(0, sign*d) != (d == g.width) {
				t.Error("width edge")
			}
		}
	}
}

func TestCISBenchmark_AzureLiteralWitnesses(t *testing.T) {
	const empty = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	for _, name := range []string{"valid", "page", "line", "block", "index", "words", "joined", "not alone", "indent", "before", "after", "left neighbor", "right neighbor", "same block", "both neighbors", "missing", "reordered", "duplicate", "payload", "no next"} {
		t.Run(name, func(t *testing.T) {
			w := cisAzureLiteral{24, 7, 3, 2, 2, 0, 1}
			a := cisAzureLine(24, 6, 1, "Warm", 10)
			b := cisAzureLine(24, 7, 3, "  sun day", 11, 11)
			c := cisAzureLine(24, 9, 4, "Cold", 10)
			c.layout.blanks = 1
			b.style.isolated = true
			b.kind = cisLiteral
			switch name {
			case "page":
				b.page++
			case "line":
				b.layout.physical++
			case "block":
				b.fragments[0].block++
			case "index":
				b.fragments[0].index++
			case "words":
				w.words++
			case "joined":
				b.joined = true
			case "not alone":
				b.fragments[0].count++
			case "indent":
				w.indent++
			case "before":
				w.before++
			case "after":
				w.after++
			case "left neighbor":
				a.kind = cisLabel
			case "right neighbor":
				c.kind = cisTableRow
			case "both neighbors":
				c.block = a.block
				c.fragments[0].block = a.block
			case "same block":
				c.block = 3
			case "payload":
				b.kind = cisProse
			}
			lines := []cisLine{a, b, c}
			if name == "no next" {
				lines = lines[:2]
			}
			ws := []cisAzureLiteral{w}
			switch name {
			case "missing":
				ws = nil
			case "duplicate":
				ws = append(ws, w)
			case "reordered":
				w.page++
				ws = append([]cisAzureLiteral{w}, ws...)
			}
			if cisAzureInventory([][]cisLine{lines}, empty, empty, ws) != (name == "valid") {
				t.Error("incorrect literal witness decision")
			}
		})
	}
}

func TestCISBenchmark_AzureFused(t *testing.T) {
	const residue = 8.881784197001252e-16
	g := cisAzureGrid{pitch: 7.2, origin: 0, left: residue, width: residue, tail: 1}
	line := cisAzureLine(26, 2, 1, "A  B", 11, 11)
	line.words[0].xmin, line.words[0].xmax = 0, 7.2
	line.words[1].xmin, line.words[1].xmax = 21.6, 28.8
	if !g.check(line, 0) {
		t.Fatal("fused boundary rejected")
	}
	lower := math.Nextafter(residue, 0)
	g.left = lower
	if g.check(line, 0) {
		t.Error("unfused column")
	}
	g.left = residue
	g.width = lower
	if g.check(line, 0) {
		t.Error("unfused width")
	}
	line = cisAzureLine(26, 2, 1, "ABC", 11)
	line.words[0].xmin, line.words[0].xmax = 0, 21.6
	if g.check(line, 0) {
		t.Error("rounded product used for width")
	}
}

func TestCISBenchmark_AzureRawLiterals(t *testing.T) {
	const empty = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	p := cisAzureFoundations700()
	grid := cisAzureLargeGrid()
	witnesses := cisAzureLiterals()
	if len(witnesses) != 7 {
		t.Fatal("incomplete literal profile")
	}
	num := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	block := func(words ...pdftext.Word) pdftext.Block { return pdftext.Block{Lines: []pdftext.Line{{Words: words}}} }
	prose := func(text string, y float64) pdftext.Block {
		return block(pdftext.Word{Text: text, XMin: "80", XMax: "110", YMin: num(y), YMax: num(y + 13.38)})
	}
	var pages [][]cisLine
	for _, w := range witnesses {
		page := pdftext.Page{Width: num(p.geometry.width), Height: num(p.geometry.height)}
		for i := range w.block {
			page.Blocks = append(page.Blocks, prose("Warm", float64(90+20*i)))
		}
		var literal pdftext.Line
		tokens := make([]string, w.words)
		for j := range tokens {
			tokens[j] = "É"
			col := 2 * j
			literal.Words = append(literal.Words, pdftext.Word{Text: tokens[j], XMin: num(grid.origin + float64(col)*grid.pitch), XMax: num(grid.origin + float64(col+1)*grid.pitch), YMin: "210", YMax: "222.252"})
		}
		number := strconv.Itoa(w.page - 1)
		footer := block(pdftext.Word{Text: "Page", XMin: "505", XMax: "518", YMin: "760", YMax: "768"}, pdftext.Word{Text: number, XMin: "520", XMax: "535", YMin: "760", YMax: "768"})
		page.Blocks = append(page.Blocks, block(literal.Words...), prose("Cool", 250), footer)
		text := strings.Repeat(" ", w.indent) + strings.Join(tokens, " ")
		layout := strings.Repeat("\n", w.physical-w.before-w.block) + strings.Repeat("Warm\n", w.block) + strings.Repeat("\n", w.before) + text + strings.Repeat("\n", w.after+1) + "Cool\nPage " + number
		input := PDFInputs{Layout: []string{layout}, BBox: []pdftext.Page{page}}
		read := func() ([][]cisLine, error) {
			return p.text.documentPages(input, w.page, p.geometry, p.regions.main, p.regions.summary, p.main)
		}
		got, e := read()
		if e != nil || len(got) != 1 || len(got[0]) != w.block+2 {
			t.Fatalf("selected raw literal failed: %v", e)
		}
		l := got[0][w.block]
		if !l.style.isolated || l.kind != cisLiteral || !w.matches(got[0], w.block) {
			t.Fatal("wrong isolated line")
		}
		body, e := p.text.text(got[0], p.main)
		if e != nil || body != strings.Repeat("Warm\n\n", w.block)+text[p.text.margin:]+"\n\nCool" {
			t.Fatalf("literal spacing changed: %v", e)
		}
		pages = append(pages, got[0])
		literal.Words[0].XMax = num(grid.origin + grid.pitch + 1)
		if bad, err := read(); err == nil || bad != nil {
			t.Fatal("raw grid failure became prose")
		}
	}
	if !cisAzureInventory(pages, empty, empty, witnesses) || cisAzureInventory(pages[1:], empty, empty, witnesses) {
		t.Fatal("ordered literal inventory")
	}
}
