package parse

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"strings"
	"testing"
)

func TestCISBenchmark_SmallGridDrift(t *testing.T) {
	for _, tc := range []struct {
		name string
		f    cisText
		x    float64
	}{{"Storage", cisAzureStorage201().text, 83.424}, {"Database", cisAzureDatabase201().text, 83.424}, {"Compute", cisAzureCompute201().text, 118.94}, {"Azure AI ML", cisAzureAIML100().text, 118.94}, {"Azure", cisAzureFoundations700().text, 118.94}, {"AWS", cisAWSFoundations710().text, 118.94}, {"GCP", cisGCPFoundation501().text, 83.424}, {"OCI", cisOCIFoundations312().text, 83.424}} {
		t.Run(tc.name, func(t *testing.T) {
			for _, mutation := range []string{"valid", "left", "width", "trailing", "token"} {
				b := pciBox{xmin: tc.x, xmax: tc.x + 5.4, ymin: 100, ymax: 109.189}
				l := cisLine{page: 4, blockSize: 1, fragments: []cisFragment{{0, 0, 1, 1}}, layout: &cisLayout{raw: "  É"}, text: "É"}
				switch mutation {
				case "left":
					b.xmin++
					b.xmax++
				case "width":
					b.xmax++
				case "trailing":
					l.layout.raw += " "
				case "token":
					l.layout.raw = strings.ReplaceAll(l.layout.raw, "É", "A")
				}
				l.words = []cisWord{{pciBox: b, Text: "É"}}
				list := -1
				if err := cisOwnLine(&l, cisStyle{kind: cisLiteral}, &tc.f, cisTableMatch{}, &list); (err == nil) != (mutation == "valid") {
					t.Errorf("unexpected grid result for %s", mutation)
				}
			}
		})
	}
}

func TestCISBenchmark_GridColumn71(t *testing.T) {
	l := cisLine{page: 3, blockSize: 1, fragments: []cisFragment{{0, 0, 1, 1}}, layout: &cisLayout{raw: "  Tag"}, text: "Tag", words: []cisWord{{pciBox{502.34, 100, 518.54, 109.189}, "Tag"}}}
	f := cisAzureFoundations700().text
	list := -1
	if err := cisOwnLine(&l, cisStyle{kind: cisLiteral}, &f, cisTableMatch{}, &list); err != nil {
		t.Fatal(err)
	}
	if l.grid.origin != 2 || l.grid.words[0].column != 71 {
		t.Fatal("wrong Azure origin or column")
	}
	c, dx, dw := f.grid.origins[2].residuals(l.words[0], f.grid.pitch, 0, false)
	if c != 71 || dx != -5.684341886080802e-14 || dx == math.FMA(-71, f.grid.pitch, l.words[0].xmin-118.94) || dw != float64(float64(l.words[0].xmax-l.words[0].xmin)-float64(3*f.grid.pitch)) {
		t.Fatal("fused literal residual")
	}
	l.words[0].xmin += 0.2
	l.words[0].xmax += 0.2
	if err := cisOwnLine(&l, cisStyle{kind: cisLiteral}, &f, cisTableMatch{}, &list); err == nil {
		t.Fatal("accepted drift from column 71")
	}
}

