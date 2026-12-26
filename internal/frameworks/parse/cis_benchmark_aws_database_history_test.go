package parse

import (
	"math"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func TestCISBenchmark_AWSDatabaseHistory(t *testing.T) {
	const pin, baseline = "invalid benchmark history limit", "ambiguous benchmark baseline"
	const limit = 2.9399999999999977
	move := func(top float64) func(*cisAWSDatabaseSample) {
		return func(s *cisAWSDatabaseSample) {
			for _, b := range s.in.BBox[s.profile.regions.history-1].Blocks {
				if w := &b.Lines[0].Words[0]; w.Text == "Noon" || w.Text == "Two" {
					w.YMin, w.YMax = cisAWSDatabaseNumber(top), cisAWSDatabaseNumber(top+13)
				}
			}
		}
	}
	set := func(v float64) func(*cisAWSDatabaseSample) {
		return func(s *cisAWSDatabaseSample) { s.profile.regions.historyLimit = v }
	}
	for _, tc := range []struct {
		name, fails string
		change      func(*cisAWSDatabaseSample)
	}{
		{"cells between wrapped lines", "", func(*cisAWSDatabaseSample) {}},
		{"pinned value", "", set(limit)},
		{"no pin", baseline, set(0)},
		{"next smaller limit", baseline, set(math.Nextafter(limit, 0))},
		{"next larger limit", pin, set(math.Nextafter(limit, 3))},
		{"ordinary limit", pin, set(2.7000000000000455)},
		{"limit that merges lines", baseline, set(7)},
		{"cells farther from the line", baseline, move(145.9)},
		{"cells closer to the line", pin, move(145.86)},
		{"cells on the line", pin, move(140)},
		{"page before the history", baseline, func(s *cisAWSDatabaseSample) {
			i := s.profile.regions.history - 1
			history, front := s.in.BBox[i].Blocks, &s.in.BBox[i-1]
			last := len(front.Blocks) - 1
			blocks := append([]pdftext.Block{}, front.Blocks[:last]...)
			blocks = append(blocks, history[4:len(history)-1]...)
			front.Blocks = append(blocks, front.Blocks[last])
			_, rows, _ := strings.Cut(s.in.Layout[i], "Description\n")
			rows, _, _ = strings.Cut(rows, "Page")
			s.in.Layout[i-1] = strings.Replace(s.in.Layout[i-1], "Page", rows+"Page", 1)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := cisAWSDatabaseShort()
			tc.change(&s)
			for _, n := range s.check(t, tc.fails) {
				if strings.Contains(n.Body, "Noon") || strings.Contains(n.Body, "wrapped") {
					t.Fatal("emitted history text")
				}
			}
		})
	}
}
