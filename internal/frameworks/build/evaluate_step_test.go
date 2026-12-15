package build

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"github.com/stretchr/testify/require"
)

func TestRun_EvaluatesAndSnapshotsPublicFloors(t *testing.T) {
	work := fixture(t)
	require.NoError(t, os.WriteFile("sources/frameworks-floors.yaml", []byte("baselines: []\n"), 0600))
	var out bytes.Buffer
	require.NoError(t, testRun(context.Background(), "20990101", &out))
	require.FileExists(t, filepath.Join(work, "20990101/evaluate/report.json"))
	require.FileExists(t, filepath.Join(work, "20990101/evaluate/identity.jsonl"))
	require.FileExists(t, filepath.Join(work, "20990101/evaluate/changes.jsonl"))
	require.FileExists(t, filepath.Join(work, "20990101/snapshot/sources/frameworks-floors.yaml"))
	require.Contains(t, out.String(), "evaluate complete")
	buildID, err := os.ReadFile(filepath.Join(work, "20990101/build/identity.jsonl"))
	require.NoError(t, err)
	evalID, err := os.ReadFile(filepath.Join(work, "20990101/evaluate/identity.jsonl"))
	require.NoError(t, err)
	require.Equal(t, buildID, evalID)
	buildCh, err := os.ReadFile(filepath.Join(work, "20990101/build/changes.jsonl"))
	require.NoError(t, err)
	evalCh, err := os.ReadFile(filepath.Join(work, "20990101/evaluate/changes.jsonl"))
	require.NoError(t, err)
	require.Equal(t, buildCh, evalCh)
	evalManifest := readRows[manifest](t, filepath.Join(work, "20990101/evaluate/manifest.json"))[0]
	require.Equal(t, digest(evalID), evalManifest.Outputs["identity.jsonl"])
	require.Equal(t, digest(evalCh), evalManifest.Outputs["changes.jsonl"])
}

func TestEvaluationReport_QualityConditions(t *testing.T) {
	threshold := .5
	good := EvaluationReport{PreviousDiff: previousComparison{Status: "not_applicable", Pass: true}, CalibrationSHA256: "hash", Threshold: &threshold, EvaluationResult: EvaluationResult{Restored: true, RetrievalRecipeStatus: "measured", Invariant: InvariantResult{Pass: true}, CaseSets: map[string]CaseSetMetrics{"public": {Filter: FilterGate{Pass: true}}, "licensed": {Filter: FilterGate{Pass: true}}}}, RestoredEdges: RestoredEdgesResult{Pass: true}, Downstream: DownstreamCheckResult{Pass: true}, Floors: map[string]FloorResult{"public": {Pass: true}, "licensed": {Pass: true}}}
	require.True(t, qualityPass(good))
	for _, change := range []func(*EvaluationReport){
		func(r *EvaluationReport) { r.Restored = false }, func(r *EvaluationReport) { r.RetrievalRecipeStatus = "placeholder" }, func(r *EvaluationReport) { r.Invariant.Pass = false }, func(r *EvaluationReport) { r.RestoredEdges.Pass = false }, func(r *EvaluationReport) { r.Downstream.Pass = false }, func(r *EvaluationReport) { r.CalibrationSHA256 = "" }, func(r *EvaluationReport) { r.Threshold = nil }, func(r *EvaluationReport) { r.Gaps = []GapTotal{{Blocks: true, Count: 1}} }, func(r *EvaluationReport) { r.Floors = map[string]FloorResult{} }, func(r *EvaluationReport) { r.CaseSets = map[string]CaseSetMetrics{} },
	} {
		r := good
		change(&r)
		require.False(t, qualityPass(r))
	}
}

func TestEvaluationReport_ProvenanceAndMissingBaselines(t *testing.T) {
	work := fixture(t)
	require.NoError(t, testRun(context.Background(), "20990101", &bytes.Buffer{}))
	base := filepath.Join(work, "20990101")
	reports := readRows[EvaluationReport](t, filepath.Join(base, "evaluate/report.json"))
	require.Len(t, reports, 1)
	r := reports[0]
	require.False(t, r.QualityPass)
	require.Equal(t, "no_baseline", r.Floors["public"].Status)
	require.Equal(t, "no_baseline", r.Floors["licensed"].Status)
	require.Equal(t, "not_applicable", r.PreviousDiff.Status)
	require.Nil(t, r.Previous)
	require.Contains(t, r.PreviousDiff.Reason, "input")
	raw, err := os.ReadFile(filepath.Join(base, "build/build.json"))
	require.NoError(t, err)
	require.Equal(t, digest(raw), r.BuildManifestSHA256)
	require.Len(t, r.RecipeHashes, 7)
}

func TestRecipeSHA256_JSONBRoundTrip(t *testing.T) {
	r := stepRecipe("snapshot")
	raw, err := json.Marshal(r)
	require.NoError(t, err)
	var decoded any
	require.NoError(t, json.Unmarshal(raw, &decoded))
	require.Equal(t, RecipeSHA256(r), RecipeSHA256(decoded))
}

type failingEvaluator struct{ fakeDatabase }

