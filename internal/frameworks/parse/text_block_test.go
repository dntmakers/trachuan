package parse

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

const blockBody = "Audit:\nRun it.\n\n$ one \\\n  two \\\n\n$ three\n\nA  B\n1  2\n\nA  B\n3  4"

func blockList() []TextBlock {
	return []TextBlock{
		{"label", 0, 0}, {"text", 1, 1}, {"literal", 3, 6}, {"table", 8, 9}, {"table", 11, 12},
	}
}

func TestValidateTextBlocks_Accepts(t *testing.T) {
	for name, tc := range map[string]struct {
		body   string
		blocks []TextBlock
	}{
		"every format":              {blockBody, blockList()},
		"unknown kinds":             {blockBody, nil},
		"unknown kinds of nothing":  {"", nil},
		"empty body":                {"", []TextBlock{}},
		"text over blank lines":     {"One.\n\nTwo.\n- three", []TextBlock{{"text", 0, 3}}},
		"adjacent blocks":           {"One.\nTwo.", []TextBlock{{"text", 0, 0}, {"text", 1, 1}}},
		"prose equal to a label":    {"Audit:\nAudit:", []TextBlock{{"label", 0, 0}, {"text", 1, 1}}},
		"extra blank lines between": {"One.\n\n\n\nTwo.", []TextBlock{{"text", 0, 0}, {"literal", 4, 4}}},
	} {
		t.Run(name, func(t *testing.T) {
			require.NoError(t, ValidateTextBlocks(tc.body, tc.blocks))
		})
	}
}

func invalidBlockLists() map[string][]TextBlock {
	change := func(edit func([]TextBlock) []TextBlock) []TextBlock { return edit(blockList()) }
	return map[string][]TextBlock{
		"empty list for a body": {},
		"gap":                   change(func(b []TextBlock) []TextBlock { return append(b[:1], b[2:]...) }),
		"gap at the end":        change(func(b []TextBlock) []TextBlock { return b[:4] }),
		"gap inside a run":      change(func(b []TextBlock) []TextBlock { b[2].Last = 4; return b }),
		"overlap":               change(func(b []TextBlock) []TextBlock { b[1].Last = 3; return b }),
		"repeated":              change(func(b []TextBlock) []TextBlock { return append(b[:1], b...) }),
		"out of order":          change(func(b []TextBlock) []TextBlock { b[3], b[4] = b[4], b[3]; return b }),
		"blank first line":      change(func(b []TextBlock) []TextBlock { b[2].First = 2; return b }),
		"blank last line":       change(func(b []TextBlock) []TextBlock { b[1].Last = 2; return b }),
		"two-line label":        change(func(b []TextBlock) []TextBlock { b[0].Last = 1; return append(b[:1], b[2:]...) }),
		"line past the end":     change(func(b []TextBlock) []TextBlock { b[4].Last = 13; return b }),
		"block past the end":    append(blockList(), TextBlock{"text", 13, 13}),
		"negative line":         change(func(b []TextBlock) []TextBlock { b[0].First = -1; return b }),
		"reversed":              change(func(b []TextBlock) []TextBlock { b[3].First, b[3].Last = 9, 8; return b }),
		"unknown format":        change(func(b []TextBlock) []TextBlock { b[1].Format = "code"; return b }),
		"no format":             change(func(b []TextBlock) []TextBlock { b[1].Format = ""; return b }),
	}
}

func TestValidateTextBlocks_Refuses(t *testing.T) {
	for name, blocks := range invalidBlockLists() {
		t.Run(name, func(t *testing.T) {
			require.EqualError(t, ValidateTextBlocks(blockBody, blocks), "invalid text blocks")
			raw, err := json.Marshal(blocks)
			require.NoError(t, err)
			_, err = DecodeTextBlocks(raw, blockBody)
			require.EqualError(t, err, "invalid text blocks")
		})
	}
	require.Error(t, ValidateTextBlocks("", []TextBlock{{"text", 0, 0}}))
	require.Error(t, ValidateTextBlocks("\n", []TextBlock{{"text", 0, 1}}))
}

func TestDecodeTextBlocks(t *testing.T) {
	raw, err := json.Marshal(blockList())
	require.NoError(t, err)
	require.JSONEq(t, `[{"format":"label","first":0,"last":0},{"format":"text","first":1,"last":1},{"format":"literal","first":3,"last":6},{"format":"table","first":8,"last":9},{"format":"table","first":11,"last":12}]`, string(raw))
	blocks, err := DecodeTextBlocks(raw, blockBody)
	require.NoError(t, err)
	require.Equal(t, blockList(), blocks)
	blocks, err = DecodeTextBlocks([]byte("null"), blockBody)
	require.NoError(t, err)
	require.Nil(t, blocks)
	blocks, err = DecodeTextBlocks([]byte("[]"), "")
	require.NoError(t, err)
	require.NotNil(t, blocks)
	for name, bad := range map[string]string{
		"nothing":         ``,
		"object":          `{}`,
		"string":          `"text"`,
		"null block":      `[null]`,
		"missing format":  `[{"first":0,"last":0}]`,
		"missing first":   `[{"format":"text","last":0}]`,
		"missing last":    `[{"format":"text","first":0}]`,
		"null first":      `[{"format":"text","first":null,"last":0}]`,
		"extra field":     `[{"format":"text","first":0,"last":0,"kind":"x"}]`,
		"folded field":    `[{"Format":"text","first":0,"last":0}]`,
		"repeated field":  `[{"format":"text","format":"text","first":0,"last":0}]`,
		"fraction":        `[{"format":"text","first":0.5,"last":0}]`,
		"string line":     `[{"format":"text","first":"0","last":0}]`,
		"trailing value":  `[{"format":"text","first":0,"last":0}] []`,
		"nested":          `[[{"format":"text","first":0,"last":0}]]`,
		"numeric boolean": `[{"format":"text","first":false,"last":0}]`,
	} {
		t.Run(name, func(t *testing.T) {
			_, badErr := DecodeTextBlocks([]byte(bad), "One.")
			require.EqualError(t, badErr, "invalid text blocks")
		})
	}
	_, err = DecodeTextBlocks([]byte(`[{"format":"text","first":0,"last":0}]`), "One.")
	require.NoError(t, err)
}
