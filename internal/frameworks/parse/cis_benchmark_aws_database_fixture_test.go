package parse

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

type cisAWSDatabaseSample struct {
	in      PDFInputs
	profile cisProfile
}

func cisAWSDatabaseNumber(v float64) string { return strconv.FormatFloat(v, 'f', 4, 64) }

func cisAWSDatabaseCell(x, end, top, bottom float64, text string) pdftext.Block {
	tokens := strings.Fields(text)
	words := make([]pdftext.Word, len(tokens))
	step := (end - x) / float64(len(tokens))
	for i, token := range tokens {
		left := x + float64(i)*step
		words[i] = pdftext.Word{XMin: cisAWSDatabaseNumber(left), XMax: cisAWSDatabaseNumber(left + step - 1), YMin: cisAWSDatabaseNumber(top), YMax: cisAWSDatabaseNumber(bottom), Text: token}
	}
	words[len(words)-1].XMax = cisAWSDatabaseNumber(end)
	return pdftext.Block{Lines: []pdftext.Line{{Words: words}}}
}

type cisAWSDatabasePage struct {
	blocks []pdftext.Block
	lines  []string
}

func (p *cisAWSDatabasePage) cell(x, end, top, bottom float64, text string) {
	p.blocks = append(p.blocks, cisAWSDatabaseCell(x, end, top, bottom, text))
}

func (p *cisAWSDatabasePage) line(top, bottom, end float64, text string) {
	p.cell(72.024, end, top, bottom, text)
	p.lines = append(p.lines, text)
}

func (p *cisAWSDatabasePage) opening(top float64, text string) {
	p.line(top, top+17.7954, 275, text)
}

func (p *cisAWSDatabasePage) recommendation(id string, omit ...string) {
	p.opening(54.5562, id+" Paper dial (Manual)")
	y := 90.0
	for _, field := range []struct {
		label, value string
		width        float64
	}{
		{"Profile Applicability:", "• Level 1", 116.136},
		{"Description:", "A dial.", 70.104},
		{"Rationale:", "Read time.", 58.092},
		{"Impact:", "None seen.", 42.768},
		{"Audit:", "Look.", 34.62},
		{"Remediation:", "Turn.", 76.128},
		{"Default Value:", "Still.", 80.148},
		{"References:", "Atlas.", 68.748},
		{"Additional Information:", "Read twice.", 132.036},
	} {
		if slices.Contains(omit, field.label) {
			continue
		}
		p.line(y, y+13, 72.024+field.width, field.label)
		p.line(y+22, y+35, 135, field.value)
		if field.label == "Audit:" {
			p.cell(83.424, 105.024, y+42, y+51.189, "read")
			p.cell(118.94, 140.54, y+58, y+67.189, "show")
			p.lines = append(p.lines, "  read", "        show")
			y += 32
		}
		y += 44
	}
	p.line(y, y+13, 148.716, "CIS Controls:")
	p.cell(85, 125, 560, 573.38, "Controls")
	p.cell(85, 125, 573.8, 587.18, "Version")
	p.cell(170, 220, 566.9, 580.28, "Control")
	for i, x := range []float64{436, 473, 511} {
		p.cell(x, x+20, 566.9, 580.28, "IG "+strconv.Itoa(i+1))
	}
	p.cell(88, 105, 600, 613, "v8")
	p.cell(160, 210, 600, 613, "Blue")
	p.cell(512, 522, 600, 613, "●")
	p.lines = append(p.lines, "     Controls", "                Control      IG 1  IG 2  IG 3", "     Version", "     v8         Blue                       ●")
}

func (p *cisAWSDatabasePage) checklist(top float64, ids ...string) {
	p.cell(498, 517, top, top+10, "Set")
	p.cell(177, 370, top+15, top+25, "CIS Benchmark Recommendation")
	p.cell(482, 533.92, top+15, top+25, "Correctly")
	p.cell(481, 501, top+30, top+40, "Yes")
	p.cell(516, 531, top+30, top+40, "No")
	p.lines = append(p.lines, "Set", "CIS Benchmark Recommendation  Correctly", "Yes No")
	for i, id := range ids {
		y := top + 60 + float64(i)*29
		if i > 0 {
			p.lines = append(p.lines, "")
		}
		p.cell(77, 100, y, y+13, id)
		if !strings.HasPrefix(id, "2.") || id == "2.1" {
			p.cell(165, 310, y, y+13, "Stands")
			p.lines = append(p.lines, id+"  Stands")
			continue
		}
		p.cell(165, 480.572, y, y+13, "Paper dial (Manual)")
		p.cell(486, 496, y, y+13, "☐")
		p.cell(519, 529, y, y+13, "☐")
		p.lines = append(p.lines, id+"  Paper dial (Manual)  ☐  ☐")
	}
}

func (p *cisAWSDatabasePage) history() {
	p.cell(97, 122, 107.36, 120, "Date")
	p.cell(163, 206, 107.36, 120, "Version")
	p.cell(349, 414, 107.36, 120, "Description")
	p.cell(213, 520, 140, 153, "First wrapped")
	p.cell(97, 130, 145.88, 158.88, "Noon")
	p.cell(163, 180, 145.88, 158.88, "Two")
	p.cell(213, 520, 153.8, 166.8, "second line")
	p.lines = append(p.lines, "Date Version Description", "", "Noon  Two  First wrapped", "           second line")
}