func (failingEvaluator) Evaluate(context.Context, EvaluationRequest) (EvaluationResult, error) {
	return EvaluationResult{}, errors.New("invented question text in engine failure")
}
func TestRun_EvaluationFailureIsPrivateAndRetryable(t *testing.T) {
	work := fixture(t)
	var out bytes.Buffer
	err := testDefaultRun(context.Background(), "20990101", &out, fakeEmbedder{}, failingEvaluator{})
	require.Error(t, err)
	require.NotContains(t, err.Error(), "invented question text")
	require.NoDirExists(t, filepath.Join(work, "20990101/evaluate"))
	out.Reset()
	require.NoError(t, testRun(context.Background(), "20990101", &out))
	require.Equal(t, 6, strings.Count(out.String(), "skipped"))
	require.Contains(t, out.String(), "evaluate complete")
}

func TestEvaluationStep_RejectsChangedBuiltCases(t *testing.T) {
	work := fixture(t)
	require.NoError(t, testRun(context.Background(), "20990101", &bytes.Buffer{}))
	base := filepath.Join(work, "20990101")
	cases := []byte("{\"id\":\"invented\"}\n")
	require.NoError(t, os.WriteFile(filepath.Join(base, "build/cases.jsonl"), cases, 0600))
	manifestPath := filepath.Join(base, "build/manifest.json")
	raw, err := os.ReadFile(manifestPath)
	require.NoError(t, err)
	var m manifest
	require.NoError(t, json.Unmarshal(raw, &m))
	m.Outputs["cases.jsonl"] = digest(cases)
	raw, err = json.Marshal(m)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(manifestPath, raw, 0600))
	err = evaluateStep(context.Background(), base, t.TempDir(), DatabaseRequest{Rel: "20990101"}, fakeDatabase{}, testStepSnapshot(t, base, parse.Default()))
	require.ErrorContains(t, err, "built case mapping mismatch")
}

type changedDumpEvaluator struct{ fakeDatabase }

func (d changedDumpEvaluator) Evaluate(ctx context.Context, req EvaluationRequest) (EvaluationResult, error) {
	result, err := d.fakeDatabase.Evaluate(ctx, req)
	if err != nil {
		return EvaluationResult{}, err
	}
	if err := os.WriteFile(req.DumpPath, []byte("changed before return"), 0600); err != nil {
		return EvaluationResult{}, err
	}
	return result, nil
}

func TestRun_EvaluationFinalDumpFailureDoesNotPublish(t *testing.T) {
	work := fixture(t)
	err := testDefaultRun(context.Background(), "20990101", &bytes.Buffer{}, fakeEmbedder{}, changedDumpEvaluator{})
	require.Error(t, err)
	require.NoDirExists(t, filepath.Join(work, "20990101/evaluate"))
}

type resultThenFailureEvaluator struct{ fakeDatabase }

func (d resultThenFailureEvaluator) Evaluate(ctx context.Context, req EvaluationRequest) (EvaluationResult, error) {
	result, err := d.fakeDatabase.Evaluate(ctx, req)
	if err != nil {
		return EvaluationResult{}, err
	}
	return result, errors.New("invented failure after result")
}

func TestRun_EvaluationFailureAfterResultDoesNotPublish(t *testing.T) {
	work := fixture(t)
	err := testDefaultRun(context.Background(), "20990101", &bytes.Buffer{}, fakeEmbedder{}, resultThenFailureEvaluator{})
	require.Error(t, err)
	require.NoDirExists(t, filepath.Join(work, "20990101/evaluate"))
}

type returnedResultEvaluator struct {
	fakeDatabase
	invalid bool
}

func (d returnedResultEvaluator) Evaluate(ctx context.Context, req EvaluationRequest) (EvaluationResult, error) {
	if req.InspectRestored != nil {
		if err := req.InspectRestored(ctx, nil); err != nil {
			return EvaluationResult{}, err
		}
	}
	result, err := syntheticEvaluation(req)
	if err != nil {
		return result, err
	}
	if d.invalid {
		result.Cases = []CaseResult{{ID: "unexpected"}}
	} else {
		result.Invariant.Callers[0].Failures = []InvariantFailure{{Operation: "original", Class: "all"}}
	}
	return result, nil
}

func TestRun_EvaluationStoresReturnedResult(t *testing.T) {
	work := fixture(t)
	require.NoError(t, testDefaultRun(context.Background(), "20990101", &bytes.Buffer{}, fakeEmbedder{}, returnedResultEvaluator{}))
	rows := readRows[EvaluationReport](t, filepath.Join(work, "20990101/evaluate/report.json"))
	require.Len(t, rows, 1)
	require.Len(t, rows[0].Invariant.Callers[0].Failures, 1)
	require.Equal(t, "original", rows[0].Invariant.Callers[0].Failures[0].Operation)
}

func TestRun_RefusesUnboundPlaceholder(t *testing.T) {
	work := fixture(t)
	err := testDefaultRun(t.Context(), "20990101", &bytes.Buffer{}, fakeEmbedder{}, returnedResultEvaluator{invalid: true})
	require.ErrorContains(t, err, "evaluation report mismatch")
	require.NoDirExists(t, filepath.Join(work, "20990101", "evaluate"))
}
