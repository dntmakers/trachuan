package build

import (
	"encoding/json"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"github.com/stretchr/testify/require"
)

func TestDecodeControls_BoundsTheBlockBytes(t *testing.T) {
	const blocks = `[{"format":"text","first":0,"last":0}]`
	record := func(length int) []byte {
		control := Control{Code: "fw-alpha", Version: "v1", Citation: "A", Body: "One.", BodyBlocks: []parse.TextBlock{{Format: "text"}}}
		raw := string(encodedControls(t, 8, []Control{control}))
		padded := strings.Replace(raw, blocks, "["+strings.Repeat(" ", length-len(blocks))+blocks[1:], 1)
		require.Len(t, padded, len(raw)+length-len(blocks))
		return []byte(padded)
	}
	controls, err := decodeControls(8, record(48))
	require.NoError(t, err)
	require.Equal(t, []parse.TextBlock{{Format: "text"}}, controls[0].BodyBlocks)
	_, err = decodeControls(8, record(49))
	require.EqualError(t, err, "invalid control record")
}

func TestControlRecords_BoundTheText(t *testing.T) {
	for _, version := range []int{5, 6, 7, 8} {
		most := Control{Code: "fw-alpha", Version: "v1", Citation: "A-1", TitleOriginal: strings.Repeat("é", 100_000), Body: strings.Repeat("a", 600_000),
			Notes: []string{strings.Repeat("é", 300_000), strings.Repeat("b", 299_999)}, Tables: []string{strings.Repeat("c", 300_000), "c"}}
		got, err := decodeControls(version, encodedControls(t, version, []Control{most}))
		require.NoError(t, err)
		require.Equal(t, []Control{most}, got)
		over := most
		over.Tables = append([]string{"a"}, most.Tables...)
		require.EqualError(t, writeControls(t.TempDir(), version, []Control{most, over}, nil), invalidControlRecord)
		var record any = over
		if version == 8 {
			record = markedControl{Control: over}
		}
		raw, err := json.Marshal(record)
		require.NoError(t, err)
		_, err = decodeControls(version, raw)
		require.EqualError(t, err, invalidControlRecord)
	}
}
