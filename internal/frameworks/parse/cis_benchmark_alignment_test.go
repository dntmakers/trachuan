package parse

import (
	"cmp"
	"reflect"
	"slices"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func TestCISBenchmark_AlignedReaders(t *testing.T) {
	base, p := cisFixtureDocument()
	want, err := cisBenchmarkPages(base, cisFixtureDigest, p)
	if err != nil || len(want) != 1 {
		t.Fatalf("invalid unsplit fixture: %v", err)
	}
	for _, name := range []string{"left summary", "right summary", "Controls", "introduction", "region", "footer", "label", "title", "three fragments"} {
		t.Run(name, func(t *testing.T) {
			in, p := cisFixtureDocument()
			split := func(page, block, x1, x2, y1, y2, h1, h2 int, left, right string) {
				b := &in.BBox[page].Blocks
				(*b)[block] = cisFixtureBlock(x1, y1, h1, left)
				*b = append(*b, cisFixtureBlock(x2, y2, h2, right))
			}
			switch name {
			case "left summary":
				split(10, 1, 100, 200, 62, 63, 12, 8, "CIS Benchmark", "Recommendation")
			case "right summary":
				split(10, 2, 380, 410, 50, 51, 12, 8, "Set", "Correctly")
				in.Layout[10] = strings.Replace(in.Layout[10], "Set\nCIS Benchmark Recommendation   Correctly", "Set Correctly\nCIS Benchmark Recommendation", 1)
			case "Controls":
				split(9, 13, 315, 330, 256, 256, 11, 9, "IG", "1")
			case "introduction":
				split(4, 0, 30, 110, 20, 20, 15, 13, "Consensus", "Guidance")
			case "region":
				split(1, 0, 30, 110, 20, 20, 21, 19, "Terms of", "Use")
			case "footer":
				split(1, 1, 420, 450, 650, 651, 12, 8, "Page", "1")
			case "label":
				split(8, 2, 30, 70, 90, 90, 11, 9, "Profile", "Applicability:")
			case "three fragments":
				split(10, 1, 100, 190, 62, 63, 12, 8, "CIS", "Recommendation")
				in.BBox[10].Blocks = append(in.BBox[10].Blocks, cisFixtureBlock(125, 62, 10, "Benchmark"))
			case "title":
				split(10, 6, 95, 135, 100, 101, 12, 8, "Clock", "(Manual)")
			}
			got, err := cisBenchmarkPages(in, cisFixtureDigest, p)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("split changed document: %v", err)
			}
		})
	}
}

func TestCISBenchmark_TableAlignedWords(t *testing.T) {
	in := cisFixtureFields()
	g, f := cisFixtureGeometry(), cisFixtureText()
	lines, err := cisPageLines(in.BBox[1], 3, g)
	if err != nil {
		t.Fatal(err)
	}
	fragments := lines
	lines, err = f.align(lines, in.Layout[1])
	if err != nil {
		t.Fatal(err)
	}
	for i := range fragments {
		clear(fragments[i].words)
	}
	var state cisBlockState
	if err = state.ownBlocks(lines, cisFixtureMain(), &f, cisFixtureMain().top); err != nil || len(state.mapping) != 1 {
		t.Fatalf("Controls used fragments after alignment: %v", err)
	}
}

func (f cisText) align(lines []cisLine, layout string) ([]cisLine, error) {
	raw, err := cisLayoutContent(layout, lines[0].page, len(lines)+1)
	if err != nil {
		return nil, err
	}
	return f.alignLines(lines, raw[:len(raw)-1])
}

func cisPageLines(p pdftext.Page, number int, g cisGeometry) ([]cisLine, error) {
	lines, err := cisBoxLines(p, number, g)
	if err != nil {
		return nil, err
	}
	return cisPageContent(lines, number, g)
}

func cisFixtureAligned(pages []pdftext.Page, first int, g cisGeometry) ([][]cisLine, error) {
	result := make([][]cisLine, len(pages))
	f := cisFixtureText()
	for i, p := range pages {
		lines, err := cisPageLines(p, first+i, g)
		if err != nil {
			return nil, err
		}
		var raw []cisLayout
		for rest := lines; len(rest) > 0; {
			n := 1
			span := cisBand{rest[0].ymin, rest[0].ymax}
			for n < len(rest) {
				next := cisBand{min(span.min, rest[n].ymin), max(span.max, rest[n].ymax)}
				if !cisCentered(rest[0].pciBox, next, f.baseline) || !cisCentered(rest[n].pciBox, next, f.baseline) {
					break
				}
				span = next
				n++
			}
			group := slices.Clone(rest[:n])
			rest = rest[n:]
			slices.SortFunc(group, func(a, b cisLine) int { return cmp.Compare(a.xmin, b.xmin) })
			var parts []string
			for _, l := range group {
				parts = append(parts, l.text)
			}
			raw = append(raw, cisLayout{raw: strings.Join(parts, " ")})
		}
		result[i], err = f.alignLines(lines, raw)
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}

func cisReadChecklist(pages []pdftext.Page, first int, g cisGeometry, s cisSummary) ([]cisChecklistRow, error) {
	if err := g.validate(nil, nil, &s, nil); err != nil {
		return nil, err
	}
	lines, err := cisFixtureAligned(pages, first, g)
	if err != nil {
		return nil, err
	}
	return cisChecklist(lines, g, s)
}

func cisReadBody(pages []pdftext.Page, first int, g cisGeometry, m cisMain) ([]cisBodyHeading, error) {
	if err := g.validate(&m, nil, nil, nil); err != nil {
		return nil, err
	}
	lines, err := cisFixtureAligned(pages, first, g)
	if err != nil {
		return nil, err
	}
	return cisWalkPrepared(g, m, nil, lines)
}

func TestCISBenchmark_AlignedStarts(t *testing.T) {
	in := PDFInputs{BBox: []pdftext.Page{cisFixturePage(2, cisFixtureBlock(30, 20, 20, "Recommendations"), cisFixtureBlock(30, 50, 14, "1 Branch"), cisFixtureBlock(30, 100, 10, "Blue"), cisFixtureBlock(130, 100, 10, "1.1 Extra"))}, Layout: []string{"Recommendations\n1 Branch\nBlue 1.1 Extra\nPage 1"}}
	got, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), cisFixtureText())
	if err != nil || len(got) != 1 || !slices.Contains(got[0].starts, "1.1") || got[0].Body != "Blue 1.1 Extra" {
		t.Fatalf("lost aligned evidence: %v", err)
	}
}

func TestCISBenchmark_IntersectingFragments(t *testing.T) {
	in, p := cisFixtureDocument()
	blocks := &in.BBox[10].Blocks
	(*blocks)[1] = cisFixtureBlock(100, 62, 12, "CIS Recommendation")
	w := &(*blocks)[1].Lines[0].Words[1]
	w.XMin, w.XMax = "190", "246"
	*blocks = append(*blocks, cisFixtureBlock(125, 63, 8, "Benchmark"))
	if got, err := cisBenchmarkPages(in, cisFixtureDigest, p); err == nil || got != nil {
		t.Fatal("accepted intersecting fragments")
	}
}
