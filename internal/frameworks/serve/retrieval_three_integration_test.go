//go:build integration

package serve

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRetrievalTwo_Replay(t *testing.T) {
	e, _ := buildFixtureWithCases(t, false, false, true)
	record := calibrationRecord(t, e)
	h := sha256.New()
	enc := json.NewEncoder(h)
	require.NoError(t, enc.Encode(record))
	for _, caller := range []Caller{fakeCaller(), fakeCaller("fw-alpha"), fakeCaller("*")} {
		for _, q := range []string{"fw-alpha A-1", "explain fw-alpha A-1?", "quartz", "nebula"} {
			for _, filters := range []map[string][]string{nil, {"frameworks": {"fw-alpha"}}} {
				r := Request{Query: q, Limit: 2, Filters: filters}
				for pages := 0; ; pages++ {
					require.Less(t, pages, 20)
					resp, err := e.Search(t.Context(), r, caller)
					require.NoError(t, err)
					require.NoError(t, enc.Encode(resp))
					if resp.NextCursor == "" {
						break
					}
					r.Cursor = resp.NextCursor
				}
			}
		}
	}
	require.Equal(t, "205219a52f623dbe3753e329155ef6aacd58a75c41230167735d51541e57f11e", fmt.Sprintf("%x", h.Sum(nil)))
}

func TestRetrievalThree_PinPages(t *testing.T) {
	e, trace := buildFixtureRecipe(t, false, false, false, true)
	require.Equal(t, 3, e.recipe.Version)
	threshold := 2.0
	e.recipe.Abstention.Threshold = &threshold
	q := "explain fw-alpha standard A-1?"
	for _, caller := range []Caller{fakeCaller(), fakeCaller("*")} {
		trace.reset()
		r := Request{Query: q, Limit: 8}
		first, err := e.Search(t.Context(), r, caller)
		require.NoError(t, err)
		trace.assertSearchScan(t, e.project(caller))
		require.False(t, first.Abstain)
		require.Len(t, first.Hits, 8)
		require.Equal(t, "fw:fw-alpha:2#A-1", first.Hits[0].Handle)
		require.Equal(t, new(true), first.Hits[0].Lookup)
		require.Nil(t, first.Hits[0].Score)
		if first.Hits[0].TextWithheld {
			require.Empty(t, first.Hits[0].Snippet)
			require.Empty(t, first.Hits[0].TitleOriginal)
		} else {
			require.NotEmpty(t, first.Hits[0].Snippet)
		}
		r.Limit = 1
		seen := map[string]bool{}
		for i := 0; ; i++ {
			page, pageErr := e.Search(t.Context(), r, caller)
			require.NoError(t, pageErr)
			repeat, repeatErr := e.Search(t.Context(), r, caller)
			require.NoError(t, repeatErr)
			require.Equal(t, page, repeat)
			require.False(t, page.Abstain)
			require.Len(t, page.Hits, 1)
			hit := page.Hits[0]
			require.False(t, seen[hit.Handle])
			seen[hit.Handle] = true
			if i < len(first.Hits) {
				require.Equal(t, first.Hits[i], hit)
			}
			if i > 0 {
				require.Nil(t, hit.Lookup)
				require.NotNil(t, hit.Score)
				require.Positive(t, *hit.Score)
			}
			if page.NextCursor == "" {
				break
			}
			r.Cursor = page.NextCursor
		}
	}
	value, lookup, err := e.CalibrationSearch(t.Context(), q)
	require.NoError(t, err)
	require.True(t, lookup)
	require.Nil(t, value)
	e.embedder = failedQuery{errors.New("synthetic error")}
	_, err = e.Search(t.Context(), Request{Query: q}, fakeCaller())
	require.ErrorIs(t, err, ErrUnavailable)
	exact, err := e.Search(t.Context(), Request{Query: "fw-alpha A-1"}, fakeCaller())
	require.NoError(t, err)
	require.Len(t, exact.Hits, 2)
}

