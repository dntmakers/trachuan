package parse

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func TestCISBenchmark_AzureAIMLFooter(t *testing.T) {
	for _, name := range []string{"valid", "spaces", "wrong box", "wrong layout", "geometry", "missing", "extra layout", "extra box", "extra both", "moved", "repeated", "extra page", "foundations", "main"} {
		t.Run(name, func(t *testing.T) {
			f := cisAzureAIML100().text
			first := 551
			in := PDFInputs{Layout: []string{"Tail\nPage 550", "Page 551"}, BBox: []pdftext.Page{cisFixturePage(551, cisFixtureBlock(30, 30, 10, "Tail")), cisFixturePage(552)}}
			switch name {
			case "spaces":
				in.Layout[1] = " \n   Page   551 \n\n "
			case "wrong box":
				in.BBox[1] = cisFixturePage(551)
			case "wrong layout":
				in.Layout[1] = "Page 550"
			case "geometry":
				in.BBox[1].Blocks[0] = cisFixtureBlock(340, 650, 10, "Page 551")
			case "missing":
				in.Layout[1] = " "
			case "extra layout":
				in.Layout[1] = "Tail\nPage 551"
			case "extra box", "extra both":
				in.BBox[1] = cisFixturePage(552, cisFixtureBlock(30, 30, 10, "Tail"))
				if name == "extra both" {
					in.Layout[1] = "Tail\nPage 551"
				}
			case "moved", "main":
				first = 550
				if name == "main" {
					first = 108
				}
				in.BBox = []pdftext.Page{cisFixturePage(first, cisFixtureBlock(30, 30, 10, "Tail")), cisFixturePage(first + 1)}
				in.Layout = []string{"Tail\nPage " + strconv.Itoa(first-1), "Page " + strconv.Itoa(first)}
				if name == "main" {
					f.proseHeight = cisBand{9, 10}
				}
			case "repeated":
				in.BBox[0] = cisFixturePage(551)
				in.Layout[0] = "Page 550"
			case "extra page":
				in.BBox = append(in.BBox, cisFixturePage(553, cisFixtureBlock(30, 30, 10, "Extra")))
				in.Layout = append(in.Layout, "Extra\nPage 552")
			case "foundations":
				f = cisAzureFoundations700().text
			}
			got, err := f.documentPages(in, first, cisFixtureGeometry(), 18, 510, cisFixtureMain())
			if name == "valid" || name == "spaces" {
				if err != nil || len(got) != 2 || len(got[1]) != 1 || got[1][0].exclusion == "" || got[1][0].page != 552 {
					t.Fatalf("lost terminal footer: %v", err)
				}
			} else if err == nil || got != nil {
				t.Fatal("accepted invalid terminal page")
			}
		})
	}
}

func TestCISBenchmark_AzureAIMLFields(t *testing.T) {
	in, f := cisLocalFixture()
	m, g := cisFixtureMain(), cisFixtureGeometry()
	headings, err := cisReadFields(in, 2, g, m, f)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range cisFields() {
		for _, mutation := range []string{"missing", "empty", "reordered", "present"} {
			h := headings[0]
			h.lines = slices.Clone(h.lines)
			i := slices.IndexFunc(h.lines, func(l cisLine) bool { return l.label == field.label })
			end := i + 1
			for end < len(h.lines) && h.lines[end].kind != cisLabel {
				end++
			}
			switch mutation {
			case "missing":
				h.lines = slices.Delete(h.lines, i, end)
			case "empty":
				h.lines = slices.Delete(h.lines, i+1, end)
			case "reordered":
				j := end
				if j == len(h.lines) {
					j = 0
				}
				h.lines[i], h.lines[j] = h.lines[j], h.lines[i]
			}
			body, e := cisAzureAIML100().text.fields(h, m, false)
			ok := mutation == "present" || mutation == "missing" && field.label == "Additional Information:"
			if (e == nil) != ok || ok && strings.Contains(body, field.label+"\n") != (mutation == "present") {
				t.Errorf("%s %s: %v", mutation, field.label, e)
			}
		}
	}
}

func TestCISBenchmark_AzureAIMLTitle(t *testing.T) {
	const sha = "70ea86e397e1f6ea053cf04380cb34e9284811e43a03d9a642c472dac47eaf53"
	for _, mutation := range []string{"valid", "no hyphen", "midline", "unwrapped", "different summary", "space retained", "body page", "summary page", "absent"} {
		var rows []cisChecklistRow
		var headings []cisBodyHeading
		for i, id := range []string{"1", "2", "2.1", "2.2", "2.3", "2.4", "2.5", "2.6"} {
			rows = append(rows, cisChecklistRow{ID: id, Title: "Clock", Page: 512})
			headings = append(headings, cisBodyHeading{ID: id, Title: "Clock", Page: 20 + i})
		}
		parts := []string{"2.6.1 Sky-", "blue dial (Manual)"}
		r := cisChecklistRow{ID: "2.6.1", Page: 513, Title: "Sky-blue dial", Assessment: "Manual"}
		switch mutation {
		case "no hyphen":
			parts[0] = "2.6.1 Sky"
		case "midline":
			parts = []string{"2.6.1 Sky- blue", "dial (Manual)"}
		case "unwrapped":
			parts = []string{"2.6.1 Sky- blue dial (Manual)"}
		case "different summary":
			r.Title = "Sky-green dial"
		case "space retained":
			r.Title = "Sky- blue dial"
		case "summary page":
			r.Page++
		}
		lines, err := cisPageLines(cisFixturePage(168, cisFixtureBlock(30, 20, 14, parts...)), 168, cisFixtureGeometry())
		if err != nil {
			t.Fatal(err)
		}
		for i := range lines {
			lines[i].kind = cisHeading
		}
		m := cisFixtureMain()
		h, _, err := m.heading(lines, m.top)
		if err != nil {
			t.Fatal(err)
		}
		h.Profile = true
		if mutation == "body page" {
			h.Page++
		}
		if mutation != "absent" {
			rows = append(rows, r)
			headings = append(headings, h)
		}
		nodes, err := cisBenchmarkInventory(rows, headings, sha, cisExceptions{}, false)
		if mutation == "valid" {
			if err != nil || nodes[len(nodes)-1].PublisherTitle != "Sky- blue dial" {
				t.Fatalf("lost body hyphenation: %v", err)
			}
		} else if err == nil || nodes != nil {
			t.Errorf("accepted %s", mutation)
		}
	}
}

