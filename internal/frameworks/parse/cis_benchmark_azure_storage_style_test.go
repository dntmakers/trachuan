package parse

import (
	"crypto/sha256"
	"fmt"
	"math"
	"strings"
	"testing"
)

func TestCISBenchmark_AzureStorageMarkers(t *testing.T) {
	p := cisAzureStorage201()
	for indent := 2; indent <= 6; indent++ {
		for _, spaces := range []string{"", " ", "  ", "   ", " "} {
			for _, split := range []bool{false, true} {
				l := cisAzureLine(42, 0, 1, strings.Repeat(" ", indent)+"•"+spaces+"Mint", 14.652, 13.38)
				if split {
					l.joined = true
					l.fragments = []cisFragment{{1, 0, 1, 1}, {2, 0, 1, 1}}
				}
				want := indent >= 3 && indent <= 5 && spaces == " " && !split
				if cisAzureOwn(&l, p.main, p.text) != want {
					t.Errorf("indent %d, spacing %q, split %t", indent, spaces, split)
				}
			}
		}
	}
	a, b := cisAzureLine(42, 0, 1, "   • Mint", 14.652, 13.38), cisAzureLine(43, 7, 1, "    • Rose", 14.652, 12.252)
	if !cisAzureOwn(&a, p.main, p.text) || !cisAzureOwn(&b, p.main, p.text) {
		t.Fatal("valid markers")
	}
	all := fmt.Sprintf("%x", sha256.Sum256([]byte{0, 0, 0, 42, 0, 0, 0, 0, 0, 0, 0, 43, 0, 0, 0, 7}))
	for i, lines := range [][]cisLine{{a, b}, {b, a}, {a}, {a, b, b}} {
		if cisAzureInventory([][]cisLine{lines}, all, cisStorageWide, nil) != (i == 0) {
			t.Errorf("marker inventory %d", i)
		}
	}
	b.layout.physical++
	if cisAzureInventory([][]cisLine{{a, b}}, all, cisStorageWide, nil) {
		t.Error("moved marker")
	}
}

func TestCISBenchmark_AzureStorageNumberedLists(t *testing.T) {
	p := cisAzureStorage201()
	for _, tc := range []struct {
		page, layout, block, first int
		height                     float64
		item                       string
		want                       string
	}{
		{89, 15, 11, 0, 12.252, "Sage", "10. Leaf Sage"}, {218, 21, 10, 0, 13.38, "Vale", "10. Leaf Vale"}, {154, 17, 1, 16, 13.38, "11. Pine", "10. Leaf\n11. Pine"},
	} {
		for k, gap := range cisComputeEdges(cisBand{1.0439999999999827, 4.314000000000078}) {
			a := cisAzureLine(tc.page, tc.layout, tc.block, "10. Leaf", 13.38, 13.38)
			a.index = tc.first
			a.joined = true
			a.fragments = []cisFragment{{tc.block, tc.first, tc.first + 3, 1}, {tc.block, tc.first + 1, tc.first + 3, 1}}
			b := cisAzureLine(tc.page, tc.layout+1, tc.block, tc.item, tc.height, tc.height)
			b.index = tc.first + 2
			b.fragments[0] = cisFragment{tc.block, b.index, b.index + 1, len(b.words)}
			b.ymin = gap
			if !cisAzureOwn(&a, p.main, p.text) || !cisAzureOwn(&b, p.main, p.text) {
				t.Fatal("list ownership")
			}
			lines := []cisLine{a, b}
			if p.text.azureBands.validPage(lines, p.main) != (tc.page != 89 || k > 0 && k < 4) {
				t.Errorf("page %d gap %g", tc.page, gap)
			}
			if k == 2 {
				if got, err := p.text.text(lines, p.main); err != nil || got != tc.want {
					t.Errorf("page %d text %q: %v", tc.page, got, err)
				}
			}
			if tc.page == 89 {
				if p.text.azureBands.validPage(lines[1:], p.main) {
					t.Error("isolated larger line")
				}
				lines[1].fragments[0].index--
				if p.text.azureBands.validPage(lines, p.main) {
					t.Error("wrong anchor index")
				}
			}
		}
	}
}

