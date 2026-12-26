package parse

import (
	"math"
	"strings"
	"testing"
)

func TestCISBenchmark_AzureDatabaseBounds(t *testing.T) {
	p := cisAzureDatabase201()
	cisTestComputeGeometry(t, p)
	cisTestComputeBoxLimits(t, p.geometry, 0.3359999999999985, 0)
	cisTestComputeWordBands(t, p, 13.355999999999995, 15.654600000000016, 17.7954)
	cisTestComputeJoinedBullet(t, p)
	cisTestComputeMarkers(t, p)
	cisTestComputeLargerWrap(t, p, cisBand{1.1639999999999873, 4.283999999999992})
	cisTestAzureThresholds(t, p, 0.5640000000000782, 1.608000000000061, 0.07000000000005002, 4.237500000000068)
	cisTestAzureHeaderAndWrapGaps(t, p, 0.4399999999999977, 3.2565199999999948, 4.548000000000002)
	cisTestComputeSubhead(t, p, 53, pciBox{72.024, 239.9438, 292.12908, 255.5984})
	for _, tc := range []struct{ got, want cisBand }{
		{p.geometry.contentX, cisBand{43.2, 540.184}}, {p.geometry.contentY, cisBand{54.06, 747.216}},
		{p.geometry.footerX, cisBand{501.58, 540.184}}, {p.geometry.footerY, cisBand{759.015, 769.05}},
		{p.main.firstTop, cisBand{103.2962, 103.2962}}, {p.main.top, cisBand{54.3738, 54.6762}},
		{p.summary.gaps.slots[0], cisBand{0.41599999999994, 0.4499999999999318}},
		{p.summary.gaps.slots[1], cisBand{15.416000000000054, 17.610000000000014}},
		{p.text.mapping.gaps.slots[0], cisBand{0.25499999999996703, 0.5450000000000159}},
		{p.text.mapping.gaps.slots[1], cisBand{8.489999999999952, 8.629999999999995}},
	} {
		for _, v := range cisComputeEdges(tc.want) {
			if tc.got.has(v) != tc.want.has(v) {
				t.Errorf("wrong edge %g for %v", v, tc.want)
			}
		}
	}
	for _, d := range []float64{math.Nextafter(5.158000000000129, 0), 5.158000000000129, math.Nextafter(5.158000000000129, math.Inf(1))} {
		m := p.text.mapping
		m.splitTolerance = d
		if m.validLocal(p.text) != (d < 5.158000000000129) {
			t.Errorf("adjacent limit %g", d)
		}
	}
	for _, gap := range []float64{math.Nextafter(0, -1), 0, 1} {
		a := cisComputeSample(23, 0, 0, pciBox{72.024, -15, 120, 0}, "2 Amber")
		a.kind = cisHeading
		b := cisComputeSample(23, 1, 0, pciBox{72.024, gap, 130, gap + 15}, "Gold")
		b.kind = cisHeading
		b.index = 1
		if _, _, err := p.main.heading([]cisLine{a, b}, cisBand{-15, -15}); (err == nil) != (gap >= 0) {
			t.Errorf("wrap start %g", gap)
		}
	}
}

func TestCISBenchmark_AzureDatabaseFragments(t *testing.T) {
	p := cisAzureDatabase201()
	for _, change := range []string{"valid", "fragment", "line", "origin", "indent", "space", "constant"} {
		t.Run(change, func(t *testing.T) {
			var lines []cisLine
			var want [][8]uint32
			for _, n := range []int{2, 3, 4, 5, 7, 8, 12} {
				l := cisAzureLine(41, n, n, "  É  b", 9.189, 9.189)
				l.words[0].xmin, l.words[0].xmax = 83.424, 88.824
				l.words[1].xmin, l.words[1].xmax = 105.024, 110.424
				l.joined = true
				l.fragments = []cisFragment{{n, 0, 1, 1}, {n + 20, 0, 1, 1}}
				second := [8]uint32{41, uint32(n), uint32(n + 20), 0, 0, 1, 4, 5}
				if n == 5 {
					l.fragments = []cisFragment{{5, 0, 2, 1}, {5, 1, 2, 1}}
					second[2], second[3] = 5, 1
				}
				if n == 12 {
					l.joined = false
					l.fragments = []cisFragment{{12, 0, 1, 2}}
					second[2], second[4] = 12, 1
				}
				want = append(want, [8]uint32{41, uint32(n), uint32(n), 0, 0, 1, 0, 2}, second)
				lines = append(lines, l)
			}
			switch change {
			case "fragment":
				lines[3].fragments = lines[3].fragments[:1]
			case "line":
				lines[3].fragments[1].index = 0
			case "origin":
				lines[1].words[0].xmin, lines[1].words[0].xmax = 118.94, 124.34
			case "indent":
				lines[4].layout.raw = " É  b"
			case "space":
				lines[0].layout.raw = "  É b"
			case "constant":
				lines[6].layout.raw = "  É   b"
			}
			ok := true
			for i := range lines {
				if !cisAzureOwn(&lines[i], p.main, p.text) {
					ok = false
					break
				}
			}
			if (ok && cisGridInventory([]cisBodyHeading{{lines: lines}}, cisTestGridHash(want...))) != (change == "valid") {
				t.Fatal("incorrect fragment inventory")
			}
		})
	}
}

