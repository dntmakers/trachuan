package parse

import (
	"math"
	"strconv"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func cisComputeEdges(b cisBand) []float64 {
	return []float64{math.Nextafter(b.min, math.Inf(-1)), b.min, (b.min + b.max) / 2, b.max, math.Nextafter(b.max, math.Inf(1))}
}

func TestCISBenchmark_AzureComputeGeometry(t *testing.T) {
	cisTestComputeGeometry(t, cisAzureCompute201())
}

func cisTestComputeGeometry(t *testing.T, p cisProfile) {
	t.Helper()
	original := p
	valid := func() bool { return p.geometry.validate(&p.main, &p.text, &p.summary, &p.regions) == nil }
	if !valid() {
		t.Fatal("invalid Azure geometry")
	}
	for _, r := range p.geometry.relations(&p.main, &p.text, &p.summary, &p.regions) {
		for _, b := range r.bands {
			for _, x := range cisComputeEdges(b) {
				l := cisLine{words: []cisWord{{pciBox{x, 0, x, x}, "Jade"}}}
				for _, axis := range []cisDimension{cisLeft, cisHeight} {
					if (b.position(l, axis) == cisInside) != (x >= b.min && x <= b.max) {
						t.Errorf("%s rejected wrong edge %g", r.field, x)
					}
				}
			}
		}
	}
	for _, mutate := range []func(*cisProfile){
		func(p *cisProfile) { p.text.mapping.singleTolerance = 3 },
		func(p *cisProfile) { p.text.mapping.splitTolerance = p.text.mapping.adjacentMinimum },
		func(p *cisProfile) { p.text.baseline = p.text.mapping.adjacentMinimum },
		func(p *cisProfile) { p.text.azureBands.gapMin = math.Nextafter(-p.geometry.lineOverlap, math.Inf(-1)) },
		func(p *cisProfile) { p.text.azureBands.gapMax = math.Nextafter(p.main.paragraphGap, math.Inf(1)) },
		func(p *cisProfile) { p.text.azureBands.prose.slots[0] = p.text.codeHeight },
		func(p *cisProfile) { p.text.azureBands.large = p.text.azureBands.marker },
		func(p *cisProfile) { p.text.azure = true },
		func(p *cisProfile) { p.text.azureBands.marker = cisBand{15.65459999999996, 15.65459999999996} },
		func(p *cisProfile) { p.main.heights.slots[0].min = 15.6545999999999 },
		func(p *cisProfile) { p.summary.compute = false; p.summary.database = false },
	} {
		p = original
		mutate(&p)
		if valid() {
			t.Fatal("accepted conflicting Azure limits")
		}
	}
}

func TestCISBenchmark_AzureComputeWordBands(t *testing.T) {
	cisTestComputeWordBands(t, cisAzureCompute201(), 13.356000000000023, 15.654600000000073, 17.795399999999972)
}

func cisTestComputeWordBands(t *testing.T, p cisProfile, smallMax, lowerMax, upperMin float64) {
	t.Helper()
	f := p.text
	for _, tc := range []struct {
		band         cisBand
		kind         cisBlockKind
		marker, wrap bool
	}{
		{cisBand{9.188999999999965, 9.189000000000078}, cisLiteral, false, false},
		{cisBand{10.034999999999968, 10.035000000000082}, cisProse, false, false},
		{cisBand{12.251999999999953, 12.252000000000066}, cisProse, false, true},
		{cisBand{13.355999999999995, smallMax}, cisProse, false, false},
		{cisBand{13.379999999999939, 13.38000000000011}, cisProse, false, false},
		{cisBand{14.65199999999993, 14.652000000000044}, cisProse, true, false},
		{cisBand{15.65459999999996, lowerMax}, cisHeading, false, false},
		{cisBand{17.763479999999994, 17.76348000000001}, cisHeading, false, false},
		{cisBand{upperMin, 17.795400000000008}, cisHeading, false, false},
	} {
		for _, v := range cisComputeEdges(tc.band) {
			line := cisAzureLine(22, 0, 0, "Moss", v)
			if tc.marker {
				line = cisAzureLine(22, 0, 0, "• Moss", v, 13.38)
			}
			style, err := f.azureStyle(line, p.main)
			if (err == nil) != tc.band.has(v) || err == nil && (style.kind != tc.kind || style.marker != tc.marker || style.wrap != tc.wrap) {
				t.Errorf("wrong word owner at %g", v)
			}
		}
	}
	for _, b := range []cisBand{{15.654600000000002, 15.654600000000002}, {17.763479999999994, 17.76348000000001}, {17.7954, 17.795400000000008}} {
		for _, v := range cisComputeEdges(b) {
			l := cisAzureLine(25, 0, 0, "2 Moss", v, v)
			if cisAzureOwn(&l, p.main, f) != b.has(v) {
				t.Errorf("opening used scan band at %g", v)
			}
		}
	}
}

func TestCISBenchmark_AzureComputeBoxLimits(t *testing.T) {
	cisTestComputeBoxLimits(t, cisAzureCompute201().geometry, 0.33600000000001273, 0.08799999999996544)
}

func cisTestComputeBoxLimits(t *testing.T, g cisGeometry, baseline, overlap float64) {
	t.Helper()
	for _, tc := range []struct {
		name  string
		limit float64
	}{
		{"baseline", baseline},
		{"overlap", overlap},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, d := range []float64{math.Nextafter(tc.limit, 0), tc.limit, math.Nextafter(tc.limit, math.Inf(1))} {
				page := pdftext.Page{Width: "612", Height: "792"}
				want := 1
				if tc.name == "baseline" {
					block := cisFixtureBlock(75, 0, 1, "Amber Pine")
					words := block.Lines[0].Words
					words[0].YMax = "0.125"
					words[1].YMax = strconv.FormatFloat(0.125+d, 'f', -1, 64)
					page.Blocks = []pdftext.Block{block}
				} else {
					want = 2
					page.Blocks = []pdftext.Block{cisFixtureBlock(75, 0, 1, "Amber"), cisFixtureBlock(75, 0, 1, "Pine")}
					page.Blocks[0].Lines[0].Words[0].YMax = "0.1875"
					top := 0.1875 - d
					if tc.limit == 0 && d > 0 {
						top = math.Nextafter(0.1875, 0)
					}
					page.Blocks[1].Lines[0].Words[0].YMin = strconv.FormatFloat(top, 'f', -1, 64)
				}
				lines, err := cisBoxLines(page, 20, g)
				if (err == nil) != (d <= tc.limit) || err == nil && len(lines) != want {
					t.Errorf("deviation %g: %v", d, err)
				}
			}
		})
	}
}

