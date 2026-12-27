package parse

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func cisOCIFixture() PDFInputs {
	var in PDFInputs
	number := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	for page := 1; page <= 233; page++ {
		p := pdftext.Page{Width: "612", Height: "792"}
		var lines []string
		cell := func(x, end, top, bottom float64, text string) {
			tokens := strings.Fields(text)
			words := make([]pdftext.Word, len(tokens))
			step := (end - x) / float64(len(tokens))
			for i, token := range tokens {
				left := x + float64(i)*step
				words[i] = pdftext.Word{XMin: number(left), XMax: number(left + step - 1), YMin: number(top), YMax: number(bottom), Text: token}
			}
			words[len(words)-1].XMax = number(end)
			p.Blocks = append(p.Blocks, pdftext.Block{Lines: []pdftext.Line{{Words: words}}})
		}
		line := func(y, bottom, end float64, text string) {
			cell(72.024, end, y, bottom, text)
			lines = append(lines, text)
		}
		region := func(title string) { line(54.9962, 86.1716, 380, title) }
		switch page {
		case 2, 3, 6:
			region(map[int]string{2: "Terms of Use", 3: "Table of Contents", 6: "Overview"}[page])
		case 10, 11, 14, 15:
			line(54.5562, 72.3516, 275, map[int]string{10: "Consensus Guidance", 11: "Typographical Conventions", 14: "Profile Definitions", 15: "Acknowledgements"}[page])
		case 16:
			region("Recommendations")
			line(103.2962, 121.0916, 175, "1 Stands")
		case 17, 18, 78:
			id := map[int]string{17: "2", 18: "2.1", 78: "3"}[page]
			line(54.5562, 72.3516, 175, id+" Stands")
		case 68, 72, 77:
			id := map[int]string{68: "2.2", 72: "2.3", 77: "2.4"}[page]
			line(54.5562, 72.3516, 275, id+" Paper dial (Manual)")
			line(100, 113, 188.16, "Profile Applicability:")
			line(120, 133, 125, "• Level 1")
			line(160, 173, 142.128, "Description:")
			line(180, 193, 125, "A dial.")
			line(220, 233, 130.116, "Rationale:")
			line(240, 253, 125, "Read time.")
			line(280, 293, 106.644, "Audit:")
			line(300, 313, 125, "Look.")
			if page != 77 {
				break
			}
			fallthrough
		case 71, 75:
			line(340, 353, 148.152, "Remediation:")
			line(360, 373, 125, "Turn.")
			line(400, 413, 140.772, "References:")
			line(420, 433, 125, "Atlas.")
			if page == 75 {
				break
			}
			fallthrough
		case 76:
			cell(83.424, 105.024, 440, 449.189, "read")
			lines = append(lines, "  read")
			line(460, 473, 148.716, "CIS Controls:")
			cell(85, 125, 500, 513.38, "Controls")
			cell(85, 125, 513.8, 527.18, "Version")
			cell(170, 220, 506.9, 520.28, "Control")
			for i, x := range []float64{436, 473, 511} {
				cell(x, x+20, 506.9, 520.28, "IG "+strconv.Itoa(i+1))
			}
			cell(88, 105, 550, 563, "v8")
			cell(160, 210, 550, 563, "Blue")
			cell(512, 522, 550, 563, "●")
			lines = append(lines, "     Controls", "                Control      IG 1  IG 2  IG 3", "     Version", "     v8         Blue                       ●")
		case 73:
			lines = append(lines, strings.Repeat("\n", 19))
			for i := range 17 {
				y := 80 + float64(i)*25
				line(y, y+13, 135, "Notes.")
			}
			cell(83.424, 105.024, 600, 609.189, "read")
			cell(83.424, 105.024, 620, 629.189, "show")
			p.Blocks[17].Lines = append(p.Blocks[17].Lines, p.Blocks[18].Lines...)
			p.Blocks = p.Blocks[:18]
			lines = append(lines, "  read", "  show", "")
			line(652.36, 665.74, 148.716, "Paper Clock:")
			words := p.Blocks[18].Lines[0].Words
			words[0].XMax = "106.02"
			words[1].XMin = "109.32"
			line(676, 689.38, 210, "Fold twice.")
		case 206, 207, 208, 209, 210:
			y := 57.0
			if page == 206 {
				region("Appendix: Summary Table")
				y = 104
			}
			cell(490, 510, y, y+10, "Set")
			cell(100, 350, y+15, y+25, "CIS Benchmark Recommendation")
			cell(482, 533, y+15, y+25, "Correctly")
			cell(481, 501, y+30, y+40, "Yes")
			cell(516, 531, y+30, y+40, "No")
			lines = append(lines, "Set", "CIS Benchmark Recommendation  Correctly", "Yes No")
			ids := [][]string{{"1"}, {"2"}, {"2.1"}, {"2.2", "2.3"}, {"2.4", "3"}}
			for i, id := range ids[page-206] {
				title, marks := "Stands", ""
				y = 160 + float64(i)*29
				if i > 0 {
					lines = append(lines, "")
				}
				if id == "2.2" || id == "2.3" || id == "2.4" {
					title, marks = "Paper dial (Manual)", "  ☐  ☐"
					cell(481, 501.988, y, y+13, "☐")
					cell(516, 531, y, y+13, "☐")
				}
				cell(77, 100, y, y+13, id)
				cell(165, 310, y, y+13, title)
				lines = append(lines, id+"  "+title+marks)
			}
		case 211, 212, 214, 216, 218, 219, 221, 223:
			index := map[int]int{211: 0, 212: 1, 214: 2, 216: 3, 218: 4, 219: 5, 221: 6, 223: 7}[page]
			name := "Appendix: CIS Controls v" + strconv.Itoa(8-index/4)
			second := "Unmapped Recommendations"
			if index%4 != 3 {
				name += " IG " + strconv.Itoa(index%4+1)
				second = "Mapped Recommendations"
			}
			region(name)
			line(91.7162, 122.8916, 380, second)
		case 225:
			region("Appendix: Change History")
			cell(102, 125, 107.36, 120, "Date")
			cell(165, 205, 107.36, 120, "Version")
			cell(347, 412, 107.36, 120, "Description")
			lines = append(lines, "Date Version Description")
		default:
			line(120, 133, 210, "Invented note.")
		}
		if page > 1 {
			footer := "Page " + strconv.Itoa(page-1)
			cell(502, 540, 760, 769, footer)
			lines = append(lines, footer)
		}
		in.Layout = append(in.Layout, strings.Join(lines, "\n"))
		in.BBox = append(in.BBox, p)
	}
	return in
}

