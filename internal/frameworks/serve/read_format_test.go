package serve

import (
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	rowfixture "danny.vn/trachuan/internal/frameworks/releaserow/testfixture"
	"danny.vn/trachuan/internal/retrieval"
	"github.com/stretchr/testify/require"
)

func bodyUnit(format, text string) ReadUnit {
	return ReadUnit{Kind: "body", Text: text, Format: format}
}

func TestReadText_BlocksGiveUnitsWithAFormat(t *testing.T) {
	for name, tc := range map[string]struct {
		body, blocks string
		want         []ReadUnit
	}{
		"every format": {rowfixture.BlockBody, rowfixture.BlockList, []ReadUnit{
			bodyUnit("label", "Audit:"), bodyUnit("text", "Run it."), bodyUnit("literal", "$ one \\\n  two \\\n\n$ three"),
			bodyUnit("table", "A  B\n1  2"), bodyUnit("table", "A  B\n3  4"),
		}},
		"text lines": {"First.\n\n\n  - second \n \nThird.\n", `[{"format":"text","first":0,"last":5}]`, []ReadUnit{
			bodyUnit("text", "First."), bodyUnit("text", "  - second "), bodyUnit("text", " "), bodyUnit("text", "Third."),
		}},
		"prose that equals a label": {"Audit:\nAudit:\nAudit:", `[{"format":"text","first":0,"last":0},{"format":"label","first":1,"last":1},{"format":"text","first":2,"last":2}]`, []ReadUnit{
			bodyUnit("text", "Audit:"), bodyUnit("label", "Audit:"), bodyUnit("text", "Audit:"),
		}},
		"adjacent blocks": {"A  B\n1  2\nA  B\n    x \\\n\n\n\ty\t\\", `[{"format":"table","first":0,"last":1},{"format":"table","first":2,"last":2},{"format":"literal","first":3,"last":6}]`, []ReadUnit{
			bodyUnit("table", "A  B\n1  2"), bodyUnit("table", "A  B"), bodyUnit("literal", "    x \\\n\n\n\ty\t\\"),
		}},
		"outer blank lines and a carriage return": {"\n\n$ a\r\n\r\n$ b\n\n", `[{"format":"literal","first":2,"last":4}]`, []ReadUnit{
			bodyUnit("literal", "$ a\r\n\r\n$ b"),
		}},
		"empty body":             {"", `[]`, nil},
		"unknown kinds":          {"Audit:\r\n\r\n  $ a \\\n \n", `null`, []ReadUnit{bodyUnit("", "Audit:"), bodyUnit("", "  $ a \\"), bodyUnit("", " ")}},
		"unknown kinds, no body": {"", `null`, nil},
	} {
		t.Run(name, func(t *testing.T) {
			blocks, err := parse.DecodeTextBlocks([]byte(tc.blocks), tc.body)
			require.NoError(t, err)
			for _, source := range []string{"", "ocr"} {
				units := textUnits("Invented", tc.body, blocks, []string{"note"}, []string{"a  b"}, source)
				want := []ReadUnit{{Kind: "title_original", Text: "Invented"}}
				want = append(want, tc.want...)
				want = append(want, ReadUnit{Kind: "note", Text: "note"}, ReadUnit{Kind: "table", Text: "a  b"})
				for i := range want {
					want[i].TextSource = source
				}
				require.Equal(t, want, units)
			}
		})
	}
}

func TestReadText_FormatSerializesOnlyWhenSet(t *testing.T) {
	require.JSONEq(t, `[{"kind":"title_original","text":"Invented"},{"kind":"body","text":"$ a"},{"kind":"note","text":"n"},{"kind":"table","text":"t"}]`,
		serializedRaw(textUnits("Invented", "$ a", nil, []string{"n"}, []string{"t"}, "")))
	require.JSONEq(t, `[{"kind":"title_original","text":"Invented"},{"kind":"body","text":"$ a","format":"literal"},{"kind":"note","text":"n"},{"kind":"table","text":"t"}]`,
		serializedRaw(textUnits("Invented", "$ a", []parse.TextBlock{{Format: parse.BlockLiteral}}, []string{"n"}, []string{"t"}, "")))
}

func TestReadPage_LongLiteralKeepsItsFormatAndRejoins(t *testing.T) {
	e := testEngine()
	p := e.project(fakeCaller())
	c := continuation{Operation: "read", Release: e.release, Access: p.version, Handle: "fw:fw-beta:1#A-1", Mode: "control"}
	c.Digest = readDigest(c.Handle, c.Mode)
	literal := strings.TrimSuffix(strings.Repeat("$ invented \\\n    --flag \"x\"\n\n", 2500), "\n\n")
	body := "Audit:\n" + literal + "\nDone."
	last := strings.Count(literal, "\n") + 1
	blocks := []parse.TextBlock{{Format: "label"}, {Format: "literal", First: 1, Last: last}, {Format: "text", First: last + 1, Last: last + 1}}
	require.NoError(t, parse.ValidateTextBlocks(body, blocks))
	units := textUnits("Invented", body, blocks, nil, nil, "")
	require.Len(t, units, 4)
	var joined string
	var rest []ReadUnit
	parts, pages := 0, 0
	for {
		page, cost := e.readPage(units, c, p, retrieval.ReadCallCap, retrieval.PartSize)
		require.Empty(t, page.Error)
		require.LessOrEqual(t, cost, retrieval.ReadCallCap)
		pages++
		for _, unit := range page.Units {
			require.LessOrEqual(t, serializedSize(unit), retrieval.PartSize)
			if unit.Part == 0 {
				rest = append(rest, unit)
				continue
			}
			parts++
			require.Equal(t, parts, unit.Part)
			require.Equal(t, "literal", unit.Format)
			joined += unit.Text
		}
		if page.Next == "" {
			require.True(t, page.Complete)
			break
		}
		var err error
		c, err = e.decodeContinuation(page.Next, "read", c.Digest, p)
		require.NoError(t, err)
	}
	require.Greater(t, pages, 1)
	require.Greater(t, parts, 2)
	require.Equal(t, literal, joined)
	require.Equal(t, []ReadUnit{{Kind: "title_original", Text: "Invented"}, bodyUnit("label", "Audit:"), bodyUnit("text", "Done.")}, rest)
}
