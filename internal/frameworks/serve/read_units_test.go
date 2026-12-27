package serve

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
)

func TestReadText_ParagraphsNotesAndTables(t *testing.T) {
	units := textUnits("Publisher", "first\n\nsecond\n \n", nil, []string{"note"}, []string{"table"}, "")
	var kinds, texts []string
	for _, unit := range units {
		kinds = append(kinds, unit.Kind)
		texts = append(texts, unit.Text)
	}
	require.Equal(t, []string{"title_original", "body", "body", "body", "note", "table"}, kinds)
	require.Equal(t, []string{"Publisher", "first", "second", " ", "note", "table"}, texts)
}

func TestReadParts_PreserveTextAndBoundSerializedUnits(t *testing.T) {
	for _, text := range []string{strings.Repeat("invented word ", 100), strings.Repeat("a\u0301", 200), strings.Repeat("\"\\\n", 100)} {
		parts, ok := readUnitParts(ReadUnit{Kind: "body", Text: text}, 150)
		require.True(t, ok)
		require.Greater(t, len(parts), 1)
		var joined string
		for i, part := range parts {
			require.LessOrEqual(t, serializedSize(part), 150)
			require.Equal(t, i+1, part.Part)
			require.Equal(t, len(parts), part.Parts)
			require.True(t, utf8.ValidString(part.Text))
			joined += part.Text
		}
		require.Equal(t, text, joined)
	}
	_, ok := readUnitParts(ReadUnit{Kind: "outline", Outline: &Outline{Title: strings.Repeat("x", 200)}}, 100)
	require.False(t, ok)
	parts, ok := readUnitParts(ReadUnit{Kind: "mapping", Edge: &MappingEdge{Evidence: strings.Repeat("invented ", 100)}}, 200)
	require.True(t, ok)
	var evidence string
	for _, part := range parts {
		evidence += part.Edge.Evidence
	}
	require.Equal(t, strings.Repeat("invented ", 100), evidence)
}

func TestReadPage_ContinuationsAndCallCap(t *testing.T) {
	e := testEngine()
	p := e.project(fakeCaller())
	c := continuation{Operation: "read", Release: e.release, Access: p.version, Handle: "fw:fw-beta:1#A-1", Mode: "control"}
	c.Digest = readDigest(c.Handle, c.Mode)
	units := []ReadUnit{{Kind: "body", Text: strings.Repeat("invented ", 100)}}
	page, cost := e.readPage(units, c, p, 250, 150)
	require.Empty(t, page.Error)
	require.NotEmpty(t, page.Next)
	require.False(t, page.Complete)
	require.LessOrEqual(t, cost, 250)
	deferred, cost := e.readPage(units, c, p, 0, 150)
	require.Equal(t, "call_cap", deferred.NotRead)
	require.NotEmpty(t, deferred.Next)
	require.Zero(t, cost)
	var text string
	for {
		for _, part := range page.Units {
			text += part.Text
		}
		if page.Next == "" {
			break
		}
		var err error
		c, err = e.decodeContinuation(page.Next, "read", c.Digest, p)
		require.NoError(t, err)
		page, _ = e.readPage(units, c, p, 250, 150)
	}
	require.True(t, page.Complete)
	require.Equal(t, units[0].Text, text)
	bad, _ := e.readPage(units, continuation{Unit: 99}, p, 250, 150)
	require.Equal(t, "invalid_next", bad.Error)
}

func TestReadText_LabelsOCRTextUnits(t *testing.T) {
	for _, source := range []string{"", "ocr", "ocr_agent_corrected"} {
		t.Run(source, func(t *testing.T) {
			units := textUnits("Publisher", "first\nsecond", nil, []string{"note"}, []string{"table"}, source)
			require.Len(t, units, 5)
			for _, unit := range units {
				require.Equal(t, source, unit.TextSource, unit.Kind)
			}
		})
	}
}