func TestCISBenchmark_AzureDatabaseLastWrap(t *testing.T) {
	m := cisAzureDatabase201().text.mapping
	var cols [5][]cisLine
	for i, n := range []int{8, 9, 10, 12, 13, 14, 16} {
		y := 100 + float64(i)*13.8
		if n == 16 {
			y += 8.14
		}
		l := cisLine{page: 45, layout: &cisLayout{physical: n, order: i}, pciBox: pciBox{160, y, 330, y + 13.38}, text: "Mint"}
		if n == 16 {
			l.layout.blanks = 1
		}
		cols[1] = append(cols[1], l)
		if n == 10 || n == 16 {
			if n == 10 {
				l.ymin += 6.9
				l.ymax += 6.9
			}
			l.text = "v8"
			cols[0] = append(cols[0], l)
		}
	}
	owners := map[*cisLayout]int{}
	rows, err := m.localRows(cols, 90, owners)
	if err != nil || len(rows) != 2 || len(rows[0].values[1]) != 6 || owners[cols[1][5].layout] != 0 || owners[cols[1][6].layout] != 1 {
		t.Fatalf("wrong wrap assignment: %v", err)
	}
	cols[1][5].layout.blanks = 1
	if _, err = m.localRows(cols, 90, nil); err == nil {
		t.Fatal("accepted separator before last wrap")
	}
}

func TestCISBenchmark_AzureDatabaseOccupiedSlots(t *testing.T) {
	m := cisAzureDatabase201().text.mapping
	header := cisTableLine{headerStyle: true, values: [5]string{"Controls Version", "Control", "IG 1", "IG 2", "IG 3"}}
	raw := "Controls Version Control" + strings.Repeat(" ", 70) + "IG 1       IG 2       IG 3"
	columns, ok := m.anchors([]cisLine{{layout: &cisLayout{raw: raw}}}, []cisTableLine{header})
	if !ok {
		t.Fatal("invalid synthetic anchors")
	}
	m.layoutColumns = columns
	for _, version := range []int{4, 5, 6, 7} {
		for _, control := range []int{15, 16, 17, 86, 87, 88} {
			line := strings.Repeat(" ", version) + "v8" + strings.Repeat(" ", control-version-2) + "X"
			row := cisTableLine{values: [5]string{"v8", "X"}}
			want := version >= 5 && version <= 6 && control >= 16 && control <= 87
			if (m.agree(&cisLayout{raw: line}, &row) == nil) != want {
				t.Errorf("version %d control %d", version, control)
			}
		}
	}
}

func TestCISBenchmark_AzureDatabaseChecklistHeading(t *testing.T) {
	s := cisAzureDatabase201().summary
	for _, right := range []float64{math.Nextafter(533.92, 0), 533.92, math.Nextafter(533.92, math.Inf(1))} {
		h := cisLine{words: []cisWord{{pciBox{170, 80, 350, 92}, "CIS Benchmark Recommendation"}, {pciBox{495, 56, 510, 69}, "Set"}, {pciBox{481, 70, right, 83}, "Correctly"}, {pciBox{481, 86, 500, 99}, "Yes"}, {pciBox{516, 86, 531, 99}, "No"}}}
		if s.validHeader([]cisLine{h}) != (right <= 533.92) {
			t.Errorf("combined heading at %g", right)
		}
		h.words[4].xmax = math.Nextafter(531.832, math.Inf(1))
		if s.validHeader([]cisLine{h}) {
			t.Error("combined heading width applied to No")
		}
	}
}

func TestCISBenchmark_AzureDatabaseLabelLines(t *testing.T) {
	cisTestLabelLines(t, cisAzureDatabase201(), cisLabelLines{10.379999999999995, 9.899999999999977, "3226e9e6f61940320961644ee1a2811c20e20245e836cc1707898820e50034f9"})
}
