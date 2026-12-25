//go:build frameworksproof

package proof

import (
	"context"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/evaluate"
	"github.com/stretchr/testify/require"
)

func TestCheckVectorRows_SeparatesRosterDefectsFromDisagreement(t *testing.T) {
	row := VectorRow{Release: "20990101", CaseID: "a", RecipeHash: embedding.QueryRecipe1().Hash(), TokenCount: 1, VectorSHA256: strings.Repeat("a", 64)}
	at := func(release, id string, change func(*VectorRow)) VectorRow {
		next := row
		next.Release, next.CaseID = release, id
		if change != nil {
			change(&next)
		}
		return next
	}
	cases := map[VectorCaseKey]string{{Release: "20990101", CaseID: "a"}: "one", {Release: "20990101", CaseID: "b"}: "two", {Release: "20990102", CaseID: "a"}: "one"}
	b, second := at("20990101", "b", nil), at("20990102", "a", nil)
	drift := at("20990102", "a", func(r *VectorRow) { r.VectorSHA256 = strings.Repeat("b", 64) })
	for _, tc := range []struct {
		name string
		rows []VectorRow
		want string
	}{
		{"complete", []VectorRow{row, b, second}, ""},
		{"another query", []VectorRow{row, at("20990101", "b", func(r *VectorRow) { r.VectorSHA256 = strings.Repeat("b", 64) }), second}, ""},
		{"missing", []VectorRow{row, b}, CodeEvidence},
		{"none", nil, CodeEvidence},
		{"extra", []VectorRow{row, b, second, at("20990102", "b", nil)}, CodeEvidence},
		{"duplicate", []VectorRow{row, b, second, row}, CodeEvidence},
		{"malformed", []VectorRow{row, b, at("20990102", "a", func(r *VectorRow) { r.VectorSHA256 = "x" })}, CodeEvidence},
		{"another recipe", []VectorRow{row, b, at("20990102", "a", func(r *VectorRow) { r.RecipeHash = strings.Repeat("a", 64) })}, CodeEvidence},
		{"digest", []VectorRow{row, b, drift}, CodeVector},
		{"token count", []VectorRow{row, b, at("20990102", "a", func(r *VectorRow) { r.TokenCount = 2 })}, CodeVector},
		{"defect after disagreement", []VectorRow{row, drift, b, b}, CodeEvidence},
		{"missing beside disagreement", []VectorRow{row, drift}, CodeEvidence},
	} {
		t.Run(tc.name, func(t *testing.T) { require.Equal(t, tc.want, Code(CheckVectorRows(tc.rows, cases))) })
	}
}

func vectorCases() []evaluate.GoldenCase {
	return []evaluate.GoldenCase{
		{ID: "ranked", Question: "invented one", Adjudication: "accepted"},
		{ID: "whole", Question: "invented two", Adjudication: "unverified"},
		{ID: "outside", Question: "invented three", Adjudication: "out_of_release"},
	}
}

func vectorLogs(t *testing.T, releases []ReplayRelease, search func(rel string, item evaluate.GoldenCase, ctx context.Context, cache *PinnedQueryCache)) map[string]*VectorLog {
	t.Helper()
	cache, err := NewPinnedQueryCache(t.Context(), denseBytes(t), validVectorSource())
	require.NoError(t, err)
	logs := map[string]*VectorLog{}
	for _, release := range releases {
		rel := release.Binding.Rel
		logs[rel] = NewVectorLog(rel)
		for _, item := range release.Cases {
			if item.Adjudication != "out_of_release" {
				search(rel, item, logs[rel].Case(t.Context(), item), cache)
			}
		}
	}
	return logs
}

func vectorReleases() []ReplayRelease {
	return []ReplayRelease{{Binding: ReleaseBinding{Rel: "20990101"}, Cases: vectorCases()}, {Binding: ReleaseBinding{Rel: "20990102"}, Cases: vectorCases()}}
}