func TestCISBenchmark_AzureComputeJoinedBullet(t *testing.T) {
	cisTestComputeJoinedBullet(t, cisAzureCompute201())
}

func cisTestComputeJoinedBullet(t *testing.T, p cisProfile) {
	t.Helper()
	for _, raw := range []string{"•Pine", "   •Pine  Tree"} {
		l := cisAzureLine(41, 0, 1, raw, 13.38, 13.38)
		if raw == "•Pine" {
			l.fragments[0].words = 1
		}
		if cisAzureOwn(&l, p.main, p.text) {
			t.Errorf("accepted joined leading bullet %q", raw)
		}
		other := cisAzureFoundations700()
		if !cisAzureOwn(&l, other.main, other.text) || l.kind != cisProse {
			t.Error("changed Foundations prose ownership")
		}
	}
}

func TestCISBenchmark_AzureComputeMarkers(t *testing.T) {
	cisTestComputeMarkers(t, cisAzureCompute201())
}

func cisTestComputeMarkers(t *testing.T, p cisProfile) {
	t.Helper()
	for _, tc := range []struct {
		raw       string
		split, ok bool
	}{
		{"• Moss", false, true}, {"•   Moss", true, true}, {"• Moss", true, false}, {"•   Moss", false, false},
		{"•  Moss", false, false}, {"•    Moss", true, false}, {"• Moss", true, false}, {"- Moss", false, false},
	} {
		l := cisAzureLine(41, 0, 1, tc.raw, 14.652, 13.38)
		if tc.split {
			l.joined = true
			l.fragments = []cisFragment{{1, 0, 1, 1}, {2, 1, 3, 1}}
		}
		if cisAzureOwn(&l, p.main, p.text) != tc.ok {
			t.Errorf("marker %q split=%t", tc.raw, tc.split)
		}
		if tc.ok && (!l.list || !l.style.marker || l.style.wide != tc.split || tc.split && (l.block != 2 || l.index != 1)) {
			t.Error("wrong list anchor")
		}
	}
	for _, mutate := range []func(*cisLine){
		func(l *cisLine) { l.fragments[0].block = 2 }, func(l *cisLine) { l.fragments[0].words++ },
		func(l *cisLine) { l.fragments = append(l.fragments, cisFragment{3, 0, 1, 1}) },
		func(l *cisLine) { l.words[1].Text = "Mist" }, func(l *cisLine) { l.words[1].ymax = 9.189 },
		func(l *cisLine) { l.words[1].ymax = 17.7954 }, func(l *cisLine) { l.layout.raw = "•   Mo ss" },
	} {
		l := cisAzureLine(42, 4, 1, "•   Moss", 14.652, 13.38)
		l.joined = true
		l.fragments = []cisFragment{{1, 0, 1, 1}, {2, 0, 1, 1}}
		mutate(&l)
		if cisAzureOwn(&l, p.main, p.text) {
			t.Error("accepted changed split marker")
		}
	}
}