func TestCISBenchmark_AzureStorageFields(t *testing.T) {
	p := cisAzureStorage201()
	for _, index := range []int{0, 1} {
		l := cisComputeSample(79, 35, 18, pciBox{72.024, 0, 204.06, 13.38}, "Extra shade:")
		l.index = index
		l.fragments[0].index = index
		if !cisAzureOwn(&l, p.main, p.text) || (l.kind == cisLabel) != (index == 0) {
			t.Errorf("label at index %d", index)
		}
		if index == 1 {
			a := cisAzureLine(79, 34, 18, "Green", 13.38)
			if s, err := p.text.text([]cisLine{a, l}, p.main); err != nil || s != "Green Extra shade:" {
				t.Errorf("continuation %q: %v", s, err)
			}
		}
	}
	for missing := -1; missing < 10; missing++ {
		h := cisBodyHeading{ID: "1.1", Assessment: "Manual", Profile: true}
		for i, f := range cisFields() {
			if missing == i {
				continue
			}
			label := cisLine{}
			label.kind = cisLabel
			label.label = f.label
			value := cisLine{text: "Sample"}
			if i == 0 {
				value.text = "• Level 1"
			}
			if i == 9 {
				value.kind = cisMappingRow
				value.layout = &cisLayout{raw: "   Table"}
			}
			h.lines = append(h.lines, label, value)
		}
		text, err := p.text.fields(h, p.main, false)
		if (err == nil) != (missing == -1 || missing == 8) || err == nil && (!strings.HasSuffix(text, "CIS Controls:\n   Table") || strings.Contains(text, "Additional Information:") != (missing == -1)) {
			t.Errorf("missing %d: %v", missing, err)
		}
		if missing == 3 || missing == 6 {
			other := cisAzureCompute201()
			if _, err = other.text.fields(h, other.main, false); err != nil {
				t.Errorf("changed Compute field %d", missing)
			}
		}
	}
}

func TestCISBenchmark_AzureStorageGrid(t *testing.T) {
	p := cisAzureStorage201()
	o := p.text.grid.origins[1]
	for i, x := range cisComputeEdges(cisBand{-0.004000000000075943, 0.07600000000002183}) {
		for j, w := range cisComputeEdges(cisBand{-0.004000000000047521, 0.07999999999998408}) {
			if o.accept(x, w) != (i > 0 && i < 4 && j > 0 && j < 4) {
				t.Errorf("residual %g %g", x, w)
			}
		}
	}
	for _, name := range []string{"valid", "origin", "shift", "width", "fragment", "indent", "offset", "column", "trailing"} {
		l := cisAzureLine(23, 7, 3, "  Ê   Z", 9.189, 9.189)
		l.words[0].xmin = 83.424
		l.words[0].xmax = 88.824
		l.words[1].xmin = 94.224
		l.words[1].xmax = 99.624
		switch name {
		case "origin":
			l.words[0].xmin = 118.94
			l.words[0].xmax = 124.34
		case "shift":
			l.words[0].xmin++
			l.words[0].xmax++
		case "width":
			l.words[1].xmax = math.Nextafter(100, 101)
		case "fragment":
			l.joined = true
			l.fragments = []cisFragment{{3, 0, 2, 1}, {3, 1, 2, 1}}
		case "indent":
			l.layout.raw = " " + l.layout.raw
		case "offset":
			l.layout.raw = "  Ê  Z"
		case "column":
			l.words[1].xmin += 5.4
			l.words[1].xmax += 5.4
		case "trailing":
			l.layout.raw += " "
		}
		want := cisTestGridHash([8]uint32{23, 7, 3, 0, 0, 1, 0, 2}, [8]uint32{23, 7, 3, 0, 1, 1, 2, 6})
		ok := cisAzureOwn(&l, p.main, p.text) && l.kind == cisLiteral && cisGridInventory([]cisBodyHeading{{lines: []cisLine{l}}}, want)
		if ok != (name == "valid") {
			t.Errorf("grid %s", name)
		}
		if ok {
			if got, err := p.text.text([]cisLine{l}, p.main); err != nil || got != "  Ê   Z" {
				t.Errorf("literal %q: %v", got, err)
			}
		}
	}
}