func TestCISBenchmark_AzureAIMLBinding(t *testing.T) {
	const id = "cisbenchazureaiml-v1-0-0-pdf"
	const sha = "70ea86e397e1f6ea053cf04380cb34e9284811e43a03d9a642c472dac47eaf53"
	table := Default()
	e, ok := table.Requirements(id)
	if !ok || e.EditionCode != "cisbenchazureaiml" || e.EditionVersion != "v1.0.0" || e.Revision != "1" || e.SourceSHA != sha || e.CitationScheme != "cis-benchmark" || e.Role != "text" || e.Format != "pdf" || !e.Layout || !e.BBox || e.OCRPages || e.Replacement != 0 || !table.NeedsPDF(id) {
		t.Fatal("invalid Azure AI and ML binding")
	}
	in, p := cisFixtureDocument()
	in.Layout[0] = "InventedPrivateText"
	for _, digest := range []string{cisAzureFoundations700SHA, cisAWSFoundations710SHA, cisOCIFoundations312SHA, cisGCPFoundation501SHA, sha} {
		result, err := table.ParsePDF(id, in, digest, new(1))
		if err == nil || result != nil || strings.Contains(err.Error(), in.Layout[0]) || digest != sha && err.Error() != "source fingerprint mismatch" {
			t.Fatal("accepted invalid input or exposed private text")
		}
	}
	if nodes, err := cisBenchmarkPages(in, sha, p); err == nil || nodes != nil || err.Error() != "source fingerprint mismatch" {
		t.Fatal("accepted fingerprint with another profile")
	}
}

func cisAIMLRegionFixture(t *testing.T) (cisProfile, [][]cisLine) {
	t.Helper()
	p := cisAzureAIML100()
	r := p.regions
	p.geometry = cisFixtureGeometry()
	p.regions.secondTop = cisBand{42, 42}
	p.regions.introHeight = cisBand{14, 14}
	for i := range p.regions.introTop.active() {
		p.regions.introTop.slots[i] = cisBand{20, 20}
	}
	line := func(page, y, h int, text string) cisLine {
		lines, err := cisPageLines(cisFixturePage(page, cisFixtureBlock(30, y, h, text)), page, p.geometry)
		if err != nil {
			t.Fatal(err)
		}
		return lines[0]
	}
	pages := make([][]cisLine, r.pages)
	for i := range pages {
		pages[i] = []cisLine{line(i+2, 70, 10, "Clock")}
		pages[i][0].page = i + 1
	}
	pages[551] = []cisLine{{page: 552, cisOwnership: cisOwnership{exclusion: cisAzureFurniture}}}
	for i, a := range r.anchors() {
		h := 20
		if i >= 3 && i <= 6 {
			h = 14
		}
		pages[a.page-1] = []cisLine{line(a.page, 20, h, a.label)}
		if a.second != "" {
			pages[a.page-1] = append(pages[a.page-1], line(a.page, 42, h, a.second))
		}
	}
	return p, pages
}

func TestCISBenchmark_AzureAIMLRegions(t *testing.T) {
	p, pages := cisAIMLRegionFixture(t)
	r := p.regions
	if err := p.checkRegions(pages, PDFInputs{}); err != nil {
		t.Fatal(err)
	}
	for _, page := range []int{1, 2, 7, 18, 509, 510, 520, 521, 551, 552} {
		extra := slices.Clone(pages)
		extra[page-1] = append(slices.Clone(extra[page-1]), cisLine{text: "Appendix: Change History", page: page})
		if p.checkRegions(extra, PDFInputs{}) == nil {
			t.Errorf("accepted history on %d", page)
		}
	}
	for _, page := range r.appendices {
		short := slices.Clone(pages)
		short[page-1] = short[page-1][:1]
		if p.checkRegions(short, PDFInputs{}) == nil {
			t.Errorf("truncated appendix on %d", page)
		}
	}
	for _, bad := range [][][]cisLine{pages[:551], append(slices.Clone(pages), pages[551])} {
		if p.checkRegions(bad, PDFInputs{}) == nil {
			t.Error("accepted changed document length")
		}
	}
	p.text = cisAzureFoundations700().text
	if p.checkRegions(pages, PDFInputs{}) == nil {
		t.Error("accepted missing history for Foundations")
	}
}

func TestCISBenchmark_AzureAIMLCrossEdition(t *testing.T) {
	in, generic := cisFixtureDocument()
	for _, bad := range []PDFParser{
		cisBenchmarkPDF("cisbenchazureaiml", "v1.0.0", "1", cisFixtureDigest, generic),
		cisBenchmarkPDF("cisbenchazureaiml", "v1.0.1", "1", cisAzureAIML100SHA, cisAzureAIML100()),
		cisBenchmarkPDF("other", "v1.0.0", "1", cisAzureAIML100SHA, cisAzureAIML100()),
	} {
		if got, err := bad.cisBinding.parse(in, bad.SourceSHA, new(1)); err == nil || got != nil || err.Error() != "source fingerprint mismatch" {
			t.Error("invalid binding did not fail before inspecting content")
		}
	}
}