func TestCollectVectorRows_RecordsOnlyScoredCasesThatEmbedded(t *testing.T) {
	releases := vectorReleases()
	logs := vectorLogs(t, releases, func(_ string, item evaluate.GoldenCase, ctx context.Context, cache *PinnedQueryCache) {
		if item.ID == "whole" {
			return
		}
		for range 4 {
			_, err := cache.Embed(ctx, item.Question)
			require.NoError(t, err)
		}
	})
	rows, err := CollectVectorRows(releases, logs)
	require.NoError(t, err)
	source := validVectorSource()
	var want []VectorRow
	for _, rel := range []string{"20990101", "20990102"} {
		row, rowErr := NewVectorRow(rel, "ranked", source.vector, source.recipe)
		require.NoError(t, rowErr)
		want = append(want, row)
	}
	require.Equal(t, want, rows)
}

func TestCollectVectorRows_RefusesDefects(t *testing.T) {
	embed := func(_ string, item evaluate.GoldenCase, ctx context.Context, cache *PinnedQueryCache) {
		_, err := cache.Embed(ctx, item.Question)
		require.NoError(t, err)
	}
	other := validVectorSource()
	other.vector.Values[0], other.vector.Values[1] = 0, 1
	for _, tc := range []struct {
		name   string
		search func(string, evaluate.GoldenCase, context.Context, *PinnedQueryCache)
		change func(*testing.T, []ReplayRelease, map[string]*VectorLog)
		want   string
	}{
		{"complete", embed, nil, ""},
		{"no log", embed, func(_ *testing.T, _ []ReplayRelease, logs map[string]*VectorLog) { delete(logs, "20990102") }, CodeEvidence},
		{"extra log", embed, func(_ *testing.T, _ []ReplayRelease, logs map[string]*VectorLog) {
			logs["20990103"] = NewVectorLog("20990103")
		}, CodeEvidence},
		{"log of another release", embed, func(_ *testing.T, _ []ReplayRelease, logs map[string]*VectorLog) {
			logs["20990102"] = logs["20990101"]
		}, CodeEvidence},
		{"case never searched", embed, func(_ *testing.T, releases []ReplayRelease, _ map[string]*VectorLog) {
			releases[0].Cases = append(releases[0].Cases, build.GoldenCase{ID: "late", Question: "invented late", Adjudication: "accepted"})
		}, CodeEvidence},
		{"case outside the roster", embed, func(_ *testing.T, releases []ReplayRelease, _ map[string]*VectorLog) {
			releases[0].Cases = releases[0].Cases[1:]
		}, CodeEvidence},
		{"another query", func(_ string, item evaluate.GoldenCase, ctx context.Context, cache *PinnedQueryCache) {
			_, err := cache.Embed(ctx, item.Question+" ")
			require.NoError(t, err)
		}, nil, CodeEvidence},
		{"another vector in another release", func(rel string, item evaluate.GoldenCase, ctx context.Context, cache *PinnedQueryCache) {
			if rel == "20990102" {
				var err error
				cache, err = NewPinnedQueryCache(ctx, denseBytes(t), other)
				require.NoError(t, err)
			}
			_, err := cache.Embed(ctx, item.Question)
			require.NoError(t, err)
		}, nil, CodeVector},
		{"another vector in one case", func(rel string, item evaluate.GoldenCase, ctx context.Context, cache *PinnedQueryCache) {
			embed(rel, item, ctx, cache)
			second, err := NewPinnedQueryCache(ctx, denseBytes(t), other)
			require.NoError(t, err)
			embed(rel, item, ctx, second)
		}, nil, CodeVector},
	} {
		t.Run(tc.name, func(t *testing.T) {
			releases := vectorReleases()
			logs := vectorLogs(t, releases, tc.search)
			if tc.change != nil {
				tc.change(t, releases, logs)
			}
			rows, err := CollectVectorRows(releases, logs)
			require.Equal(t, tc.want, Code(err))
			require.Equal(t, tc.want == "", rows != nil)
		})
	}
}
