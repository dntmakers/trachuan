//go:build integration

package releaserow_test

import (
	"context"
	"encoding/json"
	"maps"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/releaserow"
	"danny.vn/trachuan/internal/frameworks/testfixture"
	"danny.vn/trachuan/internal/testpg"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func releaseDB(t *testing.T) *pgx.Conn {
	t.Helper()
	ctx := t.Context()
	db, err := pgx.Connect(ctx, testpg.NewDatabase(t))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close(context.Background())) })
	_, err = db.Exec(ctx, `CREATE TABLE public.release(
 singleton boolean,kind text,rel text,schema_version int,versions_sealed boolean,
 snapshot_recipe jsonb,parse_recipe jsonb,relate_recipe jsonb,chunk_recipe jsonb,embed_recipe jsonb,
 dense_recipe jsonb,lexical_recipe jsonb,retrieval_recipe jsonb,
 snapshot_input_hash text,parse_input_hash text,relate_input_hash text,chunk_input_hash text,embed_input_hash text,
 framework_count bigint,version_count bigint,control_count bigint,built_at timestamptz,extra text)`)
	require.NoError(t, err)
	_, err = db.Exec(ctx, `INSERT INTO public.release VALUES(true,'frameworks','20990101',2,true,$1,$2,$3,$4,$5,$6,$7,$8,
 'a','b','c','d','e',0,0,0,now(),'extra')`, testfixture.RecipeFixture(t, "retrieval", 2).Columns()...)
	require.NoError(t, err)
	return db
}

func TestReadRecipeReader(t *testing.T) {
	db := releaseDB(t)
	table := parse.Default()
	testfixture.CheckRecipeReader(t, false, func(t *testing.T, set testfixture.RecipeSet, _ string, _ int) error {
		_, err := db.Exec(t.Context(), testfixture.UpdateRecipes, set.Columns()...)
		require.NoError(t, err)
		row, err := releaserow.Read(t.Context(), db, table, releaserow.Metadata)
		if err != nil {
			require.Nil(t, row)
			return err
		}
		require.NotEmpty(t, row.JSON)
		require.NotZero(t, row.Index.Retrieval.Version)
		for i, name := range []string{"snapshot", "parse", "relate", "chunk", "embed"} {
			require.Equal(t, name, row.Steps[i].Name)
		}
		return nil
	})
}

func TestRead_EmbeddingPairs(t *testing.T) {
	db := releaseDB(t)
	want := map[string]error{
		testfixture.PairReadable: nil, testfixture.PairUnlisted: releaserow.ErrPair,
		testfixture.PairBadStep: releaserow.ErrSteps, testfixture.PairBadDense: releaserow.ErrIndex,
	}
	for _, tc := range testfixture.PairCases(t) {
		t.Run(tc.Name, func(t *testing.T) {
			set := testfixture.RecipeFixture(t, "retrieval", 2)
			set["dense"], set["embed"] = json.RawMessage(tc.Dense), json.RawMessage(tc.Embed)
			_, err := db.Exec(t.Context(), testfixture.UpdateRecipes, set.Columns()...)
			require.NoError(t, err)
			for _, projection := range []releaserow.Projection{releaserow.Recipes, releaserow.Metadata, releaserow.Ordered} {
				row, err := releaserow.Read(t.Context(), db, parse.Default(), projection)
				if cause := want[tc.Verdict]; cause != nil {
					require.ErrorIs(t, err, cause)
					require.Nil(t, row)
					continue
				}
				require.NoError(t, err)
				stored, err := json.Marshal(row.Index.Dense)
				require.NoError(t, err)
				require.JSONEq(t, tc.Dense, string(stored))
				require.Equal(t, row.Index.Dense.DocumentHash, row.Steps[4].Parameters["embedding_recipe_hash"])
			}
		})
	}
}

