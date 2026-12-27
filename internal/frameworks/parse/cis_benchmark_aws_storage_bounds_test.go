package parse

import (
	"math"
	"strconv"
	"strings"
	"testing"
)

func cisAWSStorageEdges(b cisBand) [5]float64 {
	return [5]float64{math.Nextafter(b.min, math.Inf(-1)), b.min, (b.min + b.max) / 2, b.max, math.Nextafter(b.max, math.Inf(1))}
}

func TestCISBenchmark_AWSStorageBands(t *testing.T) {
	p := cisAWSStorage101()
	expected := map[string][]cisBand{
		"geometry.headerY":           {{0, 54.059999999999995}},
		"geometry.contentX":          {{72.024, 540.184}},
		"geometry.contentY":          {{54.06, 746.376}},
		"geometry.footerX":           {{501.58, 540.184}},
		"geometry.footerY":           {{759.015, 769.05}},
		"geometry.regionLeft":        {{72.024, 72.024}},
		"geometry.regionTop":         {{54.9962, 57.0362}},
		"geometry.regionHeight":      {{31.175399999999996, 31.175400000000003}},
		"main.firstTop":              {{103.2962, 103.2962}},
		"main.top":                   {{54.3738, 54.6762}},
		"main.left":                  {{72.024, 72.024}},
		"main.heights":               {{15.654600000000002, 15.654600000000002}, {17.763479999999994, 17.76348000000001}, {17.7954, 17.795400000000008}},
		"main.labelLeft":             {{72.024, 72.024}},
		"main.labelHeight":           {{10.034999999999968, 14.652000000000044}},
		"summary.id":                 {{76.224, 99.672}},
		"summary.title":              {{160.46, 470.564}},
		"summary.yes":                {{480.58, 501.988}},
		"summary.no":                 {{515.86, 533.92}},
		"summary.firstHeader":        {{102.68, 146.78}},
		"summary.header":             {{56.1, 100.1}},
		"summary.gaps":               {{0.4199999999999591, 0.44999999999998863}, {15.419999999999987, 17.71999999999997}},
		"text.proseHeight":           {{10.034999999999968, 14.652000000000044}},
		"text.codeHeight":            {{9.188999999999965, 9.189000000000078}},
		"text.mapping.layoutColumns": {{5, 7}, {16, 87}},
		"text.mapping.offsets":       {{2, 2}, {2, 2}, {3, 3}},
		"text.mapping.gaps":          {{0.25499999999999545, 0.5400000000000773}, {8.489999999999952, 8.639999999999986}},
		"text.mapping.columns":       {{84.864, 134.232}, {153.02, 421.565}, {435.31, 458.302}, {472.78, 495.652}, {510.22, 532.972}},
		"text.mapping.headerHeight":  {{13.379999999999939, 13.380000000000052}},
		"regions.introTop":           {{54.5562, 54.5562}, {54.5562, 54.5562}, {54.5562, 54.5562}, {54.5562, 54.5562}},
		"regions.introHeight":        {{17.795400000000008, 17.795400000000008}},
		"regions.secondTop":          {{91.7162, 91.7162}},
		"regions.historyTop":         {{107.36, 107.36}},
		"regions.historyColumns":     {{95.064, 121.068}, {153.5, 197.624}, {340.63, 406.738}},
	}
	for _, w := range []float64{116.136, 70.10399999999998, 58.09200000000001, 42.768, 34.620000000000005, 76.12799999999999, 80.148, 68.74799999999999, 132.036, 76.69200000000001} {
		expected["main.labelWidths"] = append(expected["main.labelWidths"], cisBand{w, w})
	}
	for _, rel := range p.geometry.relations(&p.main, &p.text, &p.summary, &p.regions) {
		if rel.unset {
			continue
		}
		want := expected[rel.field]
		if len(want) != len(rel.bands) {
			t.Errorf("unexpected bands for %s", rel.field)
			continue
		}
		for i, b := range want {
			for j, v := range cisAWSStorageEdges(b) {
				point := cisLine{words: []cisWord{{pciBox: pciBox{ymin: v}}}}
				if inside := j > 0 && j < 4; (rel.bands[i].position(point, cisTop) == cisInside) != inside {
					t.Errorf("%s edge %g", rel.field, v)
				}
			}
		}
		delete(expected, rel.field)
	}
	if len(expected) != 0 {
		t.Errorf("bands without a relation: %d", len(expected))
	}
}

