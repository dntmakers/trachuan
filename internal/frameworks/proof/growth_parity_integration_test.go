//go:build integration && frameworksproof

package proof

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/serve"
	"danny.vn/trachuan/internal/testpg"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func newGrowthTestDatabase(t *testing.T, template testpg.Builder, label string) *pgx.Conn {
	t.Helper()
	ctx := context.Background()
	admin, base, err := testpg.OpenAdministrator(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, admin.Close(ctx)) })
	name, runKey, err := testpg.CreateCorpus(ctx, admin, t.Name()+"/"+label)
	require.NoError(t, err)
	frameworkName := strings.Replace(name, "corpus_vn_", "frameworks_", 1)
	require.True(t, testpg.DropCorpusDatabase(t, admin, name, runKey))
	_, err = admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{frameworkName}.Sanitize()+" TEMPLATE "+pgx.Identifier{template.Template}.Sanitize())
	require.NoError(t, err)
	_, err = admin.Exec(ctx, "COMMENT ON DATABASE "+pgx.Identifier{frameworkName}.Sanitize()+" IS '{\"run_key\":\""+runKey+"\"}'")
	require.NoError(t, err)
	t.Cleanup(func() { testpg.DropCorpusDatabase(t, admin, frameworkName, runKey) })
	base.Path = "/" + frameworkName
	conn, err := pgx.Connect(ctx, base.String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close(ctx) })
	return conn
}

func collectAllPages(t *testing.T, ctx context.Context, engine *serve.Engine, req serve.Request, caller serve.Caller) ([]serve.Hit, serve.Response) {
	t.Helper()
	var hits []serve.Hit
	var first serve.Response
	seen := map[string]bool{}
	page := 0
	for {
		res, err := engine.Search(ctx, req, caller)
		require.NoError(t, err)
		if page == 0 {
			first = res
		} else {
			require.Equal(t, first.Abstain, res.Abstain)
			require.Equal(t, first.Reason, res.Reason)
		}
		for _, h := range res.Hits {
			require.False(t, seen[h.Handle], "duplicate handle %s", h.Handle)
			seen[h.Handle] = true
			hits = append(hits, h)
		}
		page++
		if res.NextCursor == "" || len(hits) >= 20 {
			break
		}
		req.Cursor = res.NextCursor
	}
	return hits, first
}

