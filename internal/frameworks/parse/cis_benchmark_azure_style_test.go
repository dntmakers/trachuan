package parse

import (
	"math"
	"slices"
	"strings"
	"testing"
)

func cisAzureSample() (cisMain, cisText) {
	_, f := cisLocalFixture()
	f.azure = true
	f.mapping.singleTolerance = 3
	f.proseHeight = cisBand{9, 10.5}
	f.mapping.headerHeight = f.proseHeight
	f.azureBands = cisAzureBands{prose: cisBandSet{count: 2, slots: [10]cisBand{{5, 5.5}, {6, 6.5}}}, large: cisBand{11, 11.5}, marker: cisBand{12, 12.5}, gapMin: -1, gapMax: 3}
	m := cisFixtureMain()
	m.labelHeight = f.proseHeight
	return m, f
}

func cisAzureLine(page, idx, block int, raw string, heights ...float64) cisLine {
	l := cisLine{page: page, block: block, layout: &cisLayout{raw: raw, physical: idx}, text: strings.Join(strings.Fields(raw), " "), fragments: []cisFragment{{block, 0, 1, len(heights)}}}
	for i, t := range strings.Fields(raw) {
		x := float64(30 + 10*i)
		l.words = append(l.words, cisWord{pciBox: pciBox{xmin: x, xmax: x + 8, ymax: heights[i]}, Text: t})
	}
	return l
}

func cisAzureMark(page, idx int, wide, split bool) cisLine {
	raw := "  • Sample"
	if wide {
		raw = "  •   Sample"
	}
	l := cisAzureLine(page, idx, 2, raw, 12, 10)
	if split {
		l.joined = true
		l.fragments = []cisFragment{{2, 0, 1, 1}, {4, 0, 3, 1}}
	}
	return l
}

func cisAzureOwn(l *cisLine, m cisMain, f cisText) bool {
	style, e := cisStyleKind(*l, m, &f)
	list := -1
	return e == nil && cisOwnLine(l, style, &f, cisTableMatch{}, &list) == nil
}

func TestCISBenchmark_AzureMarkers(t *testing.T) {
	m, f := cisAzureSample()
	const all = "256c0186c7c7b791ef33b3f63eecb0fcc487542d85b100bc4ae7773316ff3fb8"
	const wide = "6ed5542822df52a26b3c767a53c9a4d0c3816045b1dd5446209f0e3bb80bbe7b"
	for _, name := range []string{"one", "split", "spacing swap", "wrong payload", "wrong marker", "wide single", "same block", "three fragments", "break", "zero", "two", "four", "nbsp", "missing", "extra", "duplicate", "order", "shifted", "marker height", "payload height", "detached", "marker elsewhere", "other profile", "wrong words"} {
		t.Run(name, func(t *testing.T) {
			a, b := cisAzureMark(23, 0, false, name != "one"), cisAzureMark(24, 9, true, true)
			switch name {
			case "spacing swap":
				a.layout.raw, b.layout.raw = b.layout.raw, a.layout.raw
			case "wrong payload":
				b.layout.raw = "  •   Samples"
			case "wrong marker":
				b.words[0].Text = "-"
			case "wide single":
				b = cisAzureMark(24, 9, true, false)
			case "same block":
				b.fragments[1].block = 2
			case "three fragments":
				b.fragments = append(b.fragments, cisFragment{6, 0, 1, 1})
			case "break":
				b.layout.raw = "  •\nSample"
			case "zero":
				b.layout.raw = "  •Sample"
			case "two":
				b.layout.raw = "  •  Sample"
			case "four":
				b.layout.raw = "  •    Sample"
			case "nbsp":
				b.layout.raw = "  • Sample"
			case "shifted":
				b.layout.physical++
			case "marker height":
				b.words[0].ymax = 10
			case "payload height":
				b.words[1].ymax = 14
			case "detached":
				b = cisAzureLine(24, 9, 2, "•", 12)
			case "marker elsewhere":
				b = cisAzureLine(24, 9, 2, "Sample •", 10, 12)
			case "other profile":
				f = cisFixtureText()
			case "wrong words":
				b.fragments[0].words = 2
			}
			lines := []cisLine{a, b}
			switch name {
			case "missing":
				lines = lines[:1]
			case "extra":
				lines = append(lines, cisAzureMark(25, 1, false, false))
			case "duplicate":
				lines = append(lines, b)
			case "order":
				slices.Reverse(lines)
			}
			ok := true
			for i := range lines {
				l := &lines[i]
				if !cisAzureOwn(l, m, f) || !l.list || l.kind != cisProse || l.joined && l.block != 4 {
					ok = false
					break
				}
			}
			ok = ok && cisAzureInventory([][]cisLine{lines}, all, wide, nil)
			if ok != (name == "one" || name == "split") {
				t.Fatal("wrong marker decision")
			}
		})
	}
}

