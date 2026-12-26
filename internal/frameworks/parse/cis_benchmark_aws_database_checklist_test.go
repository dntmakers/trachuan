package parse

import (
	"math"
	"slices"
	"strconv"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func (s cisAWSDatabaseSample) checklistWords(text string) []*pdftext.Word {
	var words []*pdftext.Word
	r := s.profile.regions
	for page := r.summary; page < r.appendices[0]; page++ {
		for _, b := range s.in.BBox[page-1].Blocks {
			for i := range b.Lines[0].Words {
				if w := &b.Lines[0].Words[i]; w.Text == text {
					words = append(words, w)
				}
			}
		}
	}
	return words
}

func TestCISBenchmark_AWSDatabaseChecklist(t *testing.T) {
	const pin, header, row = "invalid benchmark header bands", "invalid benchmark summary header", "crossing benchmark checklist cell"
	exact := func(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }
	right := func(text string, x float64) func(*cisAWSDatabaseSample) {
		return func(s *cisAWSDatabaseSample) {
			for _, w := range s.checklistWords(text) {
				w.XMax = exact(x)
			}
		}
	}
	left := func(text string, x float64) func(*cisAWSDatabaseSample) {
		return func(s *cisAWSDatabaseSample) {
			for _, w := range s.checklistWords(text) {
				w.XMin = exact(x)
			}
		}
	}
	box := func(second bool, x, end float64) func(*cisAWSDatabaseSample) {
		return func(s *cisAWSDatabaseSample) {
			w := s.checklistWords("☐")[0]
			if second {
				w = s.checklistWords("☐")[1]
			}
			w.XMin, w.XMax = exact(x), exact(end)
		}
	}
	down, up := math.Inf(-1), math.Inf(1)
	for _, tc := range []struct {
		name, fails string
		change      func(*cisAWSDatabaseSample)
	}{
		{"title at its limit", "", right("(Manual)", 480.572)},
		{"title past its limit", row, right("(Manual)", math.Nextafter(480.572, up))},
		{"title just past the header edge", "", right("(Manual)", math.Nextafter(480.46, up))},
		{"titles at the header edge", pin, right("(Manual)", 480.46)},
		{"checkboxes at their edges", "", func(s *cisAWSDatabaseSample) {
			box(false, 485.98, 496.312)(s)
			box(true, 518.74, 529.072)(s)
		}},
		{"Yes checkbox left of its band", row, box(false, math.Nextafter(485.98, down), 496)},
		{"Yes checkbox right of its band", row, box(false, 486, math.Nextafter(496.312, up))},
		{"No checkbox left of its band", row, box(true, math.Nextafter(518.74, down), 529)},
		{"No checkbox right of its band", row, box(true, 519, math.Nextafter(529.072, up))},
		{"Yes left of its header band", header, left("Yes", math.Nextafter(480.46, down))},
		{"Yes right of its header band", header, right("Yes", math.Nextafter(501.868, up))},
		{"No left of its header band", header, left("No", math.Nextafter(515.86, down))},
		{"right header at its edges", "", func(s *cisAWSDatabaseSample) {
			left("Correctly", 480.46)(s)
			right("Correctly", 533.92)(s)
		}},
		{"right header past its edge", header, right("Correctly", math.Nextafter(533.92, up))},
		{"no pin", header, func(s *cisAWSDatabaseSample) {
			s.profile.summary.yesHeader, s.profile.summary.noHeader = cisBand{}, cisBand{}
		}},
		{"one band for header and checkbox", row, func(s *cisAWSDatabaseSample) {
			c := &s.profile.summary
			c.title.max = 480.4
			c.yes, c.no, c.yesHeader, c.noHeader = c.yesHeader, c.noHeader, cisBand{}, cisBand{}
		}},
		{"Yes header band alone", pin, func(s *cisAWSDatabaseSample) { s.profile.summary.noHeader = cisBand{} }},
		{"No header band alone", pin, func(s *cisAWSDatabaseSample) { s.profile.summary.yesHeader = cisBand{} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := cisAWSDatabaseShort()
			tc.change(&s)
			if nodes := s.check(t, tc.fails); nodes != nil && slices.ContainsFunc(nodes[3:6], func(n Node) bool { return n.PublisherTitle != "Paper dial" }) {
				t.Error("wrong title")
			}
		})
	}
}
