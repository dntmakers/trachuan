package lexical

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSortDocument_StopsDuringComparisons(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	terms := make([]string, 8192)
	for i := range terms {
		terms[i] = strconv.Itoa(len(terms) - i)
	}
	comparisons := 0
	err := sortDocument(ctx, terms, func(a, b string) int {
		comparisons++
		if comparisons == 256 {
			cancel()
		}
		return cmp.Compare(a, b)
	})
	require.ErrorIs(t, err, context.Canceled)
	require.Less(t, comparisons, len(terms))
	require.False(t, slices.IsSorted(terms))
}

func TestDocumentCountsContext_PreservesLargeDocumentOrderAndWeights(t *testing.T) {
	tf := map[string]int{"invented2798": 3, "invented5584": 2, strings.Repeat("x", 16385): 1}
	for i := range 4096 {
		tf[strconv.Itoa(i)] = i%7 + 1
	}
	stats := Stats{N: 5, AvgDL: 1024, DF: make(map[string]int64, len(tf))}
	for token, count := range tf {
		stats.DF[token] = int64(count%5 + 1)
	}
	want, err := DocumentCounts(tf, stats, Recipe1())
	require.NoError(t, err)
	got, err := DocumentCountsContext(t.Context(), tf, stats, Recipe1())
	require.NoError(t, err)
	require.Equal(t, want, got)
}

func TestDocumentCounts_MatchesDocumentEncoding(t *testing.T) {
	r := Recipe1()
	stats := Stats{N: 3, TotalTokens: 8, AvgDL: 8.0 / 3, DF: map[string]int64{"a": 2, "b": 1}}
	want, err := Document("a a b", stats, r)
	require.NoError(t, err)
	got, err := DocumentCounts(map[string]int{"a": 2, "b": 1}, stats, r)
	require.NoError(t, err)
	require.Equal(t, want, got)
	_, err = DocumentCounts(map[string]int{"a": -1}, stats, r)
	require.Error(t, err)
	_, err = DocumentCounts(map[string]int{"a": 1}, stats, Recipe{})
	require.Error(t, err)
}