func TestCISBenchmark_AWSStorageProfile(t *testing.T) {
	p := cisAWSStorage101()
	g, m, f, s, r := p.geometry, p.main, p.text, p.summary, p.regions
	c := f.mapping
	if err := g.validate(&m, &f, &s, &r); err != nil {
		t.Fatal(err)
	}
	if cisAWSStorage101SHA != "d5a6f345df4b36708af195be516b95cd06a103b3b2545a1101629323948f0f6c" {
		t.Error("wrong source digest")
	}
	for _, spec := range cisKnownBenchmarks() {
		names := spec.id == "cisbenchawsstorage-v1-0-1-pdf" && spec.code == "cisbenchawsstorage" && spec.version == "v1.0.1" && spec.revision == "1"
		if bound := spec.sha == cisAWSStorage101SHA; bound != names || cisBenchmarkProfileMatches(spec.sha, p) != bound {
			t.Errorf("wrong binding identity for %s", spec.id)
		}
	}
	if !p.titleTokens || f.aws || f.oci || f.azureWords() || c.singleTolerance != 0 || !s.pageLocal || !c.pageLocal || c.mark != '\u25cf' || len(p.exceptions.omissions)+len(p.exceptions.gaps) != 0 {
		t.Error("wrong edition settings")
	}
	if p.pins() != (cisPins{fieldPresence: true, fieldSubhead: true, labelLines: true}) || len(f.subheads) != 1 {
		t.Fatal("wrong pins")
	}
	if p.gridSHA != "aa05019b6f5c93d9aa583d1dc6af47c9cef3c00dba58ae5fe133d45178bc1c41" || f.fieldSHA != "26edb3c6082cc44e96433571163d1775c3bc3234c7ca877bb2368e80463e6bb5" {
		t.Error("wrong inventory hashes")
	}
	if f.subheads[0] != (cisFieldSubhead{
		owner: 26, field: 4,
		page: 82, layout: 23, block: 10,
		before: 1, after: 0,
		box:      pciBox{72.024, 421.5238, 437.51328, 437.1784},
		words:    7,
		wordSHA:  "2740bbef8bd23ab73167b0c12d547b6b18ff9451e414a992bb4a6d01bb309d5c",
		previous: cisSubheadNeighbor{layout: 21, block: 9, index: 0, box: pciBox{72.024, 393.83, 106.644, 407.21}, kind: cisLabel},
		next:     cisSubheadNeighbor{layout: 24, block: 11, index: 0, box: pciBox{93.384, 447.73, 520.954, 461.11}, kind: cisProse},
	}) {
		t.Error("wrong subhead entry")
	}
	if g.width != 612 || g.height != 792 || r.pages != 185 || r.contents != 3 || r.overview != 6 || r.intro != [4]int{10, 11, 14, 15} || r.main != 16 || r.summary != 168 || r.appendices != [8]int{172, 173, 175, 177, 178, 179, 181, 183} || r.history != 185 {
		t.Error("wrong region boundaries")
	}
	if g.baselineTolerance != 0.33600000000001273 || g.lineOverlap != 0 || m.wrapGap != 3.2565199999999948 || m.paragraphGap != 4.121999999999957 || f.baseline != 2.7000000000000455 || f.margin != 0 {
		t.Error("wrong line limits")
	}
	if s.centerTolerance != 0.5640000000000782 || s.containmentTolerance != 1.608000000000061 || s.headerTolerance != 0 || c.centerTolerance != 0.15000000000009095 || c.containmentTolerance != 0 || c.headerTolerance != 0.07500000000001705 || c.headerGap != 0.45000000000001705 || c.splitTolerance != 4.237500000000068 || c.adjacentMinimum != 5.159999999999968 {
		t.Error("wrong table limits")
	}
	for _, limit := range []*float64{&f.baseline, &f.mapping.splitTolerance} {
		old := *limit
		for _, v := range []float64{math.Nextafter(c.adjacentMinimum, 0), c.adjacentMinimum} {
			*limit = v
			if f.mapping.validLocal(f) != (v < c.adjacentMinimum) {
				t.Error("accepted overlapping alignment limits")
			}
		}
		*limit = old
	}
}

