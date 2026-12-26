//go:build integration

package cli

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/releaserow"
	"danny.vn/trachuan/internal/frameworks/testfixture"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func bindFrameworkSnapshot(t *testing.T, conn *pgx.Conn, work, rel string) {
	t.Helper()
	hash, err := build.CheckSignableMode(filepath.Join(work, rel))
	require.NoError(t, err)
	_, err = conn.Exec(t.Context(), `UPDATE release SET parse_input_hash=$1`, hash)
	require.NoError(t, err)
}

func TestReleaseRow_MetadataAlwaysChecksBinding(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	conn, rel, builder, _ := frameworksRecipeDatabase(t)
	work := t.TempDir()
	writeFrameworkSnapshotFixture(t, work, rel, "ordinary")
	bindFrameworkSnapshot(t, conn, work, rel)
	hash, err := build.CheckSignableMode(filepath.Join(work, rel))
	require.NoError(t, err)
	_, err = readFrameworksReleaseRow(t.Context(), builder, rel, hash)
	require.NoError(t, err)
	_, err = readFrameworksReleaseRow(t.Context(), builder, rel, "different")
	require.Error(t, err)
	recipes := testfixture.RecipeFixture(t, "retrieval", 4)
	_, err = conn.Exec(t.Context(), `UPDATE release SET retrieval_recipe=$1`, recipes["retrieval"])
	require.NoError(t, err)
	_, err = readFrameworksReleaseRow(t.Context(), builder, rel, hash)
	require.Error(t, err)
}

func TestReleaseRow_ExportsOnlyTheWriterPair(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	conn, rel, builder, _ := frameworksRecipeDatabase(t)
	work := t.TempDir()
	t.Setenv("FRAMEWORKS_WORK_DIR", work)
	t.Setenv("CORPUS_BUILDER_DATABASE_URL", builder)
	writeFrameworkSnapshotFixture(t, work, rel, "ordinary")
	bindFrameworkSnapshot(t, conn, work, rel)
	hash, err := build.CheckSignableMode(filepath.Join(work, rel))
	require.NoError(t, err)
	store := func(pair embedding.Pair) {
		dense, marshalErr := json.Marshal(testfixture.DenseFor(pair.Document, pair.Query))
		require.NoError(t, marshalErr)
		embed, marshalErr := json.Marshal(testfixture.EmbedStepFor(pair.Document))
		require.NoError(t, marshalErr)
		_, execErr := conn.Exec(t.Context(), `UPDATE release SET dense_recipe=$1::jsonb,embed_recipe=$2::jsonb`, dense, embed)
		require.NoError(t, execErr)
		_, readErr := releaserow.Read(t.Context(), conn, parse.Default(), releaserow.Metadata)
		require.NoError(t, readErr)
	}
	reference, candidate := testfixture.ListedPairs(t)
	output := filepath.Join(work, rel, "release", "release.json")
	var out, stderr bytes.Buffer

	store(candidate)
	_, err = readFrameworksReleaseRow(t.Context(), builder, rel, hash)
	require.EqualError(t, err, "frameworks release snapshot binding mismatch")
	require.NotZero(t, Run(t.Context(), []string{"frameworks", "release-row", rel}, &out, &stderr))
	require.NoFileExists(t, output)

	store(reference)
	_, err = readFrameworksReleaseRow(t.Context(), builder, rel, hash)
	require.NoError(t, err)
	require.Zero(t, Run(t.Context(), []string{"frameworks", "release-row", rel}, &out, &stderr), stderr.String())
	require.FileExists(t, output)
}

func TestReleaseRow_RejectsTrialRecipeInOrdinarySnapshot(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	conn, rel, builder, _ := frameworksRecipeDatabase(t)
	work := t.TempDir()
	t.Setenv("CORPUS_BUILDER_DATABASE_URL", builder)
	writeFrameworkSnapshotFixture(t, work, rel, "ordinary")
	bindFrameworkSnapshot(t, conn, work, rel)
	recipes := testfixture.RecipeFixture(t, "retrieval", 4)
	_, err := conn.Exec(t.Context(), `UPDATE release SET retrieval_recipe=$1`, recipes["retrieval"])
	require.NoError(t, err)
	var out, stderr bytes.Buffer
	require.NotZero(t, Run(t.Context(), []string{"frameworks", "release-row", rel}, &out, &stderr))
}
