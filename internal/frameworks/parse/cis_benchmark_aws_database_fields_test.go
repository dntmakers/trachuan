package parse

import (
	"slices"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/pdftext"
)

func TestCISBenchmark_AWSDatabaseFields(t *testing.T) {
	const omitted = cisAWSDatabaseAll &^ (1 << 7)
	pin := cisAWSDatabasePin(cisAWSDatabaseAll, omitted, cisAWSDatabaseAll)
	short := map[string][]string{"2.3": {"References:"}}
	for _, tc := range []struct {
		name, pin, fails string
		omit             map[string][]string
		empty            bool
	}{
		{"pinned omission", pin, "", short, false},
		{"no pin", "", "unexpected benchmark field", short, false},
		{"pin of the edition", cisAWSDatabase211().text.fieldSHA, cisFieldPinError, short, false},
		{"label present again", pin, cisFieldPinError, nil, false},
		{"pin without an omission", cisAWSDatabasePin(cisAWSDatabaseAll, cisAWSDatabaseAll, cisAWSDatabaseAll), cisFieldPinError, nil, false},
		{"another label lost", pin, cisFieldPinError, map[string][]string{"2.3": {"References:", "Remediation:"}}, false},
		{"optional label lost", pin, cisFieldPinError, map[string][]string{"2.3": {"References:", "Default Value:"}}, false},
		{"omission in the previous node", pin, cisFieldPinError, map[string][]string{"2.2": {"References:"}}, false},
		{"omission in two nodes", pin, cisFieldPinError, map[string][]string{"2.3": {"References:"}, "2.4": {"References:"}}, false},
		{"empty value", pin, "empty benchmark field", short, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := cisAWSDatabaseFixture(tc.omit)
			s.profile.text.fieldSHA = tc.pin
			if tc.empty {
				p := s.profile.regions.main + 3
				blocks := s.in.BBox[p].Blocks
				at := slices.IndexFunc(blocks, func(b pdftext.Block) bool { return b.Lines[0].Words[0].Text == "Turn." })
				s.in.BBox[p].Blocks = slices.Delete(blocks, at, at+1)
				s.in.Layout[p] = strings.Replace(s.in.Layout[p], "Turn.\n", "", 1)
			}
			nodes := s.check(t, tc.fails)
			if nodes == nil {
				return
			}
			if strings.Contains(nodes[4].Body, "References:") || strings.Replace(nodes[3].Body, "\n\nReferences:\nAtlas.", "", 1) != nodes[4].Body {
				t.Error("omission changed another field")
			}
		})
	}
}
