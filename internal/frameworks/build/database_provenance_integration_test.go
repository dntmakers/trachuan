//go:build integration

package build

import (
	"context"
	"strconv"
	"testing"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/embedding"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"
)

func TestDatabase_ReleaseRowAndRecipeUseTheAppliedSchema(t *testing.T) {
	base, d := databaseFixture(t)
	ctx := context.Background()
	conn := frameworkDB(t)
	require.NoError(t, loadDatabase(ctx, conn, base, "20990101", d, fakeEmbedder{}))
	var rowVersion int
	var constraint string
	require.NoError(t, conn.QueryRow(ctx, `SELECT r.schema_version,pg_get_constraintdef(c.oid) FROM release r,pg_constraint c
 WHERE c.conname='release_schema_version_check' AND c.conrelid='release'::regclass`).Scan(&rowVersion, &constraint))
	require.Equal(t, schema.SchemaVersion, rowVersion)
	require.Equal(t, "CHECK ((schema_version = "+strconv.Itoa(rowVersion)+"))", constraint)
	parameters := buildRecipe(rowVersion).Parameters
	require.Equal(t, rowVersion, parameters["schema_version"])
	hash, err := schema.SchemaSHA256(rowVersion, embedding.DocumentRecipe1().Dimensions)
	require.NoError(t, err)
	require.Equal(t, hash, parameters["schema_sha256"])
}

func TestDatabase_ReleaseRowRefusesAVersionOtherThanTheAppliedDDL(t *testing.T) {
	_, d := databaseFixture(t)
	ctx := context.Background()
	for _, applied := range schema.SupportedSchemaVersions() {
		for _, row := range []int{1, 2, 3} {
			t.Run(strconv.Itoa(applied)+"/"+strconv.Itoa(row), func(t *testing.T) {
				conn := frameworkDB(t)
				require.NoError(t, schema.ApplyTablesVersion(ctx, conn, applied, embedding.DocumentRecipe1().Dimensions))
				err := initializeRelease(ctx, conn, "20990101", row, d.steps)
				if row == applied {
					require.NoError(t, err)
					var stored int
					require.NoError(t, conn.QueryRow(ctx, `SELECT schema_version FROM release`).Scan(&stored))
					require.Equal(t, applied, stored)
					return
				}
				var pgErr *pgconn.PgError
				require.ErrorAs(t, err, &pgErr)
				require.Equal(t, "23514", pgErr.Code)
				require.Equal(t, "release_schema_version_check", pgErr.ConstraintName)
				var count int
				require.NoError(t, conn.QueryRow(ctx, `SELECT count(*) FROM release`).Scan(&count))
				require.Zero(t, count)
			})
		}
	}
}
