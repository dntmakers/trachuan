package parse

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func TestCISBenchmark_AWSComputeBounds(t *testing.T) {
	t.Run("bands", cisAWSComputeBandEdges)
	t.Run("limits", cisAWSComputeLimits)
	t.Run("grid", cisAWSComputeGrid)
	t.Run("content and footer", cisAWSComputePageEdges)
	t.Run("line styles", cisAWSComputeStyles)
	p := cisAWSCompute201()
	t.Run("tables", func(t *testing.T) {
		cisAzureTableEdges(t, p)
		cisAzureIGOffsets(t, p)
		cisAzureMeasuredGaps(t, p)
		cisAzureMeasuredAlignment(t, p)
		cisAzurePhysicalColumns(t, p)
	})
	t.Run("gaps", func(t *testing.T) {
		cisTestAzureHeaderAndWrapGaps(t, p, 0.4499999999999318, 3.3565200000000033, 4.530000000000086)
	})
	t.Run("boxes", cisAWSComputeBoxEdges)
}

func cisAWSComputeBandEdges(t *testing.T) {
	want := map[string][]cisBand{
		"geometry.headerY":      {{0, 53.96399999999999}},
		"geometry.contentX":     {{72.024, 540.184}},
		"geometry.contentY":     {{53.964, 747.696}},
		"geometry.footerX":      {{501.58, 540.184}},
		"geometry.footerY":      {{759.015, 769.05}},
		"geometry.regionTop":    {{54.9962, 57.0362}},
		"geometry.regionLeft":   {{72.024, 72.024}},
		"geometry.regionHeight": {{31.175399999999996, 31.175400000000003}},
		"main.firstTop":         {{103.2962, 103.2962}},
		"main.top":              {{54.3738, 54.6762}},
		"main.left":             {{72.024, 72.024}},
		"main.heights":          {{15.654600000000002, 15.654600000000002}, {17.763479999999994, 17.76348000000001}, {17.7954, 17.795400000000008}},
		"main.labelLeft":        {{72.024, 72.024}},
		"main.labelHeight":      {{10.034999999999968, 14.652000000000044}},
		"main.labelWidths": {
			{116.136, 116.136}, {70.10399999999998, 70.10399999999998}, {58.09200000000001, 58.09200000000001}, {42.768, 42.768}, {34.620000000000005, 34.620000000000005},
			{76.12799999999999, 76.12799999999999}, {80.148, 80.148}, {68.74799999999999, 68.74799999999999}, {132.036, 132.036}, {76.69200000000001, 76.69200000000001},
		},
		"summary.id":                 {{76.224, 106.272}},
		"summary.title":              {{160.46, 470.552}},
		"summary.yes":                {{480.58, 501.988}},
		"summary.no":                 {{515.86, 533.92}},
		"summary.gaps":               {{0.41599999999994, 0.45000000000001705}, {15.416000000000054, 17.696000000000026}},
		"summary.firstHeader":        {{102.68, 146.78}},
		"summary.header":             {{56.1, 100.1}},
		"text.proseHeight":           {{10.034999999999968, 14.652000000000044}},
		"text.codeHeight":            {{9.188999999999965, 9.189000000000078}},
		"text.mapping.layoutColumns": {{5, 11}, {16, 87}},
		"text.mapping.offsets":       {{2, 2}, {2, 2}, {3, 3}},
		"text.mapping.gaps":          {{0.25100000000009004, 0.5549999999999784}, {8.489999999999895, 8.6400000000001}},
		"text.mapping.columns":       {{84.864, 134.232}, {153.02, 421.888}, {435.31, 458.302}, {472.78, 495.652}, {510.22, 532.972}},
		"text.mapping.headerHeight":  {{13.379999999999939, 13.38000000000011}},
		"regions.introTop":           {{54.5562, 54.5562}, {54.5562, 54.5562}, {54.5562, 54.5562}, {54.5562, 54.5562}},
		"regions.introHeight":        {{17.795400000000008, 17.795400000000008}},
		"regions.secondTop":          {{91.7162, 91.7162}},
		"regions.historyTop":         {{107.36, 107.36}},
		"regions.historyColumns":     {{96.504, 122.508}, {154.94, 199.064}, {334.51, 400.618}},
	}
	p := cisAWSCompute201()
	if err := p.geometry.validate(&p.main, &p.text, &p.summary, &p.regions); err != nil {
		t.Fatal(err)
	}
	for _, r := range p.geometry.relations(&p.main, &p.text, &p.summary, &p.regions) {
		if r.unset {
			continue
		}
		bands, ok := want[r.field]
		delete(want, r.field)
		if !ok || !slices.Equal(r.bands, bands) {
			t.Errorf("wrong %s", r.field)
		}
		for _, b := range r.bands {
			for i, x := range cisComputeEdges(b) {
				l := cisLine{words: []cisWord{{pciBox{x, 0, x, x}, "Fern"}}}
				for _, axis := range []cisDimension{cisLeft, cisHeight} {
					if (b.position(l, axis) == cisInside) != (i != 0 && i != 4) {
						t.Errorf("%s at %g", r.field, x)
					}
				}
			}
		}
	}
	for field := range want {
		t.Errorf("unchecked %s", field)
	}
}

