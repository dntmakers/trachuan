package testfixture

import (
	"encoding/json"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"github.com/stretchr/testify/require"
)

func TestSchemaThreeSteps_AreValidRecipes(t *testing.T) {
	snapshot, parsed := SchemaThreeSteps(parse.Default())
	for name, step := range map[string]steprecipe.Step{"snapshot": snapshot, "parse": parsed} {
		raw, err := json.Marshal(step)
		require.NoError(t, err)
		_, err = steprecipe.DecodeStep(name, raw, parse.Default())
		require.NoError(t, err)
	}
	require.True(t, steprecipe.ValidPair(snapshot.Version, parsed.Version))
}
