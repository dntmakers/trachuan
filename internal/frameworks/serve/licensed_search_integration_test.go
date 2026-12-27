//go:build integration

package serve

import (
	"context"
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
	base, oldTrace := buildFixture(t, false)
	old, err := openFourFixture(t, base, fourWire(t))
	require.NoError(t, err)
	expanded, trace := buildFixtureWithCases(t, false, false, false, fixtureEdition{"fw-alpha", "3", "licensed"})
	e, err := openFourFixture(t, expanded, fourWire(t))
	require.NoError(t, err)
	require.Len(t, e.versions, len(old.versions)+1)
	publicChunk := func(engine *Engine) indexChunk {
		t.Helper()
		for _, v := range engine.versions {
			if v.handle != "fw:fw-alpha:1" {
				continue
			}
			part := engine.partitions[v.id]
			for _, chunk := range part.public.chunks {
				if chunk.controlID == part.citations["A-1"].id {
					return chunk
				}
			}
		}
		t.Fatal("missing public chunk")
		return indexChunk{}
	}
	original, added := publicChunk(old), publicChunk(e)
	require.NotEqual(t, original.postings, added.postings)
	require.NotEmpty(t, original.localPostings)
	require.Equal(t, original.localPostings, added.localPostings)
	mixed := fakeCaller("fw-gamma")
	for _, codes := range [][]string{{"fw-alpha", "fw-beta"}, {"fw-beta", "fw-gamma"}, {"fw-beta"}, {"fw-gamma"}} {
		r := Request{Query: "quartz", Limit: 1, Filters: map[string][]string{
			"frameworks": codes,
			"versions":   {"fw:fw-alpha:1", "fw:fw-alpha:2", "fw:fw-beta:1", "fw:fw-gamma:1"},
		}}
		scans := func(engine *Engine) projection {
			var want projection
			for _, v := range engine.versions {
				if v.handle == "fw:fw-alpha:3" || !slices.Contains(codes, v.info.Code) {
					continue
				}
				if v.info.Code == "fw-alpha" {
					want.reduced = append(want.reduced, v.id)
				} else {
					want.readable = append(want.readable, v.id)
				}
			}
			return want
		}
		oldScan, newScan := scans(old), scans(e)
		seen := map[string]bool{}
		pages := 0
		for {
			oldTrace.reset()
			before, oldErr := old.Search(t.Context(), r, mixed)
			require.NoError(t, oldErr)
			oldTrace.assertSearchScan(t, oldScan)
			trace.reset()
			after, searchErr := e.Search(t.Context(), r, mixed)
			require.NoError(t, searchErr)
			trace.assertSearchScan(t, newScan)
			require.Equal(t, responseBytes(t, before, nil), responseBytes(t, after, nil))
			require.Len(t, after.Hits, 1)
			require.True(t, after.Abstain)
			for _, fw := range after.Frameworks {
				seen[fw.Code] = true
			}
			pages++
			if after.NextCursor == "" {
				break
			}
			r.Cursor = after.NextCursor
		}
		require.Len(t, seen, len(codes))
		for _, code := range codes {
			require.True(t, seen[code])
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
	e.embedder = failedQuery{err: ErrUnavailable}
	for _, search := range []func(context.Context, string) (*float64, bool, error){e.CalibrationSearch, e.EntitledCalibrationSearch} {
		_, _, err = search(t.Context(), query)
		require.ErrorIs(t, err, ErrUnavailable)
		cosine, lookup, err = search(t.Context(), "fw-alpha A-1")
		require.NoError(t, err)
		require.Nil(t, cosine)
		require.True(t, lookup)
	}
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