func cisTestGridHash(rows ...[8]uint32) string {
	var b []byte
	for _, row := range rows {
		for _, v := range row {
			b = binary.BigEndian.AppendUint32(b, v)
		}
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func TestCISBenchmark_GridInventory(t *testing.T) {
	f := cisGCPFoundation501().text
	for _, name := range []string{"valid", "offset", "indent", "reorder", "missing", "same block", "missing block line", "count", "trailing", "mixed block", "mixed line", "origin swap", "overflow", "repeated", "word order", "page order", "blank", "unknown"} {
		t.Run(name, func(t *testing.T) {
			a := cisLine{page: 9, block: 2, index: 0, blockSize: 2, joined: true, fragments: []cisFragment{{2, 0, 2, 2}, {2, 1, 2, 1}}, layout: &cisLayout{physical: 0, raw: "  É    x  z"}, words: []cisWord{{pciBox{83.424, 100, 88.824, 109.189}, "É"}, {pciBox{94.224, 100, 99.624, 109.189}, "x"}, {pciBox{105.02, 100, 110.42, 109.189}, "z"}}}
			b := cisLine{page: 9, block: 3, index: 0, blockSize: 1, fragments: []cisFragment{{3, 0, 1, 1}}, layout: &cisLayout{physical: 2, blanks: 1, raw: "   x"}, words: []cisWord{{pciBox{83.184, 120, 88.584, 129.189}, "x"}}}
			want := cisTestGridHash([8]uint32{9, 0, 2, 0, 0, 1, 0, 2}, [8]uint32{9, 0, 2, 0, 1, 1, 2, 7}, [8]uint32{9, 0, 2, 1, 0, 1, 4, 10}, [8]uint32{9, 2, 3, 0, 0, 0, 0, 3})
			switch name {
			case "offset":
				a.layout.raw = "  É   x  z"
			case "indent":
				a.layout.raw = " " + a.layout.raw
			case "reorder":
				a.fragments[0], a.fragments[1] = a.fragments[1], a.fragments[0]
			case "missing":
				a.fragments = a.fragments[:1]
			case "same block":
				a.fragments[1].index = 0
			case "missing block line":
				a.fragments[0].count = 3
				a.fragments[1].count = 3
			case "count":
				a.fragments[1].count = 3
			case "trailing":
				a.layout.raw += " "
			case "mixed block":
				a.fragments[0].count = 3
				a.fragments[1].count = 3
				b.block = 2
				b.index = 2
				b.blockSize = 3
				b.fragments[0] = cisFragment{2, 2, 3, 1}
				want = cisTestGridHash([8]uint32{9, 0, 2, 0, 0, 1, 0, 2}, [8]uint32{9, 0, 2, 0, 1, 1, 2, 7}, [8]uint32{9, 0, 2, 1, 0, 1, 4, 10}, [8]uint32{9, 2, 2, 2, 0, 0, 0, 3})
			case "mixed line":
				a.words[2].xmin = 104.78
				a.words[2].xmax = 110.18
			case "origin swap":
				b.words[0].xmin = 83.424
				b.words[0].xmax = 88.824
			case "overflow":
				a.layout.physical = int(uint64(math.MaxUint32) + 1)
			case "repeated":
				b = a
			case "word order":
				a.words[0], a.words[1] = a.words[1], a.words[0]
			case "page order":
				b.page = 8
			case "blank":
				b.layout.physical++
			case "unknown":
				want = ""
			}
			lines := []cisLine{a, b}
			ok := true
			list := -1
			for i := range lines {
				if cisOwnLine(&lines[i], cisStyle{kind: cisLiteral}, &f, cisTableMatch{}, &list) != nil {
					ok = false
					break
				}
			}
			valid := ok && cisGridInventory([]cisBodyHeading{{lines: lines}}, want)
			if valid != (name == "valid") {
				t.Fatal("unexpected grid inventory result")
			}
			if valid {
				got, err := f.text(lines, cisFixtureMain())
				if err != nil || got != "  É    x  z\n\n   x" {
					t.Fatal("lost exact Layout")
				}
			}
		})
	}
}

func TestCISBenchmark_GridIntervals(t *testing.T) {
	commonLeft := cisResidual{-0.004000000000075943, 0.07600000000002183}
	commonWidth := cisResidual{-0.004000000000019099, 0.0800000000000125}
	farLeft := cisResidual{-5.684341886080802e-14, 0.07999999999998408}
	for _, tc := range []struct {
		profile cisProfile
		origins [3]cisGridOrigin
	}{
		{cisAzureStorage201(), [3]cisGridOrigin{1: {83.424, cisResidual{-0.004000000000075943, 0.07600000000002183}, cisResidual{-0.004000000000047521, 0.07999999999998408}}}},
		{cisAzureDatabase201(), [3]cisGridOrigin{1: {83.424, commonLeft, cisResidual{-0.004000000000047521, 0.07600000000002183}}}},
		{cisAzureCompute201(), [3]cisGridOrigin{
			1: {83.424, cisResidual{-0.004000000000047521, 0.07600000000002183}, cisResidual{-0.004000000000019099, 0.07999999999998408}},
			2: {118.94, cisResidual{0, 1.0658141036401503e-14}, cisResidual{-2.842170943040401e-14, 5.329070518200751e-15}},
		}},
		{cisAzureAIML100(), [3]cisGridOrigin{
			1: {83.424, commonLeft, cisResidual{-0.004000000000047521, 0.08000000000004093}},
			2: {118.94, farLeft, cisResidual{-5.684341886080802e-14, 0.07999999999998408}},
		}},
		{cisAzureFoundations700(), [3]cisGridOrigin{
			1: {83.424, commonLeft, cisResidual{-0.004000000000047521, 0.07999999999998408}},
			2: {118.94, farLeft, cisResidual{-4.973799150320701e-14, 0.0800000000000054}},
		}},
		{cisGCPFoundation501(), [3]cisGridOrigin{
			0: {83.184, cisResidual{-0.0040000000000048885, 0}, cisResidual{-0.0040000000000048885, 0.07600000000002183}},
			1: {83.424, commonLeft, cisResidual{-0.004000000000075943, 0.07599999999997209}},
		}},
		{cisAWSFoundations710(), [3]cisGridOrigin{
			0: {83.184, cisResidual{-0.004000000000019099, 0.02600000000001046}, cisResidual{-0.0040000000000048885, 0.029999999999972715}},
			1: {83.424, commonLeft, commonWidth},
			2: {118.94, farLeft, cisResidual{-7.105427357601002e-14, 0.05000000000006821}},
		}},
		{cisOCIFoundations312(), [3]cisGridOrigin{1: {83.424, commonLeft, commonWidth}}},
	} {
		g := tc.profile.text.grid
		if !g.valid() || g.pitch != 5.4 || g.origins != tc.origins || tc.profile.text.margin != 0 {
			t.Fatal("incorrect edition grid")
		}
		for i, o := range tc.origins {
			if o.x == 0 {
				continue
			}
			for j, b := range []cisResidual{o.left, o.width} {
				for _, v := range []float64{math.Nextafter(b.min, math.Inf(-1)), b.min, 0, b.max, math.Nextafter(b.max, math.Inf(1))} {
					left, width := v, 0.0
					if j == 1 {
						left, width = 0, v
					}
					if g.origins[i].accept(left, width) != (v == b.min || v == 0 || v == b.max) {
						t.Fatal("wrong signed boundary")
					}
				}
			}
		}
	}
	for _, tc := range []struct {
		x     float64
		valid bool
	}{{30, false}, {31, false}, {31.125, true}, {33.625, true}, {34, false}, {35, false}, {36, false}, {36.125, true}, {40, false}, {41, false}, {44, false}, {45, false}} {
		a := cisGridOrigin{30, cisResidual{-.25, .5}, cisResidual{-.1, .1}}
		b := cisGridOrigin{tc.x, cisResidual{-.5, .75}, cisResidual{-.1, .1}}
		g := cisSmallGrid{pitch: 5, origins: [3]cisGridOrigin{a, b}}
		if g.valid() != tc.valid {
			t.Errorf("wrong modulo overlap at %g", tc.x)
		}
	}
	for _, v := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), 2.7, -2.7, 3, -3} {
		for _, j := range []int{0, 1, 2, 3} {
			g := cisAWSFoundations710().text.grid
			o := &g.origins[0]
			fields := []*float64{&o.left.min, &o.left.max, &o.width.min, &o.width.max}
			*fields[j] = v
			if g.valid() {
				t.Fatal("invalid residual interval")
			}
		}
	}
	g := cisAWSFoundations710().text.grid
	g.origins[0] = g.origins[1]
	if g.valid() {
		t.Fatal("duplicate origin")
	}
}

