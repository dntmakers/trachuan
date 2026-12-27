//go:build frameworksproof

package proof

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/embedding"
	"github.com/stretchr/testify/require"
)

func TestProofFreeze_BindsTheActiveBuildToThisSchema(t *testing.T) {
	current, err := schema.SchemaSHA256(2, embedding.DocumentRecipe1().Dimensions)
	require.NoError(t, err)
	t.Run("same digest", func(t *testing.T) {
		f := newFreezeFixtureOf(t, current, []string{activeRel})
		_, err := Freeze(t.Context(), f.env, f.pools)
		require.NoError(t, err, "%v", errors.Unwrap(err))
	})
	t.Run("another digest", func(t *testing.T) {
		f := newFreezeFixtureOf(t, strings.Repeat("a", 64), []string{activeRel})
		_, err := Freeze(t.Context(), f.env, f.pools)
		require.Equal(t, CodeBinding, Code(err))
	})
}

func TestProofFreeze_RefusesARecordedRunWithoutItsCaseFile(t *testing.T) {
	f := newFreezeFixture(t)
	for _, path := range []string{
		filepath.Join(f.source, "trachuan", "golden.csv"),
		filepath.Join(f.source, "trachuan", "golden-review.yaml"),
		filepath.Join(f.source, "trachuan", "floors.yaml"),
		filepath.Join(f.source, "trachuan", "previous-report.json"),
		filepath.Join(f.source, "trachuan", "previous-identity.jsonl"),
		filepath.Join(f.root, "sources", "frameworks-floors.yaml"),
	} {
		require.NoError(t, os.Remove(path))
	}
	f.caseless = true
	f.buildOriginal(t, twoRel, poolCodes("two"), true)
	require.NoFileExists(t, filepath.Join(f.work, twoRel, "snapshot", "trachuan", "golden.csv"))
	_, err := Freeze(t.Context(), f.env, f.pools)
	require.Equal(t, CodeFreeze, Code(err), "%v", errors.Unwrap(err))
}
