package parse

import (
	"reflect"
	"strconv"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func cisDocumentGrid(first, layout, block uint32) string {
	return cisTestGridHash([8]uint32{first, layout, block, 0, 0, 0, 2, 4}, [8]uint32{first, layout, block, 0, 1, 0, 7, 11}, [8]uint32{first, layout, block, 0, 2, 0, 12, 16}, [8]uint32{first + 1, 0, 0, 0, 0, 0, 0, 2}, [8]uint32{first + 1, 2, 1, 0, 0, 0, 2, 4})
}

func cisFixtureDocument() (PDFInputs, cisProfile) {
	p := cisProfile{gridSHA: cisDocumentGrid(9, 17, 13), geometry: cisFixtureGeometry(), main: cisFixtureMain(), summary: cisFixtureSummary(), text: cisFixtureText(),
		regions: cisRegions{introTop: cisBandSet{count: 4, slots: [10]cisBand{{20, 25}, {20, 25}, {20, 25}, {20, 25}}}, contents: 3, overview: 4, intro: [4]int{5, 6, 7, 8}, main: 9, summary: 11, appendices: [8]int{12, 13, 14, 15, 16, 17, 18, 19}, history: 20, pages: 21,
			introHeight: cisBand{13, 15}, secondTop: cisBand{41, 45}, historyTop: cisBand{60, 65}, historyColumns: cisBandSet{count: 3, slots: [10]cisBand{{30, 125}, {130, 220}, {230, 420}}}}}
	in := PDFInputs{BBox: []pdftext.Page{{Width: "500", Height: "700", Blocks: []pdftext.Block{cisFixtureBlock(30, 100, 20, "Blue dial")}}}, Layout: []string{"Blue dial"}}
	add := func(text string, blocks ...pdftext.Block) {
		n := len(in.BBox) + 1
		in.BBox = append(in.BBox, cisFixturePage(n, blocks...))
		in.Layout = append(in.Layout, text+"\n Page "+strconv.Itoa(n-1))
	}
	for i, t := range []string{"Terms of Use", "Table of Contents", "Overview", "Consensus Guidance", "Typographical Conventions", "Profile Definitions", "Acknowledgements"} {
		height := 20
		if i >= 3 {
			height = 14
		}
		b := cisFixtureBlock(30, 20, height, t)
		if i == 1 {
			add(t+"\nRecommendations ... 8", b, cisFixtureBlock(30, 70, 10, "Recommendations ... 8"))
		} else {
			add(t, b)
		}
	}
	main := cisFixtureFields()
	for i, p := range main.BBox {
		value, _, _ := strings.Cut(main.Layout[i], "Page ")
		add(value, p.Blocks[:len(p.Blocks)-1]...)
	}
	check := cisFixtureChecklist()[0]
	add("Appendix: Summary Table\nSet\nCIS Benchmark Recommendation   Correctly\nYes   No\n1   Clock (Manual)  ☐  ☐", append(check.Blocks[:5:5], cisFixtureBlock(34, 100, 10, "1"), cisFixtureBlock(95, 100, 10, "Clock (Manual)"), cisFixtureBlock(380, 100, 10, "☐"), cisFixtureBlock(430, 100, 10, "☐"))...)
	for _, v := range []string{"v8", "v7"} {
		for _, ig := range []string{" IG 1", " IG 2", " IG 3", ""} {
			title := "Appendix: CIS Controls " + v + ig
			subtitle := "Mapped Recommendations"
			if ig == "" {
				subtitle = "Unmapped Recommendations"
			}
			add(title+"\n"+subtitle, cisFixtureBlock(30, 20, 20, title, subtitle))
		}
	}
	add("Appendix: Change History\nDate   Version   Description", cisFixtureBlock(30, 20, 20, "Appendix: Change History"), cisFixtureBlock(30, 60, 10, "Date"), cisFixtureBlock(145, 60, 10, "Version"), cisFixtureBlock(250, 60, 10, "Description"))
	add("Extra", cisFixtureBlock(30, 30, 10, "Extra"))
	return in, p
}

func TestCISBenchmark_InputLimits(t *testing.T) {
	in, p := cisFixtureDocument()
	large := strings.Repeat("x", 1_000_001)
	for _, boxes := range []bool{false, true} {
		if boxes {
			for i := range in.BBox {
				in.BBox[i].Blocks[0].XMin = large
				in.BBox[i].Blocks[0].XMax = large
				in.BBox[i].Blocks[0].YMin = large
			}
		} else {
			in.Layout[0] = strings.Repeat(large, 50)
		}
		if nodes, err := cisBenchmarkPages(in, cisFixtureDigest, p); err == nil || nodes != nil {
			t.Errorf("accepted oversized input, boxes=%v", boxes)
		}
		in.Layout[0] = "Blue dial"
	}
}

func TestCISBenchmark_Regions(t *testing.T) {
	in, p := cisFixtureDocument()
	got, err := cisBenchmarkPages(in, cisFixtureDigest, p)
	want := []Node{{Citation: "1", CitationNorm: "1", Parent: -1, Kind: "recommendation", PublisherTitle: "Round clock", Body: cisFixtureBodyText, Status: "active"}}
	if err != nil || !reflect.DeepEqual(cisWithoutBlocks(t, got), want) {
		t.Fatalf("region inventory mismatch: %d, %v", len(got), err)
	}
}

func TestCISBenchmark_RegionRejects(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*PDFInputs)
	}{
		{"duplicate history footer", func(in *PDFInputs) { in.Layout[20] += "\nPage 20" }},
		{"missing summary opener in layout", func(in *PDFInputs) { in.Layout[10] = strings.TrimPrefix(in.Layout[10], "Appendix: Summary Table\n") }},
		{"missing contents in layout", func(in *PDFInputs) { in.Layout[20] = "Page 20" }},
		{"cover number", func(in *PDFInputs) {
			in.BBox[0].Blocks = append(in.BBox[0].Blocks, cisFixtureBlock(420, 650, 10, "Page 0"))
		}},
		{"missing terms", func(in *PDFInputs) { in.BBox[1].Blocks[0] = cisFixtureBlock(30, 20, 20, "Terms") }},
		{"contents impostor", func(in *PDFInputs) { in.BBox[2].Blocks[0] = cisFixtureBlock(30, 20, 20, "Table of Contents ... 4") }},
		{"front footer", func(in *PDFInputs) { in.Layout[3] = "Overview\nPage 6" }},
		{"misordered intro", func(in *PDFInputs) {
			in.BBox[5].Blocks[0], in.BBox[6].Blocks[0] = in.BBox[6].Blocks[0], in.BBox[5].Blocks[0]
		}},
		{"wrong opening band", func(in *PDFInputs) { in.BBox[6].Blocks[0] = cisFixtureBlock(30, 50, 14, "Profile Definitions") }},
		{"misordered controls", func(in *PDFInputs) {
			in.BBox[11].Blocks[0], in.BBox[12].Blocks[0] = in.BBox[12].Blocks[0], in.BBox[11].Blocks[0]
		}},
		{"truncated appendix", func(in *PDFInputs) { in.BBox[13].Blocks[0].Lines = in.BBox[13].Blocks[0].Lines[:1] }},
		{"history column", func(in *PDFInputs) { in.BBox[19].Blocks[3] = cisFixtureBlock(180, 60, 10, "Description") }},
		{"extra header", func(in *PDFInputs) { in.BBox[20].Blocks[0] = cisFixtureBlock(30, 20, 20, "Overview") }},
		{"truncated history", func(in *PDFInputs) { in.BBox = in.BBox[:20]; in.Layout = in.Layout[:20] }},
		{"margin intrusion", func(in *PDFInputs) {
			in.BBox[20].Blocks = append(in.BBox[20].Blocks, cisFixtureBlock(20, 90, 10, "HiddenSentinel"))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in, p := cisFixtureDocument()
			tc.change(&in)
			got, err := cisBenchmarkPages(in, cisFixtureDigest, p)
			if got != nil || err == nil || strings.Contains(err.Error(), "HiddenSentinel") {
				t.Fatalf("expected private rejection: %v", err)
			}
		})
	}
}
