//go:build integration && frameworksproof

package proof

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"danny.vn/trachuan/internal/builderurl"
	"danny.vn/trachuan/internal/frameworks/serve"
	"danny.vn/trachuan/internal/testpg"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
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
	canonical, err := builderurl.Canonical(base.String())
	require.NoError(t, err)
	connConfig, err := builderurl.ConnConfig(canonical)
	require.NoError(t, err)
	conn, err := pgx.ConnectConfig(ctx, connConfig)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close(ctx) })
	return conn
}

func growthPoolOpener(t *testing.T, conn *pgx.Conn) func(context.Context) (*pgxpool.Pool, error) {
	t.Helper()
	name := conn.Config().Database
	var mu sync.Mutex
	var opened []*pgxpool.Pool
	t.Cleanup(func() {
		mu.Lock()
		defer mu.Unlock()
		for _, pool := range opened {
			pool.Close()
		}
	})
	return func(ctx context.Context) (*pgxpool.Pool, error) {
		config, err := builderurl.PoolConfigFromConn(conn.Config())
		if err != nil {
			return nil, err
		}
		config.AfterConnect = func(ctx context.Context, c *pgx.Conn) error {
			var current, comment string
			if scanErr := c.QueryRow(ctx, `SELECT current_database(), COALESCE(shobj_description(d.oid,'pg_database'),'') FROM pg_database d WHERE d.datname=current_database()`).Scan(&current, &comment); scanErr != nil {
				return scanErr
			}
			if current != name || !strings.Contains(comment, "run_key") {
				return fmt.Errorf("growth pool marker check failed")
			}
			return nil
		}
		pool, err := pgxpool.NewWithConfig(ctx, config)
		if err != nil {
			return nil, err
		}
		if err = pool.Ping(ctx); err != nil {
			pool.Close()
			return nil, err
		}
		mu.Lock()
		opened = append(opened, pool)
		mu.Unlock()
		return pool, nil
	}
}

func TestGrowthFixture_BuildPrefixesParityAndFamilies(t *testing.T) {
	fixture, _, err := LoadEmbeddedGrowthFixture()
	require.NoError(t, err)

	ctx := t.Context()
	template := testpg.NewBuilder(t)
	key := []byte(strings.Repeat("g", 32))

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
			OpenPool:      growthPoolOpener(t, conn2),
			CursorKey:     key,
		})
		require.NoError(t, err2)
		t.Cleanup(b2.Close)

		b4, err4 := BuildGrowthPrefix(ctx, fixture, prefix.Name, GrowthBuildConfig{
			WorkDir:       t.TempDir(),
			Release:       rel4,
			RecipeVersion: 4,
			Conn:          conn4,
			OpenPool:      growthPoolOpener(t, conn4),
			CursorKey:     key,
		})
		require.NoError(t, err4)
		t.Cleanup(b4.Close)

		require.Equal(t, rel2, b2.Engine.Release())
		require.Equal(t, rel4, b4.Engine.Release())
		require.True(t, b2.Engine.ReleaseRecipeReady())
		require.True(t, b4.Engine.ReleaseRecipeReady())
		require.Equal(t, 2, b2.Retrieval.Version)
		require.Equal(t, 4, b4.Retrieval.Version)
		require.Equal(t, "measured", b2.Retrieval.Status)
		require.Equal(t, "measured", b4.Retrieval.Status)
		require.NotNil(t, b2.Retrieval.Abstention.Threshold)
		require.NotNil(t, b4.Retrieval.Abstention.Threshold)
		require.Equal(t, *b2.Retrieval.Abstention.Threshold, *b4.Retrieval.Abstention.Threshold)

		require.NoError(t, VerifySameGrowthCorpus(ctx, conn2, conn4, b2.ParserTable))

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
			if probe.Caller != "free-only" {
				continue
			}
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
				require.NoError(t, CompareFreeOnlyParity(ctx, b2.Engine, b4.Engine, req), "parity %s/%s/%s", probe.ID, prefix.Name, mode)
				reqLimit1 := req
				reqLimit1.Limit = 1
				require.NoError(t, CompareFreeOnlyParity(ctx, b2.Engine, b4.Engine, reqLimit1), "parity-limit1 %s/%s/%s", probe.ID, prefix.Name, mode)
			}
		}

		if idx == 0 {
			require.Error(t, CompareFreeOnlyParity(ctx, b2.Engine, b4.Engine, serve.Request{Query: ""}))
			_, relErr := verifyBuiltReleaseRow(ctx, b4.pool, b4.ParserTable, "20999999", 4, wantFamilies)
			require.Error(t, relErr)
		}
	}
}