func cisOCIGridFixture() cisProfile {
	p := cisOCIFoundations312()
	p.gridSHA = cisTestGridHash([8]uint32{71, 4, 4, 0, 0, 1, 0, 2}, [8]uint32{73, 37, 17, 0, 0, 1, 0, 2}, [8]uint32{73, 38, 17, 1, 0, 1, 0, 2}, [8]uint32{76, 0, 0, 0, 0, 1, 0, 2}, [8]uint32{77, 13, 13, 0, 0, 1, 0, 2})
	p.text.labelLines = cisLabelLines{sha: cisTestLabelHash([5]uint32{4, 4, 73, 40, 18})}
	return p
}

func TestCISBenchmark_OCI(t *testing.T) {
	const name = "cisbenchocifoundations-v3-1-2-pdf"
	table := Default()
	entry, ok := table.Requirements(name)
	if !ok || entry.Revision != "2" || entry.EditionCode != "cisbenchocifoundations" || entry.EditionVersion != "v3.1.2" || entry.Role != "text" || entry.Format != "pdf" || !entry.Layout || !entry.BBox || entry.OCRPages || entry.Replacement != 0 || !table.NeedsPDF(name) {
		t.Fatal("missing or invalid OCI benchmark binding")
	}
	in := cisOCIFixture()
	count := 7
	if result, err := table.ParsePDF(name, in, entry.SourceSHA, &count); err == nil || result != nil {
		t.Fatal("unbound literal inventory accepted")
	}
	parseFixture := func(expected *int) (*Result, error) {
		nodes, err := cisBenchmarkPagesResolved(in, entry.SourceSHA, cisOCIGridFixture())
		result, err := finish(nodes, err, expected)
		if err != nil {
			return nil, err
		}
		return result, nil
	}
	got, err := parseFixture(&count)
	if err != nil || got == nil || len(got.Nodes) != count {
		t.Fatalf("invented OCI document failed: %v", err)
	}
	want := "Assessment Status:\nManual\n\nProfile Applicability:\n• Level 1\n\nDescription:\nA dial.\n\nRationale:\nRead time.\n\nAudit:\nLook.\n\nRemediation:\nTurn.\n\nReferences:\nAtlas.\n\n  read\n\nCIS Controls:\n     Controls\n                Control      IG 1  IG 2  IG 3\n     Version\n     v8         Blue                       ●"
	if n := got.Nodes[5]; n.Citation != "2.4" || n.Parent != 1 || n.Kind != "recommendation" || n.PublisherTitle != "Paper dial" || n.Body != want {
		t.Fatal("wrong recommendation, optional fields or procedure")
	}
	audit := "Look. Notes." + strings.Repeat("\n\nNotes.", 16) + "\n\n  read\n  show\n\nPaper Clock:\n\nFold twice. Invented note."
	if n := got.Nodes[4]; n.Citation != "2.3" || n.Parent != 1 || n.Body != strings.Replace(want, "Look.", audit, 1) {
		t.Fatal("lost or misplaced Audit subheading")
	}
	for _, digest := range []string{cisGCPFoundation501SHA, cisAWSFoundations710SHA} {
		if result, err := table.ParsePDF(name, in, digest, &count); err == nil || result != nil || err.Error() != "source fingerprint mismatch" {
			t.Fatal("accepted a different edition")
		}
	}
	count++
	if result, err := parseFixture(&count); err == nil || result != nil {
		t.Fatal("accepted a wrong inventory total")
	}
	count--
	in.BBox[209].Blocks[5].Lines[0].Words[0].XMax = "501.989"
	if result, err := parseFixture(&count); err == nil || result != nil || strings.Contains(err.Error(), "Paper dial") {
		t.Fatal("accepted an out-of-band checklist mark or exposed input")
	}
}

