//go:build frameworksproof

package proof

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/releaserow"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/retrieval"
	"github.com/stretchr/testify/require"
)

func anotherPair() retrieval.DenseRecipe {
	other := steprecipe.Dense()
	other.Query.Language = "invented"
	other.QueryHash = other.Query.Hash()
	return other
}

func readerPair(t *testing.T) retrieval.DenseRecipe {
	t.Helper()
	report := func(name string) (recipe embedding.Recipe) {
		raw, err := os.ReadFile(filepath.Join("..", "..", "embedding", "recipes", name))
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(raw, &recipe))
		return recipe
	}
	document, query := report("vi-v2-document-python-3.14.11.json"), report("vi-v2-query-go-1.27.5.json")
	registry, err := embedding.EmbeddedRegistry()
	require.NoError(t, err)
	_, listed := registry.Lookup(embedding.PairHashes{Document: document.Hash(), Query: query.Hash()})
	require.True(t, listed)
	return retrieval.DenseRecipe{Version: 1, Model: document.Model, Dimensions: document.Dimensions, Document: document, DocumentHash: document.Hash(), Query: query, QueryHash: query.Hash()}
}

func TestExtractSignedActive_RefusesAnotherPair(t *testing.T) {
	selected := stagedActive{Rel: activeRel, Sequence: 7}
	buildJSON := []byte(`{"retrieval_recipe":{}}`)
	manifest := signedManifest(t, nil, nil, []byte("dump"), buildJSON)
	_, pair, err := extractSignedActive(manifest, selected)
	require.NoError(t, err)
	require.JSONEq(t, string(denseBytes(t)), string(pair))
	raw, err := json.Marshal(anotherPair())
	require.NoError(t, err)
	manifest["recipes"].(map[string]any)["dense"] = json.RawMessage(raw)
	_, _, err = extractSignedActive(manifest, selected)
	require.Equal(t, CodeFreeze, Code(err))
}

func TestNewPinnedQueryCache_RefusesAnotherPair(t *testing.T) {
	source := validVectorSource()
	source.recipe = anotherPair().Query
	raw, err := json.Marshal(anotherPair())
	require.NoError(t, err)
	_, err = NewPinnedQueryCache(t.Context(), raw, source)
	require.Equal(t, CodeRuntime, Code(err))
}

func TestEnvDense_RefusesAnotherPair(t *testing.T) {
	_, err := Env{}.dense()
	require.NoError(t, err)
	_, err = Env{denseFn: anotherPair}.dense()
	require.Equal(t, CodeFreeze, Code(err))
}

func TestCheckStoredPair_RefusesAnotherPair(t *testing.T) {
	writer, err := build.ProofWriterPair()
	require.NoError(t, err)
	row := &releaserow.Row{Rel: activeRel, Index: steprecipe.Index{Dense: writer}}
	require.NoError(t, checkStoredPair(row))
	for _, other := range []retrieval.DenseRecipe{anotherPair(), readerPair(t)} {
		row.Index.Dense = other
		require.Equal(t, CodeBinding, Code(checkStoredPair(row)))
	}
}
