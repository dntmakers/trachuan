package serve

import (
	"slices"
	"testing"

	"danny.vn/trachuan/internal/embedding"
	"github.com/stretchr/testify/require"
)

func TestIdentity_PublicReleaseAndFrameworkCodes(t *testing.T) {
	e := testEngine()
	if e.Release() != e.release {
		t.Fatal("release identity differs")
	}
	codes := e.FrameworkCodes()
	if !slices.Equal(codes, []string{"fw-alpha", "fw-beta"}) {
		t.Fatalf("codes=%v", codes)
	}
	codes[0] = "changed"
	if e.FrameworkCodes()[0] != "fw-alpha" {
		t.Fatal("caller mutated engine identity")
	}
}

func TestEngine_QueryRecipeHashUsesEngineDenseRecipe(t *testing.T) {
	first := &Engine{}
	second := &Engine{}
	first.dense.Query = embedding.Recipe{Model: "synthetic-first"}
	second.dense.Query = embedding.Recipe{Model: "synthetic-second"}

	require.Equal(t, first.dense.Query.Hash(), first.QueryRecipeHash())
	require.Equal(t, second.dense.Query.Hash(), second.QueryRecipeHash())
	require.NotEqual(t, first.QueryRecipeHash(), second.QueryRecipeHash())
}
