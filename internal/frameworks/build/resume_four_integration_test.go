//go:build integration

package build

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/retrieval/lexical"
	"github.com/stretchr/testify/require"
)

type fourDatabase struct{ sourceTestDatabase }

func (d fourDatabase) Evaluate(ctx context.Context, req EvaluationRequest) (EvaluationResult, error) {
	if req.Calibration == nil || req.EntitledCalibration == nil || req.Calibration.EngineRecipeSHA256 == req.EntitledCalibration.EngineRecipeSHA256 {
		return EvaluationResult{}, fmt.Errorf("missing calibration binding")
	}
	result, err := d.sourceTestDatabase.Evaluate(ctx, req)
	if err != nil {
		return result, err
	}
	result.RetrievalRecipeStatus = "measured"
	for _, c := range req.Cases {
		row := CaseResult{ID: c.ID, Target: c.Target, Negative: c.Negative, Adjudication: c.Adjudication, Code: c.Code, Version: c.Version, Access: c.Access, CaseSets: map[string]map[string]CaseOutcome{}, Results: map[string]map[string]CaseOutcome{}}
		for _, set := range []string{"public", "licensed"} {
			if !caseSetMember(row, set) {
				continue
			}
			modes := map[string]CaseOutcome{"open": {Rank: 1, Abstention: "answered"}, "filtered": {Rank: 1, Abstention: "answered"}}
			if c.Negative {
				modes = map[string]CaseOutcome{"open": {Abstention: "abstained"}}
			}
			row.CaseSets[set] = modes
			row.Results[callerFor(set)] = modes
		}
		result.Cases = append(result.Cases, row)
	}
	return result, nil
}

func TestRetrievalFour_EvaluateAndResume(t *testing.T) {
	work := fixture(t)
	_, opener := inventedCalibration(t)
	db := sourceTestDatabase{conn: frameworkDB(t)}
	opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}
	const rel = "20990101"
	run := func(d Database) error {
		return RunWithOptions(t.Context(), rel, io.Discard, fakeEmbedder{}, d, opts, opener)
	}
	require.NoError(t, run(db))
	base := filepath.Join(work, rel)
	dir := filepath.Join(base, "build")
	eval := filepath.Join(base, "evaluate")
	require.NoError(t, os.Rename(eval, filepath.Join(base, "original-evaluate")))
	replace := func(dir, name string, value any) []byte {
		t.Helper()
		raw, err := json.Marshal(value)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), raw, 0600))
		return raw
	}
	built := readRows[buildManifest](t, filepath.Join(dir, "build.json"))[0]
	require.Equal(t, 2, built.Recipe.Version)
	families := [][2]string{{"fw-alpha", "fw-alpha"}, {"fw-beta", "fw-beta"}}
	built.Recipe = expectedFourBuild(families)
	raw, err := json.Marshal(built.Recipe.Parameters["retrieval_recipe"])
	require.NoError(t, err)
	r, err := steprecipe.DecodeRetrieval(raw)
	require.NoError(t, err)
	record := readRows[CalibrationRecord](t, filepath.Join(dir, "calibration.json"))[0]
	pair := calibrationPair{Version: 2, Public: record, Entitled: record}
	pair.Public.EngineRecipeSHA256 = steprecipe.CalibrationHash(r, denseRecipe(), lexical.Recipe1())
	pair.Entitled.EngineRecipeSHA256 = steprecipe.EntitledCalibrationHash(r, denseRecipe(), lexical.Recipe1())
	built.CalibrationSHA256 = digest(replace(dir, "calibration.json", pair))
	measured := measuredRetrievalRecipe(record.Threshold, built.CalibrationSHA256)
	measured["version"] = 4
	measured["families"] = families
	measured["abstention"].(map[string]any)["entitled_threshold"] = record.Threshold
	built.RetrievalRecipe = measured
	replace(dir, "build.json", built)
	_, err = db.conn.Exec(t.Context(), `UPDATE release SET retrieval_recipe=$1`, measured)
	require.NoError(t, err)
	step := readRows[manifest](t, filepath.Join(dir, "manifest.json"))[0]
	step.Recipe = built.Recipe
	replace(dir, "manifest.json", step)
	resealStepManifest(t, dir)
	require.NoError(t, run(fourDatabase{db}))
	require.NoError(t, run(db))
	report := readRows[EvaluationReport](t, filepath.Join(eval, "report.json"))[0]
	require.False(t, report.QualityPass)
	require.False(t, report.PreviousDiff.Pass)
	require.NotEmpty(t, report.PreviousDiff.Reason)
	info, err := os.Stat(filepath.Join(eval, pairedAbstentionOutput))
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), info.Mode().Perm())
	*report.Threshold += .01
	replace(eval, "report.json", report)
	resealStepManifest(t, eval)
	require.ErrorContains(t, run(db), "evaluation report mismatch")
	pair.Public.Scores[0].CaseID = "other-id"
	built.CalibrationSHA256 = digest(replace(dir, "calibration.json", pair))
	measured["abstention"].(map[string]any)["calibration_sha256"] = built.CalibrationSHA256
	replace(dir, "build.json", built)
	resealStepManifest(t, dir)
	require.ErrorContains(t, run(db), "calibration case mapping mismatch")
	step.Recipe = expectedFourBuild([][2]string{{"fw-alpha", "fw-alpha"}})
	replace(dir, "manifest.json", step)
	require.ErrorContains(t, run(db), "build step recipe mismatch")
}