func TestCISBenchmark_GridRoundedTouch(t *testing.T) {
	edge := math.Nextafter(2, 0)
	for _, tc := range []struct {
		x, residual float64
		valid       bool
	}{
		{34, edge, false},
		{34, math.Nextafter(edge, 0), true},
		{42, -edge, false},
		{42, -math.Nextafter(math.Nextafter(edge, 0), 0), true},
	} {
		r := tc.residual
		a := cisGridOrigin{x: 30, left: cisResidual{-r, -r}}
		b := cisGridOrigin{x: tc.x, left: cisResidual{r, r}}
		for _, pair := range [][3]cisGridOrigin{{a, b}, {b, a}} {
			g := cisSmallGrid{pitch: 4, origins: pair}
			if g.valid() != tc.valid {
				t.Errorf("wrong disjointness for origins %g, %g and residual %g", pair[0].x, pair[1].x, r)
			}
		}
	}
}

func TestCISBenchmark_GridRoundedQuotient(t *testing.T) {
	const delta = 1 << 52
	a, b := cisGridOrigin{x: 4}, cisGridOrigin{x: delta + 4}
	for _, pair := range [][3]cisGridOrigin{{a, b}, {b, a}} {
		g := cisSmallGrid{pitch: 0.6730444827985615, origins: pair}
		q := float64(delta / g.pitch)
		if q >= 1<<53 || math.Floor(q) != math.Ceil(q) || float64(q*g.pitch) == delta || float64((q+1)*g.pitch) != delta {
			t.Fatal("invalid rounded quotient fixture")
		}
		if g.valid() {
			t.Errorf("missed neighboring multiple for origins %g, %g", pair[0].x, pair[1].x)
		}
	}
}

func TestCISBenchmark_GridQuotientLimit(t *testing.T) {
	g := cisSmallGrid{pitch: 1.5}
	p := float64(g.pitch * (1 << 53))
	for _, x := range []float64{p, p + 2, 1 << 54} {
		if g.disjoint(x, x) || g.disjoint(-x, -x) {
			t.Errorf("accepted an unsafe endpoint quotient for %g", x)
		}
	}
	gap := float64(p/2 + 1)
	if !g.disjoint(gap, gap) || !g.disjoint(-gap, -gap) {
		t.Fatal("rejected a disjoint interval below the quotient limit")
	}
	g.pitch = 1
	if g.disjoint(1<<53, 1<<53) || g.disjoint(-1<<53, -1<<53) {
		t.Fatal("accepted the integer precision limit")
	}
}

