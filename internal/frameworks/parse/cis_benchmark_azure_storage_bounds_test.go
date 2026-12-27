package parse

import (
	"math"
	"testing"
)

func TestCISBenchmark_AzureStorageGeometry(t *testing.T) {
	p := cisAzureStorage201()
	if err := p.geometry.validate(&p.main, &p.text, &p.summary, &p.regions); err != nil {
		t.Fatal(err)
	}
	for _, r := range p.geometry.relations(&p.main, &p.text, &p.summary, &p.regions) {
		for _, b := range r.bands {
			for i, x := range cisComputeEdges(b) {
				l := cisLine{words: []cisWord{{pciBox{x, 0, x, x}, "Lake"}}}
				for _, axis := range []cisDimension{cisLeft, cisHeight} {
					if (b.position(l, axis) == cisInside) != (i != 0 && i != 4) {
						t.Errorf("%s at %g", r.field, x)
					}
				}
			}
		}
	}
	for _, mutate := range []func(*cisProfile){
		func(p *cisProfile) { p.text.compute = true }, func(p *cisProfile) { p.text.azure = true }, func(p *cisProfile) { p.summary.storage = false },
		func(p *cisProfile) { p.text.mapping.singleTolerance = 0 }, func(p *cisProfile) { p.text.mapping.singleTolerance = 5.158000000000129 },
		func(p *cisProfile) { p.text.mapping.splitTolerance = 5.158000000000129 }, func(p *cisProfile) { p.text.baseline = 5.158000000000129 },
		func(p *cisProfile) { p.text.azureBands.marker = cisBand{15.65459999999996, 15.65459999999996} },
		func(p *cisProfile) { p.text.azureBands.gapMin = -math.SmallestNonzeroFloat64 }, func(p *cisProfile) { p.text.azureBands.gapMax = math.Nextafter(4.314000000000078, 5) },
	} {
		q := p
		mutate(&q)
		if q.geometry.validate(&q.main, &q.text, &q.summary, &q.regions) == nil {
			t.Error("conflicting Storage limits accepted")
		}
	}
	cisTestAzureThresholds(t, p, 0.5190000000000055, 0, 0.07499999999998863, 4.237500000000011)
	cisTestAzureHeaderAndWrapGaps(t, p, 0.44999999999998863, 3.3565200000000033, 4.314000000000078)
}

func TestCISBenchmark_AzureStorageWordBands(t *testing.T) {
	p := cisAzureStorage201()
	for _, tc := range []struct {
		band         cisBand
		kind         cisBlockKind
		marker, wrap bool
	}{
		{cisBand{9.188999999999965, 9.189000000000078}, cisLiteral, false, false},
		{cisBand{10.034999999999968, 10.035000000000082}, cisProse, false, false},
		{cisBand{12.251999999999953, 12.252000000000066}, cisProse, false, true},
		{cisBand{13.356000000000023, 13.356000000000023}, cisProse, false, false},
		{cisBand{13.379999999999939, 13.38000000000011}, cisProse, false, false},
		{cisBand{14.65199999999993, 14.652000000000044}, cisProse, true, false},
		{cisBand{15.65459999999996, 15.654600000000073}, cisHeading, false, false},
		{cisBand{17.763479999999994, 17.76348000000001}, cisHeading, false, false},
		{cisBand{17.7954, 17.795400000000008}, cisHeading, false, false},
	} {
		for i, x := range cisComputeEdges(tc.band) {
			l := cisAzureLine(22, 0, 0, "Sand", x)
			if tc.marker {
				l = cisAzureLine(22, 0, 0, "   • Sand", x, 13.38)
			}
			s, err := p.text.azureStyle(l, p.main)
			if (err == nil) != (i != 0 && i != 4) || err == nil && (s.kind != tc.kind || s.marker != tc.marker || s.wrap != tc.wrap) {
				t.Errorf("style at %g", x)
			}
		}
	}
	for _, b := range []cisBand{{15.654600000000002, 15.654600000000002}, {17.763479999999994, 17.76348000000001}, {17.7954, 17.795400000000008}} {
		for i, v := range cisComputeEdges(b) {
			for _, block := range []int{0, 1} {
				l := cisAzureLine(22, 1, block, "2 Sand", v, v)
				if cisAzureOwn(&l, p.main, p.text) != (block == 0 && i != 0 && i != 4) {
					t.Errorf("opening %d at %g", block, v)
				}
			}
		}
	}
}

func TestCISBenchmark_AzureStorageControlBands(t *testing.T) {
	p := cisAzureStorage201()
	for k, x := range cisComputeEdges(cisBand{13.379999999999995, 13.380000000000052}) {
		l := cisAzureLine(31, 3, 1, "Control", x)
		s, err := cisStyleKind(l, p.main, &p.text)
		if err != nil || s.header != (k > 0 && k < 4) {
			t.Errorf("header height %g", x)
		}
	}
	for k, x := range cisComputeEdges(cisBand{153.02, 420.301}) {
		l := cisLine{words: []cisWord{{pciBox{x, 2, x, 9}, "Pear"}}}
		row, err := p.text.mapping.project(l)
		if (err == nil && row.values[1] == "Pear") != (k > 0 && k < 4) {
			t.Errorf("Control at %g", x)
		}
	}
	for _, tc := range []struct {
		gaps        cisBandSet
		wrap, start cisBand
	}{
		{p.summary.gaps, cisBand{0.30000000000001137, 0.4500000000000455}, cisBand{15.416000000000054, 15.57000000000005}},
		{p.text.mapping.gaps, cisBand{0.25499999999999545, 0.5400000000000205}, cisBand{8.48599999999999, 8.639999999999986}},
	} {
		for j, b := range []cisBand{tc.wrap, tc.start} {
			for i, d := range cisComputeEdges(b) {
				var cols [5][]cisLine
				cols[1] = []cisLine{{layout: &cisLayout{}, pciBox: pciBox{160, -12, 210, 0}}, {layout: &cisLayout{order: 1, blanks: j}, pciBox: pciBox{160, d, 210, d + 12}}}
				spans, err := cisPartitionRows(cols, cisRowRules{gaps: tc.gaps, headerBottom: -20})
				if (err == nil) != (i > 0 && i < 4) || err == nil && len(spans.rows) != j+1 {
					t.Errorf("row gap %g: %v", d, err)
				}
			}
		}
	}
	for _, d := range []float64{math.Nextafter(5.158000000000129, 0), 5.158000000000129, math.Nextafter(5.158000000000129, 6)} {
		m := p.text.mapping
		m.splitTolerance = d
		if m.validLocal(p.text) != (d < 5.158000000000129) {
			t.Errorf("adjacent limit %g", d)
		}
	}
}

func TestCISBenchmark_AzureStorageLabelLines(t *testing.T) {
	cisTestLabelLines(t, cisAzureStorage201(), cisLabelLines{10.5, 9.899999999999977, "ad14769bed445e5f3ad7fd8de871e8e2c97557780f19f38be2ff8cf62186d5ba"})
}