func TestCISBenchmark_AzureHeights(t *testing.T) {
	m, f := cisAzureSample()
	bands := []cisBand{f.proseHeight, f.codeHeight, f.azureBands.large, f.azureBands.marker}
	bands = append(bands, f.azureBands.prose.active()...)
	bands = append(bands, m.heights.active()...)
	for _, b := range bands {
		for _, h := range []float64{b.min, b.max, math.Nextafter(b.min, math.Inf(-1)), math.Nextafter(b.max, math.Inf(1))} {
			l := cisAzureLine(40, 3, 1, "Two", h)
			if b == f.azureBands.marker {
				l = cisAzureMark(40, 3, false, false)
				l.words[0].ymax = h
			}
			if _, e := cisStyleKind(l, m, &f); (e == nil) != b.has(h) {
				t.Fatalf("height %g at %+v: %v", h, b, e)
			}
		}
	}
	for _, change := range []func(*cisText){func(f *cisText) { f.azureBands.large = f.azureBands.marker }, func(f *cisText) { f.azureBands.prose.slots[0] = f.codeHeight }, func(f *cisText) { f.azureBands.gapMin = math.Nextafter(-1, math.Inf(-1)) }, func(f *cisText) { f.azureBands.gapMax = math.Nextafter(m.paragraphGap, math.Inf(1)) }, func(f *cisText) { f.azureBands.gapMin = math.NaN() }, func(f *cisText) { f.azureBands.gapMin = 4 }} {
		g := cisFixtureGeometry()
		g.lineOverlap = 1
		bad := f
		change(&bad)
		if g.validate(&m, &bad, nil, nil) == nil {
			t.Error("invalid Azure geometry")
		}
	}
}

func TestCISBenchmark_AzureWraps(t *testing.T) {
	m, f := cisAzureSample()
	for _, name := range []string{"chain", "lower", "upper", "below", "above", "marker block", "skipped constituent", "blank", "page", "index", "prose missing", "fragment", "list payload", "new owner", "new list", "mixed word", "wrong token", "unknown"} {
		t.Run(name, func(t *testing.T) {
			a := cisAzureMark(23, 0, true, true)
			a.ymax = 0
			b := cisAzureLine(23, 1, 4, "large.", 11)
			b.index = 1
			b.fragments[0] = cisFragment{4, 1, 3, 1}
			b.ymin = 1
			b.ymax = 12
			c := cisAzureLine(23, 2, 4, "more", 11)
			c.index = 2
			c.fragments[0] = cisFragment{4, 2, 3, 1}
			c.ymin = 13
			c.ymax = 24
			switch name {
			case "lower":
				b.ymin = -1
			case "upper":
				b.ymin = 3
			case "below":
				b.ymin = math.Nextafter(-1, math.Inf(-1))
			case "above":
				b.ymin = math.Nextafter(3, math.Inf(1))
			case "marker block":
				b.block = 2
				b.fragments[0].block = 2
			case "skipped constituent":
				b.fragments[0].index = 2
			case "blank":
				b.layout.blanks = 1
			case "page":
				b.page++
			case "index":
				b.layout.physical++
			case "prose missing":
				a.words[1].ymax = 11
			case "fragment":
				b.joined = true
				b.fragments = append(b.fragments, cisFragment{4, 2, 3, 1})
			case "list payload":
				c = cisAzureMark(23, 2, false, false)
				c.words[1].ymax = 11
			case "new list":
				c = cisAzureMark(23, 2, false, false)
			case "mixed word":
				c = cisAzureLine(23, 2, 4, "mixed (item).", 10, 11)
			case "wrong token":
				b.layout.raw = "larg e."
			case "unknown":
				b.words[0].ymax = 11.75
			}
			lines := []cisLine{a, b, c}
			ok := true
			for i := range lines {
				if !cisAzureOwn(&lines[i], m, f) {
					ok = false
					break
				}
			}
			if name == "new owner" {
				lines[0].kind = cisLabel
			}
			ok = ok && f.azureBands.validPage(lines, m)
			want := slices.Contains([]string{"chain", "lower", "upper", "list payload", "new list", "mixed word"}, name)
			if ok != want {
				t.Fatal("wrong continuation")
			}
			if ok {
				body, e := f.text(lines, m)
				if e != nil || !strings.HasPrefix(body, "• Sample large.") || name == "chain" && body != "• Sample large. more" || strings.Contains(name, "list") && !strings.Contains(body, "\n• Sample") {
					t.Fatal("incorrect list separator")
				}
			}
		})
	}
}

