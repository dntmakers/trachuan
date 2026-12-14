package parse

import (
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func cisPathFixture(version float64) (PDFInputs, cisText) {
	in, f := cisLocalFixture()
	f.baseline = 0.5
	f.proseHeight = cisBand{9, 13}
	m := &f.mapping
	m.gaps.slots[0] = cisBand{0.25, 1}
	m.centerTolerance = 2
	m.containmentTolerance = 0
	m.splitTolerance = 4
	m.adjacentMinimum = 5
	p := &in.BBox[1]
	p.Blocks = p.Blocks[:16:16]
	add := func(x int, top, bottom float64, value string) {
		b := cisFixtureBlock(x, 280, 10, value)
		for j := range b.Lines[0].Words {
			w := &b.Lines[0].Words[j]
			w.YMin = strconv.FormatFloat(top+180, 'f', -1, 64)
			w.YMax = strconv.FormatFloat(bottom+180, 'f', -1, 64)
		}
		p.Blocks = append(p.Blocks, b)
	}
	add(125, 100, 112, "Dial")
	add(315, 107.15, 118.15, "X")
	add(45, version, version+11, "v8")
	add(125, 112.5, 125.5, "Blue")
	p.Blocks = append(p.Blocks, cisFixtureBlock(420, 650, 10, "Page 2"))
	prefix, _, _ := strings.Cut(in.Layout[1], "            Round")
	in.Layout[1] = prefix + "            Dial\n                               X\n    v8\n            Blue\n  Page 2"
	return in, f
}

func TestCISBenchmark_CompletePartition(t *testing.T) {
	for _, tc := range []struct {
		name    string
		version float64
		split   bool
		valid   bool
	}{
		{"split survives following version", 107.25, true, true},
		{"adjacency boundary", 108.15, true, true},
		{"two complete paths", 108.25, false, false},
		{"separate survives", 108.25, false, true},
		{"no complete path", 107.25, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in, f := cisPathFixture(tc.version)
			if tc.name == "separate survives" || tc.name == "no complete path" {
				f.mapping.splitTolerance = 3
			}
			m := cisFixtureMain()
			m.heights.slots[0].min = 14
			m.labelHeight = f.proseHeight
			got, err := cisReadFields(in, 2, cisFixtureGeometry(), m, f)
			if !tc.valid {
				if err == nil || got != nil {
					t.Fatal("accepted a nonunique partition")
				}
				return
			}
			if err != nil || len(got) != 1 || !strings.HasSuffix(got[0].Body, "          Dial\n                             X\n  v8\n          Blue") {
				t.Fatalf("lost the only complete partition: %v", err)
			}
			pages, err := f.documentPages(in, 2, cisFixtureGeometry(), 2, 4, m)
			if err != nil {
				t.Fatal(err)
			}
			last := pages[1]
			line := last[len(last)-3]
			if (line.layout.second != nil) != tc.split {
				t.Fatal("wrong path selected")
			}
		})
	}
}

func TestCISBenchmark_CandidateReadOnly(t *testing.T) {
	f := cisFixtureText()
	pg := cisFixturePage(2, cisFixtureBlock(45, 101, 10, "v8"), cisFixtureBlock(125, 100, 10, "blue"))
	lines, err := cisPageLines(pg, 2, cisFixtureGeometry())
	if err != nil {
		t.Fatal(err)
	}
	slices.Reverse(lines)
	before := slices.Clone(lines)
	raw := []cisLayout{{raw: cisControlText}}
	saved := slices.Clone(raw)
	if f.projectCandidate(lines, cisBand{100, 111}, raw) == nil {
		t.Fatal("invalid fixture")
	}
	if !reflect.DeepEqual(lines, before) || !reflect.DeepEqual(raw, saved) {
		t.Fatal("candidate changed source order or layout")
	}
}

func TestCISBenchmark_AdjacentLimit(t *testing.T) {
	f := cisFixtureText()
	f.baseline = 1
	for _, d := range []float64{1, math.Nextafter(1, math.Inf(1))} {
		a := []cisLine{{pciBox: pciBox{ymin: 0, ymax: 2 * (2 - d)}}}
		b := []cisLine{{pciBox: pciBox{ymin: 2, ymax: 4}}}
		shared := cisBand{0, 4}
		if (f.common(a, shared) && f.common(b, shared)) != (d == 1) {
			t.Fatal("inclusive adjacency bound changed")
		}
	}
}

