package build

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/retrieval"
	"danny.vn/trachuan/internal/retrieval/lexical"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"
)

type releaseRecorder struct {
	sql  string
	args []any
}

func (r *releaseRecorder) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	r.sql, r.args = sql, args
	return pgconn.CommandTag{}, nil
}

func TestBuildRecipe_RejectsPreviousCalibrationPolicy(t *testing.T) {
	base := t.TempDir()
	tmp, target := filepath.Join(base, "tmp"), filepath.Join(base, "build")
	require.NoError(t, os.Mkdir(tmp, 0700))
	stage := newStagedOutputs(tmp)
	require.NoError(t, writeFile(tmp, "artifact", []byte("invented artifact"), stage))
	previous := buildRecipe()
	previous.Parameters["calibration"] = "public-free-only-open/1"
	require.NoError(t, seal(tmp, target, previous, nil, stage))
	require.ErrorContains(t, validate(target, buildRecipe(), nil), "inputs or recipe changed")
}

func TestRelease_BootstrapRecipe(t *testing.T) {
	r := &releaseRecorder{}
	steps := map[string]stepProvenance{"snapshot": {Recipe: stepRecipe("snapshot")}, "parse": {Recipe: stepRecipe("parse")}}
	require.NoError(t, initializeRelease(context.Background(), r, "20990101", steps, 2))
	encoded, err := json.Marshal(r.args)
	require.NoError(t, err)
	var args []json.RawMessage
	require.NoError(t, json.Unmarshal(encoded, &args))
	var recipe map[string]any
	for _, raw := range args {
		var candidate map[string]any
		if json.Unmarshal(raw, &candidate) == nil && candidate["dense_depth"] != nil {
			recipe = candidate
		}
	}
	require.NotNil(t, recipe, "release must store a retrieval recipe")
	require.Equal(t, float64(2), recipe["version"])
	require.Equal(t, "placeholder", recipe["status"])
	law := retrieval.Recipe3()
	require.Equal(t, float64(law.DenseDepth), recipe["dense_depth"])
	require.Equal(t, float64(law.LexicalDepth), recipe["lexical_depth"])
	require.Equal(t, map[string]any{"k": float64(60), "dense_weight": float64(1), "lexical_weight": 0.5, "routed_lexical_weight": float64(1)}, recipe["rrf"])
	require.Equal(t, map[string]any{"statistic": "first-hit-best-permitted-cosine", "threshold": 0.5297041131124263, "status": "bootstrap-from-law"}, recipe["abstention"])
	require.Equal(t, map[string]any{"release": "vn/20261115_3", "recipe_version": float64(3), "calibration_sha256": "9264612fa2d933e3f0b1ee451e7707598192f9c66ed52224d48a9a327ca65113"}, recipe["source"])
	params, err := json.Marshal(databaseRecipe(2))
	require.NoError(t, err)
	require.Contains(t, string(params), `"retrieval_recipe":`)
}

func TestReleaseRejectsMixedVersionsBeforeInsert(t *testing.T) {
	r := &releaseRecorder{}
	steps := map[string]stepProvenance{"snapshot": {Recipe: recipe{Version: 3}}, "parse": {Recipe: recipe{Version: 5}}}
	require.Error(t, initializeRelease(context.Background(), r, "20990101", steps, 2))
	require.Nil(t, r.args)
}

func TestBuildRecipe_RejectsMixedRetrievalAndDraft(t *testing.T) {
	for _, pair := range [][3]int{{2, 2, 2}, {3, 3, 3}, {3, 2, 2}, {3, 3, 2}, {2, 2, 3}, {2, 3, 2}, {4, 4, 4}, {0, 0, 0}} {
		m := buildManifest{Recipe: buildRecipe(), RetrievalRecipe: bootstrapRetrievalRecipe(2)}
		m.Recipe.Version = pair[0]
		m.Recipe.Parameters["retrieval_recipe"].(map[string]any)["version"] = pair[1]
		m.RetrievalRecipe["version"] = pair[2]
		err := validateCalibration(nil, m, "")
		if pair == [3]int{2, 2, 2} || pair == [3]int{3, 3, 3} {
			require.NoError(t, err, "pair %v", pair)
		} else {
			require.Error(t, err, "pair %v", pair)
		}
	}
}

func TestBuildRecipe_CalibrationBindsEngineAndMeasuredVersion(t *testing.T) {
	for _, version := range []int{2, 3} {
		draft, err := json.Marshal(bootstrapRetrievalRecipe(version))
		require.NoError(t, err)
		var r steprecipe.Retrieval
		require.NoError(t, json.Unmarshal(draft, &r))
		record := CalibrationRecord{Version: 1, Threshold: .5, CaseFileSHA256: digest([]byte("invented cases")), EngineRecipeSHA256: steprecipe.CalibrationHash(r, denseRecipe(), lexical.Recipe1()), QueryEmbedderRecipeSHA256: embedding.QueryRecipe1().Hash()}
		raw, err := json.Marshal(record)
		require.NoError(t, err)
		hash := digest(raw)
		m := buildManifest{Recipe: buildRecipeFor(version), RetrievalRecipe: measuredRetrievalRecipe(version, .5, hash), CalibrationSHA256: hash}
		require.NoError(t, validateCalibration(raw, m, record.CaseFileSHA256))
		for _, other := range []string{"", digest([]byte("other invented cases"))} {
			changed := record
			changed.CaseFileSHA256 = other
			unbound, err := json.Marshal(changed)
			require.NoError(t, err)
			unboundHash := digest(unbound)
			unboundBuild := buildManifest{Recipe: m.Recipe, RetrievalRecipe: measuredRetrievalRecipe(version, .5, unboundHash), CalibrationSHA256: unboundHash}
			require.ErrorContains(t, validateCalibration(unbound, unboundBuild, record.CaseFileSHA256), "calibration case file mismatch")
		}
		m.RetrievalRecipe = measuredRetrievalRecipe(5-version, .5, hash)
		require.Error(t, validateCalibration(raw, m, record.CaseFileSHA256))
		m.Recipe = buildRecipeFor(5 - version)
		require.ErrorContains(t, validateCalibration(raw, m, record.CaseFileSHA256), "calibration record mismatch")
	}
}
