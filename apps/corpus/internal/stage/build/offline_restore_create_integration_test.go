//go:build integration

package build

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func TestCreateAndMark_ContinuesAfterCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	marked := false
	created, err := createAndMark(ctx, func(phase context.Context) (bool, error) {
		cancel()
		return true, phase.Err()
	}, func(phase context.Context) error {
		marked = true
		return phase.Err()
	})
	require.NoError(t, err)
	require.True(t, created)
	require.True(t, marked)
	require.ErrorIs(t, ctx.Err(), context.Canceled)
}

func TestCreateTemporaryDatabase_RefusesExistingMatchingMarker(t *testing.T) {
	admin, cfg, name := offlineFixture(t)
	ctx := t.Context()
	require.NoError(t, writeMarker(ctx, admin, name, "expected"))
	var before uint32
	require.NoError(t, admin.QueryRow(ctx, `SELECT oid FROM pg_database WHERE datname=$1`, name).Scan(&before))
	cluster, err := DatabaseClusterID(ctx, cfg)
	require.NoError(t, err)
	called := false
	created, err := CreateTemporaryDatabase(ctx, cfg, name, "expected", cluster, func(context.Context, *pgx.Conn) error {
		called = true
		return nil
	})
	require.Error(t, err)
	require.False(t, created)
	require.False(t, called)
	var after uint32
	require.NoError(t, admin.QueryRow(ctx, `SELECT oid FROM pg_database WHERE datname=$1`, name).Scan(&after))
	require.Equal(t, before, after)
}