func TestCISBenchmark_PathBoundaries(t *testing.T) {
	for _, test := range []struct {
		name                 string
		before, after, limit float64
		want                 int
	}{
		{"header suppresses separate", 99, 120, 1, 2},
		{"footer suppresses separate", 80, 102.75, 1, 2},
		{"both boundaries", 99, 102.75, 1, 2},
		{"two", 80, 120, 1, 0},
		{"separate", 80, 120, 0.5, 1},
		{"none at header", 99, 120, 0.5, 0},
		{"none at footer", 80, 102.75, 0.5, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := cisFixtureText()
			f.mapping.pageLocal = true
			f.baseline = 0.625
			f.mapping.splitTolerance = test.limit
			f.mapping.centerTolerance = 2
			f.mapping.containmentTolerance = 2
			f.mapping.gaps = cisLocalSummary().gaps
			line := func(x, y float64, value string) cisLine {
				b := pciBox{xmin: x, xmax: x + 4, ymin: y, ymax: y + 1}
				return cisLine{pciBox: b, text: value, page: 2, words: []cisWord{{pciBox: b, Text: value}}}
			}
			head := line(125, test.before, "Head")
			before := cisBaseline{[]cisLine{head}, cisBand{head.ymin, head.ymax}}
			header := []cisTableLine{{boxes: [5]pciBox{head.pciBox}}}
			boxes := []cisLine{line(45, 100.125, "v8"), line(125, 100.125, "blue"), line(315, 101.625, "X"), line(420, test.after, "End")}
			raw := []cisLayout{{raw: cisControlText}, {raw: strings.Repeat(" ", 31) + "X"}, {raw: "End"}}
			original, originalLayout := slices.Clone(boxes), slices.Clone(raw)
			f.proseHeight = cisBand{1, 12}
			planner := cisControlPlanner{cisText: f, main: cisFixtureMain(), geometry: cisFixtureGeometry()}
			plan, rows, err := planner.controlPlan(boxes, raw, before, header)
			if !reflect.DeepEqual(boxes, original) || !reflect.DeepEqual(raw, originalLayout) {
				t.Fatal("partition exploration modified input")
			}
			if test.want == 0 {
				if err == nil || plan != nil || rows != nil {
					t.Fatal("invalid partition accepted")
				}
				return
			}
			if err != nil || len(rows) != 1 || len(plan) != 2 || plan[0].used != test.want {
				t.Fatalf("incorrect complete partition: %v", err)
			}
		})
	}
}

func TestCISBenchmark_PartitionChain(t *testing.T) {
	const count = 1024
	_, f := cisPathFixture(107.25)
	f.mapping.layoutColumns = cisFixtureText().mapping.layoutColumns
	line := func(x, y, height float64, value string) cisLine {
		b := pciBox{xmin: x, xmax: x + 4, ymin: y, ymax: y + height}
		return cisLine{pciBox: b, text: value, words: []cisWord{{pciBox: b, Text: value}}, page: 2}
	}
	top := line(125, 70, 10, "Head")
	header := []cisTableLine{{boxes: [5]pciBox{top.pciBox}}}
	prior := cisBaseline{[]cisLine{top}, cisBand{70, 80}}
	for _, ambiguous := range []bool{false, true} {
		var boxes []cisLine
		var raw []cisLayout
		for i := range count {
			y := 100 + float64(i)*36
			offset := 7.25
			if ambiguous {
				offset = 8.25
			}
			boxes = append(boxes, line(125, y, 12, "Dial"), line(315, y+7.15, 11, "X"), line(45, y+offset, 11, "v8"), line(125, y+12.5, 13, "Blue"))
			raw = append(raw, cisLayout{raw: "            Dial", blanks: 1}, cisLayout{raw: strings.Repeat(" ", 31) + "X"}, cisLayout{raw: "    v8"}, cisLayout{raw: "            Blue"})
		}
		boxes = append(boxes, line(420, 100+count*36, 10, "End"))
		raw = append(raw, cisLayout{raw: "End"})
		g := cisFixtureGeometry()
		g.contentY.max = 100 + count*36
		m := cisFixtureMain()
		m.heights.slots[0].min = 14
		m.labelHeight = f.proseHeight
		planner := cisControlPlanner{cisText: f, main: m, geometry: g}
		plan, rows, err := planner.controlPlan(boxes, raw, prior, header)
		if ambiguous {
			if err == nil || plan != nil || rows != nil {
				t.Fatal("accepted competing paths after convergence")
			}
			continue
		}
		if err != nil || len(rows) != count || len(plan) != 4*count {
			t.Fatalf("lost a complete partition in a long chain: %v", err)
		}
		for i := range count {
			if plan[4*i].used != 2 || plan[4*i+2].used != 1 || plan[4*i+3].used != 1 {
				t.Fatal("incorrect path reconstruction")
			}
		}
	}
}

