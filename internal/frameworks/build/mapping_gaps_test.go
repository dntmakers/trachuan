package build

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/frameworks/relate"
	"github.com/stretchr/testify/require"
)

func TestRelate_LocalLinksAreTypedWithinVersionEdges(t *testing.T) {
	work := fixture(t)
	require.NoError(t, testRun(context.Background(), "20990101", &bytes.Buffer{}))
	edges, err := readRelateRows(&snapshotParseInputs{}, filepath.Join(work, "20990101"))
	require.NoError(t, err)
	require.Len(t, edges, 1)
	require.Equal(t, "within_version", edges[0].Kind)
	require.Equal(t, relate.Key{Code: "fw-beta", Version: "v1", Citation: "A-2"}, edges[0].From)
	require.Equal(t, &relate.Key{Code: "fw-beta", Version: "v1", Citation: "AA-9"}, edges[0].Control)
	require.Equal(t, "direct", edges[0].Admission)
	require.False(t, edges[0].Resolved)
	gaps := readRows[Gap](t, filepath.Join(work, "20990101/relate/gaps.jsonl"))
	citation := "A-2"
	require.Equal(t, []Gap{{Kind: "mapping_unresolved", Code: "fw-beta", Version: "v1", Citation: &citation, Count: 1}}, gaps)
}

func TestAggregateRelateGaps_AggregatesPublicGapCounts(t *testing.T) {
	c1 := "A.1"
	staleID := "link-1"
	gaps := aggregateRelateGaps([]Gap{
		{Kind: "mapping_dropped", Code: "fw-alpha", Version: "v1", Count: 2},
		{Kind: "mapping_unresolved", Code: "fw-alpha", Version: "v1", Citation: &c1, Count: 1},
		{Kind: "mapping_unresolved", Code: "fw-alpha", Version: "v1", Citation: &c1, Count: 1},
		{Kind: "knowledge_stale", Code: "fw-alpha", Version: "v1", Citation: &staleID, Count: 1, Detail: "1:2"},
	})
	require.Len(t, gaps, 3)
	for _, gap := range gaps {
		require.Equal(t, "fw-alpha", gap.Code)
		switch gap.Kind {
		case "mapping_dropped":
			require.Equal(t, 2, gap.Count)
			require.Nil(t, gap.Citation)
		case "mapping_unresolved":
			require.Equal(t, 2, gap.Count)
			require.Equal(t, "A.1", *gap.Citation)
		case "knowledge_stale":
			require.Equal(t, 1, gap.Count)
			require.Equal(t, "link-1", *gap.Citation)
			require.Equal(t, "1:2", gap.Detail)
		}
	}
}