func TestRetrievalThree_EmptyHeadingAndHierarchy(t *testing.T) {
	e, trace := buildFixtureRecipe(t, false, false, false, true)
	require.Equal(t, 3, e.recipe.Version)
	threshold := 2.0
	e.recipe.Abstention.Threshold = &threshold
	for _, v := range e.versions {
		if v.handle != "fw:fw-alpha:2" {
			continue
		}
		for _, c := range e.partitions[v.id].controls {
			switch c.norm {
			case "A":
				c.norm, c.citation = "A.5.1", "A.5.1"
			case "A-1":
				c.norm, c.citation = "A.5.1.1", "A.5.1.1"
			}
		}
	}
	for _, caller := range []Caller{fakeCaller(), fakeCaller("*")} {
		r := Request{Query: "which steps implement fw-alpha A.5.1?", Limit: 8, Filters: map[string][]string{"versions": {"fw:fw-alpha:2"}}}
		trace.reset()
		page, err := e.Search(context.Background(), r, caller)
		require.NoError(t, err)
		require.False(t, page.Abstain)
		require.Equal(t, new(true), page.Hits[0].Lookup)
		require.Empty(t, page.Hits[0].Snippet)
		require.Equal(t, "A.5.1", page.Hits[0].Citation)
		var siblings []string
		for _, hit := range page.Hits[1:] {
			siblings = append(siblings, hit.Citation)
		}
		require.Contains(t, siblings, "A.5.1.1")
		require.Contains(t, siblings, "A-2")
		trace.assertProjection(t, e.project(caller).readable)
		r.Query = "explain fw-alpha A.5.1.99"
		page, err = e.Search(t.Context(), r, caller)
		require.NoError(t, err)
		require.True(t, page.Abstain)
		require.Nil(t, page.Hits[0].Lookup)
		r.Query = "explain fw-alpha A.5.1?"
		r.Limit = 1
		trace.reset()
		page, err = e.Search(t.Context(), r, caller)
		require.NoError(t, err)
		if page.Hits[0].TextWithheld {
			for _, read := range trace.snapshot() {
				require.False(t, strings.Contains(read.sql, "control_text"))
			}
		}
	}
}

func TestRetrievalThree_PrivateMutation(t *testing.T) {
	a, traceA := buildFixtureRecipe(t, false, false, true, true)
	recordA := calibrationRecord(t, a)
	b, traceB := buildFixtureRecipe(t, true, false, true, true)
	recordB := calibrationRecord(t, b)
	require.Equal(t, 3, a.recipe.Version)
	require.Equal(t, recordA, recordB)
	require.Equal(t, a.CalibrationRecipeHash(), recordA.EngineRecipeSHA256)
	for _, q := range []string{"explain fw-alpha A-1?", "explain fw-alpha A-99?", "quartz"} {
		for _, caller := range []Caller{fakeCaller(), fakeCaller("fw-gamma")} {
			r := Request{Query: q, Limit: 2}
			for i := 0; ; i++ {
				require.Less(t, i, 20)
				traceA.reset()
				traceB.reset()
				ra, ea := a.Search(t.Context(), r, caller)
				rb, eb := b.Search(t.Context(), r, caller)
				require.NoError(t, ea)
				require.NoError(t, eb)
				require.Equal(t, responseBytes(t, ra, ea), responseBytes(t, rb, eb))
				traceA.assertSearchScan(t, a.project(caller))
				traceB.assertSearchScan(t, b.project(caller))
				require.Equal(t, traceA.snapshot(), traceB.snapshot())
				if ra.NextCursor == "" {
					break
				}
				r.Cursor = ra.NextCursor
			}
		}
	}
	r := Request{Query: "explain fw-alpha A-1?", Limit: 1}
	ra, ea := a.Search(t.Context(), r, fakeCaller("*"))
	rb, eb := b.Search(t.Context(), r, fakeCaller("*"))
	require.NoError(t, ea)
	require.NoError(t, eb)
	require.NotEqual(t, ra.Hits[0].Snippet, rb.Hits[0].Snippet)
}
