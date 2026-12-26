//go:build integration && frameworksproof

package proof

import (
	"context"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	rowfixture "danny.vn/trachuan/internal/frameworks/releaserow/testfixture"
	"danny.vn/trachuan/internal/frameworks/testfixture"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func markedPoolFixture(t *testing.T) *pgx.Conn {
	t.Helper()
	db := poolFixture(t)
	testfixture.StoreRecipes(t, db, testfixture.RecipeFixture(t, "parse", 8), "parse", 8)
	return db
}

func TestPoolSnapshot_SchemaThreeAddsOnlyBodyBlocks(t *testing.T) {
	ctx := context.Background()
	columns := func(db *pgx.Conn) []string {
		var names []string
		require.NoError(t, db.QueryRow(ctx, `SELECT array_agg(table_name||'.'||column_name ORDER BY 1) FROM information_schema.columns WHERE table_schema='public'`).Scan(&names))
		return names
	}
	require.ElementsMatch(t, append(columns(poolFixture(t)), "control_text.body_blocks"), columns(markedPoolFixture(t)))
}

func TestPoolSnapshot_ComparesBlocksAsAValue(t *testing.T) {
	ctx := context.Background()
	old, err := ReadPoolSnapshot(ctx, poolFixture(t), parse.Default())
	require.NoError(t, err)
	require.Equal(t, []any{2, 5, false}, []any{old.SchemaVersion, old.ParseVersion, old.BodyBlocks})
	db := markedPoolFixture(t)
	unmarked, err := ReadPoolSnapshot(ctx, db, parse.Default())
	require.NoError(t, err)
	require.Equal(t, []any{3, 8, false}, []any{unmarked.SchemaVersion, unmarked.ParseVersion, unmarked.BodyBlocks})
	require.Equal(t, PoolControl, ComparePools(old, unmarked, nil))
	read := old
	read.SchemaVersion, read.ParseVersion = 3, 8
	require.Equal(t, read, unmarked)
	require.Empty(t, ComparePools(read, unmarked, nil))
	seen := map[string]bool{old.Controls[0].Hash: true}
	for _, blocks := range []string{`[]`, `[{"format":"text","first":0,"last":0}]`, `[{"format":"literal","first":0,"last":0}]`} {
		_, err = db.Exec(ctx, `UPDATE control_text SET body_blocks=$1::text::jsonb WHERE control_id=1`, blocks)
		require.NoError(t, err)
		marked, readErr := ReadPoolSnapshot(ctx, db, parse.Default())
		require.NoError(t, readErr)
		require.True(t, marked.BodyBlocks)
		require.False(t, seen[marked.Controls[0].Hash])
		seen[marked.Controls[0].Hash] = true
		require.Equal(t, PoolControl, ComparePools(unmarked, marked, nil))
		require.Empty(t, ComparePools(marked, marked, nil))
		require.Equal(t, old.Chunks, marked.Chunks)
	}
}

func TestPoolSnapshot_RefusesAReleaseThatContradictsItsColumns(t *testing.T) {
	ctx := context.Background()
	added := poolFixture(t)
	_, err := added.Exec(ctx, `ALTER TABLE control_text ADD COLUMN body_blocks jsonb`)
	require.NoError(t, err)
	dropped := markedPoolFixture(t)
	_, err = dropped.Exec(ctx, `ALTER TABLE control_text DROP COLUMN body_blocks`)
	require.NoError(t, err)
	for _, db := range []*pgx.Conn{added, dropped} {
		_, err = ReadPoolSnapshot(ctx, db, parse.Default())
		require.ErrorContains(t, err, "body blocks column differs from the release schema")
	}
	unmatched := poolFixture(t)
	require.NoError(t, rowfixture.UseSchema(ctx, unmatched, 3))
	_, err = ReadPoolSnapshot(ctx, unmatched, parse.Default())
	require.Error(t, err)
}
