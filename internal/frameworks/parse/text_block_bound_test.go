package parse

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func storedBlocks(count int) string {
	items := make([]string, count)
	for i := range items {
		items[i] = fmt.Sprintf(`{"last": %d, "first": %d, "format": "literal"}`, i, i)
	}
	return "[" + strings.Join(items, ", ") + "]"
}

func bodyLines(count int) string {
	return strings.TrimSuffix(strings.Repeat("x\n", count), "\n")
}

func TestDecodeTextBlocks_BoundsTheBytes(t *testing.T) {
	for name, tc := range map[string]struct {
		raw, body string
		limit     int
	}{
		"null":             {`null`, "", 48},
		"one line":         {storedBlocks(1), "x", 48},
		"ten lines":        {storedBlocks(10), bodyLines(10), 2 + 10*46},
		"eleven lines":     {storedBlocks(11), bodyLines(11), 2 + 11*48},
		"most blocks":      {storedBlocks(16384), bodyLines(16384), 2 + 16384*54},
		"past most blocks": {`[{"format":"literal","first":0,"last":99999}]`, bodyLines(100000), 2 + 16384*54},
	} {
		t.Run(name, func(t *testing.T) {
			require.LessOrEqual(t, len(tc.raw), tc.limit)
			padded := tc.raw + strings.Repeat(" ", tc.limit-len(tc.raw))
			_, err := DecodeTextBlocks([]byte(padded), tc.body)
			require.NoError(t, err)
			_, err = DecodeTextBlocks([]byte(padded+" "), tc.body)
			require.EqualError(t, err, "invalid text blocks")
		})
	}
}

func TestValidateTextBlocks_BoundsTheCount(t *testing.T) {
	blocks := make([]TextBlock, 16385)
	for i := range blocks {
		blocks[i] = TextBlock{BlockText, i, i}
	}
	require.NoError(t, ValidateTextBlocks(bodyLines(16384), blocks[:16384]))
	require.EqualError(t, ValidateTextBlocks(bodyLines(16385), blocks), "invalid text blocks")
}

func TestMaxTextBlockBytes_CoversEveryBody(t *testing.T) {
	require.Equal(t, 2+16384*64, MaxTextBlockBytes)
	require.LessOrEqual(t, maxTextBlockBytes(bodyLines(100000)), MaxTextBlockBytes)
}
