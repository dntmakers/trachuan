package parse

import (
	"math"
	"slices"
	"strconv"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func TestCISBenchmark_AWSDatabaseBounds(t *testing.T) {
	p := cisAWSDatabase211()
	want := map[string][]cisBand{
		"geometry.headerY":           {{0, 54.059999999999995}},
		"geometry.contentX":          {{72.024, 540.220003}},
		"geometry.contentY":          {{54.06, 748.296}},
		"geometry.footerX":           {{501.58, 540.184}},
		"geometry.footerY":           {{759.015, 769.05}},
		"geometry.regionTop":         {{54.9962, 57.0362}},
		"geometry.regionLeft":        {{72.024, 72.024}},
		"geometry.regionHeight":      {{31.175399999999996, 31.175400000000003}},
		"main.firstTop":              {{103.2962, 103.2962}},
		"main.top":                   {{54.3738, 54.6762}},
		"main.left":                  {{72.024, 72.024}},
		"main.heights":               {{15.654600000000002, 15.654600000000002}, {17.763479999999994, 17.76348000000001}, {17.7954, 17.795400000000008}},
		"main.labelLeft":             {{72.024, 72.024}},
		"main.labelHeight":           {{10.034999999999968, 14.652000000000044}},
		"main.labelWidths":           {{116.136, 116.136}, {70.10399999999998, 70.10399999999998}, {58.09200000000001, 58.09200000000001}, {42.768, 42.768}, {34.620000000000005, 34.620000000000005}, {76.12799999999999, 76.12799999999999}, {80.148, 80.148}, {68.74799999999999, 68.74799999999999}, {132.036, 132.036}, {76.69200000000001, 76.69200000000001}},
		"summary.id":                 {{76.224, 106.272}},
		"summary.title":              {{160.46, 480.572}},
		"summary.yes":                {{485.98, 496.312}},
		"summary.no":                 {{518.74, 529.072}},
		"summary.yesHeader":          {{480.46, 501.868}},
		"summary.noHeader":           {{515.86, 533.92}},
		"summary.gaps":               {{0.41599999999994, 0.4500000000000455}, {15.416000000000054, 17.730000000000018}},
		"summary.firstHeader":        {{102.68, 146.78}},
		"summary.header":             {{56.1, 100.1}},
		"text.proseHeight":           {{10.034999999999968, 14.652000000000044}},
		"text.codeHeight":            {{9.188999999999965, 9.189000000000078}},
		"text.mapping.layoutColumns": {{5, 7}, {16, 87}},
		"text.mapping.offsets":       {{2, 2}, {2, 2}, {3, 3}},
		"text.mapping.gaps":          {{0.25099999999997635, 0.5550000000000068}, {8.48599999999999, 8.639999999999986}},
		"text.mapping.columns":       {{84.864, 134.232}, {153.02, 421.148}, {435.31, 458.302}, {472.78, 495.652}, {510.22, 532.972}},
		"text.mapping.headerHeight":  {{13.379999999999995, 13.38000000000011}},
		"regions.introTop":           {{54.5562, 54.5562}, {54.5562, 54.5562}, {54.5562, 54.5562}, {54.5562, 54.5562}},
		"regions.introHeight":        {{17.795400000000008, 17.795400000000008}},
		"regions.secondTop":          {{91.7162, 91.7162}},
		"regions.historyTop":         {{107.36, 107.36}},
		"regions.historyColumns":     {{96.504, 122.508}, {162.38, 206.504}, {348.07, 414.178}},
	}
	for _, r := range p.geometry.relations(&p.main, &p.text, &p.summary, &p.regions) {
		bands, ok := want[r.field]
		if !ok || !slices.Equal(bands, r.bands) {
			t.Errorf("%s differs from its measured bands", r.field)
		}
		delete(want, r.field)
		for _, b := range r.bands {
			for i, x := range cisComputeEdges(b) {
				l := cisLine{words: []cisWord{{pciBox{x, 0, x, x}, "Reed"}}}
				for _, axis := range []cisDimension{cisLeft, cisHeight} {
					if (b.position(l, axis) == cisInside) != (i != 0 && i != 4) {
						t.Errorf("%s at %g", r.field, x)
					}
				}
			}
		}
	}
	if len(want) != 0 {
		t.Errorf("%d measured bands are not in the profile", len(want))
	}
	s, m := p.summary, p.text.mapping
	for name, v := range map[string][2]float64{
		"line baseline":         {p.geometry.baselineTolerance, 0.33600000000001273},
		"line overlap":          {p.geometry.lineOverlap, 0.036000000000001364},
		"title wrap":            {p.main.wrapGap, 3.2565199999999948},
		"paragraph gap":         {p.main.paragraphGap, 4.163999999999987},
		"checklist header":      {s.headerTolerance, 0},
		"checklist center":      {s.centerTolerance, 0.5640000000000782},
		"checklist containment": {s.containmentTolerance, 1.6079999999999472},
		"ordinary":              {p.text.baseline, 2.7000000000000455},
		"header gap":            {m.headerGap, 0.45000000000001705},
		"Controls header":       {m.headerTolerance, 0.060000000000172804},
		"Controls center":       {m.centerTolerance, 0.15000000000009095},
		"Controls containment":  {m.containmentTolerance, 0},
		"split":                 {m.splitTolerance, 4.237500000000068},
		"adjacent":              {m.adjacentMinimum, 5.158000000000129},
		"history":               {p.regions.historyLimit, 2.9399999999999977},
	} {
		if v[0] != v[1] {
			t.Errorf("%s limit is %g", name, v[0])
		}
	}
}

func TestCISBenchmark_AWSDatabaseBoxLimits(t *testing.T) {
	g := cisAWSDatabase211().geometry
	box := func(low, high float64, text string) pdftext.Word {
		return pdftext.Word{XMin: "75", XMax: "95", YMin: strconv.FormatFloat(low, 'g', -1, 64), YMax: strconv.FormatFloat(high, 'g', -1, 64), Text: text}
	}
	parse := func(lines ...pdftext.Line) bool {
		got, err := cisBoxLines(pdftext.Page{Width: "612", Height: "792", Blocks: []pdftext.Block{{Lines: lines}}}, 20, g)
		return err == nil && len(got) == len(lines)
	}
	const baseline, overlap = 0.33600000000001273, 0.036000000000001364
	for _, d := range []float64{math.Nextafter(baseline, 0), baseline, math.Nextafter(baseline, 1)} {
		a, b := box(0, 0.125, "Amber"), box(0, 0.125+d, "Pine")
		b.XMin, b.XMax = "100", "120"
		if parse(pdftext.Line{Words: []pdftext.Word{a, b}}) != (d <= baseline) {
			t.Errorf("line baseline %g", d)
		}
	}
	for _, d := range []float64{math.Nextafter(overlap, 0), overlap, math.Nextafter(overlap, 1)} {
		const bottom = 5.0 / 64
		if bottom-(bottom-d) != d {
			t.Fatal("fixture lost the exact overlap")
		}
		if parse(pdftext.Line{Words: []pdftext.Word{box(0, bottom, "Amber")}}, pdftext.Line{Words: []pdftext.Word{box(bottom-d, 1, "Pine")}}) != (d <= overlap) {
			t.Errorf("line overlap %g", d)
		}
	}
}

func TestCISBenchmark_AWSDatabaseLimits(t *testing.T) {
	p := cisAWSDatabase211()
	cisTestAzureHeaderAndWrapGaps(t, p, 0.45000000000001705, 3.2565199999999948, 4.163999999999987)
	cisAzureTableEdges(t, p)
	cisAzureMeasuredGaps(t, p)
	cisAzureMeasuredAlignment(t, p)
	cisAzurePhysicalColumns(t, p)
	cisAzureIGOffsets(t, p)
	for name, mutate := range map[string]func(*cisProfile){
		"single-line limit":       func(p *cisProfile) { p.text.mapping.singleTolerance = 2.8 },
		"split at adjacent":       func(p *cisProfile) { p.text.mapping.splitTolerance = 5.158000000000129 },
		"ordinary at adjacent":    func(p *cisProfile) { p.text.baseline = 5.158000000000129 },
		"code into prose":         func(p *cisProfile) { p.text.codeHeight.max = 10.034999999999968 },
		"prose into headings":     func(p *cisProfile) { p.text.proseHeight.max = 15.654600000000002 },
		"title into the checkbox": func(p *cisProfile) { p.summary.title.max = 485.98 },
		"content into the footer": func(p *cisProfile) { p.geometry.contentY.max = 759.015 },
		"history at ordinary":     func(p *cisProfile) { p.regions.historyLimit = 2.7000000000000455 },
	} {
		q := p
		mutate(&q)
		if q.geometry.validate(&q.main, &q.text, &q.summary, &q.regions) == nil {
			t.Errorf("accepted %s", name)
		}
	}
}

func TestCISBenchmark_AWSDatabaseStyles(t *testing.T) {
	p := cisAWSDatabase211()
	for _, tc := range []struct {
		band   cisBand
		kind   cisBlockKind
		header bool
	}{
		{cisBand{9.188999999999965, 9.189000000000078}, cisLiteral, false},
		{cisBand{10.034999999999968, 14.652000000000044}, cisProse, false},
		{cisBand{13.379999999999995, 13.38000000000011}, cisProse, true},
		{cisBand{15.654600000000002, 15.654600000000002}, cisHeading, false},
		{cisBand{17.763479999999994, 17.76348000000001}, cisHeading, false},
		{cisBand{17.7954, 17.795400000000008}, cisHeading, false},
	} {
		for i, x := range cisComputeEdges(tc.band) {
			s, err := cisStyleKind(cisLine{words: []cisWord{{pciBox{85, 0, 125, x}, "Reed"}}}, p.main, &p.text)
			inside := i != 0 && i != 4
			if tc.header {
				if err != nil || s.kind != tc.kind || s.header != inside {
					t.Errorf("header style at %g: %v", x, err)
				}
			} else if (err == nil) != inside || inside && s.kind != tc.kind {
				t.Errorf("style at %g: %v", x, err)
			}
		}
	}
}

func TestCISBenchmark_AWSDatabaseGrid(t *testing.T) {
	const pitch = 5.4
	g := cisAWSDatabase211().text.grid
	origins := [3]cisGridOrigin{
		1: {83.424, cisResidual{-0.004000000000075943, 0.07600000000002183}, cisResidual{-0.004000000000019099, 0.07999999999998408}},
		2: {118.94, cisResidual{-2.842170943040401e-14, 0.07999999999998408}, cisResidual{-5.684341886080802e-14, 0.08000000000004093}},
	}
	if g.pitch != pitch || g.origins != origins || !g.valid() {
		t.Fatal("wrong literal grid")
	}
	for index, o := range origins {
		if o == (cisGridOrigin{}) {
			continue
		}
		for _, width := range []bool{false, true} {
			b := o.left
			if width {
				b = o.width
			}
			for i, v := range cisComputeEdges(cisBand(b)) {
				left, extra := 0.0, 0.0
				if width {
					extra = v
				} else {
					left = v
				}
				if o.accept(left, extra) != (i != 0 && i != 4) {
					t.Errorf("origin %d residual %g, width %t", index, v, width)
				}
			}
		}
		for shift, ok := range map[float64]bool{0: true, 2 * pitch: true, -pitch: false, 1: false, pitch / 2: false} {
			x := o.x + shift
			l := cisLine{layout: &cisLayout{raw: "  read"}, words: []cisWord{{pciBox{x, 0, x + 4*pitch, 9.189}, "read"}}}
			got, matched := g.match(l, false)
			if matched != ok || ok && (got.origin != index || got.words[0].column != int(math.Round(shift/pitch))) {
				t.Errorf("origin %d shifted by %g", index, shift)
			}
		}
		l := cisLine{layout: &cisLayout{raw: "  read"}, words: []cisWord{{pciBox{o.x, 0, o.x + 4*pitch + 1, 9.189}, "read"}}}
		if _, ok := g.match(l, false); ok {
			t.Errorf("origin %d accepted a wider word", index)
		}
	}
	l := cisLine{layout: &cisLayout{raw: "  read"}, words: []cisWord{{pciBox{83.184, 0, 83.184 + 4*pitch, 9.189}, "read"}}}
	if _, ok := g.match(l, false); ok {
		t.Error("accepted an origin this edition does not use")
	}
}
