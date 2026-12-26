package parse

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

const cisAWSStorageAllFields = 1<<cisFieldCount - 1

type cisAWSStorageSample struct {
	page   pdftext.Page
	layout []string
}

func (s *cisAWSStorageSample) cell(x, end, top, bottom float64, text string) {
	number := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	tokens := strings.Fields(text)
	step := (end - x) / float64(len(tokens))
	words := make([]pdftext.Word, len(tokens))
	for i, token := range tokens {
		left := x + float64(i)*step
		words[i] = pdftext.Word{XMin: number(left), XMax: number(left + step - 1), YMin: number(top), YMax: number(bottom), Text: token}
	}
	words[len(words)-1].XMax = number(end)
	s.page.Blocks = append(s.page.Blocks, pdftext.Block{Lines: []pdftext.Line{{Words: words}}})
}

func (s *cisAWSStorageSample) line(top, bottom, end float64, text string) {
	s.cell(72.024, end, top, bottom, text)
	s.layout = append(s.layout, text)
}

func (s *cisAWSStorageSample) controls() {
	s.line(520, 533, 148.716, "CIS Controls:")
	s.cell(85, 125, 550, 563.38, "Controls")
	s.cell(85, 125, 563.8, 577.18, "Version")
	s.cell(170, 220, 556.9, 570.28, "Control")
	for i, x := range []float64{436, 473, 511} {
		s.cell(x, x+20, 556.9, 570.28, "IG "+strconv.Itoa(i+1))
	}
	s.cell(88, 105, 600, 613, "v8")
	s.cell(160, 210, 600, 613, "Blue")
	s.cell(512, 522, 600, 613, "●")
	s.layout = append(s.layout, "     Controls", "                Control      IG 1  IG 2  IG 3", "     Version", "     v8         Blue                       ●")
}

func (s *cisAWSStorageSample) checklist(first bool, ids ...string) {
	y := 57.0
	if first {
		s.line(54.9962, 86.1716, 380, "Appendix: Summary Table")
		y = 104
	}
	s.cell(490, 510, y, y+10, "Set")
	s.cell(100, 350, y+15, y+25, "CIS Benchmark Recommendation")
	s.cell(482, 533, y+15, y+25, "Correctly")
	s.cell(481, 501, y+30, y+40, "Yes")
	s.cell(516, 531, y+30, y+40, "No")
	s.layout = append(s.layout, "Set", "CIS Benchmark Recommendation  Correctly", "Yes No")
	for i, id := range ids {
		title, marks := "Stands", ""
		y = 160 + float64(i)*29
		if i > 0 {
			s.layout = append(s.layout, "")
		}
		if strings.Contains(id, ".") {
			title, marks = "Paper dial (Manual)", "  ☐  ☐"
			s.cell(481, 501.988, y, y+13, "☐")
			s.cell(516, 531, y, y+13, "☐")
		}
		s.cell(77, 99, y, y+13, id)
		s.cell(165, 310, y, y+13, title)
		s.layout = append(s.layout, id+"  "+title+marks)
	}
}

func cisAWSStorageFieldText(i int) (string, string, float64) {
	return cisFields()[i].label, []string{"• Level 1", "Read two.", "Read three.", "Read four.", "Read five.", "Read six.", "Read seven.", "Read eight.", "Read nine."}[i],
		[]float64{188.16, 142.128, 130.116, 114.792, 106.644, 148.152, 152.172, 140.772, 204.06}[i]
}

