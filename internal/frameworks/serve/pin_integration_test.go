//go:build integration

package serve

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRetrievalThree_ProseCitation(t *testing.T) {
	e, _ := buildFixtureRecipe(t, false, false, false, true)
	require.Equal(t, 3, e.recipe.Version)
	for i, v := range e.versions {
		if v.info.Code == "fw-alpha" {
			e.versions[i].aliases = []string{"Alpha", "Édition", "Overlap Two", "Same"}
		}
		if v.info.Code == "fw-beta" {
			e.versions[i].aliases = []string{"Alpha Extended", "Two Beta", "Same", "fw-alpha"}
			e.versions[i].cisBenchmark = true
			for _, c := range e.partitions[v.id].controls {
				if c.norm == "A-1" {
					c.citation, c.norm = "1.1", "1.1"
				}
				if c.norm == "A-2" {
					c.citation, c.norm = "1", "1"
				}
			}
		}
		if v.info.Code == "fw-alpha" {
			for _, c := range e.partitions[v.id].controls {
				if c.norm == "A-2" {
					c.citation, c.norm = "A-1(2)", "A-1(2)"
				}
				if c.norm == "A-3" && v.info.Version == "2" {
					c.citation, c.norm = "A-1!", "A-1!"
				}
			}
		}
	}
	const alpha = "fw:fw-alpha:2#A-1"
	const beta = "fw:fw-beta:1#1.1"
	for _, tc := range []struct {
		query, want string
		filters     map[string][]string
	}{
		{"explain fw-alpha A-1?", alpha, nil}, {"explain Alpha    A - 1,", alpha, nil}, {"why édition A-1:", alpha, nil},
		{"explain fw-alpha A-1!", "fw:fw-alpha:2#A-1%21", nil}, {"explain fw-alpha A-1 ( 2 )?", "fw:fw-alpha:2#A-1(2)", nil},
		{"read fw-alpha A-1;", alpha, nil}, {"read fw-alpha A-1.", alpha, nil}, {"fw-alpha A-1. explain", alpha, nil},
		{"explain Alpha Extended 1 . 1", beta, nil}, {"read Alpha Extended 1.1. next", beta, nil}, {"fw-beta 1.", "", nil},
		{"explain fw-beta 1.", "fw:fw-beta:1#1", nil}, {"explain fw-beta 01.1", "", nil}, {"explain fw-beta 1.1.99", "", nil},
		{"explain fw-alpha A-01", "", nil}, {"explain fw-alpha A-1 / 2", "", nil}, {"explain fw-alpha A-1 . 9", "", nil},
		{"explain fw-alpha A-1. 9", "", nil}, {"explain fw-alpha A-1 (3)", "", nil}, {"explain fw-alpha A-1??", "", nil},
		{"explain fw-alpha A-1)", "", nil}, {"explain fw-alpha\tA-1", "", nil}, {"explain fw-alpha A", "", nil},
		{"explain fw-alpha A-1 and fw-beta", "", nil}, {"explain Alpha A-1 and Alpha", "", nil}, {"explain Overlap Two Beta 1.1", "", nil},
		{"explain Same A-1", "", map[string][]string{"frameworks": {"fw-alpha"}}}, {"explain Alpha Extended A-1", "", nil},
		{"explain _fw-alpha A-1", "", nil}, {"explain z-fw-alpha A-1", "", nil}, {"explain ９fw-alpha A-1", "", nil},
		{"explain fw-alpha A-1?", "fw:fw-alpha:1#A-1", map[string][]string{"versions": {"fw:fw-alpha:1"}, "frameworks": {"fw-alpha"}}},
		{"explain fw-alpha A-1!", "", map[string][]string{"versions": {"fw:fw-alpha:1"}}},
		{"explain fw-alpha A-1?", "", map[string][]string{"frameworks": {"fw-beta"}}},
		{"explain fw-alpha A-1?", "", map[string][]string{"frameworks": {"fw-alpha"}, "versions": {"fw:fw-beta:1"}}},
	} {
		t.Run(tc.query, func(t *testing.T) {
			resp, err := e.Search(t.Context(), Request{Query: tc.query, Filters: tc.filters}, fakeCaller())
			require.NoError(t, err)
			got := ""
			if len(resp.Hits) > 0 && resp.Hits[0].Lookup != nil {
				got = resp.Hits[0].Handle
			}
			require.Equal(t, tc.want, got)
		})
	}
}
