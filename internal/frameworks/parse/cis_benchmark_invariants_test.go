package parse

import (
	"reflect"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func TestCISBenchmark_HeadingTableConflict(t *testing.T) {
	for _, wrapped := range []bool{false, true} {
		heading := cisFixtureBlock(30, 50, 14, "1 Branch")
		top := 50.0
		layout := "  Recommendations\n  1 Branch\n  A Blue\n  Page 1"
		if wrapped {
			heading = cisFixtureBlock(30, 50, 14, "1 First", "A Branch")
			top = 66
			layout = "  Recommendations\n  1 First\n  A Branch\n  A Blue\n  Page 1"
		}
		in := PDFInputs{BBox: []pdftext.Page{cisFixturePage(2, cisFixtureBlock(30, 20, 20, "Recommendations"), heading, cisFixtureBlock(30, 90, 10, "A Blue"))}, Layout: []string{layout}}
		f := cisFixtureText()
		if got, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), f); err != nil || len(got) != 1 {
			t.Fatalf("invalid heading fixture: %v", err)
		}
		header := []string{"1", "Branch"}
		if wrapped {
			header[0] = "A"
		}
		f.tables = cisMeasuredSet[cisTableBand]{count: 1, slots: [10]cisTableBand{{page: 2, closed: true, vertical: cisBand{top, 100}, columns: cisBandSet{count: 2, slots: [10]cisBand{{30, 36}, {38, 160}}}, header: header}}}
		if got, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), f); err == nil || err.Error() != "ambiguous benchmark line ownership" || got != nil {
			t.Errorf("wrapped=%v: heading also accepted as table header: %v", wrapped, err)
		}
	}
}

func TestCISBenchmark_CellMidpoint(t *testing.T) {
	for _, delta := range []float64{0, 3, 4, 4.01, 5} {
		for _, reverse := range []bool{false, true} {
			var cols [5][]cisLine
			for i, y := range []float64{100, 100 + delta} {
				if reverse {
					i = 1 - i
				}
				cols[2+i] = []cisLine{{pciBox: pciBox{ymin: y, ymax: y + 10}, text: "☐", page: 8}}
			}
			prior := cisFixturePrior("1", "First (Manual)")
			rules := cisRowRules{rowStartLeft: cisBand{124, 126}, wrapLeft: cisBand{149, 151}, bottom: cisBand{599, 601}, continuation: cisBand{100, 100}, tolerance: 2, checklist: true}
			got, err := cisRowSpans(cols, rules, &prior)
			if (err == nil) != (delta <= 4) || err == nil && (len(got) != 1 || got[0].row.Title != "First") {
				t.Errorf("delta=%v reverse=%v: %v", delta, reverse, err)
			}
		}
	}
}

func TestCISBenchmark_HeaderMidpoint(t *testing.T) {
	for _, delta := range []int{3, 4, 5} {
		pages := cisFixtureChecklist()
		pages[0].Blocks[4] = cisFixtureBlock(430, 76+delta, 10, "No")
		s := cisFixtureSummary()
		s.firstHeader.max = 92
		if _, err := cisReadChecklist(pages, 8, cisFixtureGeometry(), s); (err == nil) != (delta <= 4) {
			t.Errorf("summary header delta=%d: %v", delta, err)
		}
		p := cisFixturePage(2, cisFixtureBlock(30, 100, 10, "Left"), cisFixtureBlock(125, 100+delta, 10, "Right"))
		lines, err := cisPageLines(p, 2, cisFixtureGeometry())
		if err != nil {
			t.Fatal(err)
		}
		if _, err = cisFixtureText().align(lines, "Left Right\nPage 1"); (err == nil) != (delta <= 4) {
			t.Errorf("alignment delta=%d: %v", delta, err)
		}
	}
}

func TestCISBenchmark_FurnitureOverlap(t *testing.T) {
	for _, edge := range []float64{640, 660} {
		in, p := cisFixtureDocument()
		p.geometry.contentY.max = edge
		if got, err := cisBenchmarkPages(in, cisFixtureDigest, p); err == nil || err.Error() != "invalid benchmark page geometry" || got != nil {
			t.Errorf("content overlaps footer at %v: %v", edge, err)
		}
		page := cisFixturePage(2, cisFixtureBlock(30, 20, 20, "Recommendations"), cisFixtureBlock(30, 50, 14, "1 Branch"), cisFixtureBlock(30, 642, 10, "Extra"))
		if got, err := cisReadBody([]pdftext.Page{page}, 2, p.geometry, p.main); err == nil || got != nil {
			t.Errorf("accepted footer prose at %v", edge)
		}
	}
}