func TestCISBenchmark_AzureComputeLargerWrap(t *testing.T) {
	cisTestComputeLargerWrap(t, cisAzureCompute201(), cisBand{-0.08799999999996544, 4.548000000000002})
}

func cisTestComputeLargerWrap(t *testing.T, p cisProfile, gap cisBand) {
	t.Helper()
	for _, d := range cisComputeEdges(gap) {
		a := cisAzureLine(29, 6, 2, "Silver", 13.38)
		a.fragments[0].count = 2
		b := cisAzureLine(29, 7, 2, "Æ", 12.252)
		b.fragments[0] = cisFragment{2, 1, 2, 1}
		b.index = 1
		b.ymin = d
		if !cisAzureOwn(&a, p.main, p.text) || !cisAzureOwn(&b, p.main, p.text) || !b.style.wrap || b.style.isolated {
			t.Fatal("incorrect larger-family owner")
		}
		if p.text.azureBands.validPage([]cisLine{a, b}, p.main) != gap.has(d) || p.text.azureBands.validPage([]cisLine{b}, p.main) {
			t.Errorf("wrong wrap for gap %g", d)
		}
	}
}

func TestCISBenchmark_AzureComputeTableThresholds(t *testing.T) {
	cisTestAzureThresholds(t, cisAzureCompute201(), 0.5190000000000055, 1.4880000000000564, 0.060000000000172804, 4.237500000000068)
}