func TestCISBenchmark_OCIBounds(t *testing.T) {
	p := cisOCIFoundations312()
	f := p.text
	for _, rel := range p.geometry.relations(&p.main, &f, &p.summary, &p.regions) {
		for _, b := range rel.bands {
			for _, point := range []float64{math.Nextafter(b.min, math.Inf(-1)), b.min, b.max, math.Nextafter(b.max, math.Inf(1))} {
				line := cisLine{words: []cisWord{{pciBox: pciBox{ymin: point}}}}
				if (b.position(line, cisTop) == cisInside) != (point == b.min || point == b.max) {
					t.Fatalf("%s accepts an incorrect boundary", rel.field)
				}
			}
		}
	}
	for _, tc := range []struct {
		split bool
		limit float64
	}{{false, 2.7099999999999795}, {true, 4.237500000000011}} {
		for _, d := range []float64{tc.limit, math.Nextafter(tc.limit, math.Inf(1))} {
			line := func(x, bottom float64, text string) cisLine {
				box := pciBox{xmin: x, xmax: x + 4, ymax: bottom}
				return cisLine{pciBox: box, text: text, words: []cisWord{{pciBox: box, Text: text}}}
			}
			cells := []cisLine{line(90, 2*(2*tc.limit-d), "v8"), line(160, 4*tc.limit, "Blue")}
			raw := []cisLayout{{raw: "     v8         Blue"}}
			if tc.split {
				cells = append(cells, line(512, 4*tc.limit, "●"))
				raw = append(raw, cisLayout{raw: strings.Repeat(" ", 99) + "●"})
			}
			f.mapping.layoutColumns.count = 5
			f.mapping.layoutColumns.slots[2] = cisBand{90, 90}
			f.mapping.layoutColumns.slots[3] = cisBand{95, 95}
			f.mapping.layoutColumns.slots[4] = cisBand{99, 99}
			if (f.projectCandidate(cells, cisBand{0, 4 * tc.limit}, raw) != nil) != (d == tc.limit) {
				t.Fatalf("incorrect alignment threshold, split=%t", tc.split)
			}
		}
	}
}
