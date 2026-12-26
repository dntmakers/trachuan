//go:build integration

package serve

import (
	"encoding/json"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"github.com/stretchr/testify/require"
)

func fourWire(t *testing.T) map[string]any {
	t.Helper()
	raw, err := json.Marshal(rankRecipe())
	require.NoError(t, err)
	var r map[string]any
	require.NoError(t, json.Unmarshal(raw, &r))
	r["version"], r["status"] = 4, "measured"
	a := r["abstention"].(map[string]any)
	a["status"], a["threshold"], a["entitled_threshold"], a["calibration_sha256"] = "measured", .5, 2, strings.Repeat("a", 64)
	r["families"] = [][2]string{{"fw-alpha", "fw-alpha"}, {"fw-beta", "fw-beta"}, {"fw-gamma", "fw-gamma"}}
	return r
}

func openFourFixture(t *testing.T, e *Engine, wire map[string]any) (*Engine, error) {
	t.Helper()
	_, err := e.db.Exec(t.Context(), `UPDATE release SET retrieval_recipe=$1::jsonb`, wire)
	require.NoError(t, err)
	return Open(t.Context(), e.db, syntheticQuery{}, Options{Pair: writerPin(), ParserTable: parse.Default(), CursorKey: e.key})
}

func TestOpen_RetrievalFourValidatesRestoredFamilies(t *testing.T) {
	e, _ := buildFixture(t, false)
	loaded, err := openFourFixture(t, e, fourWire(t))
	require.NoError(t, err)
	require.Equal(t, 4, loaded.recipe.Version)
	for _, families := range []any{nil, []string{"fw-alpha"}, [][]string{{"fw-alpha", "fw-alpha"}}, [][]string{{"fw-alpha", "fw-alpha", "extra"}, {"fw-beta", "fw-beta"}, {"fw-gamma", "fw-gamma"}}, [][2]string{{"fw-beta", "fw-beta"}, {"fw-alpha", "fw-alpha"}, {"fw-gamma", "fw-gamma"}}, [][2]string{{"fw-alpha", "fw-alpha"}, {"fw-beta", "cis:linux"}, {"fw-gamma", "fw-gamma"}}, [][2]string{{"fw-alpha", "fw-alpha"}, {"fw-beta", "fw-beta"}, {"fw-other", "fw-other"}}} {
		wire := fourWire(t)
		wire["families"] = families
		loaded, err = openFourFixture(t, e, wire)
		require.ErrorIs(t, err, ErrUnavailable)
		require.Nil(t, loaded)
	}
}

func TestSearch_RetrievalFourProjectionAndPins(t *testing.T) {
	e, trace := buildFixture(t, false)
	four, err := openFourFixture(t, e, fourWire(t))
	require.NoError(t, err)
	ctx := t.Context()
	for _, query := range []string{"quartz", "explain fw-alpha A-1?", "fw-alpha A-1", "nebula"} {
		for _, filter := range []map[string][]string{nil, {"frameworks": {"fw-beta"}}} {
			r := Request{Query: query, Filters: filter, Limit: 1}
			for {
				before, err2 := e.Search(ctx, r, fakeCaller())
				require.NoError(t, err2)
				after, err4 := four.Search(ctx, r, fakeCaller("fw-absent"))
				require.NoError(t, err4)
				require.Equal(t, responseBytes(t, before, nil), responseBytes(t, after, nil))
				if after.NextCursor == "" {
					break
				}
				r.Cursor = after.NextCursor
			}
		}
	}
	mixed := fakeCaller("fw-gamma")
	r := Request{Query: "Explain fw-alpha standard A-1?", Limit: 1}
	trace.reset()
	var hits []Hit
	seen := map[string]bool{}
	for {
		res, searchErr := four.Search(ctx, r, mixed)
		require.NoError(t, searchErr)
		require.False(t, res.Abstain)
		require.Len(t, res.Hits, 1)
		h := res.Hits[0]
		require.False(t, seen[h.Handle])
		seen[h.Handle] = true
		hits = append(hits, h)
		if res.NextCursor == "" {
			break
		}
		r.Cursor = res.NextCursor
	}
	trace.assertProjection(t, four.project(mixed).readable)
	require.Greater(t, len(hits), 2)
	for i, handle := range []string{"fw:fw-alpha:2#A-1", "fw:fw-alpha:1#A-1"} {
		require.Equal(t, handle, hits[i].Handle)
		require.True(t, *hits[i].Lookup)
		require.Nil(t, hits[i].Score)
		require.True(t, hits[i].TextWithheld)
		require.Empty(t, hits[i].Snippet)
	}
	for _, h := range hits[2:] {
		require.NotNil(t, h.Score)
		require.Nil(t, h.Lookup)
	}
	_, err = four.Search(ctx, r, fakeCaller())
	require.ErrorIs(t, err, ErrCursorExpired)
	res, err := four.Search(ctx, Request{Query: "quartz", Filters: map[string][]string{"frameworks": {"fw-beta"}}}, mixed)
	require.NoError(t, err)
	require.True(t, res.Abstain)
	require.Equal(t, "low_confidence", res.Reason)
	require.NotEmpty(t, res.Hits)
	require.Equal(t, 1.0/61, *res.Hits[0].Score)
}
