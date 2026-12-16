package build

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/retrieval/lexical"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func TestCalibration_PublishesMeasuredRecipeAndHashedRecord(t *testing.T) {
	dir := t.TempDir()
	db := &releaseRecorder{}
	e := calibrationEngine{map[string]calibrationAnswer{
		"private invented positive": {cosine: cosine(.8)}, "private invented negative": {cosine: cosine(.2)},
	}}
	r, err := CalibrateCases(context.Background(), e, calibrationCases(), strings.Repeat("b", 64))
	require.NoError(t, err)
	rawDraft, err := json.Marshal(bootstrapRetrievalRecipe())
	require.NoError(t, err)
	draft, err := steprecipe.DecodeRetrieval(rawDraft)
	require.NoError(t, err)
	r.EngineRecipeSHA256 = steprecipe.CalibrationHash(draft, denseRecipe(), lexical.Recipe1())
	hash, recipe, err := persistCalibration(context.Background(), db, dir, databaseInputs{build: buildRecipe(), caseHash: r.CaseFileSHA256}, calibrationPair{Public: r})
	require.NoError(t, err)
	raw, err := os.ReadFile(filepath.Join(dir, "calibration.json"))
	require.NoError(t, err)
	require.Equal(t, digest(raw), hash)
	require.Equal(t, "measured", recipe["status"])
	require.Equal(t, hash, recipe["abstention"].(map[string]any)["calibration_sha256"])
	require.Equal(t, recipe, db.args[0])
	require.NotContains(t, string(raw), "private invented")
	info, err := os.Stat(filepath.Join(dir, "calibration.json"))
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), info.Mode().Perm())
}

func TestCalibration_RejectsDifferentEngineHash(t *testing.T) {
	e := calibrationEngine{map[string]calibrationAnswer{
		"private invented positive": {cosine: cosine(.8)}, "private invented negative": {cosine: cosine(.2)},
	}}
	caseHash := strings.Repeat("b", 64)
	record, err := CalibrateCases(context.Background(), e, calibrationCases(), caseHash)
	require.NoError(t, err)
	draftJSON, err := json.Marshal(bootstrapRetrievalRecipe())
	require.NoError(t, err)
	var draft steprecipe.Retrieval
	require.NoError(t, json.Unmarshal(draftJSON, &draft))
	validEngine := steprecipe.CalibrationHash(draft, denseRecipe(), lexical.Recipe1())
	check := func(record CalibrationRecord, valid bool) {
		t.Helper()
		raw, marshalErr := json.Marshal(record)
		require.NoError(t, marshalErr)
		hash := digest(raw)
		m := buildManifest{Recipe: buildRecipe(), CalibrationSHA256: hash, RetrievalRecipe: measuredRetrievalRecipe(record.Threshold, hash)}
		validateErr := validateCalibration(raw, m, caseHash)
		if valid {
			require.NoError(t, validateErr)
		} else {
			require.ErrorContains(t, validateErr, "calibration record mismatch")
		}
	}
	check(record, false)
	opener := func(context.Context, *pgx.Conn) (CalibrationEngine, func(), error) { return e, nil, nil }
	_, _, err = calibrateBuild(context.Background(), nil, t.TempDir(), databaseInputs{build: buildRecipe(), caseHash: caseHash, cases: calibrationCases()}, opener, nil)
	require.ErrorContains(t, err, "calibration engine recipe mismatch")
	record.EngineRecipeSHA256 = validEngine
	check(record, true)
	for _, change := range []func(*CalibrationRecord){func(r *CalibrationRecord) { r.Threshold += 0.01 }, func(r *CalibrationRecord) { r.BalancedAccuracy += 0.01 }, func(r *CalibrationRecord) { r.LookupCount++ }, func(r *CalibrationRecord) { r.Candidates = nil }} {
		altered := record
		change(&altered)
		check(altered, false)
	}
	record.QueryEmbedderRecipeSHA256 = strings.Repeat("c", 64)
	check(record, false)
}

func TestBuild_PlaceholderHasNoCalibration(t *testing.T) {
	work := fixture(t)
	goldenInput(t, "floors.yaml", "baselines: []\n")
	require.NoError(t, testRun(context.Background(), "20990101", os.Stderr))
	dir := filepath.Join(work, "20990101/build")
	raw, err := os.ReadFile(filepath.Join(dir, "build.json"))
	require.NoError(t, err)
	var m buildManifest
	require.NoError(t, json.Unmarshal(raw, &m))
	require.Empty(t, m.CalibrationSHA256)
	require.Equal(t, "placeholder", m.RetrievalRecipe["status"])
	require.NoFileExists(t, filepath.Join(dir, "calibration.json"))
	require.NoError(t, validateBuild(filepath.Dir(dir), testStepSnapshot(t, filepath.Dir(dir), parse.Default()), buildRecipe()))
}