func TestCISBenchmark_GridAssignment(t *testing.T) {
	g := cisSmallGrid{pitch: 4, origins: [3]cisGridOrigin{{30, cisResidual{-.125, .25}, cisResidual{-.25, .125}}}}
	l := cisLine{layout: &cisLayout{raw: "Ā"}, words: []cisWord{{Text: "Ā"}}}
	for _, tc := range []struct {
		edge      float64
		direction int
		width     bool
	}{{29.875, -1, false}, {30.25, 1, false}, {33.75, -1, true}, {34.125, 1, true}} {
		for _, value := range []float64{tc.edge, math.Nextafter(tc.edge, math.Inf(tc.direction))} {
			if tc.width {
				l.words[0].xmin, l.words[0].xmax = 30, value
			} else {
				l.words[0].xmin, l.words[0].xmax = value, value+4
			}
			if _, ok := g.match(l, false); ok != (value == tc.edge) {
				t.Fatal("wrong signed word bound")
			}
		}
	}
	for _, x := range []float64{26, 30 + 4*(1+float64(math.MaxUint32)), math.NaN(), math.Inf(1)} {
		l.words[0].xmin, l.words[0].xmax = x, x+4
		if _, ok := g.match(l, false); ok {
			t.Fatal("invalid grid column")
		}
	}
	l.words[0].xmin, l.words[0].xmax = 30, 34
	g.origins[1] = g.origins[0]
	g.origins[1].x += .125
	if _, ok := g.match(l, false); ok {
		t.Fatal("ambiguous assignment")
	}
}

func TestCISBenchmark_GridAlignedFragments(t *testing.T) {
	in, p := cisFixtureDocument()
	page := &in.BBox[8]
	first := cisFixtureBlock(38, 351, 8, "show")
	second := cisFixtureBlock(58, 350, 8, "dial")
	first.Lines = append(first.Lines, second.Lines...)
	page.Blocks[13] = first
	page.Blocks = append(page.Blocks, cisFixtureBlock(78, 350, 8, `\`))
	if nodes, err := cisBenchmarkPages(in, cisFixtureDigest, p); err == nil || nodes != nil {
		t.Fatal("stale fragment provenance")
	}
	p.gridSHA = cisTestGridHash(
		[8]uint32{9, 17, 13, 0, 0, 0, 2, 4},
		[8]uint32{9, 17, 13, 1, 0, 0, 7, 11},
		[8]uint32{9, 17, 15, 0, 0, 0, 12, 16},
		[8]uint32{10, 0, 0, 0, 0, 0, 0, 2},
		[8]uint32{10, 2, 1, 0, 0, 0, 2, 4},
	)
	if nodes, err := cisBenchmarkPages(in, cisFixtureDigest, p); err != nil || len(nodes) != 1 || nodes[0].Body != cisFixtureBodyText {
		t.Fatalf("aligned fragments changed literal output: %v", err)
	}
	page.Blocks[13].Lines[0], page.Blocks[13].Lines[1] = page.Blocks[13].Lines[1], page.Blocks[13].Lines[0]
	if nodes, err := cisBenchmarkPages(in, cisFixtureDigest, p); err == nil || nodes != nil {
		t.Fatal("reordered fragments")
	}
}

func TestCISBenchmark_EveryGridDrift(t *testing.T) {
	specs := cisKnownBenchmarks()
	if len(specs) < 8 {
		t.Fatalf("known bindings: %d", len(specs))
	}
	for _, spec := range specs {
		t.Run(spec.id, func(t *testing.T) {
			f := spec.profile().text
			checked := 0
			for _, origin := range f.grid.origins {
				if origin.x == 0 {
					continue
				}
				checked++
				for name, delta := range map[string][2]float64{"valid": {0, 0}, "right": {1, 1}, "left": {-1, -1}, "wide": {0, 1}, "narrow": {0, -1}} {
					box := pciBox{xmin: origin.x + delta[0], xmax: origin.x + f.grid.pitch + delta[1], ymin: 100, ymax: 109.189}
					l := cisLine{page: 4, blockSize: 1, fragments: []cisFragment{{0, 0, 1, 1}}, layout: &cisLayout{raw: "  É"}, text: "É", words: []cisWord{{box, "É"}}}
					list := -1
					if err := cisOwnLine(&l, cisStyle{kind: cisLiteral}, &f, cisTableMatch{}, &list); (err == nil) != (name == "valid") {
						t.Errorf("unexpected %s result at %g: %v", name, origin.x, err)
					}
				}
			}
			if checked == 0 {
				t.Error("binding without a grid origin")
			}
		})
	}
}