func cisAWSDatabaseRegions() cisRegions {
	return cisRegions{
		pages: 416, contents: 3, overview: 6, intro: [4]int{10, 11, 14, 15}, main: 16, summary: 390,
		appendices: [8]int{397, 399, 402, 405, 406, 408, 411, 415}, history: 416,
	}
}

func cisAWSDatabaseFixture(omit map[string][]string) cisAWSDatabaseSample {
	profile := cisAWSDatabase211()
	r := cisAWSDatabaseRegions()
	regions := map[int]string{2: "Terms of Use", r.contents: "Table of Contents", r.overview: "Overview", r.main: "Recommendations", r.summary: "Appendix: Summary Table", r.history: "Appendix: Change History"}
	appendix := map[int]string{}
	for i, page := range r.appendices {
		name, second := "Appendix: CIS Controls v"+strconv.Itoa(8-i/4), "Unmapped Recommendations"
		if i%4 != 3 {
			name, second = name+" IG "+strconv.Itoa(i%4+1), "Mapped Recommendations"
		}
		regions[page], appendix[page] = name, second
	}
	intro := map[int]string{}
	for i, page := range r.intro {
		intro[page] = []string{"Consensus Guidance", "Typographical Conventions", "Profile Definitions", "Acknowledgements"}[i]
	}
	var in PDFInputs
	var grid [][8]uint32
	for page := 1; page <= r.pages; page++ {
		var p cisAWSDatabasePage
		if title := regions[page]; title != "" {
			p.line(54.9962, 86.1716, 380, title)
		}
		switch {
		case appendix[page] != "":
			p.line(91.7162, 122.8916, 380, appendix[page])
		case intro[page] != "":
			p.opening(54.5562, intro[page])
		case page == r.main:
			p.opening(103.2962, "1 Stands")
			p.line(140, 153, 135, "Quiet notes.")
		case page > r.main && page <= r.main+2:
			p.opening(54.5562, []string{"2", "2.1"}[page-r.main-1]+" Stands")
		case page > r.main+2 && page <= r.main+5:
			id := "2." + strconv.Itoa(page-r.main-1)
			const layout = 11
			p.recommendation(id, omit[id]...)
			grid = append(grid, [8]uint32{uint32(page), layout, layout, 0, 0, 1, 0, 2}, [8]uint32{uint32(page), layout + 1, layout + 1, 0, 0, 2, 0, 8})
		case page > r.main+5 && page <= r.main+8:
			p.opening(54.5562, strconv.Itoa(page-r.main-3)+" Stands")
		case page == r.summary:
			p.checklist(104, "1", "2")
		case page > r.summary && page < r.summary+5:
			p.checklist(57, []string{"2.1", "2.2", "2.3", "2.4"}[page-r.summary-1])
		case page == r.summary+5:
			p.checklist(57, "3", "4")
		case page == r.summary+6:
			p.checklist(57, "5")
		case page == r.history:
			p.history()
		case regions[page] == "":
			p.line(120, 133, 210, "Invented note.")
		}
		if page > 1 {
			footer := "Page " + strconv.Itoa(page-1)
			p.cell(502, 540, 760, 769, footer)
			p.lines = append(p.lines, footer)
		}
		in.BBox = append(in.BBox, pdftext.Page{Width: "612", Height: "792", Blocks: p.blocks})
		in.Layout = append(in.Layout, strings.Join(p.lines, "\n"))
	}
	profile.gridSHA = cisTestGridHash(grid...)
	profile.text.labelLines = cisLabelLines{}
	return cisAWSDatabaseSample{in, profile}
}

const cisAWSDatabaseAll = 1<<10 - 1

func cisAWSDatabaseShort() cisAWSDatabaseSample {
	s := cisAWSDatabaseFixture(map[string][]string{"2.3": {"References:"}})
	s.profile.text.fieldSHA = cisAWSDatabasePin(cisAWSDatabaseAll, cisAWSDatabaseAll&^(1<<7), cisAWSDatabaseAll)
	return s
}

func cisAWSDatabasePin(masks ...uint32) string {
	return cisTestFieldHash(append(append([]uint32{0, 0, 0}, masks...), 0, 0, 0)...)
}

func (s cisAWSDatabaseSample) parse() ([]Node, error) {
	return cisBenchmarkPagesResolved(s.in, cisAWSDatabase211SHA, s.profile)
}

func (s cisAWSDatabaseSample) check(t *testing.T, fails string) []Node {
	t.Helper()
	nodes, err := s.parse()
	if fails == "" {
		if err != nil || len(nodes) != 9 {
			t.Fatalf("invented document failed: %d, %v", len(nodes), err)
		}
		return nodes
	}
	if err == nil || nodes != nil || err.Error() != fails {
		t.Fatalf("wrong result: %v", err)
	}
	return nil
}
