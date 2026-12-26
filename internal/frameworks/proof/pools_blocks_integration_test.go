//go:build integration && frameworksproof

package proof

import (
	"context"
	"testing"

	rowfixture "danny.vn/trachuan/internal/frameworks/releaserow/testfixture"
	"github.com/stretchr/testify/require"
)

func TestPoolSnapshot_SchemaThreeAddsOnlyBodyBlocks(t *testing.T) {
	ctx := context.Background()
	columns := func(change string) []string {
		db := poolFixture(t)
		_, err := db.Exec(ctx, change)
		require.NoError(t, err)
		var names []string
		require.NoError(t, db.QueryRow(ctx, `SELECT array_agg(table_name||'.'||column_name ORDER BY 1) FROM information_schema.columns WHERE table_schema='public'`).Scan(&names))
		return names
	}
	require.ElementsMatch(t, append(columns(`SELECT 1`), "control_text.body_blocks"), columns(rowfixture.SchemaThree))
}

func TestPoolSnapshot_SchemaTwoEqualsSchemaThreeWithNullBlocks(t *testing.T) {
	ctx := context.Background()
	old, err := ReadPoolSnapshot(ctx, poolFixture(t))
	require.NoError(t, err)
	require.False(t, old.BodyBlocks)
	db := poolFixture(t)
	_, err = db.Exec(ctx, rowfixture.SchemaThree)
	require.NoError(t, err)
	unmarked, err := ReadPoolSnapshot(ctx, db)
	require.NoError(t, err)
	require.Equal(t, old, unmarked)
	require.Empty(t, ComparePools(old, unmarked, nil))
	seen := map[string]bool{old.Controls[0].Hash: true}
	for _, blocks := range []string{`[]`, `[{"format":"text","first":0,"last":0}]`, `[{"format":"literal","first":0,"last":0}]`} {
		_, err = db.Exec(ctx, `UPDATE control_text SET body_blocks=$1::text::jsonb WHERE control_id=1`, blocks)
		require.NoError(t, err)
		marked, readErr := ReadPoolSnapshot(ctx, db)
		require.NoError(t, readErr)
		require.True(t, marked.BodyBlocks)
		require.False(t, seen[marked.Controls[0].Hash])
		seen[marked.Controls[0].Hash] = true
		require.Equal(t, PoolControl, ComparePools(old, marked, nil))
		require.Equal(t, old.Chunks, marked.Chunks)
	}
}
