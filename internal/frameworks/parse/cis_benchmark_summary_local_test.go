package parse

import (
	"slices"
	"strings"
	"testing"
)

func cisLocalSummary() cisSummary {
	s := cisFixtureSummary()
	s.pageLocal = true
	s.headerTolerance, s.containmentTolerance = 2, 2
	s.rowStartLeft, s.wrapLeft, s.bottom, s.continuation = cisBand{}, cisBand{}, cisBand{}, cisBand{}
	s.wrapGap = 0
	s.gaps = cisBandSet{count: 2, slots: [10]cisBand{{2, 4}, {18, 22}}}
	return s
}

func cisLocalChecklist(t *testing.T, wrap, start int) [][]cisLine {
	t.Helper()
	p := cisFixtureChecklist()
	y := 110 + start
	p[0].Blocks[7] = cisFixtureBlock(95, y, 10, "Clock dial")
	p[0].Blocks[7].Lines = append(p[0].Blocks[7].Lines, cisFixtureBlock(95, y+10+wrap, 10, "2.7 positions (Automated)").Lines...)
	for j, x := range []int{34, 380, 430} {
		p[0].Blocks[8+j] = cisFixtureBlock(x, y+5+wrap/2, 10, []string{"1.1", "☐", "☐"}[j])
	}
	pages, err := cisFixtureAligned(p, 8, cisFixtureGeometry())
	if err != nil {
		t.Fatal(err)
	}
	for i := range pages[0] {
		if pages[0][i].text == "Clock dial" {
			pages[0][i].layout.blanks = 1
		}
	}
	return pages
}

func TestCISBenchmark_SummaryLocal(t *testing.T) {
	for _, test := range []struct {
		name        string
		wrap, start int
		valid       bool
	}{
		{"equal left edges", 2, 20, true}, {"lower edges", 2, 18, true}, {"upper edges", 4, 22, true}, {"wrap below", 1, 20, false}, {"wrap above", 5, 20, false}, {"start below", 2, 17, false}, {"start above", 2, 23, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			rows, err := cisChecklist(cisLocalChecklist(t, test.wrap, test.start), cisFixtureGeometry(), cisLocalSummary())
			if !test.valid {
				if err == nil || rows != nil {
					t.Fatal("unmeasured gap accepted")
				}
				return
			}
			if err != nil || len(rows) != 3 || rows[1].ID != "1.1" || rows[1].Title != "Clock dial 2.7 positions" || rows[1].Assessment != "Automated" {
				t.Fatalf("lost centered cells or numeric title: %v", err)
			}
		})
	}
}

func TestCISBenchmark_SummaryLocalRejects(t *testing.T) {
	for _, name := range []string{"no separator", "extra separator", "missing header", "missing first id", "split before id", "split after id", "touch", "cross", "off center", "non-title blank"} {
		t.Run(name, func(t *testing.T) {
			pages := cisLocalChecklist(t, 2, 20)
			s := cisLocalSummary()
			a := pages[0]
			i := slices.IndexFunc(a, func(l cisLine) bool { return l.text == "Clock dial" })
			if i < 1 {
				t.Fatal("fixture")
			}
			switch name {
			case "no separator":
				a[i].layout.blanks = 0
			case "extra separator":
				a[i+2].layout.blanks = 1
			case "missing header":
				pages[1] = pages[1][1:]
			case "missing first id":
				a[i-1].words = a[i-1].words[1:]
			case "split before id", "split after id":
				k := i + 1
				if name == "split after id" {
					k++
				}
				pages[1] = slices.Insert(pages[1], len(pages[1]), a[k:]...)
				pages[0] = a[:k]
			case "touch", "cross", "off center":
				w := &a[i+1].words[1]
				w.ymin = 120
				if name == "cross" {
					w.ymin--
				}
				if name == "off center" {
					w.ymin = 132
					w.ymax = 142
				} else {
					s.centerTolerance = 30
				}
			case "non-title blank":
				a[i+1].layout.blanks = 1
			}
			if got, err := cisChecklist(pages, cisFixtureGeometry(), s); err == nil || got != nil || strings.Contains(err.Error(), "Clock") {
				t.Fatalf("accepted invalid row or disclosed text: %v", err)
			}
		})
	}
}

func TestCISBenchmark_SummaryLocalGeometry(t *testing.T) {
	g := cisFixtureGeometry()
	for _, kind := range []string{"valid", "empty", "inverted", "touching", "extra", "mixed", "legacy with gaps"} {
		t.Run(kind, func(t *testing.T) {
			s := cisLocalSummary()
			switch kind {
			case "empty":
				s.gaps = cisBandSet{}
			case "inverted":
				s.gaps.slots[0] = cisBand{4, 2}
			case "touching":
				s.gaps.slots[1].min = s.gaps.slots[0].max
			case "extra":
				s.gaps.slots[2] = cisBand{50, 60}
			case "mixed":
				s.wrapGap = 3
			case "legacy with gaps":
				legacy := cisFixtureSummary()
				legacy.gaps = s.gaps
				s = legacy
			}
			if err := g.validate(nil, nil, &s, nil); (kind == "valid") != (err == nil) {
				t.Fatalf("invalid profile validation: %v", err)
			}
		})
	}
}

func TestCISBenchmark_LocalEdition(t *testing.T) {
	p := cisGCPFoundation501()
	if !p.summary.pageLocal || !p.text.mapping.pageLocal || p.text.mapping.mark != '\u25cf' || p.text.mapping.gaps == p.summary.gaps {
		t.Fatal("missing independent page-local measurements")
	}
	if err := p.geometry.validate(&p.main, &p.text, &p.summary, &p.regions); err != nil {
		t.Fatal(err)
	}
	if p.regions.main <= p.regions.overview || p.regions.summary <= p.regions.main || p.regions.appendices[0] <= p.regions.summary || p.regions.pages < p.regions.history {
		t.Fatal("incomplete region profile")
	}
	if len(p.exceptions.omissions) != 0 || len(p.exceptions.gaps) != 0 {
		t.Fatal("unapproved inventory exceptions")
	}
}
