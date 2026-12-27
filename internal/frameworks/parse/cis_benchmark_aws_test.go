package parse

import (
	"strconv"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func cisAWSFixture() (PDFInputs, cisProfile) {
	in, p := cisFixtureDocument()
	out := PDFInputs{Layout: in.Layout[:8:8], BBox: in.BBox[:8:8]}
	add := func(layout string, blocks ...pdftext.Block) {
		n := len(out.BBox) + 1
		out.Layout = append(out.Layout, layout+"\n Page "+strconv.Itoa(n-1))
		out.BBox = append(out.BBox, cisFixturePage(n, blocks...))
	}
	add("  Recommendations\n  1 Workshop\n  Opening notes.", cisFixtureBlock(30, 20, 20, "Recommendations"), cisFixtureBlock(30, 50, 17, "1 Workshop"), cisFixtureBlock(30, 80, 10, "Opening notes."))
	add("  2 Instruments", cisFixtureBlock(30, 20, 17, "2 Instruments"))
	add("  2.1 Dials", cisFixtureBlock(30, 20, 14, "2.1 Dials"))
	main := cisFixtureFields()
	main.BBox[0].Blocks[1] = cisFixtureBlock(30, 20, 14, "2.1.1 Round", "clock (Manual)")
	main.Layout[0] = strings.Replace(main.Layout[0], "  Recommendations\n  1 Round", "  2.1.1 Round", 1)
	for i, page := range main.BBox {
		layout, _, _ := strings.Cut(main.Layout[i], "Page ")
		start := 0
		if i == 0 {
			start = 1
		}
		add(layout, page.Blocks[start:len(page.Blocks)-1]...)
	}
	blocks := cisFixtureChecklist()[0].Blocks[:5:5]
	for i, title := range []string{"Workshop", "Instruments", "Dials"} {
		y := 100 + i*25
		blocks = append(blocks, cisFixtureBlock(34, y, 10, []string{"1", "2", "2.1"}[i]), cisFixtureBlock(95, y, 10, title))
	}
	blocks = append(blocks, cisFixtureBlock(95, 175, 10, "Round clock"), cisFixtureBlock(95, 187, 10, "3.4 positions (Manual)"), cisFixtureBlock(34, 181, 10, "2.1.1"), cisFixtureBlock(380, 181, 10, "☐"), cisFixtureBlock(430, 181, 10, "☐"))
	add("Appendix: Summary Table\nSet\nCIS Benchmark Recommendation   Correctly\nYes   No\n1 Workshop\n\n2 Instruments\n\n2.1 Dials\n\nRound clock\n2.1.1 ☐ ☐\n3.4 positions (Manual)", blocks...)
	for i, page := range in.BBox[11:] {
		layout, _, _ := strings.Cut(in.Layout[i+11], "\n Page ")
		add(layout, page.Blocks[:len(page.Blocks)-1]...)
	}
	p.gridSHA = cisDocumentGrid(12, 16, 12)
	p.summary = cisLocalSummary()
	p.summary.gaps.slots[1] = cisBand{14, 16}
	p.regions.summary += 3
	for i := range p.regions.appendices {
		p.regions.appendices[i] += 3
	}
	p.regions.history += 3
	p.regions.pages += 3
	return out, p
}

func TestCISBenchmark_AWS(t *testing.T) {
	const name = "cisbenchawsfoundations-v7-1-0-pdf"
	const sha = "862aebea4527a887f62ca4a829b0cf16ea90992f47d6afbc93500cb27497bc3a"
	in, profile := cisAWSFixture()
	count := 4
	t.Run("independent inventories", func(t *testing.T) {
		fixture := Table{"invented": cisBenchmarkPDF("invented", "v1", "1", cisFixtureDigest, profile)}
		got, err := fixture.ParsePDF("invented", in, cisFixtureDigest, &count)
		if err != nil || got == nil || len(got.Nodes) != count {
			t.Fatalf("invented edition failed: %v", err)
		}
		want := []struct {
			id, kind, body string
			parent         int
		}{
			{"1", "section", "Opening notes.", -1},
			{"2", "section", "", -1},
			{"2.1", "section", "", 1},
			{"2.1.1", "recommendation", cisFixtureBodyText, 2},
		}
		for i, w := range want {
			n := got.Nodes[i]
			if n.Citation != w.id || n.Parent != w.parent || n.Ordinal != i || n.Kind != w.kind || n.Body != w.body {
				t.Fatalf("unexpected inventory or procedure at %d", i)
			}
		}
		i := profile.regions.summary - 1
		summary := PDFInputs{Layout: in.Layout[i : i+1], BBox: in.BBox[i : i+1]}
		pages, err := profile.text.alignedPages(summary, i+1, profile.geometry)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := cisChecklist(pages, profile.geometry, profile.summary)
		if err != nil || len(rows) != count || rows[3].ID != "2.1.1" || rows[3].Title != "Round clock 3.4 positions" {
			t.Fatalf("lost numeric title continuation: %v", err)
		}
	})
	t.Run("measured profile", func(t *testing.T) {
		p := cisAWSFoundations710()
		if !p.text.aws || !p.summary.pageLocal || !p.text.mapping.pageLocal || p.text.mapping.mark != '\u25cf' || p.summary.gaps == p.text.mapping.gaps || len(p.exceptions.omissions)+len(p.exceptions.gaps) != 0 {
			t.Fatal("invalid AWS table profile")
		}
		if err := p.geometry.validate(&p.main, &p.text, &p.summary, &p.regions); err != nil {
			t.Fatal(err)
		}
		if p.regions.main <= p.regions.overview || p.regions.summary <= p.regions.main || p.regions.appendices[0] <= p.regions.summary || p.regions.pages < p.regions.history {
			t.Fatal("invalid AWS region sequence")
		}
	})
	t.Run("edition and source", func(t *testing.T) {
		table := Default()
		entry, ok := table.Requirements(name)
		if !ok || entry.Revision != "2" || entry.EditionCode != "cisbenchawsfoundations" || entry.EditionVersion != "v7.1.0" || entry.SourceSHA != sha || entry.Role != "text" || entry.Format != "pdf" || !entry.Layout || !entry.BBox || entry.OCRPages || entry.Replacement != 0 || !table.NeedsPDF(name) {
			t.Fatal("missing or invalid AWS benchmark binding")
		}
		for _, swap := range []struct{ parser, digest string }{{name, cisGCPFoundation501SHA}, {"cisbenchgcpfoundation-v5-0-1-pdf", sha}} {
			if result, err := table.ParsePDF(swap.parser, in, swap.digest, &count); err == nil || err.Error() != "source fingerprint mismatch" || result != nil {
				t.Fatal("cross-edition input passed the fingerprint guard")
			}
		}
		if result, err := table.ParsePDF(name, in, sha, &count); err == nil || result != nil || strings.Contains(err.Error(), "Workshop") {
			t.Fatal("accepted invented geometry or exposed input")
		}
	})
}

func TestCISBenchmark_AWSLabelLines(t *testing.T) {
	cisTestLabelLines(t, cisAWSFoundations710(), cisLabelLines{10.379999999999995, 9.899999999999977, "959e325e55b5b6f5d91853b723714eedc8a2fed26a377f57c4d9756de26f7dd0"})
}
