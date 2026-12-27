package parse

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

type cisAWSComputePage struct {
	page  pdftext.Page
	lines []string
}

func (p *cisAWSComputePage) cell(x, end, top, bottom float64, text string) {
	number := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	tokens := strings.Fields(text)
	words := make([]pdftext.Word, len(tokens))
	step := (end - x) / float64(len(tokens))
	for i, token := range tokens {
		left := x + float64(i)*step
		words[i] = pdftext.Word{XMin: number(left), XMax: number(left + step - 1), YMin: number(top), YMax: number(bottom), Text: token}
	}
	words[len(words)-1].XMax = number(end)
	p.page.Blocks = append(p.page.Blocks, pdftext.Block{Lines: []pdftext.Line{{Words: words}}})
}

func (p *cisAWSComputePage) line(top, bottom, end float64, text string) {
	p.cell(72.024, end, top, bottom, text)
	p.lines = append(p.lines, text)
}

type cisAWSComputeField struct {
	end          float64
	label, value string
}

func cisAWSComputeFields() []cisAWSComputeField {
	return []cisAWSComputeField{
		{188.16, "Profile Applicability:", "• Level 1"},
		{142.128, "Description:", "A dial."},
		{130.116, "Rationale:", "Read time."},
		{114.792, "Impact:", "None."},
		{106.644, "Audit:", "Look."},
		{148.152, "Remediation:", "Turn."},
		{152.172, "Default Value:", "Still."},
		{140.772, "References:", "Atlas."},
		{204.06, "Additional Information:", "Read twice."},
	}
}

const cisAWSComputeTable = "     Controls\n                Control      IG 1  IG 2  IG 3\n     Version\n     v8         Blue                       ●"

func (p *cisAWSComputePage) recommendation(id string, omitted []string, audit func(*cisAWSComputePage)) {
	p.line(54.5562, 72.3516, 275, id+" Paper dial (Manual)")
	y := 80.0
	for _, field := range cisAWSComputeFields() {
		if slices.Contains(omitted, field.label) {
			continue
		}
		p.line(y, y+13, field.end, field.label)
		p.line(y+18, y+31, 125, field.value)
		y += 40
		if field.label == "Audit:" && audit != nil {
			audit(p)
			y = 480
		}
	}
	p.line(y, y+13, 148.716, "CIS Controls:")
	p.cell(85, 125, y+20, y+33.38, "Controls")
	p.cell(85, 125, y+33.8, y+47.18, "Version")
	p.cell(170, 220, y+26.9, y+40.28, "Control")
	for i, x := range []float64{436, 473, 511} {
		p.cell(x, x+20, y+26.9, y+40.28, "IG "+strconv.Itoa(i+1))
	}
	p.cell(88, 105, y+60, y+73, "v8")
	p.cell(160, 210, y+60, y+73, "Blue")
	p.cell(512, 522, y+60, y+73, "●")
	p.lines = append(p.lines, cisAWSComputeTable)
}

func (p *cisAWSComputePage) checklist(first bool, ids ...string) {
	y := 57.0
	if first {
		p.line(54.9962, 86.1716, 380, "Appendix: Summary Table")
		y = 104
	}
	p.cell(490, 510, y, y+10, "Set")
	p.cell(100, 350, y+15, y+25, "CIS Benchmark Recommendation")
	p.cell(482, 533, y+15, y+25, "Correctly")
	p.cell(481, 501, y+30, y+40, "Yes")
	p.cell(516, 531, y+30, y+40, "No")
	p.lines = append(p.lines, "Set", "CIS Benchmark Recommendation  Correctly", "Yes No")
	for i, id := range ids {
		title, marks := "Stands", ""
		y = 160 + float64(i)*29
		if i > 0 {
			p.lines = append(p.lines, "")
		}
		if strings.Contains(id, ".") {
			title, marks = "Paper dial (Manual)", "  ☐  ☐"
			p.cell(481, 501.988, y, y+13, "☐")
			p.cell(516, 531, y, y+13, "☐")
		}
		p.cell(77, 100, y, y+13, id)
		p.cell(165, 310, y, y+13, title)
		p.lines = append(p.lines, id+"  "+title+marks)
	}
}

