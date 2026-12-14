package parse

import (
	"math"
	"strings"
	"testing"
)

func TestCISBenchmark_AzureStorageChecklist(t *testing.T) {
	s := cisAzureStorage201().summary
	for _, tc := range []struct {
		what string
		ok   bool
	}{{"valid", true}, {"not wrapped", false}, {"different tokens", false}, {"different page", false}, {"blank", false}, {"stray mark", false}, {"below", false}, {"above", false}, {"no mark", false}} {
		for edge := range 4 {
			l := cisLine{page: 290, layout: &cisLayout{raw: "1 Blue ☐ ☐"}, words: []cisWord{{pciBox{76.224, 106, 109.608, 116}, "1"}, {pciBox{160.46, 100, 470.156, 111}, "Blue"}, {pciBox{480.58, 106, 501.988, 116}, "☐"}, {pciBox{515.86, 106, 533.92, 116}, "☐"}}}
			r := cisLine{page: 290, layout: &cisLayout{raw: "(Manual)", order: 1}, words: []cisWord{{pciBox{160.46, 111.4, 230, 122}, "(Manual)"}}}
			lines := []cisLine{l, r}
			switch tc.what {
			case "not wrapped":
				lines = lines[:1]
				l.words[1].Text = "Blue (Manual)"
				l.words[1].ymax = 122
				cisAzureChecklistTokens(&lines[0])
			case "different tokens":
				l.layout.raw = "1 Bl ue ☐ ☐"
			case "different page":
				lines[1].page++
			case "blank":
				r.layout.blanks = 1
			case "stray mark":
				l.words[2].Text = "●"
				l.layout.raw = "1 Blue ● ☐"
			case "above":
				l.words[edge].xmax = math.Nextafter(l.words[edge].xmax, math.Inf(1))
			case "below":
				l.words[edge].xmin = math.Nextafter(l.words[edge].xmin, 0)
			case "no mark":
				lines[0].words = lines[0].words[:2]
				l.layout.raw = "1 Blue"
			}
			got, err := s.rows(lines, 90, nil)
			if (err == nil) != tc.ok || err == nil && (len(got) != 1 || got[0].row.Title != "Blue") {
				t.Errorf("%s column %d: %v", tc.what, edge, err)
			}
		}
	}
}

func cisStorageProjection(f cisText, page, index int, deviation float64, wordOnly bool) *cisProjection {
	f.mapping.layoutColumns.count = 5
	for i := 2; i < 5; i++ {
		x := float64(90 + 10*i)
		f.mapping.layoutColumns.slots[i] = cisBand{x, x}
	}
	v := cisComputeSample(page, index, 1, pciBox{90, 0, 115, 2 * (6 - deviation)}, "v7")
	if wordOnly {
		v.ymax = 12
	}
	control := cisComputeSample(page, index, 2, pciBox{160, 0, 210, 12}, "Pine")
	return f.projectCandidate([]cisLine{v, control}, cisBand{0, 12}, []cisLayout{{physical: index, raw: "     v7         Pine"}})
}

func TestCISBenchmark_AzureStorageSingleLimit(t *testing.T) {
	const ordinary = 2.6999999999999886
	const upper = 2.7000000000000455
	f := cisAzureStorage201().text
	for _, onlyWord := range []bool{false, true} {
		for _, d := range []float64{math.Nextafter(ordinary, 0), ordinary, math.Nextafter(ordinary, 3), math.Nextafter(upper, 0), upper, math.Nextafter(upper, 3)} {
			p := cisStorageProjection(f, 56, 31, d, onlyWord)
			if (p != nil) != (d <= upper) || p != nil && (p.line.layout.overOrdinary != (d > ordinary) || p.line.layout.raw != "     v7         Pine") {
				t.Errorf("deviation %g, word=%v", d, onlyWord)
			}
			for _, other := range []cisText{cisAzureCompute201().text, cisAzureDatabase201().text, cisGCPFoundation501().text, cisOCIFoundations312().text} {
				if (cisStorageProjection(other, 56, 31, d, onlyWord) != nil) != (d <= other.baseline) || cisStorageProjection(other, 56, 31, math.Nextafter(other.baseline, 3), onlyWord) != nil {
					t.Errorf("leaked limit %g", d)
				}
				other.mapping.singleTolerance = upper
				if other.mapping.validLocal(other) {
					t.Error("allowed unmarked limit in another edition")
				}
			}
		}
	}
	a := cisStorageProjection(f, 56, 31, upper, false)
	b := cisStorageProjection(f, 158, 24, upper, true)
	if a == nil || b == nil {
		t.Fatal("missing single-line candidates")
	}
	for i, lines := range [][]cisLine{{a.line, b.line}, {a.line}, {b.line, a.line}, {a.line, b.line, b.line}, {b.line}} {
		if cisStorageUnmarked([][]cisLine{lines}) != (i == 0) {
			t.Errorf("inventory %d", i)
		}
	}
	b.line.layout.physical++
	if cisStorageUnmarked([][]cisLine{{a.line, b.line}}) {
		t.Error("moved witness")
	}
}

