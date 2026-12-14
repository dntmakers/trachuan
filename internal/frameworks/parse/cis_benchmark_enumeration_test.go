package parse

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type cisBreakFixture struct {
	pages  [][]cisLine
	rows   []cisChecklistRow
	layout []string
}

type cisBreakCase struct {
	widths, cuts []int
	gap          int
	mode         string
	summary      bool
	marks        int
}

func (c cisBreakCase) table(mutation string) cisBreakFixture {
	f := cisBreakFixture{pages: make([][]cisLine, len(c.cuts)+1)}
	x := [5]float64{45, 125, 315, 365, 415}
	if c.summary {
		x = [5]float64{35, 95, 380, 430}
	}
	y := make([]float64, len(f.pages))
	for p := range y {
		y[p] = 100
	}
	if c.mode == "cells" {
		y[1] += 20
	}
	add := func(p, col int, top float64, value string, wrapped bool) {
		left := x[col]
		if wrapped {
			left = 150
		}
		box := pciBox{xmin: left, xmax: left + 8, ymin: top, ymax: top + 10}
		l := cisLine{page: 8 + p, pciBox: box, text: value, words: []cisWord{{box, value}}}
		f.pages[p] = append(f.pages[p], l)
	}
	if mutation == "guard" || mutation == "cross" {
		v, word, mark := "v9", "Guard", "X"
		if c.summary {
			v, word, mark = "9", "Guard (Manual)", "☐"
		}
		for col, value := range []string{v, word, mark, mark} {
			top := y[0]
			if mutation == "cross" && col == 3 {
				top += 6
			}
			add(0, col, top, value, false)
		}
		f.rows = append(f.rows, cisChecklistRow{ID: "9", Title: "Guard", Page: 8, Assessment: "Manual"})
		y[0] += 20
	}
	start := 0
	for i, width := range c.widths {
		id := strconv.Itoa(i + 1)
		end := start + width
		first := slices.IndexFunc(c.cuts, func(k int) bool { return k > start })
		if first < 0 {
			first = len(c.cuts)
		}
		last := slices.IndexFunc(c.cuts, func(k int) bool { return k >= end })
		if last < 0 {
			last = len(c.cuts)
		}
		target := start < c.cuts[0] && end >= c.cuts[0]
		section := c.summary && c.mode == "sections" && i%2 == 1
		owner := first
		if c.mode == "right" {
			owner = last
		}
		var words []string
		centers := make([]float64, len(f.pages))
		for p := first; p <= last; p++ {
			stop := end
			if p < last {
				stop = c.cuts[p]
			}
			count := stop - start - len(words)
			centers[p] = y[p] + 6*float64(count-1)
			for j := range count {
				word := fmt.Sprintf("r%dl%d", i+1, len(words)+1)
				words = append(words, word)
				if c.summary && !section && len(words) == width {
					word += " (Manual)"
				}
				add(p, 1, y[p]+12*float64(j), word, p > first || j > 0)
			}
			y[p] += 12*float64(count) + float64(c.gap-2)
		}
		v, mark := "v"+id, "X"
		if c.summary {
			v, mark = id, "☐"
		}
		for _, col := range []int{0, 2, 3} {
			if section && col != 0 {
				continue
			}
			value, p := mark, owner
			if col == 0 {
				value = v
			} else if c.summary {
				p = first
				if c.marks&(1<<(col-2)) != 0 {
					p = last
				}
			}
			top := centers[p]
			required := col == 0 && !c.summary || col == 2 && c.summary
			if c.mode == "cells" && c.summary && c.marks == 1 {
				required = col == 3
			}
			if target && c.mode == "cells" && (!c.summary && col != 3 || c.summary && col > 1 && c.marks&(1<<(col-2)) != 0) {
				p, top = 1, 100
			}
			if target && required {
				switch mutation {
				case "drop":
					continue
				case "repeat":
					if last > first {
						other := first + last - p
						add(other, col, centers[other], value, false)
					} else if c.mode == "cells" && p == 1 {
						add(0, col, centers[0], value, false)
					} else {
						add(p, col, top, value, false)
					}
				}
			}
			add(p, col, top, value, false)
		}
		row := cisChecklistRow{ID: id, Page: 8 + owner, Title: strings.Join(words, " "), Assessment: "Manual"}
		if section {
			row.Assessment = ""
		}
		f.rows = append(f.rows, row)
		start = end
	}
	for p, lines := range f.pages {
		slices.SortFunc(lines, func(a, b cisLine) int {
			if cmpY := cmp.Compare(a.ymin, b.ymin); cmpY != 0 {
				return cmpY
			}
			return cmp.Compare(a.xmin, b.xmin)
		})
		for i := range lines {
			l := &lines[i]
			if p == 0 {
				l.ymin += 600 + float64(c.gap) - y[0]
				l.ymax += 600 + float64(c.gap) - y[0]
			}
			l.words[0].pciBox = l.pciBox
			padding := 2
			if !c.summary {
				switch l.xmin {
				case 125, 150:
					padding = 12
				case 315:
					padding = 31
				case 365:
					padding = 37
				case 415:
					padding = 43
				}
			}
			l.layout = &cisLayout{raw: strings.Repeat(" ", padding) + l.text}
			f.layout = append(f.layout, l.layout.raw[2:])
		}
	}
	return f
}