func cisAWSComputeRegions() cisRegions {
	return cisRegions{
		pages: 313, contents: 3, overview: 6, intro: [4]int{10, 11, 14, 15}, main: 16, summary: 286,
		appendices: [8]int{293, 295, 298, 301, 303, 305, 308, 311}, history: 313,
	}
}

func cisAWSComputeFixture(omitted map[string][]string, audit func(*cisAWSComputePage)) (PDFInputs, cisProfile) {
	p := cisAWSCompute201()
	r := cisAWSComputeRegions()
	openers := map[int]string{2: "Terms of Use", r.contents: "Table of Contents", r.overview: "Overview", r.main: "Recommendations", r.history: "Appendix: Change History"}
	seconds := map[int]string{}
	for i, page := range r.appendices {
		openers[page], seconds[page] = "Appendix: CIS Controls v"+strconv.Itoa(8-i/4), "Unmapped Recommendations"
		if i%4 != 3 {
			openers[page] += " IG " + strconv.Itoa(i%4+1)
			seconds[page] = "Mapped Recommendations"
		}
	}
	intro := map[int]string{}
	for i, name := range []string{"Consensus Guidance", "Typographical Conventions", "Profile Definitions", "Acknowledgements"} {
		intro[r.intro[i]] = name
	}
	body := []string{"1", "1.1", "1.2", "1.3", "2", "2.1", "2.2", "3"}
	checks := [][]string{{"1"}, {"1.1"}, {"1.2"}, {"1.3"}, {"2"}, {"2.1"}, {"2.2", "3"}}
	var in PDFInputs
	for n := 1; n <= r.pages; n++ {
		b := &cisAWSComputePage{page: pdftext.Page{Width: "612", Height: "792"}}
		if text, ok := openers[n]; ok {
			b.line(54.9962, 86.1716, 380, text)
		}
		if text, ok := seconds[n]; ok {
			b.line(91.7162, 122.8916, 380, text)
		}
		if text, ok := intro[n]; ok {
			b.line(54.5562, 72.3516, 275, text)
		}
		at := n - r.main
		switch {
		case at == 0:
			b.line(103.2962, 121.0916, 175, body[at]+" Stands")
		case at > 0 && at < len(body) && strings.Contains(body[at], "."):
			use := audit
			if body[at] != "2.1" {
				use = nil
			}
			b.recommendation(body[at], omitted[body[at]], use)
		case at > 0 && at < len(body):
			b.line(54.5562, 72.3516, 175, body[at]+" Stands")
		case n >= r.summary && n < r.summary+len(checks):
			b.checklist(n == r.summary, checks[n-r.summary]...)
		case n == r.history:
			b.cell(98, 121, 107.36, 120, "Date")
			b.cell(156, 198, 107.36, 120, "Version")
			b.cell(336, 400, 107.36, 120, "Description")
			b.lines = append(b.lines, "Date Version Description")
		default:
			if len(b.lines) == 0 {
				b.line(120, 133, 210, "Invented note.")
			}
		}
		if n > 1 {
			footer := "Page " + strconv.Itoa(n-1)
			b.cell(502, 540, 760, 769, footer)
			b.lines = append(b.lines, footer)
		}
		in.Layout = append(in.Layout, strings.Join(b.lines, "\n"))
		in.BBox = append(in.BBox, b.page)
	}
	p.gridSHA = cisTestGridHash()
	p.text.labelLines = cisLabelLines{}
	p.text.fieldSHA = cisAWSComputeFieldHash(omitted)
	return in, p
}

func cisAWSComputeFieldHash(omitted map[string][]string) string {
	var masks []uint32
	for _, id := range []string{"1", "1.1", "1.2", "1.3", "2", "2.1", "2.2", "3"} {
		mask := uint32(0)
		if strings.Contains(id, ".") {
			mask = 1 << (cisFieldCount - 1)
			for i, field := range cisAWSComputeFields() {
				if !slices.Contains(omitted[id], field.label) {
					mask |= 1 << i
				}
			}
		}
		masks = append(masks, mask)
	}
	return cisTestFieldHash(masks...)
}

func cisAWSComputeBody(omitted ...string) string {
	blocks := []string{"Assessment Status:\nManual"}
	for _, field := range cisAWSComputeFields() {
		if !slices.Contains(omitted, field.label) {
			blocks = append(blocks, field.label+"\n"+field.value)
		}
	}
	return strings.Join(append(blocks, "CIS Controls:\n"+cisAWSComputeTable), "\n\n")
}