func TestCISBenchmark_BandRelations(t *testing.T) {
	_, p := cisFixtureDocument()
	p.text.tables = cisMeasuredSet[cisTableBand]{count: 1, slots: [10]cisTableBand{{page: 9, header: []string{"A", "B"}, vertical: cisBand{100, 200}, columns: cisBandSet{count: 2, slots: [10]cisBand{{30, 90}, {100, 200}}}}}}
	declared := map[string]bool{}
	_, local := cisLocalFixture()
	_, azure := cisAzureSample()
	for i, f := range []cisText{p.text, local, azure} {
		s := []cisSummary{p.summary, cisLocalSummary(), cisLocalSummary()}[i]
		for _, r := range p.geometry.relations(&p.main, &f, &s, &p.regions) {
			if r.set == "" && r.parent == "" {
				t.Errorf("missing relation for %s", r.field)
			}
			declared[r.field] = true
		}
	}
	if !cisVisitBands(reflect.TypeFor[cisProfile](), "", declared) {
		t.Error("invalid band field or undeclared band")
	}
	if len(declared) != 0 {
		t.Errorf("stale relations %v", declared)
	}
}

func TestCISBenchmark_ParentBands(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*cisProfile)
	}{
		{"header touches content", func(p *cisProfile) { p.geometry.headerY.max = p.geometry.contentY.min }},
		{"header above page", func(p *cisProfile) { p.geometry.headerY.min = -1 }},
		{"footer below page", func(p *cisProfile) { p.geometry.footerY.max = p.geometry.height + 1 }},
		{"heading outside content", func(p *cisProfile) { p.main.left.min = p.geometry.contentX.min - 1 }},
		{"summary outside content", func(p *cisProfile) { p.summary.no.max = p.geometry.contentX.max + 1 }},
		{"mapping outside content", func(p *cisProfile) { p.text.mapping.columns.slots[4].max = p.geometry.contentX.max + 1 }},
		{"table outside content", func(p *cisProfile) {
			p.text.tables = cisMeasuredSet[cisTableBand]{count: 1, slots: [10]cisTableBand{{page: 9, header: []string{"A", "B"}, vertical: cisBand{610, 630}, columns: cisBandSet{count: 2, slots: [10]cisBand{{30, 90}, {100, 200}}}}}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in, p := cisFixtureDocument()
			tc.change(&p)
			in.Layout[0] = "\t"
			if got, err := cisBenchmarkPages(in, cisFixtureDigest, p); err == nil || err.Error() == "invalid benchmark layout character" || got != nil {
				t.Fatalf("accepted profile: %v", err)
			}
		})
	}
}

func TestCISBenchmark_AdjacentLayoutOwners(t *testing.T) {
	for _, delta := range []int{0, 1, 2, 3, 4, 5} {
		page := cisFixturePage(2, cisFixtureBlock(30, 100, 10, "Left"), cisFixtureBlock(125, 100+delta, 10, "Right"))
		lines, err := cisPageLines(page, 2, cisFixtureGeometry())
		if err != nil {
			t.Fatal(err)
		}
		if got, err := cisFixtureText().align(lines, "Left\nRight\nPage 1"); (err == nil) != (delta > 4) || err == nil && len(got) != 2 {
			t.Errorf("adjacent baseline with delta %d: %v", delta, err)
		}
	}
}

func cisVisitBands(typ reflect.Type, path string, declared map[string]bool) bool {
	return cisInspectBand(typ, path, declared, false)
}

func cisInspectBand(typ reflect.Type, path string, declared map[string]bool, indirect bool) bool {
	switch typ {
	case reflect.TypeFor[cisBand](), reflect.TypeFor[cisBandSet]():
		if indirect || !declared[path] {
			return false
		}
		delete(declared, path)
		return true
	case reflect.TypeFor[cisMeasuredSet[cisTableBand]]():
		return cisInspectBand(reflect.TypeFor[cisTableBand](), path, declared, indirect)
	}
	switch typ.Kind() {
	case reflect.Map:
		return cisInspectBand(typ.Key(), path+"[key]", declared, true) && cisInspectBand(typ.Elem(), path, declared, true)
	case reflect.Array, reflect.Slice, reflect.Pointer:
		return cisInspectBand(typ.Elem(), path, declared, true)
	case reflect.Struct:
		for i := range typ.NumField() {
			field := typ.Field(i)
			name := field.Name
			if path != "" {
				name = path + "." + name
			}
			if !cisInspectBand(field.Type, name, declared, indirect) {
				return false
			}
		}
	}
	return true
}

func TestCISBenchmark_IndirectBands(t *testing.T) {
	for _, typ := range []reflect.Type{
		reflect.TypeFor[map[string]cisBand](), reflect.TypeFor[map[cisBand]string](), reflect.TypeFor[map[string][]*cisBand](), reflect.TypeFor[[]cisBand](), reflect.TypeFor[*cisBand](), reflect.TypeFor[[][2]cisBand](), reflect.TypeFor[[2]*cisBand](),
	} {
		if cisVisitBands(typ, "bad", map[string]bool{"bad": true}) {
			t.Errorf("accepted indirect %s", typ)
		}
	}
}

