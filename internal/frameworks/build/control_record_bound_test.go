package build

import (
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