func cisStorageRows() []cisRowSpan {
	rows := make([]cisRowSpan, 2)
	for i, v := range []string{"v8", "v7"} {
		rows[i].values[0] = []cisRowValue{{v, 42}}
		rows[i].values[1] = []cisRowValue{{"Leaf", 42}}
	}
	rows[0].values[2] = []cisRowValue{{"●", 42}}
	rows[0].values[4] = []cisRowValue{{"●", 42}}
	return rows
}

func TestCISBenchmark_AzureStorageMapping(t *testing.T) {
	for _, what := range []string{"valid", "missing", "extra", "version", "order", "page", "mark page", "duplicate", "empty control"} {
		rows := cisStorageRows()
		switch what {
		case "missing":
			rows = rows[:1]
		case "extra":
			rows = append(rows, rows[0])
		case "version":
			rows[0].values[0][0].text = "v9"
		case "order":
			rows[0], rows[1] = rows[1], rows[0]
		case "page":
			rows[1].values[1][0].page++
		case "mark page":
			rows[0].values[4][0].page++
		case "duplicate":
			rows[0].values[0] = append(rows[0].values[0], rows[0].values[0][0])
		case "empty control":
			rows[0].values[1] = nil
		}
		groups, ok := cisStorageMembership(rows, 42)
		if ok != (what == "valid") || ok && groups != [8]bool{true, false, true, false, false, false, false, true} {
			t.Errorf("%s groups %v", what, groups)
		}
	}
}

func TestCISBenchmark_AzureStorageLayoutColumns(t *testing.T) {
	m := cisAzureStorage201().text.mapping
	m.layoutColumns.count = 5
	for i := 2; i < 5; i++ {
		x := float64(i * 50)
		m.layoutColumns.slots[i] = cisBand{x, x}
	}
	for col, b := range []cisBand{{5, 7}, {16, 87}} {
		for _, n := range []int{int(b.min) - 1, int(b.min), int(b.min) + 1, int(b.max), int(b.max) + 1} {
			cells, ok := m.slots(strings.Repeat(" ", n) + "A")
			if ok != b.has(float64(n)) || ok && cells[col] != "A" {
				t.Errorf("slot %d at %d", col, n)
			}
		}
	}
}

func TestCISBenchmark_AzureStorageUnmarkedShape(t *testing.T) {
	f := cisAzureStorage201().text
	f.mapping.layoutColumns.count = 5
	for i := 2; i < 5; i++ {
		x := float64(90 + 10*i)
		f.mapping.layoutColumns.slots[i] = cisBand{x, x}
	}
	const limit = 2.7000000000000455
	version := cisComputeSample(56, 31, 1, pciBox{90, 0, 115, 2 * (6 - limit)}, "v7")
	control := cisComputeSample(56, 31, 2, pciBox{160, 0, 210, 12}, "Pine")
	mark := cisComputeSample(56, 31, 3, pciBox{437, 0, 448, 12}, "●")
	raw := "     v7         Pine"
	if _, err := f.alignLines([]cisLine{version, control}, []cisLayout{{raw: raw}}); err == nil {
		t.Fatal("accepted outside Controls data")
	}
	for _, tc := range []struct {
		slots string
		cells []cisLine
	}{
		{raw + strings.Repeat(" ", 110-len(raw)) + "●", []cisLine{version, control, mark}},
		{"     v7" + strings.Repeat(" ", 103) + "●", []cisLine{version, mark}},
		{"     v7        Pine", []cisLine{version, control}},
		{"     v7", []cisLine{version, control}},
		{"                Pine", []cisLine{version, control}},
	} {
		if f.projectCandidate(tc.cells, cisBand{0, 12}, []cisLayout{{raw: tc.slots}}) != nil {
			t.Errorf("accepted shape %q", tc.slots)
		}
	}
}

func TestCISBenchmark_UnmarkedControlsByEdition(t *testing.T) {
	for _, tc := range []struct {
		name    string
		profile func() cisProfile
		limit   float64
	}{
		{"AWS", cisAWSFoundations710, 4.2374999999999545}, {"Azure", cisAzureFoundations700, 4.177500000000009}, {"AI ML", cisAzureAIML100, 4.177500000000009}, {"Storage", cisAzureStorage201, 2.7000000000000455},
		{"GCP", cisGCPFoundation501, 0}, {"OCI", cisOCIFoundations312, 0}, {"Compute", cisAzureCompute201, 0}, {"Database", cisAzureDatabase201, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := tc.profile().text
			if f.unmarkedOverride() != (tc.limit > 0) || f.mapping.singleTolerance != tc.limit || !f.mapping.validLocal(f) {
				t.Fatal("wrong single-line limit")
			}
			f.mapping.singleTolerance = 0
			if tc.limit == 0 {
				f.mapping.singleTolerance = 2.7000000000000455
			}
			if f.mapping.validLocal(f) {
				t.Fatal("accepted foreign single-line limit")
			}
		})
	}
}
