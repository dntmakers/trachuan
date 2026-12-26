package parse

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func cisBlockText(t *testing.T, body string, blocks []TextBlock) []string {
	t.Helper()
	require.NotNil(t, blocks)
	require.NoError(t, ValidateTextBlocks(body, blocks))
	lines := strings.Split(body, "\n")
	out := []string{}
	for _, b := range blocks {
		out = append(out, b.Format+"|"+strings.Join(lines[b.First:b.Last+1], "\n"))
	}
	return out
}

func TestCISBenchmark_TextBlocks(t *testing.T) {
	in, p := cisFixtureDocument()
	nodes, err := cisBenchmarkPagesResolved(in, cisFixtureDigest, p)
	require.NoError(t, err)
	require.Len(t, nodes, 1)
	require.Equal(t, cisFixtureBodyText, nodes[0].Body)
	controls := cisFixtureBodyText[strings.Index(cisFixtureBodyText, "CIS Controls:\n")+len("CIS Controls:\n"):]
	require.Equal(t, []string{
		"label|Assessment Status:", "text|Manual",
		"label|Profile Applicability:", "text|• Level 1\n• Level 2",
		"label|Description:", "text|An invented time-piece.\n\nUnwind.",
		"label|Rationale:", "text|For reading.",
		"label|Impact:", "text|None.",
		"label|Audit:", "text|Observe.", "literal|  show   dial \\\nAudit:\n\n  end",
		"label|Remediation:", "text|Turn clockwise.",
		"label|Default Value:", "text|Still.",
		"label|References:", "text|1. Blue\n2. Green",
		"label|Additional Information:", "text|Read twice.",
		"label|CIS Controls:", "table|" + controls,
	}, cisBlockText(t, nodes[0].Body, nodes[0].BodyBlocks))
	raw, err := json.Marshal(nodes[0])
	require.NoError(t, err)
	require.NotContains(t, strings.ToLower(string(raw)), "blocks")
}

func TestCISBenchmark_TextBlocksOfAContinuedTable(t *testing.T) {
	in := cisFixtureFields()
	in.BBox = append(in.BBox, cisFixturePage(4, cisFixtureTable(20)...))
	in.Layout = append(in.Layout, cisFixtureTableLayout+"\n  Page 3")
	h, err := cisReadFields(in, 2, cisFixtureGeometry(), cisFixtureMain(), cisFixtureText())
	require.NoError(t, err)
	got := cisBlockText(t, h[0].Body, h[0].blocks)
	require.Equal(t, "label|CIS Controls:", got[len(got)-2])
	require.True(t, strings.HasPrefix(got[len(got)-1], "table|Controls\n"))
	require.Equal(t, 2, strings.Count(got[len(got)-1], "Round"))
}

func TestCISBenchmark_TextBlocksOfSubheads(t *testing.T) {
	for _, later := range []bool{false, true} {
		in, p := cisSubheadFixture(later)
		want := "text|Paper dial\n\nTurn clockwise."
		if later {
			want = "text|Turn clockwise.\n\nPaper dial\n\nMore words."
		}
		nodes, err := cisBenchmarkPagesResolved(in, cisFixtureDigest, p)
		require.NoError(t, err)
		got := cisBlockText(t, nodes[0].Body, nodes[0].BodyBlocks)
		at := slices.Index(got, "label|Remediation:")
		require.Positive(t, at)
		require.Equal(t, []string{want, "label|Default Value:"}, got[at+1:at+3])
	}
}

func TestCISBenchmark_TextBlocksOfOneCombinedField(t *testing.T) {
	row := func(page, blanks int, kind cisBlockKind, role cisTableRole, text string) cisLine {
		l := cisLine{page: page, text: strings.TrimSpace(text), layout: &cisLayout{raw: "  " + text, blanks: blanks}}
		l.kind, l.role = kind, role
		return l
	}
	repeated := row(3, 0, cisTableRow, cisRepeatedHeader, "Hue   Dial")
	repeated.exclusion = "repeated table header"
	w := newCISBodyWriter()
	require.NoError(t, cisFixtureText().write(w, []cisLine{
		row(2, 0, cisProse, 0, "Audit:"),
		row(2, 1, cisLiteral, 0, `turn \`),
		row(2, 2, cisLiteral, 0, "  stop"),
		row(2, 1, cisTableRow, cisHeader, "Zone  Shade"),
		row(2, 0, cisTableRow, cisRowCell, "East  Blue"),
		row(2, 0, cisTableRow, cisHeader, "Hue   Dial"),
		row(2, 0, cisTableRow, cisRowCell, "Red   One"),
		repeated,
		row(3, 0, cisTableRow, cisRowCell, "Teal  Two"),
		row(3, 1, cisLiteral, 0, "Zone  Shade"),
	}, cisFixtureMain(), false))
	require.Equal(t, []string{
		"text|Audit:", "literal|turn \\\n\n\n  stop", "table|Zone  Shade\nEast  Blue", "table|Hue   Dial\nRed   One\nTeal  Two", "literal|Zone  Shade",
	}, cisBlockText(t, w.text.String(), w.blocks))
}

func TestCISBenchmark_TextBlocksOfAnEmptyBody(t *testing.T) {
	w := newCISBodyWriter()
	require.NoError(t, cisFixtureText().write(w, nil, cisFixtureMain(), false))
	require.Empty(t, w.text.String())
	require.Equal(t, []TextBlock{}, w.blocks)
}

func TestCISBenchmark_TextBlocksOfEveryNode(t *testing.T) {
	entry, ok := Default().Requirements("cisbenchocifoundations-v3-1-2-pdf")
	require.True(t, ok)
	nodes, err := cisBenchmarkPagesResolved(cisOCIFixture(), entry.SourceSHA, cisOCIGridFixture())
	require.NoError(t, err)
	require.Len(t, nodes, 7)
	formats := map[string]int{}
	for _, n := range nodes {
		require.Equal(t, n.Body == "", len(n.BodyBlocks) == 0)
		for _, text := range cisBlockText(t, n.Body, n.BodyBlocks) {
			format, _, _ := strings.Cut(text, "|")
			formats[format]++
		}
	}
	require.Len(t, formats, 4)
	audit := cisBlockText(t, nodes[4].Body, nodes[4].BodyBlocks)
	at := slices.Index(audit, "label|Audit:")
	require.Positive(t, at)
	require.Equal(t, []string{
		"text|Look. Notes." + strings.Repeat("\n\nNotes.", 16), "literal|  read\n  show", "text|Paper Clock:\n\nFold twice. Invented note.", "label|Remediation:",
	}, audit[at+1:at+5])
}