func cisAWSComputeLimits(t *testing.T) {
	p := cisAWSCompute201()
	m := p.text.mapping
	for name, v := range map[string][2]float64{
		"page width":           {p.geometry.width, 612},
		"page height":          {p.geometry.height, 792},
		"baseline":             {p.geometry.baselineTolerance, 0.33600000000001273},
		"overlap":              {p.geometry.lineOverlap, 0.03599999999999426},
		"heading wrap":         {p.main.wrapGap, 3.3565200000000033},
		"paragraph":            {p.main.paragraphGap, 4.530000000000086},
		"checklist center":     {p.summary.centerTolerance, 0.5190000000000055},
		"checklist cell":       {p.summary.containmentTolerance, 1.4880000000000564},
		"checklist header":     {p.summary.headerTolerance, 0},
		"ordinary":             {p.text.baseline, 2.7000000000000455},
		"split":                {m.splitTolerance, 4.237500000000011},
		"adjacent":             {m.adjacentMinimum, 5.1580000000000155},
		"Controls center":      {m.centerTolerance, 0.14999999999997726},
		"Controls cell":        {m.containmentTolerance, 0},
		"Controls header":      {m.headerTolerance, 0.0749999999998181},
		"Controls header wrap": {m.headerGap, 0.4499999999999318},
		"single line":          {m.singleTolerance, 0},
		"Layout margin":        {float64(p.text.margin), 0},
	} {
		if v[0] != v[1] {
			t.Errorf("wrong %s limit", name)
		}
	}
	for name, change := range map[string]func(*cisProfile){
		"split reaches adjacent":    func(p *cisProfile) { p.text.mapping.splitTolerance = 5.1580000000000155 },
		"ordinary reaches adjacent": func(p *cisProfile) { p.text.baseline = 5.1580000000000155 },
		"single-line limit":         func(p *cisProfile) { p.text.mapping.singleTolerance = 4.2374999999999545 },
		"title reaches Yes":         func(p *cisProfile) { p.summary.title.max = p.summary.yes.min },
		"content reaches header":    func(p *cisProfile) { p.geometry.headerY.max = p.geometry.contentY.min },
	} {
		q := p
		change(&q)
		if q.geometry.validate(&q.main, &q.text, &q.summary, &q.regions) == nil {
			t.Errorf("accepted conflicting limits: %s", name)
		}
	}
}

func cisAWSComputeGrid(t *testing.T) {
	p := cisAWSCompute201()
	want := [3]cisGridOrigin{
		{83.184, cisResidual{-0.004000000000019099, 0}, cisResidual{-2.842170943040401e-14, 0.02600000000002467}},
		{83.424, cisResidual{-0.004000000000075943, 0.07600000000002183}, cisResidual{-0.004000000000047521, 0.07999999999998408}},
	}
	g := p.text.grid
	if !g.valid() || g.pitch != 5.4 || g.origins != want || !cisPinnedDigest(p.gridSHA) {
		t.Fatal("wrong edition grid")
	}
	for i, o := range want[:2] {
		for j, b := range []cisResidual{o.left, o.width} {
			for k, v := range []float64{math.Nextafter(b.min, math.Inf(-1)), b.min, b.max, math.Nextafter(b.max, math.Inf(1))} {
				left, width := v, 0.0
				if j == 1 {
					left, width = 0, v
				}
				if g.origins[i].accept(left, width) != (k == 1 || k == 2) {
					t.Errorf("origin %d residual %g", i, v)
				}
			}
		}
	}
	for _, tc := range []struct {
		x      float64
		origin int
	}{{83.184, 0}, {83.424, 1}, {118.94, -1}, {83.284, -1}, {83.424 + 5.4, 1}, {83.184 + 1, -1}} {
		box := pciBox{tc.x, 100, tc.x + 5.4, 109.189}
		l := cisLine{page: 20, blockSize: 1, fragments: []cisFragment{{0, 0, 1, 1}}, layout: &cisLayout{raw: "  É"}, text: "É", words: []cisWord{{box, "É"}}}
		got, ok := g.match(l, p.text.aws)
		if ok != (tc.origin >= 0) || ok && got.origin != tc.origin {
			t.Errorf("wrong origin at %g", tc.x)
		}
	}
}