func cisAWSStorageFixture(masks [6]uint32) (PDFInputs, cisProfile) {
	var in PDFInputs
	var grid [8]uint32
	p := cisAWSStorage101()
	opening := map[int]string{161: "2.1", 162: "2.2", 163: "2.3", 164: "2.4", 166: "2.5", 167: "2.6"}
	for page := 1; page <= 185; page++ {
		s := &cisAWSStorageSample{page: pdftext.Page{Width: "612", Height: "792"}}
		region := func(title string) { s.line(54.9962, 86.1716, 380, title) }
		id := opening[page]
		switch {
		case page == 2 || page == 3 || page == 6:
			region(map[int]string{2: "Terms of Use", 3: "Table of Contents", 6: "Overview"}[page])
		case page == 10 || page == 11 || page == 14 || page == 15:
			s.line(54.5562, 72.3516, 275, map[int]string{10: "Consensus Guidance", 11: "Typographical Conventions", 14: "Profile Definitions", 15: "Acknowledgements"}[page])
		case page == 16:
			region("Recommendations")
			s.line(103.2962, 121.0916, 175, "1 Stands")
		case page == 17:
			s.line(54.5562, 72.3516, 175, "2 Stands")
		case id != "":
			mask := masks[int(id[2]-'1')]
			s.line(54.5562, 72.3516, 275, id+" Paper dial (Manual)")
			for i := range cisFieldCount - 1 {
				if mask&(1<<i) == 0 {
					continue
				}
				label, text, right := cisAWSStorageFieldText(i)
				y := 90 + float64(i)*46
				if id == "2.4" && i == 5 {
					y = 730
				}
				s.line(y, y+13, right, label)
				if id == "2.4" && i == 4 {
					s.layout = append(s.layout, "")
					p.text.subheads = []cisFieldSubhead{{
						owner: 5, field: 4, page: page, layout: len(s.layout), block: len(s.page.Blocks), before: 1, words: 2,
						box:      pciBox{72.024, 295.5238, 148.716, 311.1784},
						wordSHA:  cisTestWordHash(pciBox{72.024, 295.5238, 109.37, 311.1784}, pciBox{110.37, 295.5238, 148.716, 311.1784}),
						previous: cisSubheadNeighbor{layout: len(s.layout) - 2, block: len(s.page.Blocks) - 1, box: pciBox{72.024, y, right, y + 13}, kind: cisLabel},
						next:     cisSubheadNeighbor{layout: len(s.layout) + 1, block: len(s.page.Blocks) + 1, box: pciBox{72.024, 320, 135, 333}, kind: cisProse},
					}}
					s.cell(72.024, 148.716, 295.5238, 311.1784, "Paper Clock")
					s.page.Blocks[len(s.page.Blocks)-1].Lines[0].Words[0].XMax, s.page.Blocks[len(s.page.Blocks)-1].Lines[0].Words[1].XMin = "109.37", "110.37"
					s.layout = append(s.layout, "Paper Clock")
					y = 300
				}
				if id == "2.4" && i == 5 {
					break
				}
				s.line(y+20, y+33, 135, text)
				if id == "2.1" && i == 5 {
					grid = [8]uint32{uint32(page), uint32(len(s.layout)), uint32(len(s.page.Blocks)), 0, 0, 1, 0, 2}
					s.cell(83.424, 105.024, y+36, y+45.189, "read")
					s.layout = append(s.layout, "  read")
				}
			}
			if id != "2.4" {
				s.controls()
			}
		case page == 165:
			_, text, _ := cisAWSStorageFieldText(5)
			s.line(60, 73, 135, text)
			for i := 6; i < cisFieldCount-1; i++ {
				if masks[3]&(1<<i) != 0 {
					label, text, right := cisAWSStorageFieldText(i)
					y := 100 + float64(i-6)*46
					s.line(y, y+13, right, label)
					s.line(y+20, y+33, 135, text)
				}
			}
			s.controls()
		case page >= 168 && page <= 171:
			s.checklist(page == 168, [][]string{{"1", "2"}, {"2.1", "2.2"}, {"2.3", "2.4"}, {"2.5", "2.6"}}[page-168]...)
		case slices.Contains([]int{172, 173, 175, 177, 178, 179, 181, 183}, page):
			index := slices.Index([]int{172, 173, 175, 177, 178, 179, 181, 183}, page)
			name, second := "Appendix: CIS Controls v"+strconv.Itoa(8-index/4), "Unmapped Recommendations"
			if index%4 != 3 {
				name += " IG " + strconv.Itoa(index%4+1)
				second = "Mapped Recommendations"
			}
			region(name)
			s.line(91.7162, 122.8916, 380, second)
		case page == 185:
			region("Appendix: Change History")
			s.cell(102, 121, 107.36, 120, "Date")
			s.cell(165, 197, 107.36, 120, "Version")
			s.cell(347, 406, 107.36, 120, "Description")
			s.layout = append(s.layout, "Date Version Description")
		default:
			s.line(120, 133, 210, "Invented note.")
		}
		if page > 1 {
			footer := "Page " + strconv.Itoa(page-1)
			s.cell(502, 540, 760, 769, footer)
			s.layout = append(s.layout, footer)
		}
		in.Layout = append(in.Layout, strings.Join(s.layout, "\n"))
		in.BBox = append(in.BBox, s.page)
	}
	p.gridSHA = cisTestGridHash(grid)
	p.text.labelLines = cisLabelLines{}
	p.text.fieldSHA = cisTestFieldHash(append([]uint32{0, 0}, masks[:]...)...)
	return in, p
}

func cisAWSStorageBody(id string, mask uint32) string {
	var b strings.Builder
	b.WriteString("Assessment Status:\nManual\n\n")
	for i := range cisFieldCount - 1 {
		if mask&(1<<i) == 0 {
			continue
		}
		label, text, _ := cisAWSStorageFieldText(i)
		b.WriteString(label + "\n")
		if id == "2.4" && i == 4 {
			b.WriteString("Paper Clock\n\n")
		}
		b.WriteString(text + "\n\n")
		if id == "2.1" && i == 5 {
			b.WriteString("  read\n\n")
		}
	}
	b.WriteString("CIS Controls:\n     Controls\n                Control      IG 1  IG 2  IG 3\n     Version\n     v8         Blue                       ●")
	return b.String()
}

func cisAWSStorageMasks() [6]uint32 {
	const all = cisAWSStorageAllFields
	return [6]uint32{all, all &^ (1 << 7), all &^ (1<<2 | 1<<3 | 1<<5), all &^ (1<<6 | 1<<8), all &^ (1<<1 | 1<<7), all &^ (1<<3 | 1<<4 | 1<<6 | 1<<7 | 1<<8)}
}

func cisWantAWSStorage(t *testing.T, nodes []Node, masks [6]uint32) {
	t.Helper()
	if len(nodes) != 8 {
		t.Fatalf("parsed %d nodes", len(nodes))
	}
	for i, mask := range masks {
		id := "2." + strconv.Itoa(i+1)
		n := nodes[i+2]
		if n.Citation != id || n.Parent != 1 || n.Kind != "recommendation" || n.PublisherTitle != "Paper dial" || n.Body != cisAWSStorageBody(id, mask) {
			t.Errorf("wrong recommendation %s: %q", id, n.Body)
		}
	}
}