func TestCISBenchmark_WrappedIndirectBands(t *testing.T) {
	type holder struct{ Band cisBand }
	for _, typ := range []reflect.Type{reflect.TypeFor[map[string]holder](), reflect.TypeFor[map[holder]string](), reflect.TypeFor[[]struct{ Band cisBandSet }](), reflect.TypeFor[*struct{ Band cisMeasuredSet[cisTableBand] }](), reflect.TypeFor[[]holder](), reflect.TypeFor[*holder](), reflect.TypeFor[[2]cisBand](), reflect.TypeFor[struct{ band [2]cisBand }]()} {
		if cisVisitBands(typ, "bad", map[string]bool{"bad": true, "bad.Band": true, "bad.band": true, "bad.Band.vertical": true, "bad.Band.columns": true, "bad[key].Band": true}) {
			t.Errorf("accepted %s", typ)
		}
	}
}

func TestCISBenchmark_ZeroLabelWidthSet(t *testing.T) {
	in, p := cisFixtureDocument()
	p.main.labelWidths = cisBandSet{}
	if nodes, err := cisBenchmarkPages(in, cisFixtureDigest, p); err == nil || nodes != nil {
		t.Fatal("accepted all-zero label widths")
	}
}

func TestCISBenchmark_BaselineOrder(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		blocks := []pdftext.Block{cisFixtureBlock(30, 100, 10, "First"), cisFixtureBlock(125, 99, 24, "Second")}
		if reverse {
			blocks[0], blocks[1] = blocks[1], blocks[0]
		}
		lines, err := cisPageLines(cisFixturePage(2, blocks...), 2, cisFixtureGeometry())
		if err != nil {
			t.Fatal(err)
		}
		if lines[0].text != "First" || lines[1].text != "Second" {
			t.Errorf("reverse=%v: BBox top edge won over baseline", reverse)
		}
		for _, raw := range []string{"First\nSecond\nPage 1", "Second\nFirst\nPage 1"} {
			valid := raw[0] == 'F'
			input := []cisLine{lines[1], lines[0]}
			got, err := cisFixtureText().align(input, raw)
			if (err == nil) != valid || valid && (len(got) != 2 || got[0].text != "First") {
				t.Errorf("reverse=%v valid=%v: %v", reverse, valid, err)
			}
		}
	}
	lines, err := cisPageLines(cisFixturePage(2, cisFixtureBlock(125, 99, 12, "Right"), cisFixtureBlock(30, 100, 10, "Left")), 2, cisFixtureGeometry())
	if err != nil || lines[0].text != "Left" {
		t.Errorf("equal baseline ignored left edge: %v", err)
	}
}

func TestCISBenchmark_MeasuredSet(t *testing.T) {
	for _, tc := range []struct {
		name  string
		count int
		slots [10]cisBand
		valid bool
	}{
		{"all zero", 1, [10]cisBand{}, false},
		{"zero count", 0, [10]cisBand{{20, 90}}, false},
		{"over capacity", 11, [10]cisBand{{20, 90}}, false},
		{"missing final band", 2, [10]cisBand{{20, 90}}, false},
		{"hole", 3, [10]cisBand{{20, 90}, {}, {110, 130}}, false},
		{"inverted", 1, [10]cisBand{{90, 20}}, false},
		{"past count", 1, [10]cisBand{{20, 90}, {100, 130}}, false},
		{"last past count", 1, [10]cisBand{0: {20, 90}, 9: {110, 130}}, false},
		{"valid", 2, [10]cisBand{{20, 90}, {100, 130}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, p := cisFixtureDocument()
			p.main.labelWidths = cisBandSet{count: tc.count, slots: tc.slots}
			if err := p.geometry.validate(&p.main, &p.text, &p.summary, &p.regions); (err == nil) != tc.valid {
				t.Fatalf("measured set: %v", err)
			}
		})
	}
}

func TestCISBenchmark_MeasuredArity(t *testing.T) {
	for _, name := range []string{"heights", "mapping", "history", "intro", "auxiliary", "unused table"} {
		t.Run(name, func(t *testing.T) {
			_, p := cisFixtureDocument()
			switch name {
			case "heights":
				p.main.heights = cisBandSet{}
			case "mapping":
				p.text.mapping.columns.count = 4
				p.text.mapping.columns.slots[4] = cisBand{}
			case "history":
				p.regions.historyColumns.count = 2
				p.regions.historyColumns.slots[2] = cisBand{}
			case "intro":
				p.regions.introTop.count = 3
				p.regions.introTop.slots[3] = cisBand{}
			case "auxiliary":
				p.text.tables.count = 1
				p.text.tables.slots[0] = cisTableBand{page: 9, vertical: cisBand{50, 90}, header: []string{"Blue", "Green"}, columns: cisBandSet{count: 1, slots: [10]cisBand{{30, 70}, {80, 100}}}}
			case "unused table":
				p.text.tables.slots[9].vertical = cisBand{10, 20}
			}
			if err := p.geometry.validate(&p.main, &p.text, &p.summary, &p.regions); err == nil {
				t.Fatal("accepted invalid measured arity")
			}
		})
	}
}