func TestGrowthCorpus_RejectsDifferences(t *testing.T) {
	fixture, _, err := LoadEmbeddedGrowthFixture()
	require.NoError(t, err)
	ctx := t.Context()
	template := testpg.NewBuilder(t)
	key := []byte(strings.Repeat("g", 32))

	for _, tc := range []struct {
		name   string
		mutate string
	}{
		{"control text", `UPDATE control_text SET body = body || ' mutated' WHERE control_id = (SELECT MIN(control_id) FROM control_text)`},
		{"body posting tf", `UPDATE body_posting SET tf = tf + 1 WHERE (version_id, chunk_id, token) = (SELECT version_id, chunk_id, token FROM body_posting ORDER BY version_id, chunk_id, token LIMIT 1)`},
		{"public vector bit", `UPDATE public_chunk SET embedding = array_prepend(-0.0::real, (embedding::real[])[2:1024])::vector WHERE id = (SELECT MIN(id) FROM public_chunk)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn2 := newGrowthTestDatabase(t, template, tc.name+"-r2")
			conn4 := newGrowthTestDatabase(t, template, tc.name+"-r4")
			b2, err2 := BuildGrowthPrefix(ctx, fixture, "base", GrowthBuildConfig{
				WorkDir: t.TempDir(), Release: "20990101_1", RecipeVersion: 2, Conn: conn2, OpenPool: growthPoolOpener(t, conn2), CursorKey: key,
			})
			require.NoError(t, err2)
			t.Cleanup(b2.Close)
			b4, err4 := BuildGrowthPrefix(ctx, fixture, "base", GrowthBuildConfig{
				WorkDir: t.TempDir(), Release: "20990101_2", RecipeVersion: 4, Conn: conn4, OpenPool: growthPoolOpener(t, conn4), CursorKey: key,
			})
			require.NoError(t, err4)
			t.Cleanup(b4.Close)
			require.NoError(t, VerifySameGrowthCorpus(ctx, conn2, conn4, b2.ParserTable))
			_, execErr := conn4.Exec(ctx, tc.mutate)
			require.NoError(t, execErr)
			require.Error(t, VerifySameGrowthCorpus(ctx, conn2, conn4, b2.ParserTable))
		})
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
		OpenPool:      func(context.Context) (*pgxpool.Pool, error) { return nil, nil },
	})
	require.ErrorContains(t, err, "forbids external embedders")
}

func sortedProcessEnvironment() []string {
	env := os.Environ()
	slices.Sort(env)
	return env
}

func TestGrowthBuild_LeavesProcessStateAndBuildsPrefixesTogether(t *testing.T) {
	fixture, _, err := LoadEmbeddedGrowthFixture()
	require.NoError(t, err)
	template := testpg.NewBuilder(t)
	key := []byte(strings.Repeat("g", 32))
	prefixes := fixture.Prefixes()
	require.GreaterOrEqual(t, len(prefixes), 2)
	names := []string{prefixes[0].Name, prefixes[1].Name}
	conns := []*pgx.Conn{newGrowthTestDatabase(t, template, "iso-a"), newGrowthTestDatabase(t, template, "iso-b")}
	wd, err := os.Getwd()
	require.NoError(t, err)
	env := sortedProcessEnvironment()

	built := make([]*BuiltGrowthPrefix, 2)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			built[i], errs[i] = BuildGrowthPrefix(t.Context(), fixture, names[i], GrowthBuildConfig{
				WorkDir:       t.TempDir(),
				Release:       fmt.Sprintf("2099020%d_%d", i+1, 1),
				RecipeVersion: 4,
				Conn:          conns[i],
				OpenPool:      growthPoolOpener(t, conns[i]),
				CursorKey:     key,
			})
		}()
	}
	wg.Wait()
	for i := range names {
		require.NoError(t, errs[i])
		t.Cleanup(built[i].Close)
		require.Equal(t, names[i], built[i].Prefix)
	}
	after, err := os.Getwd()
	require.NoError(t, err)
	require.Equal(t, wd, after)
	require.Equal(t, env, sortedProcessEnvironment())
}

func growthStageDirectories(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	var stages []string
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "growth-stage-") {
			stages = append(stages, entry.Name())
		}
	}
	return stages
}

func TestGrowthBuild_RemovesWorkspaceOnCloseAndOnError(t *testing.T) {
	fixture, _, err := LoadEmbeddedGrowthFixture()
	require.NoError(t, err)
	template := testpg.NewBuilder(t)
	key := []byte(strings.Repeat("g", 32))

	work := t.TempDir()
	closeConn := newGrowthTestDatabase(t, template, "stage-close")
	opener := growthPoolOpener(t, closeConn)
	var opens atomic.Int32
	built, err := BuildGrowthPrefix(t.Context(), fixture, "base", GrowthBuildConfig{
		WorkDir: work, Release: "20990301_1", RecipeVersion: 2, Conn: closeConn, CursorKey: key,
		OpenPool: func(ctx context.Context) (*pgxpool.Pool, error) {
			opens.Add(1)
			return opener(ctx)
		},
	})
	require.NoError(t, err)
	require.GreaterOrEqual(t, opens.Load(), int32(2))
	require.Len(t, growthStageDirectories(t, work), 1)
	built.Close()
	require.Empty(t, growthStageDirectories(t, work))

	failed := t.TempDir()
	errorConn := newGrowthTestDatabase(t, template, "stage-error")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = BuildGrowthPrefix(ctx, fixture, "base", GrowthBuildConfig{
		WorkDir: failed, Release: "20990302_1", RecipeVersion: 2, Conn: errorConn, OpenPool: growthPoolOpener(t, errorConn), CursorKey: key,
	})
	require.Error(t, err)
	require.Equal(t, CodeCancelled, Code(err))
	require.Empty(t, growthStageDirectories(t, failed))

	refused := t.TempDir()
	refusedConn := newGrowthTestDatabase(t, template, "stage-refused")
	_, err = BuildGrowthPrefix(t.Context(), fixture, "base", GrowthBuildConfig{
		WorkDir: refused, Release: "20990303_1", RecipeVersion: 2, Conn: refusedConn, CursorKey: key,
		OpenPool: func(context.Context) (*pgxpool.Pool, error) { return nil, fmt.Errorf("pool refused") },
	})
	require.Error(t, err)
	require.Empty(t, growthStageDirectories(t, refused))
}

func TestGrowthBuild_RejectsUngroupedFamiliesAtRecipe4(t *testing.T) {
	_, raw, err := LoadEmbeddedGrowthFixture()
	require.NoError(t, err)
	variant, err := DecodeGrowthFixture(bytes.ReplaceAll(raw, []byte("cisbench"), []byte("cisbnch")), GrowthEmbedderSynthetic)
	require.NoError(t, err)
	template := testpg.NewBuilder(t)
	conn := newGrowthTestDatabase(t, template, "ungrouped")
	work := t.TempDir()
	_, err = BuildGrowthPrefix(t.Context(), variant, "base", GrowthBuildConfig{
		WorkDir: work, Release: "20990401_1", RecipeVersion: 4, Conn: conn, OpenPool: growthPoolOpener(t, conn), CursorKey: []byte(strings.Repeat("g", 32)),
	})
	require.ErrorIs(t, err, errGrowthRetrievalGroups)
	require.Empty(t, growthStageDirectories(t, work))
}
