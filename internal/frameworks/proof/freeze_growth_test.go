//go:build frameworksproof

package proof

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDefaultFixtures_BindEmbeddedGrowthBytes(t *testing.T) {
	raw := EmbeddedGrowthFixtures()["growth.json"]
	bound, err := bindFixtures(defaultFixtures())
	require.NoError(t, err)
	require.Equal(t, map[string]Member{"growth.json": memberOf(raw)}, bound)
}

func TestProofFreeze_BindsEmbeddedGrowthFixtureByDefault(t *testing.T) {
	f := newFreezeFixture(t)
	f.env.Fixtures = nil
	frozen, err := Freeze(t.Context(), f.env, f.pools)
	require.NoError(t, err)
	raw := EmbeddedGrowthFixtures()["growth.json"]
	require.Equal(t, map[string]Member{"growth.json": memberOf(raw)}, frozen.Fixtures.Embedded)
}