func TestGrowthFixture_BuildPrefixesParityAndFamilies(t *testing.T) {
	fixture, _, err := LoadEmbeddedGrowthFixture()
	require.NoError(t, err)

	ctx := t.Context()
	template := testpg.NewBuilder(t)
	key := []byte(strings.Repeat("g", 32))

	builtFour := make(map[string]*BuiltGrowthPrefix, len(fixture.Prefixes()))
	for idx, prefix := range fixture.Prefixes() {
		conn2 := newGrowthTestDatabase(t, template, prefix.Name+"-r2")
		conn4 := newGrowthTestDatabase(t, template, prefix.Name+"-r4")

		rel2 := fmt.Sprintf("209901%02d_1", idx+1)
		rel4 := fmt.Sprintf("209901%02d_2", idx+1)

		b2, err2 := BuildGrowthPrefix(ctx, fixture, prefix.Name, GrowthBuildConfig{
			WorkDir:       t.TempDir(),
			Release:       rel2,
			RecipeVersion: 2,
			Conn:          conn2,
			CursorKey:     key,
		})
		require.NoError(t, err2)
		t.Cleanup(b2.Close)

		b4, err4 := BuildGrowthPrefix(ctx, fixture, prefix.Name, GrowthBuildConfig{
			WorkDir:       t.TempDir(),
			Release:       rel4,
			RecipeVersion: 4,
			Conn:          conn4,
			CursorKey:     key,
		})
		require.NoError(t, err4)
		t.Cleanup(b4.Close)
		builtFour[prefix.Name] = b4

		require.True(t, b2.Engine.ReleaseRecipeReady())
		require.True(t, b4.Engine.ReleaseRecipeReady())
		require.Equal(t, 2, b2.Retrieval.Version)
		require.Equal(t, 4, b4.Retrieval.Version)
		require.Equal(t, "measured", b2.Retrieval.Status)
		require.Equal(t, "measured", b4.Retrieval.Status)
		require.NotNil(t, b2.Retrieval.Abstention.Threshold)
		require.NotNil(t, b4.Retrieval.Abstention.Threshold)
		require.Equal(t, *b2.Retrieval.Abstention.Threshold, *b4.Retrieval.Abstention.Threshold)

		wantFamilies, famErr := fixture.ExpectedFamilies(prefix.Name)
		require.NoError(t, famErr)
		require.Equal(t, wantFamilies, b4.Families)
		linuxCount, k8sCount := 0, 0
		for _, pair := range b4.Families {
			switch pair[1] {
			case "cis:linux":
				linuxCount++
			case "cis:kubernetes":
				k8sCount++
			}
		}
		require.Greater(t, linuxCount, 8)
		require.Greater(t, k8sCount, 8)

		for _, probe := range fixture.Probes {
			hasPrefix := false
			for _, p := range probe.Prefixes {
				if p == prefix.Name {
					hasPrefix = true
					break
				}
			}
			if !hasPrefix {
				continue
			}
			for _, mode := range probe.Modes {
				req := probe.Request(mode)
				if probe.Caller == "free-only" {
					require.NoError(t, CompareFreeOnlyParity(ctx, b2.Engine, b4.Engine, req), "parity %s/%s/%s", probe.ID, prefix.Name, mode)
					reqLimit1 := req
					reqLimit1.Limit = 1
					require.NoError(t, CompareFreeOnlyParity(ctx, b2.Engine, b4.Engine, reqLimit1), "parity-limit1 %s/%s/%s", probe.ID, prefix.Name, mode)
				}
				exp, ok := fixture.Expectation(probe.ID, prefix.Name, mode)
				require.True(t, ok)
				hits, first := collectAllPages(t, ctx, b4.Engine, req, probe.CallerValue())
				if exp.Decision == "abstained" {
					require.True(t, first.Abstain, "expected abstain on %s/%s/%s", probe.ID, prefix.Name, mode)
				} else {
					require.False(t, first.Abstain, "expected answer on %s/%s/%s", probe.ID, prefix.Name, mode)
				}
				switch exp.ExpectedRoute {
				case "lookup":
					require.NotEmpty(t, hits)
					for _, h := range hits {
						require.NotNil(t, h.Lookup, "expected lookup hit on %s/%s/%s", probe.ID, prefix.Name, mode)
						require.True(t, *h.Lookup)
						require.Nil(t, h.Score)
					}
				case "pin":
					require.GreaterOrEqual(t, len(hits), len(exp.Pins), "pin count on %s/%s/%s", probe.ID, prefix.Name, mode)
					for i, pin := range exp.Pins {
						require.Equal(t, pin, hits[i].Handle, "pin %d on %s/%s/%s", i, probe.ID, prefix.Name, mode)
						require.NotNil(t, hits[i].Lookup)
						require.True(t, *hits[i].Lookup)
						require.Nil(t, hits[i].Score)
					}
					for _, h := range hits[len(exp.Pins):] {
						require.Nil(t, h.Lookup)
						require.NotNil(t, h.Score)
					}
				case "ranked":
					for _, h := range hits {
						require.Nil(t, h.Lookup, "unexpected lookup on %s/%s/%s", probe.ID, prefix.Name, mode)
						require.NotNil(t, h.Score)
					}
				}
				for _, target := range exp.Targets {
					rank := 0
					for i, h := range hits {
						if h.Handle == target.Handle {
							rank = i + 1
							break
						}
					}
					require.NotZero(t, rank, "missing target %s on %s/%s/%s", target.Handle, probe.ID, prefix.Name, mode)
					require.LessOrEqual(t, rank, target.MaxRank, "target %s rank %d > %d on %s/%s/%s", target.Handle, rank, target.MaxRank, probe.ID, prefix.Name, mode)
				}
			}
		}
	}

	for _, pair := range fixture.EqualPoolPairs() {
		left, right := builtFour[pair[0]], builtFour[pair[1]]
		require.NotNil(t, left)
		require.NotNil(t, right)
		require.Equal(t, left.Families, right.Families)
		require.Equal(t, *left.Retrieval.Abstention.Threshold, *right.Retrieval.Abstention.Threshold)
		require.Equal(t, *left.Retrieval.Abstention.EntitledThreshold, *right.Retrieval.Abstention.EntitledThreshold)
		for _, probe := range fixture.Probes {
			for _, mode := range probe.Modes {
				if _, ok := fixture.Expectation(probe.ID, pair[0], mode); !ok {
					continue
				}
				req := probe.Request(mode)
				hitsL, firstL := collectAllPages(t, ctx, left.Engine, req, probe.CallerValue())
				hitsR, firstR := collectAllPages(t, ctx, right.Engine, req, probe.CallerValue())
				require.Equal(t, firstL.Abstain, firstR.Abstain, "equal pool %s/%s", probe.ID, mode)
				require.Equal(t, firstL.Reason, firstR.Reason, "equal pool %s/%s", probe.ID, mode)
				require.Equal(t, hitsL, hitsR, "equal pool %s/%s", probe.ID, mode)
			}
		}
	}
}

func TestGrowthFixture_BuildRejectsForeignEmbedderOnSynthetic(t *testing.T) {
	fixture, _, err := LoadEmbeddedGrowthFixture()
	require.NoError(t, err)
	doc, query, err := NewGrowthEmbedders(fixture)
	require.NoError(t, err)
	_, err = BuildGrowthPrefix(t.Context(), fixture, "base", GrowthBuildConfig{
		WorkDir:       t.TempDir(),
		Release:       "20990101",
		RecipeVersion: 4,
		CursorKey:     []byte(strings.Repeat("g", 32)),
		DocEmbedder:   doc,
		QueryEmbedder: query,
	})
	require.Error(t, err)
}