func TestCISBenchmark_AWSStorageBindingIdentity(t *testing.T) {
	cisCheckBindingIdentity(t, "cisbenchawsstorage-v1-0-1-pdf", "cisbenchawsstorage", "v1.0.1", cisAWSStorage101SHA, cisAWSStorage101())
}

func TestCISBenchmark_AWSStorageGrid(t *testing.T) {
	g := cisAWSStorage101().text.grid
	want := cisGridOrigin{83.424, cisResidual{-0.004000000000075943, 0.04600000000004911}, cisResidual{-0.004000000000019099, 0.07999999999998408}}
	if g.pitch != 5.4 || g.origins != [3]cisGridOrigin{1: want} {
		t.Fatal("wrong grid")
	}
	for _, tc := range []struct {
		left  bool
		value float64
		ok    bool
	}{
		{true, math.Nextafter(want.left.min, -1), false}, {true, want.left.min, true}, {true, want.left.max, true}, {true, math.Nextafter(want.left.max, 1), false},
		{false, math.Nextafter(want.width.min, -1), false}, {false, want.width.min, true}, {false, want.width.max, true}, {false, math.Nextafter(want.width.max, 1), false},
	} {
		left, width := tc.value, 0.0
		if !tc.left {
			left, width = 0, tc.value
		}
		if g.origins[1].accept(left, width) != tc.ok {
			t.Errorf("residual %g, left=%t", tc.value, tc.left)
		}
	}
	for _, x := range []float64{83.184, 118.94} {
		line := cisLine{layout: &cisLayout{raw: "  Tag"}, words: []cisWord{{pciBox{x, 100, x + 16.2, 109.189}, "Tag"}}}
		if _, ok := g.match(line, false); ok {
			t.Errorf("accepted unmeasured origin %g", x)
		}
	}
}

func TestCISBenchmark_AWSStorageLineLimits(t *testing.T) {
	p := cisAWSStorage101()
	cisTestComputeBoxLimits(t, p.geometry, 0.33600000000001273, 0)
	cisTestAzureHeaderAndWrapGaps(t, p, 0.45000000000001705, 3.2565199999999948, 4.121999999999957)
}

func TestCISBenchmark_AWSStorageEdges(t *testing.T) {
	cisTestAWSEdges(t, cisAWSStorage101(), cisAWSEdges{
		contentX:  cisBand{72.024, 540.184},
		contentY:  cisBand{54.06, 746.376},
		footerX:   cisBand{501.58, 540.184},
		footerY:   cisBand{759.015, 769.05},
		top:       cisBand{54.3738, 54.6762},
		prose:     cisBand{10.034999999999968, 14.652000000000044},
		code:      cisBand{9.188999999999965, 9.189000000000078},
		header:    cisBand{13.379999999999939, 13.380000000000052},
		headings:  []cisBand{{15.654600000000002, 15.654600000000002}, {17.763479999999994, 17.76348000000001}, {17.7954, 17.795400000000008}},
		checklist: [4]cisBand{{76.224, 99.672}, {160.46, 470.564}, {480.58, 501.988}, {515.86, 533.92}},
		controls:  [5]cisBand{{84.864, 134.232}, {153.02, 421.565}, {435.31, 458.302}, {472.78, 495.652}, {510.22, 532.972}},
		layout:    [2]cisBand{{5, 7}, {16, 87}},
		ordinary:  2.7000000000000455,
		split:     4.237500000000068,
	})
}