func TestCISBenchmark_AzureContinuationOwner(t *testing.T) {
	m, f := cisAzureSample()
	a := cisAzureLine(23, 0, 1, "Tall blue", 10, 11)
	a.joined = true
	a.fragments = []cisFragment{{1, 0, 1, 1}, {4, 0, 2, 1}}
	a.ymax = 10
	b := cisAzureLine(23, 1, 4, "wrap", 11)
	b.index = 1
	b.fragments[0] = cisFragment{4, 1, 2, 1}
	b.ymin = 11
	if !cisAzureOwn(&a, m, f) || !cisAzureOwn(&b, m, f) {
		t.Fatal("fixture")
	}
	if f.azureBands.validPage([]cisLine{a, b}, m) {
		t.Error("borrowed anchor from another block")
	}
}

func TestCISBenchmark_AzureLocalLimits(t *testing.T) {
	m, f := cisAzureSample()
	g := cisFixtureGeometry()
	g.lineOverlap = 1
	f.mapping.headerHeight = cisBand{9, 10.5}
	if err := g.validate(&m, &f, nil, nil); err != nil {
		t.Fatal(err)
	}
	for _, limit := range []float64{math.NaN(), 0, math.Inf(1), f.mapping.adjacentMinimum, math.Nextafter(f.mapping.adjacentMinimum, math.Inf(1))} {
		bad := f
		bad.mapping.singleTolerance = limit
		if bad.mapping.validLocal(bad) {
			t.Error("invalid single tolerance")
		}
	}
	for _, shape := range []string{"ordinary", "split", "single"} {
		raw := []cisLayout{{raw: cisControlText}}
		limit := f.mapping.singleTolerance
		if shape == "ordinary" {
			raw[0].raw = cisSingleControl
			limit = f.baseline
		}
		if shape == "split" {
			raw = append(raw, cisLayout{raw: cisControlMarks})
			limit = f.mapping.splitTolerance
		}
		f.mapping.layoutColumns = cisFixtureText().mapping.layoutColumns
		for _, d := range []float64{limit, math.Nextafter(limit, math.Inf(1))} {
			line := func(x, end float64, text string) cisLine {
				box := pciBox{xmin: x, xmax: x + 4, ymax: end}
				return cisLine{pciBox: box, text: text, words: []cisWord{{pciBox: box, Text: text}}}
			}
			cells := []cisLine{line(45, 2*(2*limit-d), "v8"), line(125, 4*limit, "blue")}
			if shape != "single" {
				cells = append(cells, line(315, 4*limit, "X"), line(415, 4*limit, "X"))
			}
			for k := 0; k < 2; k++ {
				if (f.projectCandidate(cells, cisBand{0, 4 * limit}, raw) != nil) != (d == limit) {
					t.Errorf("wrong %s boundary", shape)
				}
				cells[0].ymax = 4 * limit
			}
		}
	}
}

func TestCISBenchmark_AzureUnselected(t *testing.T) {
	m, f := cisAzureSample()
	l := cisAzureLine(23, 0, 2, "  (Blue)", 10)
	l.layout.raw = "  ( Blue)"
	if cisAzureOwn(&l, m, f) {
		t.Error("mismatched proportional prefix tokens")
	}
	l = cisAzureLine(26, 1, 1, "  ab", 11)
	l.words[0].xmax = 38
	if !cisAzureOwn(&l, m, f) || f.azureBands.validPage([]cisLine{l}, m) {
		t.Error("isolated line acquired literal ownership")
	}
	l = cisAzureLine(29, 7, 1, "  (Blue)", 10)
	if cisAzureOwn(&l, m, f) {
		t.Error("selected literal fell back to prose")
	}
	l = cisAzureLine(29, 7, 1, "  word.", 11)
	if cisAzureOwn(&l, m, f) {
		t.Error("selected literal ignored invalid pitch")
	}
	l = cisAzureLine(29, 7, 1, "  word.", 11)
	l.words[0].xmin = 72.024
	l.words[0].xmax = 72.024 + 4*7.2 + 3
	if cisAzureOwn(&l, m, f) {
		t.Error("mixed trailing glyph admitted")
	}
	g := cisFixtureGeometry()
	g.lineOverlap = 1
	f.azureBands.gapMax = m.paragraphGap
	if g.validate(&m, &f, nil, nil) != nil {
		t.Error("exact parent bounds rejected")
	}
}