func TestCISBenchmark_AWSComputeEdition(t *testing.T) {
	const id, code, version, revision = "cisbenchawscompute-v2-0-1-pdf", "cisbenchawscompute", "v2.0.1", "1"
	const sha = "abc3dc4fd33ad01205063b84d15d3b0fbe676ad1e480b11122dd67d351cb5e87"
	p := cisAWSCompute201()
	if cisAWSCompute201SHA != sha || !p.titleTokens || p.pins() != (cisPins{fieldPresence: true, labelLines: true}) || len(p.exceptions.gaps)+len(p.exceptions.omissions) != 0 {
		t.Fatal("wrong edition constants")
	}
	if p.gridSHA != "50a6f2578b09ffb6163289bafac90a2b852075e814d9bfab01f52c190a72fa42" || p.text.fieldSHA != "647a286e58eddcf753291040267b14e3de401ac1bb0cca1991179c0f94f1e1e4" {
		t.Error("wrong edition inventory hash")
	}
	pages := p.regions
	pages.introTop, pages.introHeight, pages.secondTop, pages.historyTop, pages.historyColumns = cisBandSet{}, cisBand{}, cisBand{}, cisBand{}, cisBandSet{}
	if pages != cisAWSComputeRegions() {
		t.Error("wrong edition regions")
	}
	f := p.text
	if f.aws || f.oci || f.azure || f.aiml || f.compute || f.database || f.storage || f.mapping.singleTolerance != 0 || f.tables.count != 0 || !f.mapping.pageLocal || !p.summary.pageLocal || f.mapping.mark != '\u25cf' {
		t.Fatal("edition inherits another edition's rule")
	}
	bound := 0
	for _, spec := range cisKnownBenchmarks() {
		if spec.id != id && spec.code != code && spec.sha != sha {
			continue
		}
		bound++
		if spec.id != id || spec.code != code || spec.version != version || spec.sha != sha || spec.revision != revision {
			t.Error("wrong binding row")
		}
	}
	if bound != 1 {
		t.Errorf("edition has %d binding rows", bound)
	}
	if !cisBenchmarkProfileMatches(sha, p) || cisBenchmarkProfileMatches(cisAWSFoundations710SHA, p) || cisBenchmarkProfileMatches(cisFixtureDigest, p) {
		t.Error("profile accepted under another digest")
	}
	in, fixture := cisAWSComputeFixture(map[string][]string{"1.2": {"References:"}}, nil)
	nodes, err := cisBenchmarkPagesResolved(in, sha, fixture)
	if err != nil || len(nodes) != 8 {
		t.Fatalf("invented document failed: %v", err)
	}
	for i, want := range []struct {
		id, body string
		parent   int
	}{
		{"1", "", -1},
		{"1.1", cisAWSComputeBody(), 0},
		{"1.2", cisAWSComputeBody("References:"), 0},
		{"1.3", cisAWSComputeBody(), 0},
		{"2", "", -1},
		{"2.1", cisAWSComputeBody(), 4},
		{"2.2", cisAWSComputeBody(), 4},
	} {
		if n := nodes[i]; n.Citation != want.id || n.Parent != want.parent || n.Ordinal != i || n.Body != want.body || (n.Kind == "recommendation") != (want.parent >= 0) {
			t.Errorf("wrong node %s", want.id)
		}
	}
	other := in
	other.Layout, other.BBox = slices.Clone(in.Layout), slices.Clone(in.BBox)
	at := fixture.regions.summary + 1
	other.BBox[at].Blocks = slices.Clone(in.BBox[at].Blocks)
	title := &other.BBox[at].Blocks[len(other.BBox[at].Blocks)-2]
	title.Lines = []pdftext.Line{{Words: slices.Clone(title.Lines[0].Words)}}
	title.Lines[0].Words[1].Text = "Dial"
	other.Layout[at] = strings.Replace(in.Layout[at], "Paper dial", "Paper Dial", 1)
	if nodes, err := cisBenchmarkPagesResolved(other, sha, fixture); err == nil || nodes != nil || err.Error() != "benchmark title mismatch" {
		t.Errorf("accepted different title tokens: %v", err)
	}
}
