//go:build integration && frameworksproof

package proofdb

import (
	"context"
	"testing"

	stagebuild "danny.vn/trachuan/apps/corpus/internal/stage/build"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func TestResources_RefuseWrongClusterBeforeUse(t *testing.T) {
	f := newDatabaseFixture(t)
	session, err := Acquire(t.Context(), f.work, f.proof, f.cfg)
	require.NoError(t, err)
	var name string
	called := false
	err = session.WithDatabase(t.Context(), f.release, f.attempt, func(ctx context.Context, conn *pgx.Conn, resources *Resources) error {
		require.NoError(t, conn.QueryRow(ctx, `SELECT pg_catalog.current_database()`).Scan(&name))
		resources.entry.Cluster = "1"
		pool, poolErr := resources.OpenPool(ctx)
		require.Nil(t, pool)
		require.ErrorIs(t, poolErr, ErrCleanup)
		return resources.WithTool(ctx, func(context.Context, stagebuild.Config, string) error {
			called = true
			return nil
		})
	})
	require.ErrorIs(t, err, ErrCleanup)
	require.False(t, called)
	require.NotEmpty(t, name)
	require.False(t, f.exists(t, name))
	require.NoError(t, session.Close())
}

func TestResources_CanceledToolStillDrops(t *testing.T) {
	f := newDatabaseFixture(t)
	session, err := Acquire(t.Context(), f.work, f.proof, f.cfg)
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	var name string
	called := false
	err = session.WithDatabase(ctx, f.release, f.attempt, func(ctx context.Context, conn *pgx.Conn, resources *Resources) error {
		require.NoError(t, conn.QueryRow(ctx, `SELECT pg_catalog.current_database()`).Scan(&name))
		cancel()
		return resources.WithTool(ctx, func(context.Context, stagebuild.Config, string) error {
			called = true
			return nil
		})
	})
	require.ErrorIs(t, err, context.Canceled)
	require.False(t, called)
	require.NotEmpty(t, name)
	require.False(t, f.exists(t, name))
	require.NoError(t, session.Close())
}
