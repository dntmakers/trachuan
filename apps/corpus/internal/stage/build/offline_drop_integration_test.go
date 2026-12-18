//go:build integration

package build

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDropTemporaryDatabase_GuardsAndMissing(t *testing.T) {
	admin, cfg, name := offlineFixture(t)
	ctx := context.Background()
	require.Error(t, DropTemporaryDatabase(ctx, cfg, name, "expected"))
	require.NoError(t, writeMarker(ctx, admin, name, "other"))
	require.Error(t, DropTemporaryDatabase(ctx, cfg, name, "expected"))
	require.NoError(t, writeMarker(ctx, admin, name, "expected"))
	require.NoError(t, DropTemporaryDatabase(ctx, cfg, name, "expected"))
	require.NoError(t, DropTemporaryDatabase(ctx, cfg, name, "expected"))
}
