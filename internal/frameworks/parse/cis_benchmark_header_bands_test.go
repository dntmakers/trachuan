package parse

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func cisHeaderBandsFixture(t *testing.T, right float64, change func(*pdftext.Page)) ([][]cisLine, cisSummary) {
	t.Helper()
	pages := cisFixtureChecklist()
	for i, lines := range [][2]int{{5, 7}, {5, 6}} {
		p := &pages[i]
		header, body := p.Blocks[:lines[0]:lines[0]], p.Blocks[lines[0]:]
		if i == 1 {
			header, body = p.Blocks[:4:4], p.Blocks[4:]
		}
		blocks := append(header, body[0], body[1])
		if i == 0 {
			title := cisFixtureBlock(95, 130, 10, "Clock dial")
			title.Lines = append(title.Lines, cisFixtureBlock(95, 142, 10, "2.7 positions (Automated)").Lines...)
			blocks = append(blocks, title, cisFixtureBlock(34, 136, 10, "1.1"), cisFixtureBlock(385, 135, 12, "☐"), cisFixtureBlock(435, 135, 12, "☐"))
		}
		p.Blocks = append(blocks, p.Blocks[len(p.Blocks)-1])
	}
	words := pages[0].Blocks[7].Lines[1].Words
	words[len(words)-1].XMax = strconv.FormatFloat(right, 'g', -1, 64)
	if change != nil {
		change(&pages[0])
	}
	lines, err := cisFixtureAligned(pages, 8, cisFixtureGeometry())
	if err != nil {
		t.Fatal(err)
	}
	for i := range lines[0] {
		if lines[0][i].text == "Clock dial" {
			lines[0][i].layout.blanks = 1
		}
	}
	s := cisLocalSummary()
	s.title, s.yes, s.no = cisBand{90, 382}, cisBand{384, 398}, cisBand{434, 448}
	s.yesHeader, s.noHeader = cisBand{379, 400}, cisBand{425, 450}
	return lines, s
}

func TestCISBenchmark_ChecklistHeaderBands(t *testing.T) {
	const pin, header, row = "invalid benchmark header bands", "invalid benchmark summary header", "crossing benchmark checklist cell"
	move := func(block int, left, right string) func(*pdftext.Page) {
		return func(p *pdftext.Page) {
			w := p.Blocks[block].Lines[0].Words
			w[0].XMin, w[len(w)-1].XMax = left, right
		}
	}
	for _, tc := range []struct {
		name, fails string
		right       float64
		change      func(*pdftext.Page)
		set         func(*cisSummary)
	}{
		{"title past the header edge", "", 381, nil, nil},
		{"title at its limit", "", 382, nil, nil},
		{"title past its limit", row, math.Nextafter(382, 383), nil, nil},
		{"title at the header edge", pin, 379, nil, nil},
		{"title before the header", pin, 300, nil, nil},
		{"checkbox outside its band", row, 381, move(9, "386", "399"), nil},
		{"checkbox crossing its band", row, 381, move(9, "383", "387"), nil},
		{"Yes left of its header band", header, 381, move(3, "378", "392"), nil},
		{"Yes right of its header band", header, 381, move(3, "384", "401"), nil},
		{"No left of its header band", header, 381, move(4, "424", "438"), nil},
		{"No right of its header band", header, 381, move(4, "430", "451"), nil},
		{"word on both sides", header, 381, func(p *pdftext.Page) {
			p.Blocks[1].Lines[0].Words[2].XMin, p.Blocks[1].Lines[0].Words[2].XMax = "379", "382"
		}, nil},
		{"no pin", header, 381, nil, func(s *cisSummary) { s.yesHeader, s.noHeader = cisBand{}, cisBand{} }},
		{"wide bands without a pin", row, 381, nil, func(s *cisSummary) {
			s.title.max = 378
			s.yes, s.no, s.yesHeader, s.noHeader = s.yesHeader, s.noHeader, cisBand{}, cisBand{}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pages, s := cisHeaderBandsFixture(t, tc.right, tc.change)
			if tc.set != nil {
				tc.set(&s)
			}
			rows, err := cisChecklist(pages, cisFixtureGeometry(), s)
			if tc.fails == "" {
				if err != nil || len(rows) != 3 || rows[1].Title != "Clock dial 2.7 positions" || rows[1].Assessment != "Automated" {
					t.Fatalf("pinned header rejected: %v", err)
				}
				return
			}
			if err == nil || rows != nil || err.Error() != tc.fails {
				t.Fatalf("wrong result: %v", err)
			}
		})
	}
}

func TestCISBenchmark_HeaderBandsPin(t *testing.T) {
	for name, change := range map[string]func(*cisProfile){
		"valid":                    func(*cisProfile) {},
		"Yes alone":                func(p *cisProfile) { p.summary.noHeader = cisBand{} },
		"No alone":                 func(p *cisProfile) { p.summary.yesHeader = cisBand{} },
		"Yes checkbox outside":     func(p *cisProfile) { p.summary.yesHeader.max = 397 },
		"No checkbox outside":      func(p *cisProfile) { p.summary.noHeader.min = 435 },
		"touching":                 func(p *cisProfile) { p.summary.yesHeader.max = p.summary.noHeader.min },
		"inverted":                 func(p *cisProfile) { p.summary.yesHeader = cisBand{400, 379} },
		"outside the page content": func(p *cisProfile) { p.summary.noHeader.max = 471 },
		"nonfinite":                func(p *cisProfile) { p.summary.noHeader.max = math.NaN() },
		"title into checkbox":      func(p *cisProfile) { p.summary.title.max = 384 },
		"other right edge":         func(p *cisProfile) { p.summary.database, p.text.database = true, true },
	} {
		t.Run(name, func(t *testing.T) {
			in, p := cisFixtureDocument()
			_, p.summary = cisHeaderBandsFixture(t, 381, nil)
			in.Layout[0] = "InventedPrivateSentinel"
			change(&p)
			nodes, err := cisBenchmarkPagesResolved(in, cisFixtureDigest, p)
			want := "invalid benchmark header bands"
			switch name {
			case "valid":
				want = "unmatched benchmark layout"
			case "title into checkbox":
				want = "invalid benchmark summary geometry"
			}
			if err == nil || nodes != nil || err.Error() != want || strings.Contains(err.Error(), "Sentinel") {
				t.Fatalf("wrong result: %v", err)
			}
		})
	}
}