func cisBreakHeaders(t *testing.T) [3][]cisLine {
	t.Helper()
	var headers [3][]cisLine
	for i, p := range cisFixtureChecklist() {
		lines, err := cisPageLines(p, 8+i, cisFixtureGeometry())
		if err != nil {
			t.Fatal(err)
		}
		headers[i] = lines[: 6-i : 6-i]
	}
	blocks := cisFixtureTable(20)[:5:5]
	lines, err := cisPageLines(cisFixturePage(8, blocks...), 8, cisFixtureGeometry())
	if err != nil {
		t.Fatal(err)
	}
	raw, _, _ := strings.Cut(cisFixtureTableLayout, "\n\n")
	headers[2], err = cisFixtureText().align(lines, raw+"\nPage 7")
	if err != nil {
		t.Fatal(err)
	}
	return headers
}

func (f cisBreakFixture) parse(headers [3][]cisLine, summary, omitTop, cleanBreak bool) (bool, error) {
	bottom, top := cisBand{598, 602}, cisBand{98, 102}
	if len(f.pages) > 2 {
		bottom.min = 108
	}
	if omitTop {
		top = cisBand{}
		if cleanBreak {
			bottom = cisBand{}
		}
	}
	if summary {
		s := cisFixtureSummary()
		s.bottom, s.continuation = bottom, top
		for p, lines := range f.pages {
			f.pages[p] = append(headers[min(p, 1)], lines...)
		}
		got, err := cisChecklist(f.pages, cisFixtureGeometry(), s)
		return slices.Equal(got, f.rows), err
	}
	text := cisFixtureText()
	text.mapping.bottom, text.mapping.continuation = bottom, top
	state := cisBlockState{pendingMapping: true}
	var all []cisLine
	var rows []cisRowSpan
	for p, data := range f.pages {
		lines := append(slices.Clone(headers[2]), data...)
		for j := range lines {
			lines[j].page = p + 8
		}
		if err := state.ownBlocks(lines, cisFixtureMain(), &text, cisFixtureMain().top); err != nil {
			return false, err
		}
		spans := state.mapping
		if p+1 < len(f.pages) && bottom.has(state.lastMapping().bottom) {
			spans = spans[:len(spans)-1]
		}
		rows = append(rows, spans...)
		all = append(all, lines...)
	}
	if err := state.finishMapping(&text); err != nil {
		return false, err
	}
	if len(rows) != len(f.rows) {
		return false, nil
	}
	for i, row := range rows {
		var cells [5]string
		for col, values := range row.values {
			parts := make([]string, len(values))
			for j, v := range values {
				parts[j] = v.text
			}
			cells[col] = strings.Join(parts, " ")
		}
		if cells != [5]string{"v" + f.rows[i].ID, f.rows[i].Title, "X", "X", ""} {
			return false, nil
		}
	}
	got, err := text.render(all, cisMain{}, true)
	header, _, _ := strings.Cut(cisFixtureTableLayout, "\n\n")
	want := strings.ReplaceAll(strings.TrimPrefix(header, "  "), "\n  ", "\n") + "\n" + strings.Join(f.layout, "\n")
	return got == want, err
}

