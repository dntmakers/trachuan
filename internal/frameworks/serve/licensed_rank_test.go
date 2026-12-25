package serve

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLicensedScore_CreditBoundAndCut(t *testing.T) {
	r := rankRecipe()
	for _, tc := range []struct {
		d, l int
		want float64
	}{
		{1, 1, 1.0 / 61}, {7, 0, 1.0 / 67}, {9, 3, (1.0/69 + 1.0/63) / 2}, {9, 9, 1.0 / 69}, {9, 10, 1.0 / 69},
		{75, 50, 1.0/135 + .5*(1.0/110-1.0/111)}, {75, 51, 1.0 / 135}, {120, 1, 1.0/180 + .5*(1.0/61-1.0/111)},
	} {
		require.InDelta(t, tc.want, r.licensedScore(tc.d, tc.l), 1e-17)
	}
	require.Greater(t, r.licensedScore(9, 3), r.licensedScore(8, 0))
	require.Less(t, r.licensedScore(17, 1), r.licensedScore(8, 0))
}

func TestLicensedRank_LexicalIsolationAndDenseWinner(t *testing.T) {
	e := testEngine()
	e.recipe = rankRecipe()
	e.recipe.Version = 4
	controls := map[int64]*control{}
	var chunks []candidate
	add := func(id, v int64, cosine, bm25 float64) {
		controls[id] = &control{id: id, versionID: v, order: []int{int(id)}}
		chunks = append(chunks, candidate{versionID: v, controlID: id, chunkID: id, ordinal: 1, cosine: cosine, bm25: bm25})
	}
	for i := int64(1); i <= 49; i++ {
		add(i, 3, 1-float64(i)/1000, 2)
	}
	add(50, 1, .8, 0)
	add(51, 1, .7, 0)
	add(52, 1, .6, 0)
	chunks = append(chunks, candidate{versionID: 1, controlID: 51, chunkID: 151, cosine: .3, bm25: 1.5, ordinal: 2}, candidate{versionID: 1, controlID: 51, chunkID: 251, cosine: .7, ordinal: 0}, candidate{versionID: 1, controlID: 52, chunkID: 152, cosine: .5, bm25: 1, ordinal: 2})
	before := e.rankLicensed(chunks, controls).hits
	byID := func(hits []ranked, id int64) ranked {
		t.Helper()
		for _, h := range hits {
			if h.controlID == id {
				return h
			}
		}
		t.Fatalf("missing %d", id)
		return ranked{}
	}
	winner := byID(before, 51)
	require.Equal(t, int64(251), winner.chunkID)
	require.Equal(t, .7, winner.cosine)
	require.InDelta(t, (1.0/111+1.0/110)/2, winner.score, 1e-17)
	require.Equal(t, 1.0/112, byID(before, 52).score)
	add(53, 2, .4, 100)
	after := e.rankLicensed(chunks, controls).hits
	for _, old := range before {
		require.Equal(t, old, byID(after, old.controlID))
	}
	chunks[len(chunks)-1].cosine = 1
	moved := e.rankLicensed(chunks, controls).hits
	require.Equal(t, 1.0/61, moved[0].score)
	require.Less(t, byID(moved, 51).score, winner.score)
	slices.Reverse(chunks)
	require.Equal(t, moved, e.rankLicensed(chunks, controls).hits)
}

func TestLicensedRank_FreeAndSameVersionLexicalCounters(t *testing.T) {
	e := testEngine()
	e.recipe = rankRecipe()
	e.recipe.Version = 4
	controls := map[int64]*control{
		1: {id: 1, versionID: 2},
		2: {id: 2, versionID: 1},
		3: {id: 3, versionID: 3},
		4: {id: 4, versionID: 1},
		5: {id: 5, versionID: 2},
	}
	chunks := []candidate{
		{controlID: 1, cosine: .9, bm25: 5},
		{controlID: 2, cosine: .8, bm25: 4},
		{controlID: 3, cosine: .7, bm25: 3},
		{controlID: 4, cosine: .6, bm25: 2},
		{controlID: 5, cosine: .5, bm25: 1},
	}
	check := func(input []candidate, want map[int64]float64) {
		t.Helper()
		hits := e.rankLicensed(input, controls).hits
		require.Len(t, hits, len(want))
		for _, hit := range hits {
			require.InDelta(t, want[hit.controlID], hit.score, 1e-17, "control %d", hit.controlID)
		}
	}
	check(chunks, map[int64]float64{
		1: 1.0 / 61, 2: (1.0/62 + 1.0/61) / 2, 3: (1.0/63 + 1.0/61) / 2,
		4: (1.0/64 + 1.0/63) / 2, 5: (1.0/65 + 1.0/63) / 2,
	})
	check(slices.Delete(slices.Clone(chunks), 2, 3), map[int64]float64{
		1: 1.0 / 61, 2: (1.0/62 + 1.0/61) / 2,
		4: (1.0/63 + 1.0/62) / 2, 5: (1.0/64 + 1.0/62) / 2,
	})
}

func TestLicensedRank_FamilyDeferralBeforeCap(t *testing.T) {
	e := testEngine()
	e.recipe = rankRecipe()
	e.recipe.Version = 4
	e.versions[0].info.Code = "cisbenchdebian12"
	e.versions[0].cisBenchmark = true
	e.versions[1].info.Code = "cisbenchubuntu24"
	e.versions[1].cisBenchmark = true
	controls := map[int64]*control{}
	var chunks []candidate
	for i := int64(1); i <= 110; i++ {
		v := i%2 + 1
		if i > 105 {
			v = 3
		}
		controls[i] = &control{id: i, versionID: v, order: []int{int(i)}}
		chunks = append(chunks, candidate{versionID: v, controlID: i, chunkID: i, cosine: 1 - float64(i)/200})
	}
	hits := e.rankLicensed(chunks, controls).hits
	require.Len(t, hits, 100)
	for i, id := range []int64{1, 2, 3, 4, 106, 107, 108, 109, 5, 6} {
		require.Equal(t, id, hits[i].controlID)
		require.Equal(t, 1/float64(60+id), hits[i].score)
	}
	single := e.rankLicensed(chunks[:105], controls).hits
	for i, h := range single {
		require.Equal(t, int64(i+1), h.controlID)
	}
	filtered := e.rankLicensed(chunks[4:], controls).hits
	for i, id := range []int64{5, 6, 7, 8, 106, 107, 108, 109, 9} {
		require.Equal(t, id, filtered[i].controlID)
	}
}
