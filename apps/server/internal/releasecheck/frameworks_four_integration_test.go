//go:build integration

package releasecheck

import (
	"net/http"
	"strconv"
	"testing"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/serve"
	"danny.vn/trachuan/internal/frameworks/testfixture"
	"danny.vn/trachuan/internal/testpg"
	"github.com/stretchr/testify/require"
)

const fourSmokeSQL = `UPDATE release SET retrieval_recipe=jsonb_set(retrieval_recipe||'{"version":4,"families":[["fw-alpha","fw-alpha"]]}'::jsonb,'{abstention,entitled_threshold}','0.2')`

func TestFrameworksSmoke_RetrievalFourAndRollback(t *testing.T) {
	admin, db, name := frameworkSmokeFixture(t)
	ctx := t.Context()
	client := embedding.NewClient("http://embedder", &http.Client{Transport: &smokeTransport{}})
	check := func() error { _, err := checkFrameworksDatabase(ctx, db, name, client, parse.Default()); return err }
	var original []byte
	require.NoError(t, admin.QueryRow(ctx, `SELECT retrieval_recipe FROM release`).Scan(&original))
	for _, tc := range []struct {
		sql   string
		valid bool
	}{
		{fourSmokeSQL, true},
		{`UPDATE release SET retrieval_recipe=jsonb_set(retrieval_recipe,'{families}','[["fw-other","fw-other"]]')`, false},
		{fourSmokeSQL, true},
		{`UPDATE release SET retrieval_recipe=retrieval_recipe #- '{abstention,threshold}'`, false},
		{`UPDATE release SET retrieval_recipe=jsonb_set(retrieval_recipe,'{abstention,threshold}','0.1')`, true},
		{`UPDATE release SET retrieval_recipe=jsonb_set(jsonb_set(retrieval_recipe #- '{abstention,calibration_sha256}','{status}','"placeholder"'),'{abstention,status}','"bootstrap-from-law"')`, false},
	} {
		_, err := admin.Exec(ctx, tc.sql)
		require.NoError(t, err)
		err = check()
		require.Equal(t, tc.valid, err == nil, "smoke acceptance: %v", err)
	}
	_, err := admin.Exec(ctx, `UPDATE release SET retrieval_recipe=$1`, original)
	require.NoError(t, err)
	require.NoError(t, check())
}

func TestFrameworksRestore_RetrievalFourThenRetainedTwo(t *testing.T) {
	ctx := t.Context()
	source, _, _ := frameworkSmokeFixture(t)
	_, err := source.Exec(ctx, `CREATE EXTENSION IF NOT EXISTS ltree`)
	require.NoError(t, err)
	dumper := newFrameworksRestore(t, 2, testpg.Release(t))
	prior := dumper.dump(t, source)
	_, err = source.Exec(ctx, fourSmokeSQL)
	require.NoError(t, err)
	current := dumper.dump(t, source)
	for _, release := range []struct {
		dump    []byte
		version int
	}{{current, 4}, {prior, 2}} {
		t.Run(strconv.Itoa(release.version), func(t *testing.T) {
			r, _, pool, client := restoredFixtureFromDump(t, release.dump, dumper.activator, dumper.reader)
			var version int
			require.NoError(t, pool.QueryRow(ctx, `SELECT (retrieval_recipe->>'version')::int FROM release WHERE singleton`).Scan(&version))
			require.Equal(t, release.version, version)
			_, checkErr := checkFrameworksDatabase(ctx, pool, r.name, client, parse.Default())
			require.NoError(t, checkErr)
		})
	}
}

func TestFrameworksSmoke_ExactSteps(t *testing.T) {
	admin, db, name := frameworkSmokeFixture(t)
	client := embedding.NewClient("http://embedder", &http.Client{Transport: &smokeTransport{}})
	for _, reader := range []string{"serve", "releasecheck"} {
		t.Run(reader, func(t *testing.T) {
			testfixture.CheckRecipeReader(t, false, func(t *testing.T, set testfixture.RecipeSet, _ string, _ int) error {
				ctx := t.Context()
				_, err := admin.Exec(ctx, testfixture.UpdateRecipes, set.Columns()...)
				require.NoError(t, err)
				if reader == "serve" {
					q := embedding.QueryRecipe1()
					_, err = serve.Open(ctx, db, embedding.Query{Client: client, RecipeHash: q.Hash(), ExpectedRecipe: &q}, serve.Options{Pair: serve.PinService(testfixture.EmbeddedRegistry()), CursorKey: make([]byte, 32), ParserTable: parse.Default()})
				} else {
					_, err = checkFrameworksDatabase(ctx, db, name, client, parse.Default())
				}
				return err
			})
		})
	}
}
