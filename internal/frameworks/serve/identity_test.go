package serve

import (
	"testing"

	"danny.vn/trachuan/internal/embedding"
	"github.com/stretchr/testify/require"
)

func TestEngine_QueryRecipeHashUsesEngineDenseRecipe(t *testing.T) {
	first := &Engine{}
	second := &Engine{}
	first.dense.Query = embedding.Recipe{Model: "synthetic-first"}
	second.dense.Query = embedding.Recipe{Model: "synthetic-second"}

	require.Equal(t, first.dense.Query.Hash(), first.QueryRecipeHash())
	require.Equal(t, second.dense.Query.Hash(), second.QueryRecipeHash())
	require.NotEqual(t, first.QueryRecipeHash(), second.QueryRecipeHash())
}