func TestCISBenchmark_AWSStorageUnusedPins(t *testing.T) {
	in, p := cisAWSStorageFixture(cisAWSStorageMasks())
	cisTestAWSUnusedHeaderBands(t, cisAWSStorage101SHA, in, p)
	cisTestAWSUnusedHistoryLimit(t, cisAWSStorage101SHA, in, p)
}

func cisAWSStorageRows(t *testing.T, summary bool, lines []cisLine, bottom float64) (int, error) {
	t.Helper()
	p := cisAWSStorage101()
	if summary {
		rows, err := p.summary.rows(lines, bottom, nil)
		return len(rows), err
	}
	var cols [5][]cisLine
	for _, line := range lines {
		row, err := p.text.mapping.project(line)
		if err != nil {
			t.Fatal(err)
		}
		row.appendColumns(&cols, line.page, line.layout)
	}
	rows, err := p.text.mapping.localRows(cols, bottom, nil)
	return len(rows), err
}

func TestCISBenchmark_AWSStorageTableHeaders(t *testing.T) {
	p := cisAWSStorage101()
	for _, dir := range []float64{-1, 1} {
		for _, d := range []float64{0, math.SmallestNonzeroFloat64} {
			span, mark := cisOCICenteredBoxes(t, dir*d)
			span.xmin, span.xmax, mark.xmin, mark.xmax = 481, 500, 516, 530
			header := cisLine{words: []cisWord{{pciBox{100, 0, 350, 0}, "CIS Benchmark Recommendation"}, {pciBox{481, 0, 530, 0}, "Set Correctly"}, {span, "Yes"}, {mark, "No"}}}
			if p.summary.validHeader([]cisLine{header}) != (d == 0) {
				t.Errorf("checklist header deviation %g", dir*d)
			}
		}
		const limit = 0.07500000000001705
		for _, d := range []float64{limit, math.Nextafter(limit, 1)} {
			span, mark := cisOCICenteredBoxes(t, dir*d)
			for i := range 5 {
				header := cisTableLine{headerStyle: true, values: [5]string{"Controls Version", "Control", "IG 1", "IG 2", "IG 3"}, boxes: [5]pciBox{span, span, span, span, span}}
				header.boxes[i] = mark
				if (p.text.mapping.header([]cisTableLine{header}) == 1) != (d == limit) {
					t.Errorf("Controls header cell %d deviation %g", i, dir*d)
				}
			}
		}
	}
}

func TestCISBenchmark_AWSStorageTableCells(t *testing.T) {
	for _, tc := range []struct {
		name                string
		center, containment float64
		x                   []float64
		text                []string
	}{
		{"summary", 0.5640000000000782, 1.608000000000061, []float64{77, 165, 481, 516}, []string{"1", "Paper (Manual)", "☐", "☐"}},
		{"controls", 0.15000000000009095, 0, []float64{88, 165, 436, 473, 511}, []string{"v8", "Paper", "●", "●", "●"}},
	} {
		for _, dir := range []float64{-1, 1} {
			for _, center := range []bool{true, false} {
				limit := tc.containment
				if center {
					limit = tc.center
				}
				for _, d := range []float64{limit, math.Nextafter(limit, math.Inf(1))} {
					var span, cell pciBox
					above := math.SmallestNonzeroFloat64
					switch {
					case center:
						span, cell = cisOCICenteredBoxes(t, dir*d)
					case d > 1.5 && dir > 0:
						span, cell, above = pciBox{ymin: -1}, pciBox{ymin: -1.6, ymax: d}, -2
					default:
						span, cell = cisOCIContainmentBoxes(t, dir, d)
					}
					for col := range tc.x {
						if col == 1 {
							continue
						}
						line := cisLine{page: 1, layout: &cisLayout{}}
						for j, x := range tc.x {
							b := span
							if j == col {
								b = cell
							}
							b.xmin, b.xmax = x, x+4
							line.words = append(line.words, cisWord{b, tc.text[j]})
						}
						if n, err := cisAWSStorageRows(t, tc.name == "summary", []cisLine{line}, above); (err == nil) != (d == limit) || err == nil && n != 1 {
							t.Errorf("%s column %d deviation %g, center=%t: %v", tc.name, col, dir*d, center, err)
						}
					}
				}
			}
		}
	}
}