func cisTestAzureThresholds(t *testing.T, p cisProfile, center, overflow, header, split float64) {
	t.Helper()
	for _, tc := range []struct {
		name  string
		limit float64
	}{
		{"summary header", 0}, {"summary center", center}, {"summary containment", overflow},
		{"mapping header", header}, {"mapping center", 0.14999999999997726}, {"mapping containment", 0},
		{"ordinary", 2.6999999999999886}, {"split", split},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, side := range []float64{-1, 1} {
				for _, d := range []float64{math.Nextafter(tc.limit, 0), tc.limit, math.Nextafter(tc.limit, math.Inf(1))} {
					var span, cell pciBox
					if tc.name == "summary containment" && d > 1.5 && side > 0 {
						span, cell = pciBox{ymin: -1, ymax: 0}, pciBox{ymin: -1.75, ymax: d}
					} else if tc.name == "summary containment" || tc.name == "mapping containment" {
						span, cell = cisOCIContainmentBoxes(t, side, d)
					} else {
						span, cell = cisOCICenteredBoxes(t, side*d)
					}
					var ok bool
					switch tc.name {
					case "summary header":
						span.xmin, span.xmax = 481, 500
						cell.xmin, cell.xmax = 516, 530
						h := cisLine{words: []cisWord{{pciBox{100, 0, 350, 0}, "CIS Benchmark Recommendation"}, {pciBox{481, 0, 530, 0}, "Set Correctly"}, {span, "Yes"}, {cell, "No"}}}
						ok = p.summary.validHeader([]cisLine{h})
					case "mapping header":
						h := cisTableLine{headerStyle: true, values: [5]string{"Controls Version", "Control", "IG 1", "IG 2", "IG 3"}}
						for i := range h.boxes {
							h.boxes[i] = span
						}
						h.boxes[2] = cell
						ok = p.text.mapping.header([]cisTableLine{h}) == 1
					case "summary center", "summary containment":
						span.xmin, span.xmax = 161, 220
						cell.xmin, cell.xmax = 77, 84
						_, err := p.summary.rows([]cisLine{{page: p.regions.summary, layout: &cisLayout{raw: "1 Tree"}, words: []cisWord{{cell, "1"}, {span, "Tree"}}}}, -2, nil)
						ok = err == nil
					case "mapping center", "mapping containment":
						var cols [5][]cisLine
						raw := &cisLayout{}
						cols[0] = []cisLine{{pciBox: cell, layout: raw, text: "v8"}}
						cols[1] = []cisLine{{pciBox: span, layout: raw, text: "Tree"}}
						_, err := p.text.mapping.localRows(cols, math.SmallestNonzeroFloat64, nil)
						ok = err == nil
					case "ordinary", "split":
						limit := p.text.baseline
						if tc.name == "split" {
							limit = p.text.splitLimit()
						}
						ok = cisCentered(cell, cisBand{span.ymin, span.ymax}, limit)
					}
					if ok != (d <= tc.limit) {
						t.Errorf("wrong deviation %g", side*d)
					}
				}
			}
		})
	}
}

func TestCISBenchmark_AzureComputeHeaderAndWrapGaps(t *testing.T) {
	cisTestAzureHeaderAndWrapGaps(t, cisAzureCompute201(), 0.4500000000000455, 3.2565199999999948, 4.548000000000002)
}

func cisTestAzureHeaderAndWrapGaps(t *testing.T, p cisProfile, headerGap, titleGap, paragraphGap float64) {
	t.Helper()
	for _, tc := range []struct {
		name  string
		limit float64
	}{{"header", headerGap}, {"title", titleGap}, {"paragraph", paragraphGap}} {
		for _, gap := range []float64{math.Nextafter(tc.limit, 0), tc.limit, math.Nextafter(tc.limit, math.Inf(1))} {
			var ok bool
			switch tc.name {
			case "header":
				header := []cisTableLine{
					{headerStyle: true, values: [5]string{"Controls"}, boxes: [5]pciBox{{ymin: -1, ymax: 0}}},
					{headerStyle: true, values: [5]string{"", "Control", "IG 1", "IG 2", "IG 3"}},
					{headerStyle: true, top: gap, values: [5]string{"Version"}, boxes: [5]pciBox{{ymin: gap, ymax: gap + 1}}},
				}
				for i := 1; i < 5; i++ {
					header[1].boxes[i] = pciBox{ymin: gap/2 - .25, ymax: gap/2 + .25}
				}
				ok = p.text.mapping.header(header) == 3
			case "title":
				a := cisComputeSample(24, 0, 0, pciBox{72.024, -15, 140, 0}, "2 Blue")
				a.kind = cisHeading
				b := cisComputeSample(24, 1, 0, pciBox{72.024, gap, 160, gap + 15}, "Rose")
				b.kind = cisHeading
				b.index = 1
				h, n, err := p.main.heading([]cisLine{a, b}, cisBand{-15, -15})
				ok = err == nil && n == 2 && h.Title == "Blue Rose"
			case "paragraph":
				got, err := p.main.separator(cisLine{}, cisLine{pciBox: pciBox{ymin: gap}})
				ok = err == nil && got == " "
			}
			if ok != (gap <= tc.limit) {
				t.Errorf("%s gap %g", tc.name, gap)
			}
		}
	}
}

func TestCISBenchmark_AzureComputeLabelLines(t *testing.T) {
	cisTestLabelLines(t, cisAzureCompute201(), cisLabelLines{10.379999999999995, 9.900000000000006, "e051d644a72fe5982c6f80c94e70d7bfcb653ca748ffa768884dafb8498bd587"})
}
