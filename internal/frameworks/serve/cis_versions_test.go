package serve

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCISBenchmark_VersionLookupOrder(t *testing.T) {
	e := &Engine{versions: []version{
		{id: 2, info: Framework{Code: "invented", Version: "2"}, cisBenchmark: true},
		{id: 1, info: Framework{Code: "invented", Version: "1"}, cisBenchmark: true},
	}}
	controls := map[int64]*control{
		10: {id: 10, versionID: 1, citation: "1.1", norm: "1.1"},
		20: {id: 20, versionID: 2, citation: "1.1", norm: "1.1"},
	}
	hits := e.lookup("invented 1 . 1", controls)
	require.Len(t, hits, 2)
	require.Equal(t, []int64{20, 10}, []int64{hits[0].controlID, hits[1].controlID})
	for id, item := range controls {
		filtered := e.lookup("invented 1 . 1", map[int64]*control{id: item})
		require.Len(t, filtered, 1)
		require.Equal(t, id, filtered[0].controlID)
	}
}
