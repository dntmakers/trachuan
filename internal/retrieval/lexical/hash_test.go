package lexical

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type countHashChecks struct {
	context.Context
	checks int
}

func (c *countHashChecks) Err() error {
	c.checks++
	return c.Context.Err()
}

func TestDocumentCountsContext_NoExtraHashChecksWithoutCancellation(t *testing.T) {
	checks := func(token string) int {
		ctx := &countHashChecks{Context: context.Background()}
		stats := Stats{N: 1, AvgDL: 1, DF: map[string]int64{token: 1}}
		_, err := DocumentCountsContext(ctx, map[string]int{token: 1}, stats, Recipe1())
		require.NoError(t, err)
		return ctx.checks
	}
	require.Equal(t, checks("law"), checks(strings.Repeat("x", 16385)))
}

func TestDimension_CancellableHashMatchesLaw(t *testing.T) {
	for _, token := range []string{"", "law", "điều", strings.Repeat("y", 4095), strings.Repeat("a", 4096), strings.Repeat("b", 4097), strings.Repeat("c", 8192), strings.Repeat("điều", 4097)} {
		got, err := dimensionBlocks(t.Context(), token, Recipe1())
		require.NoError(t, err)
		require.Equal(t, Dimension(token, Recipe1()), got, "bytes=%d", len(token))
	}
}

func BenchmarkDimensionLaw(b *testing.B) {
	recipe := Recipe1()
	for _, size := range []int{8, 32, 8193} {
		b.Run(strconv.Itoa(size), func(b *testing.B) {
			token := strings.Repeat("a", size)
			b.ReportAllocs()
			for b.Loop() {
				Dimension(token, recipe)
			}
		})
	}
}