func (c cisBreakCase) check(t *testing.T, headers [3][]cisLine) int {
	t.Helper()
	mutations := []string{"valid", "evidence", "repeat", "drop", "guard", "cross"}
	for _, mutation := range mutations {
		want := ""
		switch mutation {
		case "evidence":
			if c.mode != "between" {
				want = "missing benchmark row continuation evidence"
			}
		case "repeat":
			want = "duplicate benchmark row cell"
		case "drop":
			want = "missing benchmark row identifier"
			if c.summary {
				want = "incomplete benchmark mark pair"
			}
		case "cross":
			want = "crossing benchmark row boundary"
		}
		f := c.table(mutation)
		equal, err := f.parse(headers, c.summary, mutation == "evidence", c.mode == "between")
		if want == "" && (err != nil || !equal) || want != "" && (err == nil || err.Error() != want) {
			t.Fatalf("%+v %s: want %q, equal=%v, err=%v", c, mutation, want, equal, err)
		}
	}
	return len(mutations)
}

func cisUniqueBreaks(t *testing.T, headers [3][]cisLine) func(cisBreakCase) {
	seen := map[string]bool{}
	executions := 0
	check := func(c cisBreakCase) {
		var key strings.Builder
		for p, lines := range c.table("valid").pages {
			for _, l := range lines {
				fmt.Fprintf(&key, "%d/%g/%g/%s;", p, l.xmin, l.ymin, l.text)
			}
		}
		if seen[key.String()] {
			t.Errorf("duplicate table input %+v", c)
			return
		}
		seen[key.String()] = true
		executions += c.check(t, headers)
	}
	t.Cleanup(func() { t.Logf("%d unique fixtures, %d executions", len(seen), executions) })
	return check
}

func TestCISBenchmark_EnumerateBreaks(t *testing.T) {
	headers := cisBreakHeaders(t)
	for _, summary := range []bool{false, true} {
		kind := "controls"
		if summary {
			kind = "summary"
		}
		for _, mode := range []string{"between", "left", "right", "cells"} {
			t.Run(kind+"/"+mode, func(t *testing.T) {
				check := cisUniqueBreaks(t, headers)
				var enumerate func([]int, int)
				enumerate = func(widths []int, total int) {
					if len(widths) < 4 {
						for n := 1; n <= 3; n++ {
							enumerate(append(widths, n), total+n)
						}
					}
					for cut := 1; cut <= total; cut++ {
						boundary := false
						sum := 0
						for _, n := range widths {
							sum += n
							boundary = boundary || sum == cut
						}
						if boundary != (mode == "between" || mode == "cells") || cut == total && mode != "cells" {
							continue
						}
						marks := []int{3}
						if summary && mode != "between" {
							marks = []int{0, 1, 2, 3}
							if mode == "cells" {
								marks = marks[1:]
							}
						}
						gaps := []int{2, 10}
						if len(widths) == 1 || mode == "between" && len(widths) == 2 || mode == "cells" && len(widths) == 2 && cut == widths[0] {
							gaps = gaps[:1]
						}
						for _, gap := range gaps {
							for _, mask := range marks {
								c := cisBreakCase{widths, []int{cut}, gap, mode, summary, mask}
								check(c)
							}
						}
					}
				}
				enumerate(nil, 0)

			})
		}
		t.Run(kind+"/three pages", func(t *testing.T) {
			check := cisUniqueBreaks(t, headers)
			for _, mode := range []string{"left", "right"} {
				for _, widths := range [][]int{{3}, {2, 2}, {2, 1, 2}, {2, 2, 2}, {2, 3, 2}} {
					total := 0
					for _, n := range widths {
						total += n
					}
					gaps := []int{2, 10}
					if len(widths) == 1 {
						gaps = gaps[:1]
					}
					masks := 1
					if summary {
						masks = 4
					}
					for _, gap := range gaps {
						for mask := range masks {
							c := cisBreakCase{widths, []int{1, total - 1}, gap, mode, summary, mask}
							check(c)
							if summary && len(widths) == 3 && mode == "left" {
								c.mode = "sections"
								check(c)
							}
						}
					}
				}
			}

		})
	}
}
