//go:build integration

package serve

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSearch_LicensedSnippetUsesEarliestDenseWinner(t *testing.T) {
	base, _ := buildFixture(t, false)
	_, err := base.db.Exec(t.Context(), partitionBoundaryFixtureSQL+`;
 UPDATE body_chunk SET content='First dense winner' WHERE ordinal=2;
 UPDATE body_chunk SET content='Lexical winner',embedding=array_prepend(0::real,array_prepend(1::real,array_fill(0::real,ARRAY[1022])))::vector WHERE ordinal=1;
 UPDATE body_posting SET token='quartz' WHERE chunk_id=1`)
	require.NoError(t, err)
	wire := fourWire(t)
	wire["abstention"].(map[string]any)["entitled_threshold"] = 1
	e, err := openFourFixture(t, base, wire)
	require.NoError(t, err)
	res, err := e.Search(t.Context(), Request{Query: "quartz"}, fakeCaller("fw-gamma"))
	require.NoError(t, err)
	require.False(t, res.Abstain)
	require.Len(t, res.Hits, 1)
	require.Equal(t, "First dense winner", res.Hits[0].Snippet)
}

func TestSearch_LicensedFiltersExcludeEditionsBeforeScan(t *testing.T) {
	base, trace := buildFixture(t, false)
	e, err := openFourFixture(t, base, fourWire(t))
	require.NoError(t, err)
	old := *e
	old.versions = slices.DeleteFunc(slices.Clone(e.versions), func(v version) bool { return v.handle == "fw:fw-alpha:1" })
	mixed := fakeCaller("fw-gamma")
	for _, scope := range []string{"fw:fw-beta:1", "fw:fw-gamma:1"} {
		var selected []int64
		for _, v := range e.versions {
			if v.handle == scope {
				selected = append(selected, v.id)
			}
		}
		require.Len(t, selected, 1)
		r := Request{Query: "quartz", Limit: 1, Filters: map[string][]string{"frameworks": {"fw-beta", "fw-gamma"}, "versions": {scope, "fw:fw-alpha:2"}}}
		pages := 0
		for {
			before, oldErr := old.Search(t.Context(), r, mixed)
			require.NoError(t, oldErr)
			trace.reset()
			after, searchErr := e.Search(t.Context(), r, mixed)
			require.NoError(t, searchErr)
			trace.assertSearchScan(t, projection{readable: selected})
			require.Equal(t, responseBytes(t, before, nil), responseBytes(t, after, nil))
			require.Len(t, after.Hits, 1)
			require.True(t, after.Abstain)
			require.Equal(t, before.Abstain, after.Abstain)
			require.Equal(t, before.NextCursor == "", after.NextCursor == "")
			pages++
			if after.NextCursor == "" {
				break
			}
			r.Cursor = after.NextCursor
		}
		require.Greater(t, pages, 1)
	}
	res, err := e.Search(t.Context(), Request{Query: "quartz", Filters: map[string][]string{"frameworks": {"fw-alpha"}, "versions": {"fw:fw-beta:1"}}}, mixed)
	require.NoError(t, err)
	require.True(t, res.Abstain)
	require.Equal(t, "no_hits", res.Reason)
}

func TestSearch_LicensedPinsHydrateWithRankedFillAndPropagateErrors(t *testing.T) {
	base, trace := buildFixture(t, false)
	e, err := openFourFixture(t, base, fourWire(t))
	require.NoError(t, err)
	caller := fakeCaller("*")
	trace.reset()
	r := Request{Query: "Explain fw-alpha A-1?", Limit: 8}
	res, err := e.Search(t.Context(), r, caller)
	require.NoError(t, err)
	trace.assertSearchScan(t, e.project(caller))
	require.Len(t, res.Hits, 8)
	for i, h := range res.Hits {
		if i < 2 {
			require.NotNil(t, h.Lookup)
			require.True(t, *h.Lookup)
			require.Nil(t, h.Score)
			require.NotEmpty(t, h.Snippet)
		} else {
			require.Nil(t, h.Lookup)
			require.NotNil(t, h.Score)
		}
		require.False(t, h.TextWithheld)
	}
	e.embedder = failedQuery{err: ErrUnavailable}
	_, err = e.Search(t.Context(), r, caller)
	require.ErrorIs(t, err, ErrUnavailable)
	res, err = e.Search(t.Context(), Request{Query: "fw-alpha A-1"}, caller)
	require.NoError(t, err)
	require.Len(t, res.Hits, 2)
	require.False(t, res.Abstain)
}

func TestSearch_EntitledCalibrationUsesOnlyFreeProjection(t *testing.T) {
	base, trace := buildFixture(t, false)
	e, err := openFourFixture(t, base, fourWire(t))
	require.NoError(t, err)
	query := "Explain fw-alpha A-1?"
	trace.reset()
	cosine, lookup, err := e.CalibrationSearch(t.Context(), query)
	require.NoError(t, err)
	require.NotNil(t, cosine)
	require.False(t, lookup)
	trace.assertSearchScan(t, e.project(fakeCaller()))
	trace.reset()
	cosine, lookup, err = e.EntitledCalibrationSearch(t.Context(), query)
	require.NoError(t, err)
	require.Nil(t, cosine)
	require.True(t, lookup)
	trace.assertSearchScan(t, e.project(fakeCaller()))
	require.NotEqual(t, e.CalibrationRecipeHash(), e.EntitledCalibrationRecipeHash())
	_, _, err = base.EntitledCalibrationSearch(t.Context(), query)
	require.ErrorIs(t, err, ErrUnavailable)
}

func TestSearch_LicensedMutationAndLocalPublicVectors(t *testing.T) {
	a, ta := buildFixture(t, false)
	b, tb := buildFixture(t, true)
	before, err := openFourFixture(t, a, fourWire(t))
	require.NoError(t, err)
	after, err := openFourFixture(t, b, fourWire(t))
	require.NoError(t, err)
	mixed := fakeCaller("fw-gamma")
	for _, q := range []string{"quartz", "Explain fw-alpha A-1?", "nebula"} {
		r := Request{Query: q, Limit: 1}
		for {
			ta.reset()
			tb.reset()
			left, lerr := before.Search(t.Context(), r, mixed)
			require.NoError(t, lerr)
			right, rerr := after.Search(t.Context(), r, mixed)
			require.NoError(t, rerr)
			require.Equal(t, responseBytes(t, left, nil), responseBytes(t, right, nil))
			ta.assertSearchScan(t, before.project(mixed))
			tb.assertSearchScan(t, after.project(mixed))
			if right.NextCursor == "" {
				break
			}
			r.Cursor = right.NextCursor
		}
	}
	for _, v := range before.versions {
		if v.info.Code != "fw-alpha" {
			continue
		}
		part := before.partitions[v.id]
		part.body = indexPartition{}
		for id, c := range part.public.chunks {
			c.localPostings = nil
			part.public.chunks[id] = c
		}
	}
	query := Request{Query: "quartz"}
	_, err = before.Search(t.Context(), query, fakeCaller())
	require.NoError(t, err)
	_, err = before.Search(t.Context(), query, mixed)
	require.ErrorIs(t, err, ErrUnavailable)
}