func TestCISBenchmark_AWSStorageTableGaps(t *testing.T) {
	for _, tc := range []struct {
		name          string
		summary, wrap bool
		band          cisBand
	}{
		{"summary wrap", true, true, cisBand{0.4199999999999591, 0.44999999999998863}},
		{"summary start", true, false, cisBand{15.419999999999987, 17.71999999999997}},
		{"controls wrap", false, true, cisBand{0.25499999999999545, 0.5400000000000773}},
		{"controls start", false, false, cisBand{8.489999999999952, 8.639999999999986}},
	} {
		for i, gap := range cisAWSStorageEdges(tc.band) {
			const bottom = 1.0 / 1024
			top := bottom + gap
			if i != 2 && top-bottom != gap {
				t.Fatal("fixture lost the exact row gap")
			}
			lines := []cisLine{
				{page: 1, layout: &cisLayout{}, words: []cisWord{{pciBox{165, bottom / 2, 180, bottom}, "Paper"}}},
				{page: 1, layout: &cisLayout{order: 1}, words: []cisWord{{pciBox{165, top, 180, top + 12}, "Clock"}}},
			}
			first, last, x := "v8", "v7", 90.0
			if tc.summary {
				first, last, x = "1", "2", 77
			}
			end, want := bottom, 2
			if tc.wrap {
				end, want = top+12, 1
			} else {
				lines[1].layout.blanks = 1
				lines[1].words = append(lines[1].words, cisWord{pciBox{x, top, x + 4, top + 12}, last})
			}
			lines[0].words = append(lines[0].words, cisWord{pciBox{x, bottom / 2, x + 4, end}, first})
			n, err := cisAWSStorageRows(t, tc.summary, lines, bottom/4)
			if inside := i > 0 && i < 4; (err == nil) != inside || inside && n != want {
				t.Errorf("%s gap %g: %v", tc.name, gap, err)
			}
		}
	}
}

func TestCISBenchmark_AWSStorageIGOffsets(t *testing.T) {
	for slot, x := range []int{436, 473, 511} {
		for _, delta := range []int{-1, 0, 1} {
			in, p := cisAWSStorageFixture(cisAWSStorageMasks())
			blocks := in.BBox[161].Blocks
			mark := &blocks[len(blocks)-2].Lines[0].Words[0]
			if mark.Text != "●" {
				t.Fatal("fixture lost its mark")
			}
			mark.XMin, mark.XMax = strconv.Itoa(x), strconv.Itoa(x+10)
			prefix := "     v8         Blue"
			base := strings.Index("                Control      IG 1  IG 2  IG 3", "IG "+strconv.Itoa(slot+1)) - 1
			line := prefix + strings.Repeat(" ", base+[]int{2, 2, 3}[slot]+delta-len(prefix)) + "●"
			in.Layout[161] = strings.Replace(in.Layout[161], "     v8         Blue                       ●", line, 1)
			nodes, err := cisBenchmarkPagesResolved(in, cisAWSStorage101SHA, p)
			if (err == nil) != (delta == 0) || err == nil && !strings.HasSuffix(nodes[3].Body, line) {
				t.Errorf("IG %d offset change %d: %v", slot+1, delta, err)
			}
		}
	}
}

func TestCISBenchmark_AWSStorageLabelLines(t *testing.T) {
	cisTestLabelLines(t, cisAWSStorage101(), cisLabelLines{10.379999999999995, 9.900000000000006, "c95ff402d2f6208cd8e4561e63f203f9956709bcd149397d61733a5280ddd2c2"})
}
