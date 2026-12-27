package parse

import (
	"crypto/sha256"
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func cisAIMLEdges(b cisBand) []float64 {
	return []float64{math.Nextafter(b.min, math.Inf(-1)), b.min, (b.min + b.max) / 2, b.max, math.Nextafter(b.max, math.Inf(1))}
}

func TestCISBenchmark_AzureAIMLGeometry(t *testing.T) {
	p := cisAzureAIML100()
	g, m, f, s, r := p.geometry, p.main, p.text, p.summary, p.regions
	if err := g.validate(&m, &f, &s, &r); err != nil {
		t.Fatal(err)
	}
	if g.width != 612 || g.height != 792 || g.baselineTolerance != 0.33600000000001273 || g.lineOverlap != 0.036000000000001364 || m.wrapGap != 3.3565200000000033 || m.paragraphGap != 4.548000000000002 {
		t.Error("incorrect page or gap limits")
	}
	if r.pages != 552 || r.history != 0 || r.contents != 3 || r.overview != 8 || r.intro != [4]int{12, 13, 16, 17} || r.main != 18 || r.summary != 510 || r.appendices != [8]int{521, 523, 528, 534, 537, 539, 543, 548} {
		t.Error("wrong region boundaries")
	}
	expected := map[string][]cisBand{
		"appendix.columns":           {{77.184, 113.916}, {161.42, 469.4}, {485.98, 496.312}, {518.62, 528.952}},
		"appendix.gaps":              {{0.41600000000005366, 0.45000000000001705}, {6.656000000000063, 7.740000000000009}},
		"geometry.headerY":           {{0, 54.059999999999995}},
		"geometry.contentX":          {{72.024, 540.184}},
		"geometry.contentY":          {{54.06, 747.816}},
		"geometry.footerX":           {{501.58, 540.184}},
		"geometry.footerY":           {{759.015, 769.05}},
		"geometry.regionLeft":        {{72.024, 72.024}},
		"geometry.regionTop":         {{54.9962, 57.0362}},
		"geometry.regionHeight":      {{31.175399999999996, 31.175400000000003}},
		"regions.secondTop":          {{91.7162, 91.7162}},
		"regions.introHeight":        {{17.795400000000008, 17.795400000000008}},
		"regions.introTop":           {{54.5562, 54.5562}, {54.5562, 54.5562}, {54.5562, 54.5562}, {54.5562, 54.5562}},
		"main.firstTop":              {{103.2962, 103.2962}},
		"main.top":                   {{54.3738, 54.6762}},
		"main.left":                  {{72.024, 72.024}},
		"main.labelLeft":             {{72.024, 72.024}},
		"main.labelHeight":           {{13.379999999999939, 13.38000000000011}},
		"main.heights":               {{14.450400000000002, 14.450400000000002}, {15.654600000000002, 15.654600000000002}, {17.763479999999994, 17.76348000000001}, {17.7954, 17.795400000000008}},
		"text.proseHeight":           {{13.379999999999939, 13.38000000000011}},
		"text.codeHeight":            {{9.188999999999965, 9.189000000000078}},
		"text.azureBands.prose":      {{10.034999999999968, 10.035000000000082}, {13.355999999999995, 13.356000000000009}},
		"text.azureBands.large":      {{12.251999999999953, 12.252000000000066}},
		"text.azureBands.marker":     {{14.65199999999993, 14.652000000000044}},
		"summary.id":                 {{76.224, 112.956}},
		"summary.title":              {{160.46, 470.576}},
		"summary.yes":                {{480.58, 501.988}},
		"summary.no":                 {{515.86, 533.92}},
		"summary.firstHeader":        {{102.68, 146.78}},
		"summary.header":             {{56.1, 100.1}},
		"summary.gaps":               {{0.2999999999999545, 0.4500000000000455}, {15.41599999999994, 16.620000000000005}},
		"text.mapping.columns":       {{84.864, 134.232}, {153.02, 421.867}, {435.31, 458.302}, {472.78, 495.652}, {510.22, 532.972}},
		"text.mapping.headerHeight":  {{13.379999999999995, 13.38000000000011}},
		"text.mapping.gaps":          {{0.25499999999996703, 0.5600000000000023}, {8.489999999999895, 8.639999999999986}},
		"text.mapping.layoutColumns": {{5, 7}, {16, 88}},
		"text.mapping.offsets":       {{2, 2}, {2, 2}, {3, 3}},
	}
	for _, w := range []float64{116.136, 70.10399999999998, 58.09200000000001, 42.768, 34.620000000000005, 76.12799999999999, 80.148, 68.74799999999999, 132.036, 76.69200000000001} {
		expected["main.labelWidths"] = append(expected["main.labelWidths"], cisBand{w, w})
	}
	for _, rel := range g.relations(&m, &f, &s, &r) {
		want := expected[rel.field]
		if len(want) != len(rel.bands) {
			t.Errorf("unexpected bands for %s", rel.field)
			continue
		}
		for i, b := range want {
			for j, v := range cisAIMLEdges(b) {
				inside := j > 0 && j < 4
				dimension := cisHeight
				box := pciBox{0, 0, v, v}
				switch rel.parent {
				case "geometry.contentX", "pageX", "layout":
					dimension = cisHorizontal
					box.xmin = v
				case "geometry.contentY", "pageY":
					dimension = cisVertical
					box.ymin = v
				case "width":
					dimension = cisWidth
				}
				l := cisLine{words: []cisWord{{box, "Dial"}}}
				if (rel.bands[i].position(l, dimension) == cisInside) != inside {
					t.Errorf("%s edge %g", rel.field, v)
				}
				if rel.set == "styles" && rel.field != "geometry.regionHeight" {
					l = cisAzureLine(90, 0, 0, "Dial", v)
					if rel.field == "text.azureBands.marker" {
						l = cisAzureLine(90, 0, 0, "• Dial", v, 13.38)
					}
					if _, err := cisStyleKind(l, m, &f); (err == nil) != inside {
						t.Errorf("%s height %g: %v", rel.field, v, err)
					}
				}
			}
		}
		delete(expected, rel.field)
	}
	if len(expected) != 0 {
		t.Error("missing measured bands")
	}
	c := f.mapping
	if s.centerTolerance != 0.5190000000000055 || s.headerTolerance != 0 || s.containmentTolerance != 1.4879999999999995 || c.headerTolerance != 0.07500000000004547 || c.centerTolerance != 0.15000000000000568 || c.containmentTolerance != 0 || c.headerGap != 0.4500000000000455 || c.mark != '●' || c.adjacentMinimum != 5.1580000000000155 || f.baseline != 2.6999999999999886 || c.singleTolerance != 4.177500000000009 || c.splitTolerance != 4.252499999999941 {
		t.Error("incorrect table limits")
	}
	for _, field := range []*float64{&f.baseline, &f.mapping.splitTolerance, &f.mapping.singleTolerance} {
		old := *field
		for _, limit := range cisAIMLEdges(cisBand{c.adjacentMinimum, c.adjacentMinimum}) {
			*field = limit
			if f.mapping.validLocal(f) != (limit < c.adjacentMinimum) {
				t.Error("ambiguous adjacency")
			}
		}
		*field = old
	}
	for _, b := range c.layoutColumns.active() {
		for _, x := range []int{int(b.min) - 1, int(b.min), int((b.min + b.max) / 2), int(b.max), int(b.max) + 1} {
			c.layoutColumns.count = 5
			if _, ok := c.slots(strings.Repeat(" ", x) + "Z"); ok != b.has(float64(x)) {
				t.Errorf("layout column %d", x)
			}
		}
	}
}

func TestCISBenchmark_AzureAIMLMarkers(t *testing.T) {
	p := cisAzureAIML100()
	for _, mutation := range []string{"valid", "indent", "spaces", "one", "marker block", "payload block", "marker index", "payload index", "marker words", "payload words", "token", "extra fragment", "other page", "other index", "other edition", "missing fragment", "swapped"} {
		t.Run(mutation, func(t *testing.T) {
			for i := 10; i <= 14; i++ {
				l := cisAzureLine(339, i, 7, "    •    Blue dial", 14.652, 13.38, 12.252)
				l.joined = true
				l.fragments = []cisFragment{{7, i - 10, 5, 1}, {8, i - 10, 5, 2}}
				f := p.text
				switch mutation {
				case "indent":
					l.layout.raw = l.layout.raw[1:]
				case "spaces":
					l.layout.raw = "    •   Blue dial"
				case "one":
					l.layout.raw = "    • Blue dial"
					l.fragments = []cisFragment{{7, i - 10, 5, 3}}
					l.joined = false
				case "marker block":
					l.fragments[0].block--
				case "payload block":
					l.fragments[1].block++
				case "marker index":
					l.fragments[0].index++
				case "payload index":
					l.fragments[1].index++
				case "marker words":
					l.fragments[0].words++
				case "payload words":
					l.fragments[1].words--
				case "token":
					l.layout.raw = "    •    Blued ial"
				case "extra fragment":
					l.fragments = append(l.fragments, cisFragment{9, 0, 1, 1})
				case "other page":
					l.page++
				case "other index":
					l.layout.physical = 15
				case "other edition":
					f = cisAzureFoundations700().text
				case "missing fragment":
					l.fragments = l.fragments[:1]
				case "swapped":
					l.fragments[1], l.fragments[0] = l.fragments[0], l.fragments[1]
				}
				if cisAzureOwn(&l, p.main, f) != (mutation == "valid") {
					t.Fatalf("marker position %d", i)
				}
				if mutation == "valid" && (!l.list || !l.style.wide || l.block != 8 || l.index != i-10) {
					t.Error("lost payload ownership")
				}
			}
		})
	}
	for _, i := range []int{9, 15} {
		l := cisAzureLine(339, i, 7, "  • Dial", 14.652, 13.38)
		if !cisAzureOwn(&l, p.main, p.text) {
			t.Fatal("ordinary marker rejected")
		}
		l.fragments = []cisFragment{{7, 0, 1, 1}, {8, 0, 1, 1}}
		l.joined = true
		if cisAzureOwn(&l, p.main, p.text) {
			t.Fatal("split ordinary marker accepted")
		}
	}
}

func TestCISBenchmark_AzureAIMLWraps(t *testing.T) {
	p := cisAzureAIML100()
	a := cisAzureLine(29, 6, 2, "Dial", 13.38)
	b := cisAzureLine(29, 7, 2, "blue", 12.252)
	b.index = 1
	b.fragments[0].index = 1
	if !cisAzureOwn(&a, p.main, p.text) || !cisAzureOwn(&b, p.main, p.text) || b.kind != cisProse || p.text.azureBands.validPage([]cisLine{b}, p.main) {
		t.Fatal("unanchored large literal")
	}
	gap := cisBand{-0.036000000000001364, 4.548000000000002}
	for _, d := range cisAIMLEdges(gap) {
		b.ymin = d
		if p.text.azureBands.validPage([]cisLine{a, b}, p.main) != gap.has(d) {
			t.Errorf("signed wrap gap %g", d)
		}
	}
}

func TestCISBenchmark_AzureAIMLMarkerOrder(t *testing.T) {
	p := cisAzureAIML100()
	ordinary := cisAzureLine(24, 0, 1, "• Clock", 14.652, 13.38)
	wide := cisAzureLine(339, 10, 7, "    •    Dial", 14.652, 13.38)
	wide.fragments = []cisFragment{{7, 0, 1, 1}, {8, 0, 1, 1}}
	wide.joined = true
	if !cisAzureOwn(&ordinary, p.main, p.text) || !cisAzureOwn(&wide, p.main, p.text) {
		t.Fatal("marker fixture")
	}
	all := fmt.Sprintf("%x", sha256.Sum256([]byte{0, 0, 0, 24, 0, 0, 0, 0, 0, 0, 1, 83, 0, 0, 0, 10}))
	subset := fmt.Sprintf("%x", sha256.Sum256([]byte{0, 0, 1, 83, 0, 0, 0, 10}))
	for _, mutation := range []string{"valid", "order", "wide swap", "missing", "repeated", "displaced"} {
		lines := []cisLine{ordinary, wide}
		switch mutation {
		case "order":
			lines[0], lines[1] = lines[1], lines[0]
		case "wide swap":
			lines[0].style.wide, lines[1].style.wide = true, false
		case "missing":
			lines = lines[:1]
		case "repeated":
			lines = append(lines, wide)
		case "displaced":
			lines[0].page++
		}
		if cisAzureInventory([][]cisLine{lines}, all, subset, nil) != (mutation == "valid") {
			t.Errorf("inventory: %s", mutation)
		}
	}
}

func TestCISBenchmark_AzureAIMLGrid(t *testing.T) {
	p := cisAzureAIML100()
	for _, mutation := range []string{"valid", "indent", "offset", "origin swap", "mixed block", "shift"} {
		a := cisAzureLine(22, 0, 2, "  É   x", 9.189, 9.189)
		a.fragments = []cisFragment{{2, 0, 2, 2}}
		a.words[0].xmin, a.words[0].xmax = 83.424, 88.824
		a.words[1].xmin, a.words[1].xmax = 94.224, 99.624
		b := cisAzureLine(22, 1, 2, "  z", 9.189)
		b.fragments = []cisFragment{{2, 1, 2, 1}}
		b.words[0].xmin, b.words[0].xmax = 83.424, 88.824
		origin := uint32(1)
		switch mutation {
		case "indent":
			a.layout.raw = " " + a.layout.raw
		case "offset":
			a.layout.raw = "  É  x"
		case "shift":
			a.words[0].xmin++
			a.words[0].xmax++
		case "mixed block", "origin swap":
			b.words[0].xmin, b.words[0].xmax = 118.94, 124.34
			if mutation == "mixed block" {
				origin = 2
			} else {
				a.words[0].xmin, a.words[0].xmax = 118.94, 124.34
				a.words[1].xmin, a.words[1].xmax = 129.74, 135.14
			}
		}
		want := cisTestGridHash([8]uint32{22, 0, 2, 0, 0, 1, 0, 2}, [8]uint32{22, 0, 2, 0, 1, 1, 2, 6}, [8]uint32{22, 1, 2, 1, 0, origin, 0, 2})
		ok := cisAzureOwn(&a, p.main, p.text) && cisAzureOwn(&b, p.main, p.text) && cisGridInventory([]cisBodyHeading{{lines: []cisLine{a, b}}}, want)
		if ok != (mutation == "valid") {
			t.Errorf("grid inventory: %s", mutation)
		}
	}
}

func TestCISBenchmark_AzureAIMLScalarLimits(t *testing.T) {
	p := cisAzureAIML100()
	g, m := p.geometry, p.main
	num := func(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }
	for _, size := range []string{"width", "height"} {
		for _, d := range []float64{-1, 0, 1} {
			pg := pdftext.Page{Width: "612", Height: "792", Blocks: []pdftext.Block{cisFixtureBlock(80, 80, 10, "Clock")}}
			if size == "width" {
				pg.Width = num(math.Nextafter(612, 612+d))
			} else {
				pg.Height = num(math.Nextafter(792, 792+d))
			}
			if _, err := cisBoxLines(pg, 8, g); (err == nil) != (d == 0) {
				t.Errorf("page %s at %g: %v", size, d, err)
			}
		}
	}
	for _, delta := range cisAIMLEdges(cisBand{0, 0.33600000000001273})[1:] {
		pg := pdftext.Page{Width: "612", Height: "792", Blocks: []pdftext.Block{cisFixtureBlock(80, 80, 10, "Blue clock")}}
		words := pg.Blocks[0].Lines[0].Words
		for i := range words {
			words[i].YMin = "0"
			words[i].YMax = num(0.125 + float64(i)*delta)
		}
		if _, err := cisBoxLines(pg, 8, g); (err == nil) != (delta <= 0.33600000000001273) {
			t.Errorf("bottom spread %g: %v", delta, err)
		}
	}
	const boundary = 1 - 0.036000000000001364
	for _, top := range []float64{1, (1 + boundary) / 2, boundary, math.Nextafter(boundary, 0)} {
		delta := 1 - top
		lines := []cisLine{{pciBox: pciBox{1, 0, 2, 1}}, {pciBox: pciBox{1, top, 2, 2}}}
		if cisIntersections(lines, g.lineOverlap) != (delta > 0.036000000000001364) {
			t.Errorf("line overlap %g", delta)
		}
	}
	for _, gap := range cisAIMLEdges(cisBand{0, 3.3565200000000033}) {
		a := cisAzureLine(20, 0, 0, "1 Clock", 17.7954, 17.7954)
		a.kind = cisHeading
		b := cisAzureLine(20, 1, 0, "dial", 17.7954)
		b.kind = cisHeading
		b.index = 1
		b.ymin = gap
		for j := range a.words {
			a.words[j].xmin = 72.024
			a.words[j].ymin = 54.5
		}
		b.words[0].xmin = 72.024
		if _, _, err := m.heading([]cisLine{a, b}, m.top); (err == nil) != (gap >= 0 && gap <= 3.3565200000000033) {
			t.Errorf("heading gap %g: %v", gap, err)
		}
	}
	for _, gap := range cisAIMLEdges(cisBand{0, 4.548000000000002})[1:] {
		if got, err := m.separator(cisLine{}, cisLine{pciBox: pciBox{ymin: gap}}); err != nil || (got == " ") != (gap <= 4.548000000000002) {
			t.Errorf("paragraph gap %g", gap)
		}
	}
	for _, gap := range cisAIMLEdges(cisBand{0, 0.4500000000000455})[1:] {
		const y = 1.0 / 1024
		header := []cisTableLine{
			{headerStyle: true, values: [5]string{"Controls"}, boxes: [5]pciBox{{ymax: y}}},
			{headerStyle: true, values: [5]string{"", "Control", "IG 1", "IG 2", "IG 3"}},
			{headerStyle: true, top: y + gap, values: [5]string{"Version"}, boxes: [5]pciBox{{ymin: y + gap, ymax: 2*y + gap}}},
		}
		for j := 1; j < 5; j++ {
			header[1].boxes[j] = pciBox{ymin: gap / 2, ymax: gap/2 + 2*y}
		}
		if (p.text.mapping.header(header) == 3) != (gap <= 0.4500000000000455) {
			t.Errorf("header gap %g", gap)
		}
	}
	if p.summary.adjacentMinimum != 6.840000000000032 {
		t.Fatal("incorrect summary adjacency")
	}
	for _, limit := range cisAIMLEdges(cisBand{p.text.baseline, p.text.baseline}) {
		summary := p.summary
		summary.adjacentMinimum = limit
		if (g.validate(&m, &p.text, &summary, &p.regions) == nil) != (limit > p.text.baseline) {
			t.Errorf("summary adjacency %g", limit)
		}
	}
}

func TestCISBenchmark_AzureAIMLLabelLines(t *testing.T) {
	cisTestLabelLines(t, cisAzureAIML100(), cisLabelLines{10.375999999999976, 9.899999999999977, "6a944427ac86d8dbfd145d24824b4f69eaa83e03b2c70861bc0cf950622dbf24"})
}