func TestRead_ProjectionsAndCardinality(t *testing.T) {
	db := releaseDB(t)
	ctx := t.Context()
	table := parse.Default()
	row, err := releaserow.Read(ctx, db, table, releaserow.Metadata)
	require.NoError(t, err)
	var metadata map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(row.JSON, &metadata))
	require.Contains(t, metadata, "extra")
	require.Contains(t, metadata, "built_at")
	require.NotContains(t, metadata, "singleton")
	var ordered []byte
	require.NoError(t, db.QueryRow(ctx, `SELECT to_jsonb(r)::text FROM (
 SELECT singleton,kind,rel,schema_version,dense_recipe,chunk_recipe,lexical_recipe,retrieval_recipe,
 snapshot_recipe,parse_recipe,relate_recipe,embed_recipe,snapshot_input_hash,parse_input_hash,relate_input_hash,chunk_input_hash,embed_input_hash,
 framework_count,version_count,control_count,versions_sealed FROM public.release) r`).Scan(&ordered))
	row, err = releaserow.Read(ctx, db, table, releaserow.Ordered)
	require.NoError(t, err)
	require.Equal(t, ordered, []byte(row.JSON))
	for _, tc := range []struct {
		sql   string
		cause error
	}{
		{`INSERT INTO public.release SELECT * FROM public.release`, pgx.ErrTooManyRows},
		{`DELETE FROM public.release`, pgx.ErrNoRows},
	} {
		_, err = db.Exec(ctx, tc.sql)
		require.NoError(t, err)
		row, err = releaserow.Read(ctx, db, table, releaserow.Metadata)
		require.ErrorIs(t, err, tc.cause)
		require.Nil(t, row)
	}
}

func TestRead_DiscardedErrorNeverReturnsARelease(t *testing.T) {
	db := releaseDB(t)
	ctx := t.Context()
	for _, column := range []string{"retrieval_recipe", "embed_recipe"} {
		set := testfixture.RecipeFixture(t, "retrieval", 2)
		_, err := db.Exec(ctx, testfixture.UpdateRecipes, set.Columns()...)
		require.NoError(t, err)
		_, err = db.Exec(ctx, `UPDATE public.release SET `+pgx.Identifier{column}.Sanitize()+`='{}'`)
		require.NoError(t, err)
		for _, projection := range []releaserow.Projection{releaserow.Recipes, releaserow.Metadata, releaserow.Ordered} {
			row, _ := releaserow.Read(ctx, db, parse.Default(), projection)
			require.Nil(t, row)
		}
	}
}

func TestRead_ChecksTheWholeCombination(t *testing.T) {
	db := releaseDB(t)
	seven := testfixture.RecipeFixture(t, "parse", 7)
	eight := maps.Clone(seven)
	eight["parse"] = json.RawMessage(strings.NewReplacer(`"version":7`, `"version":8`, "controls/1", "controls/2").Replace(string(seven["parse"])))
	for _, tc := range []struct {
		name   string
		schema int
		set    testfixture.RecipeSet
		cause  error
	}{
		{"parse 5", 2, testfixture.RecipeFixture(t, "parse", 5), nil},
		{"parse 6", 2, testfixture.RecipeFixture(t, "parse", 6), nil},
		{"parse 7", 2, seven, nil},
		{"parse 8", 3, eight, nil},
		{"schema 2 with parse 8", 2, eight, releaserow.ErrSteps},
		{"schema 3 with parse 7", 3, seven, releaserow.ErrSteps},
		{"schema 4 with parse 8", 4, eight, releaserow.ErrSchema},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := db.Exec(t.Context(), testfixture.UpdateRecipes, tc.set.Columns()...)
			require.NoError(t, err)
			_, err = db.Exec(t.Context(), `UPDATE public.release SET schema_version=$1`, tc.schema)
			require.NoError(t, err)
			row, err := releaserow.Read(t.Context(), db, parse.Default(), releaserow.Recipes)
			if tc.cause != nil {
				require.ErrorIs(t, err, tc.cause)
				require.Nil(t, row)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.schema, row.SchemaVersion)
		})
	}
}
