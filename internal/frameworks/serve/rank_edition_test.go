package serve

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

func editionFixture() (*Engine, map[int64]*control, []candidate) {
	e := testEngine()
	e.recipe = rankRecipe()
	e.recipe.Version = 3
	controls := map[int64]*control{}
	chunks := []candidate{}
	for i, v := range []int64{1, 2, 3, 2, 1, 3} {
		id := int64(i + 1)
		controls[id] = &control{id: id, versionID: v, order: []int{i}}
		chunks = append(chunks, candidate{controlID: id, chunkID: id, versionID: v, cosine: 1 - float64(i)/10, bm25: float64(6 - i)})
	}
	return e, controls, chunks
}

func TestEdition_CompetitionAndGlobalFallback(t *testing.T) {
	e, c, chunks := editionFixture()
	require.NoError(t, e.recipe.validate())
	hits := e.rankEditions(chunks, c, c, nil)
	require.Len(t, hits, 6)
	for i, id := range []int64{1, 2, 3, 6, 4, 5} {
		require.Equal(t, id, hits[i].controlID)
		rank := []int{1, 1, 1, 2, 3, 3}[i]
		require.InDelta(t, 1.5/float64(60+rank), hits[i].score, 1e-16)
	}
	slices.Reverse(chunks)
	require.Equal(t, hits, e.rankEditions(chunks, c, c, nil))
	e.versions[2].info.Access = "licensed"
	for i, hit := range e.rankEditions(chunks, c, c, nil) {
		require.Equal(t, int64(i+1), hit.controlID)
		require.InDelta(t, 1.5/float64(61+i), hit.score, 1e-16)
	}
}

func TestEdition_EvidenceBeforeVersionAndCut(t *testing.T) {
	e, c, chunks := editionFixture()
	e.versions[1].info.Code = "fw-amber"
	e.versions[1].handle = "fw:fw-amber:1"
	e.recipe.DenseDepth, e.recipe.LexicalDepth = 1, 1
	chunks = chunks[:3]
	chunks[0].cosine, chunks[1].cosine, chunks[2].cosine = .8, .9, .8
	chunks[0].bm25, chunks[1].bm25, chunks[2].bm25 = 4, 5, 6
	chunks = append(chunks, candidate{controlID: 1, versionID: 1, chunkID: 11, ordinal: 1, cosine: .9, bm25: 0},
		candidate{controlID: 2, versionID: 2, chunkID: 22, ordinal: 1, cosine: .7, bm25: 8},
		candidate{controlID: 1, versionID: 1, chunkID: 12, ordinal: 2, cosine: .7, bm25: 7})
	hits := e.rankEditions(chunks, c, c, nil)
	require.Len(t, hits, 2)
	require.Equal(t, int64(2), hits[0].controlID)
	require.Equal(t, int64(2), hits[0].chunkID)
	require.Equal(t, int64(1), hits[1].controlID)
	require.Equal(t, int64(11), hits[1].chunkID)
	require.Equal(t, hits[0].score, hits[1].score)
	chunks[3].cosine = .95
	hits = e.rankEditions(chunks, c, c, nil)
	require.Equal(t, int64(1), hits[0].controlID)
	chunks[3].cosine = .9
	chunks[5].bm25 = 8
	hits = e.rankEditions(chunks, c, c, nil)
	require.Equal(t, int64(1), hits[0].controlID)
}

func TestEdition_ProjectionBeforeHeapAndRestrictedFillLast(t *testing.T) {
	e, c, chunks := editionFixture()
	e.recipe.DenseDepth, e.recipe.LexicalDepth = 1, 1
	allowed := allowedRankControls(e, c, map[string][]string{"versions": {"fw:fw-alpha:1", "fw:fw-beta:1"}})
	hits := e.rankEditions(chunks, c, allowed, nil)
	require.Len(t, hits, 2)
	require.Equal(t, int64(2), hits[0].controlID)
	require.Equal(t, int64(3), hits[1].controlID)
	require.Equal(t, hits[0].score, hits[1].score)
	chunks[2].cosine = 1
	chunks[2].bm25 = 0
	chunks[3].bm25 = 10
	chunks[3].cosine = .1
	allowed = allowedRankControls(e, c, map[string][]string{"versions": {"fw:fw-alpha:1"}})
	hits = e.rankEditions(chunks, c, allowed, nil)
	require.Len(t, hits, 2)
	require.Equal(t, int64(4), hits[0].controlID)
	require.Equal(t, .5/61, hits[0].score)
	require.Equal(t, int64(2), hits[1].controlID)
	require.Equal(t, 1.0/61, hits[1].score)
}

func TestEdition_PinCountsInBothArmsAndOccupiesOnePlace(t *testing.T) {
	e, c, chunks := editionFixture()
	e.recipe.DenseDepth, e.recipe.LexicalDepth = 1, 1
	hits := e.rankEditions(chunks, c, c, c[3])
	require.Len(t, hits, 2)
	require.Equal(t, int64(3), hits[0].controlID)
	require.Equal(t, int64(1), hits[1].controlID)
	require.Equal(t, 1.5/61, hits[1].score)
	allowed := allowedRankControls(e, c, map[string][]string{"versions": {"fw:fw-alpha:2"}})
	hits = e.rankEditions(chunks, c, allowed, c[1])
	require.Equal(t, []ranked{{controlID: 1}}, hits)
	e.recipe.DenseDepth, e.recipe.LexicalDepth = 3, 3
	hits = e.rankEditions(chunks, c, allowed, c[1])
	require.Len(t, hits, 2)
	require.Equal(t, int64(5), hits[1].controlID)
	require.InDelta(t, 1.5/63, hits[1].score, 1e-16)
}

func TestEdition_LicensedGrowthPreservesOldScoresAndChunks(t *testing.T) {
	e, c, chunks := editionFixture()
	for _, depth := range []int{3, 8} {
		e.recipe.DenseDepth, e.recipe.LexicalDepth = depth, depth
		before := e.rankEditions(chunks, c, c, nil)
		added := &control{id: 7, versionID: 4}
		e.versions = append(e.versions, version{id: 4, info: Framework{Code: "fw-gamma", Version: "1", Access: "licensed"}})
		c[7] = added
		expanded := append(slices.Clone(chunks), candidate{controlID: 7, versionID: 4, chunkID: 77, cosine: 1, bm25: 20})
		after := e.rankEditions(expanded, c, c, nil)
		require.Equal(t, int64(7), after[0].controlID)
		require.Equal(t, before[:len(after)-1], after[1:])
		delete(c, 7)
		e.versions = e.versions[:3]
	}
}