func TestReadParts_KeepTheOCRLabelOnEveryPart(t *testing.T) {
	text := strings.Repeat("invented word ", 100)
	for _, unit := range []ReadUnit{
		{Kind: "body", Text: text, TextSource: "ocr_agent_corrected"},
		{Kind: "mapping", Edge: &MappingEdge{Evidence: text, TextSource: "ocr_agent_corrected"}},
	} {
		parts, ok := readUnitParts(unit, 300)
		require.True(t, ok)
		require.Greater(t, len(parts), 1)
		for _, part := range parts {
			require.LessOrEqual(t, serializedSize(part), 300)
			if part.Edge != nil {
				require.Equal(t, "ocr_agent_corrected", part.Edge.TextSource)
				require.Empty(t, part.TextSource)
			} else {
				require.Equal(t, "ocr_agent_corrected", part.TextSource)
			}
		}
	}
}

func TestReadText_LabelSerializesOnlyWhenSet(t *testing.T) {
	for _, value := range []any{ReadUnit{Kind: "body", Text: "invented"}, Hit{Handle: "fw:fw-alpha:1#A", Citation: "A", Kind: "control"}, MappingEdge{Relation: "related"}} {
		raw := serializedRaw(value)
		require.NotContains(t, raw, "text_source")
	}
	require.Contains(t, serializedRaw(ReadUnit{Kind: "body", Text: "invented", TextSource: "ocr"}), `"text_source":"ocr"`)
	require.Contains(t, serializedRaw(Hit{TextSource: "ocr_agent_corrected"}), `"text_source":"ocr_agent_corrected"`)
	require.Contains(t, serializedRaw(MappingEdge{TextSource: "ocr"}), `"text_source":"ocr"`)
}

func serializedRaw(value any) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

func TestReadText_LabelsOnlyUnitsWithText(t *testing.T) {
	units := textUnits("", "first", nil, []string{""}, []string{"table"}, "ocr")
	require.Equal(t, []string{"title_original", "body", "note", "table"}, []string{units[0].Kind, units[1].Kind, units[2].Kind, units[3].Kind})
	require.Equal(t, []string{"", "ocr", "", "ocr"}, []string{units[0].TextSource, units[1].TextSource, units[2].TextSource, units[3].TextSource})
}

func TestReadCursor_RefusesTokensFromAnOlderPartFormat(t *testing.T) {
	e := testEngine()
	p := e.project(fakeCaller())
	handle := "fw:fw-beta:1#A-1"
	c := continuation{Operation: "read", Release: e.release, Access: p.version, Handle: handle, Mode: "control", Unit: 1, Part: 2}
	c.Digest = digestValue([]string{handle, "control"})
	_, code := e.readCursor(ReadItem{Next: e.encodeContinuation(c)}, "", p)
	require.Equal(t, "invalid_next", code)
	c.Digest = readDigest(handle, "control")
	decoded, code := e.readCursor(ReadItem{Next: e.encodeContinuation(c)}, "", p)
	require.Empty(t, code)
	require.Equal(t, 2, decoded.Part)
}

func TestReadHead_EndsTheItemWithoutItsText(t *testing.T) {
	e := testEngine()
	p := e.project(fakeCaller("*"))
	c := continuation{Operation: "read", Release: e.release, Access: p.version, Handle: "fw:fw-alpha:2#A-1", Mode: "control"}
	c.Digest = readDigest(c.Handle, c.Mode)
	head := []ReadUnit{{Kind: "head", Head: &ReadHead{Handle: c.Handle, Citation: "A-1"}}}
	page, cost := e.readHead(head, c, p, 1000)
	require.Equal(t, ReadItemResult{Handle: c.Handle, Units: head, Error: "text_unavailable"}, page)
	require.Equal(t, serializedSize(head[0]), cost)
	deferred, cost := e.readHead(head, c, p, 0)
	require.Zero(t, cost)
	require.Equal(t, "call_cap", deferred.NotRead)
	require.Empty(t, deferred.Error)
	next, err := e.decodeContinuation(deferred.Next, "read", c.Digest, p)
	require.NoError(t, err)
	page, _ = e.readHead(head, next, p, 1000)
	require.Equal(t, "text_unavailable", page.Error)
	require.Equal(t, head, page.Units)
	c.Unit = 1
	page, cost = e.readHead(head, c, p, 1000)
	require.Equal(t, ReadItemResult{Handle: c.Handle, Error: "text_unavailable"}, page)
	require.Zero(t, cost)
}

func TestReadDigest_BindsTheReadPartsFormat(t *testing.T) {
	require.Equal(t, digestValue([]string{"read-parts/2", "fw:fw-alpha:2#A-1", "control"}), readDigest("fw:fw-alpha:2#A-1", "control"))
}
