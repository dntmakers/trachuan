package testfixture

import (
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"github.com/stretchr/testify/require"
)

func TestBlockLists_AgreeWithTheValidator(t *testing.T) {
	_, err := parse.DecodeTextBlocks([]byte(BlockList), BlockBody)
	require.NoError(t, err)
	for name, list := range BadBlockLists() {
		_, err = parse.DecodeTextBlocks([]byte(list), BlockBody)
		require.Error(t, err, name)
	}
}