func cisAWSComputePageEdges(t *testing.T) {
	g := cisAWSCompute201().geometry
	inside := pciBox{72.024, 53.964, 540.184, 747.696}
	footer := pciBox{501.58, 759.015, 540.184, 769.05}
	down, up := math.Inf(-1), math.Inf(1)
	for i, change := range []func(*pciBox){
		func(*pciBox) {},
		func(b *pciBox) { b.xmin = math.Nextafter(b.xmin, down) },
		func(b *pciBox) { b.ymin = math.Nextafter(b.ymin, down) },
		func(b *pciBox) { b.xmax = math.Nextafter(b.xmax, up) },
		func(b *pciBox) { b.ymax = math.Nextafter(b.ymax, up) },
	} {
		a, b := inside, footer
		change(&a)
		change(&b)
		if g.contentLine(cisLine{text: "Fern", words: []cisWord{{a, "Fern"}}}) != (i == 0) {
			t.Errorf("content edge %d", i)
		}
		if g.validFooter(cisLine{text: "Page 19", words: []cisWord{{b, "Page 19"}}}, 20) != (i == 0) {
			t.Errorf("footer edge %d", i)
		}
	}
}

func cisAWSComputeBoxEdges(t *testing.T) {
	g := cisAWSCompute201().geometry
	const baseline, overlap = 0.33600000000001273, 0.03599999999999426
	for _, d := range []float64{math.Nextafter(baseline, 0), baseline, math.Nextafter(baseline, 1)} {
		block := cisFixtureBlock(75, 0, 1, "Amber Fern")
		words := block.Lines[0].Words
		words[0].YMax = "0.125"
		words[1].YMax = strconv.FormatFloat(0.125+d, 'f', -1, 64)
		_, err := cisBoxLines(pdftext.Page{Width: "612", Height: "792", Blocks: []pdftext.Block{block}}, 20, g)
		if (err == nil) != (d <= baseline) {
			t.Errorf("baseline deviation %g: %v", d, err)
		}
	}
	const top = 0.0625
	bottom := top + overlap
	if bottom-top != overlap {
		t.Fatal("fixture lost the exact overlap")
	}
	for _, end := range []float64{math.Nextafter(bottom, 0), bottom, math.Nextafter(bottom, 1)} {
		lines := []cisLine{{pciBox: pciBox{75, 0, 95, end}}, {pciBox: pciBox{80, top, 99, 1}}}
		if cisIntersections(lines, g.lineOverlap) != (end > bottom) {
			t.Errorf("line overlap %g", end-top)
		}
	}
}

func cisAWSComputeStyles(t *testing.T) {
	p := cisAWSCompute201()
	for _, tc := range []struct {
		band cisBand
		kind cisBlockKind
	}{
		{cisBand{9.188999999999965, 9.189000000000078}, cisLiteral},
		{cisBand{10.034999999999968, 14.652000000000044}, cisProse},
		{cisBand{15.654600000000002, 15.654600000000002}, cisHeading},
		{cisBand{17.763479999999994, 17.76348000000001}, cisHeading},
		{cisBand{17.7954, 17.795400000000008}, cisHeading},
	} {
		for i, height := range cisComputeEdges(tc.band) {
			style, err := cisStyleKind(cisLine{words: []cisWord{{pciBox{90, 0, 120, height}, "Fern"}}}, p.main, &p.text)
			if (err == nil) != (i != 0 && i != 4) || err == nil && style.kind != tc.kind {
				t.Errorf("height %g: %v", height, err)
			}
		}
	}
	for i, height := range cisComputeEdges(cisBand{13.379999999999939, 13.38000000000011}) {
		style, err := cisStyleKind(cisLine{words: []cisWord{{pciBox{85, 0, 125, height}, "Controls"}}}, p.main, &p.text)
		if err != nil || style.header != (i != 0 && i != 4) {
			t.Errorf("Controls header height %g: %v", height, err)
		}
	}
	for _, top := range cisComputeEdges(cisBand{54.3738, 54.6762}) {
		l := cisLine{page: 20, words: []cisWord{{pciBox{72.024, top, 80, top + 17}, "2"}, {pciBox{84, top, 120, top + 17}, "Fern"}}}
		l.kind = cisHeading
		if _, _, err := p.main.heading([]cisLine{l}, p.main.top); (err == nil) != (top >= 54.3738 && top <= 54.6762) || err != nil && strings.Contains(err.Error(), "Fern") {
			t.Errorf("opening at %g: %v", top, err)
		}
	}
}