func TestCISBenchmark_CompletePartitionStyle(t *testing.T) {
	for _, tc := range []struct {
		name       string
		markHeight int
		valid      bool
	}{{"literal marks", 8, true}, {"prose marks", 10, false}, {"unknown marks", 6, false}, {"heading marks", 14, false}, {"label straddle", 12, true}} {
		t.Run(tc.name, func(t *testing.T) {
			in, f := cisLocalFixture()
			f.baseline = 0.5
			f.mapping.splitTolerance = 3
			f.mapping.centerTolerance = 4
			p := &in.BBox[1]
			p.Blocks[18] = cisFixtureBlock(315, 299-tc.markHeight/2, tc.markHeight, "X")
			p.Blocks[19] = cisFixtureBlock(415, 299-tc.markHeight/2, tc.markHeight, "X")
			in.Layout[1] = strings.Replace(in.Layout[1], cisSingleControl, cisSplitControl, 1)
			got, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), f)
			if !tc.valid {
				if err == nil || got != nil {
					t.Fatal("invalid or ambiguous style accepted")
				}
				return
			}
			if err != nil || len(got) != 1 || !strings.Contains(got[0].Body, cisControlText[2:]+"\n"+cisControlMarks[2:]) {
				t.Fatalf("rejected the sole style-valid partition: %v", err)
			}
			pages, err := f.documentPages(in, 2, cisFixtureGeometry(), 2, 4, cisFixtureMain())
			if err != nil {
				t.Fatal(err)
			}
			data := pages[1]
			control, marks := data[len(data)-3], data[len(data)-2]
			if control.layout.second != nil || control.role != cisRowCell || marks.role != cisRowCell || control.kind != cisMappingRow || marks.kind != cisMappingRow || marks.style.kind == cisLiteral != (tc.markHeight == 8) {
				t.Fatal("lost table ownership or style")
			}
		})
	}
}

func TestCISBenchmark_CandidateFinalChecks(t *testing.T) {
	for _, name := range []string{"split", "mixed style", "heading", "outside content", "heading block", "margin", "page number", "literal owner"} {
		t.Run(name, func(t *testing.T) {
			f := cisFixtureText()
			f.baseline = 0.5
			f.mapping.splitTolerance = 4
			f.mapping.pageLocal = true
			planner := cisControlPlanner{cisText: f, main: cisFixtureMain(), geometry: cisFixtureGeometry()}
			line := func(x, y, h float64, text string) cisLine {
				b := pciBox{xmin: x, xmax: x + 4, ymin: y, ymax: y + h}
				return cisLine{pciBox: b, words: []cisWord{{pciBox: b, Text: text}}, text: text, block: 2, page: 3}
			}
			cells := []cisLine{line(125, 292, 10, "blue"), line(315, 294, 10, "X")}
			raw := []cisLayout{{raw: "            blue", physical: 4, order: 3}, {raw: strings.Repeat(" ", 31) + "X", physical: 5, order: 4}}
			switch name {
			case "mixed style":
				cells[1] = line(315, 295, 8, "X")
			case "heading":
				cells[0] = line(125, 292, 14, "blue")
				cells[1] = line(315, 294, 14, "X")
			case "outside content":
				planner.geometry.contentX.max = 316
			case "heading block":
				planner.heading = &cisLine{block: 2}
			case "margin":
				planner.margin = 13
			case "page number":
				cells[0] = line(125, 292, 10, "Page")
				cells[1] = line(315, 294, 10, "3")
				planner.mapping.mark = '3'
				raw[0].raw = "            Page"
				raw[1].raw = strings.Repeat(" ", 31) + "3"
			case "literal owner":
				planner.aws = true
				cells[0].page = 304
				cells[0].block = 15
				cells[0].index = 1
				cells[1].page = 304
			}
			before := slices.Clone(cells)
			for i := range before {
				before[i].words = slices.Clone(cells[i].words)
			}
			layouts := slices.Clone(raw)
			span := cisBand{min(cells[0].ymin, cells[1].ymin), max(cells[0].ymax, cells[1].ymax)}
			got := planner.candidate(cells, span, raw)
			if !reflect.DeepEqual(before, cells) || !reflect.DeepEqual(layouts, raw) {
				t.Fatal("candidate validation mutated source")
			}
			if (got != nil) != (name == "split") {
				t.Fatal("wrong candidate admission")
			}
			if got != nil && (got.role != cisRowCell || got.kind != cisMappingRow || got.mappingCell == nil || got.layout.second == nil || got.layout.physical != 4 || got.layout.second.physical != 5) {
				t.Fatal("selection lost verified ownership or layout")
			}
		})
	}
}
