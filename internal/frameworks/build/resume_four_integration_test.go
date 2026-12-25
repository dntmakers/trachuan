//go:build integration

package build

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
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

type fourDatabase struct{ sourceTestDatabase }

func (d fourDatabase) Evaluate(ctx context.Context, req EvaluationRequest) (EvaluationResult, error) {
	if req.Calibration == nil || req.RetrievalRecipe["version"] == json.Number("4") && (req.EntitledCalibration == nil || req.Calibration.EngineRecipeSHA256 == req.EntitledCalibration.EngineRecipeSHA256) {
		return EvaluationResult{}, fmt.Errorf("missing calibration binding")
	}
	result, err := d.sourceTestDatabase.Evaluate(ctx, req)
	if err != nil {
		return result, err
	}
	result.Gaps, err = ReadEvaluationGaps(ctx, d.conn)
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
		row.Filter = map[string]string{"public": CaseFilter(row, "public"), "licensed": CaseFilter(row, "licensed")}
		result.Cases = append(result.Cases, row)
	}
	for _, set := range []string{"public", "licensed"} {
		result.CaseSets[set] = ComputeMetrics(result.Cases, set, map[string]int{"fw-alpha": 1, "fw-beta": 1})
	}
	caller := InvariantCaller{Caller: "free-only", Calibration: "pass", Pass: true, Classes: map[string]InvariantClass{}, Failures: []InvariantFailure{}}
	for _, class := range []string{"control_text", "body_index", "mapping_evidence", "text_gaps", "source_files"} {
		caller.Classes[class] = InvariantClass{Status: "evaluated", Pass: true, PositiveControl: true}
	}
	result.Invariant = InvariantResult{Pass: true, MixedCoverage: "not_applicable", Callers: []InvariantCaller{caller}}
	return result, nil
}

func TestRetrievalFour_EvaluateAndResume(t *testing.T) {
	work := fixture(t)
	_, opener := inventedCalibration(t)
	floors := "baselines:\n" + floorEntry(50, "")
	goldenInput(t, "floors.yaml", floors)
	require.NoError(t, os.WriteFile("sources/frameworks-floors.yaml", []byte(floors), 0600))
	db := sourceTestDatabase{conn: frameworkDB(t)}
	opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}
	rel := "20990101"
	run := func(d Database) error {
		return testRunWithOptions(t.Context(), rel, io.Discard, fakeEmbedder{}, d, opts, opener)
	}
	require.NoError(t, run(fourDatabase{db}))
	require.NoError(t, run(db))
	base := filepath.Join(work, rel)
	dir := filepath.Join(base, "build")
	eval := filepath.Join(base, "evaluate")
	replace := func(dir, name string, value any) []byte {
		t.Helper()
		raw, err := json.Marshal(value)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), raw, 0600))
		return raw
	}
	checkTampering := func(version int) {
		original := readRows[EvaluationReport](t, filepath.Join(eval, "report.json"))[0]
		require.NotEmpty(t, original.Gaps)
		require.False(t, original.QualityPass)
		require.True(t, original.Invariant.Pass)
		if version == 2 {
			require.True(t, original.PreviousDiff.Pass)
			require.True(t, original.Floors["public"].Pass)
			require.True(t, original.Floors["licensed"].Pass)
		}
		for _, what := range []string{"caller", "class", "positive", "calibration", "metric", "outcome", "filter", "filter-case", "baseline", "drop-gap", "gap-count", "gap-blocks", "edge-count", "evidence-count", "law-count", "edge-pass", "downstream-pass", "downstream-digest", "restored", "previous", "diff", "recipe", "recipe-hash", "record", "threshold", "report-hash", "quality", "invariant", "raw-proof"} {
			t.Run(fmt.Sprintf("%d-%s", version, what), func(t *testing.T) {
				r := readRows[EvaluationReport](t, filepath.Join(eval, "report.json"))[0]
				switch what {
				case "raw-proof":
					r.Noise = "altered"
				case "drop-gap":
					r.Gaps = []GapTotal{}
					r.QualityPass = qualityPass(r)
				case "gap-count":
					r.Gaps[0].Count++
				case "gap-blocks":
					r.Gaps[0].Blocks = !r.Gaps[0].Blocks
					r.QualityPass = qualityPass(r)
				case "edge-count":
					r.RestoredEdges.EdgeCount++
				case "evidence-count":
					r.RestoredEdges.EvidenceCount++
				case "law-count":
					r.RestoredEdges.LawBasisCount++
				case "edge-pass":
					r.RestoredEdges.Pass = false
				case "downstream-pass":
					r.Downstream.Pass = false
				case "downstream-digest":
					r.Downstream.IdentitySHA256 = digest(nil)
				case "restored":
					r.Restored = false
				case "previous":
					r.Previous = &previousReference{Rel: "20990102", ReportSHA256: digest(nil)}
				case "diff":
					r.PreviousDiff.Pass = !r.PreviousDiff.Pass
				case "recipe":
					r.RetrievalRecipeStatus = "placeholder"
				case "recipe-hash":
					r.RecipeHashes["relate"] = digest(nil)
				case "record":
					r.CalibrationSHA256 = digest(nil)
				case "threshold":
					*r.Threshold += .1
				case "report-hash":
					r.BuildManifestSHA256 = digest(nil)
				case "quality":
					r.QualityPass = !r.QualityPass
				case "invariant":
					r.Invariant.Pass = false
				case "caller":
					r.Invariant.Callers = nil
				case "class":
					delete(r.Invariant.Callers[0].Classes, "text_gaps")
				case "positive":
					r.Invariant.Callers[0].Classes["text_gaps"] = InvariantClass{Pass: true, Status: "evaluated"}
				case "calibration":
					r.Invariant.Callers[0].Calibration = "unavailable"
				case "metric":
					delete(r.CaseSets["licensed"].Modes, "open")
				case "outcome":
					for _, c := range r.Cases {
						if !c.Negative {
							delete(c.Results["full"], "filtered")
							delete(c.CaseSets["licensed"], "filtered")
						}
					}
				case "filter-case":
					r.Cases[0].Filter["public"] = "changed"
				case "filter":
					v := r.CaseSets["public"]
					v.Filter.Gains++
					r.CaseSets["public"] = v
				case "baseline":
					r.Floors["public"].Checks[0].Percent++
				}
				replace(eval, "report.json", r)
				if what != "raw-proof" {
					resealStepManifest(t, eval)
				}
				err := run(db)
				replace(eval, "report.json", original)
				resealStepManifest(t, eval)
				require.Error(t, err)
			})
		}
	}
	checkTampering(2)
	require.NoError(t, os.Rename(eval, filepath.Join(base, "original-evaluate")))
	built := readRows[buildManifest](t, filepath.Join(dir, "build.json"))[0]
	require.Equal(t, 2, built.Recipe.Version)
	prior := readRows[CalibrationRecord](t, filepath.Join(dir, "calibration.json"))[0]
	prior.Scores[0].CaseID = "changed"
	changed := built
	changed.CalibrationSHA256 = digest(replace(dir, "calibration.json", prior))
	changed.RetrievalRecipe = measuredRetrievalRecipe(prior.Threshold, changed.CalibrationSHA256)
	replace(dir, "build.json", changed)
	resealStepManifest(t, dir)
	require.ErrorContains(t, run(db), "calibration case mapping mismatch")
	rel = "20990102"
	base = filepath.Join(work, rel)
	dir, eval = filepath.Join(base, "build"), filepath.Join(base, "evaluate")
	opts.TrialRetrieval4 = true
	db = sourceTestDatabase{conn: frameworkDB(t)}
	families := [][2]string{{"fw-alpha", "fw-alpha"}, {"fw-beta", "fw-beta"}}
	raw, err := json.Marshal(expectedFourBuild(families).Parameters["retrieval_recipe"])
	require.NoError(t, err)
	r, err := steprecipe.DecodeRetrieval(raw)
	require.NoError(t, err)
	opener = func(context.Context, *pgx.Conn) (CalibrationEngine, func(), error) {
		return trialEngine{fourEngine: fourEngine{steprecipe.CalibrationHash(r, denseRecipe(), lexical.Recipe1()), .2}, entitled: fourEngine{steprecipe.EntitledCalibrationHash(r, denseRecipe(), lexical.Recipe1()), .4}}, nil, nil
	}
	require.NoError(t, run(fourDatabase{db}))
	require.NoError(t, run(db))
	manifestPath := filepath.Join(dir, "manifest.json")
	manifestBytes, err := os.ReadFile(manifestPath)
	require.NoError(t, err)
	for _, tc := range []struct{ old, replacement string }{
		{`"dimensions":1024`, `"dimensions":1024.0`},
		{`"schema_version":2`, `"schema_version":2.0`},
		{`"loader_version":2`, `"loader_version":2e0`},
	} {
		altered := strings.Replace(string(manifestBytes), tc.old, tc.replacement, 1)
		require.NotEqual(t, string(manifestBytes), altered)
		require.NoError(t, os.WriteFile(manifestPath, []byte(altered), 0600))
		frozen, readErr := readSnapshotParseInputs(base, parse.Default())
		require.NoError(t, readErr)
		_, resumeErr := storedBuildRecipe(base, frozen)
		require.NoError(t, os.WriteFile(manifestPath, manifestBytes, 0600))
		require.ErrorContains(t, resumeErr, "build manifest mismatch", tc.old)
	}
	built = readRows[buildManifest](t, filepath.Join(dir, "build.json"))[0]
	pair := readRows[calibrationPair](t, filepath.Join(dir, "calibration.json"))[0]
	measured := built.RetrievalRecipe
	step := readRows[manifest](t, filepath.Join(dir, "manifest.json"))[0]
	checkTampering(4)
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
	pair.Entitled.Scores[0].CaseID = "other-id"
	built.CalibrationSHA256 = digest(replace(dir, "calibration.json", pair))
	measured["abstention"].(map[string]any)["calibration_sha256"] = built.CalibrationSHA256
	replace(dir, "build.json", built)
	resealStepManifest(t, dir)
	require.ErrorContains(t, run(db), "calibration case mapping mismatch")
	step.Recipe = expectedFourBuild([][2]string{{"fw-alpha", "fw-alpha"}})
	replace(dir, "manifest.json", step)
	require.ErrorContains(t, run(db), "build manifest mismatch")
}

func TestRetrievalTwo_ResumePassingReport(t *testing.T) {
	work := fixture(t)
	_, opener := inventedCalibration(t)
	goldenInput(t, "titles.csv", "code,version,citation,title\nfw-alpha,v1,A,Family\nfw-alpha,v1,A-2,Control\nfw-alpha,v1,A-2(1),Child\n")
	floors := "baselines:\n" + floorEntry(50, "")
	goldenInput(t, "floors.yaml", floors)
	require.NoError(t, os.WriteFile("sources/frameworks-floors.yaml", []byte(floors), 0600))
	db := sourceTestDatabase{conn: frameworkDB(t)}
	opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}
	const rel = "20990101"
	run := func(d Database) error {
		return testRunWithOptions(t.Context(), rel, io.Discard, fakeEmbedder{}, d, opts, opener)
	}
	require.NoError(t, run(fourDatabase{db}))
	file := filepath.Join(work, rel, "evaluate", "report.json")
	require.True(t, readRows[EvaluationReport](t, file)[0].QualityPass)
	raw, err := os.ReadFile(file)
	require.NoError(t, err)
	require.NoError(t, run(db))
	after, err := os.ReadFile(file)
	require.NoError(t, err)
	require.Equal(t, digest(raw), digest(after))
}

func TestPlaceholder_ResumeBindings(t *testing.T) {
	work := fixture(t)
	const rel = "20990101"
	run := func() error { return testRun(t.Context(), rel, io.Discard) }
	require.NoError(t, run())
	require.NoError(t, run())
	dir := filepath.Join(work, rel, "evaluate")
	file := filepath.Join(dir, "report.json")
	raw, err := os.ReadFile(file)
	require.NoError(t, err)
	for name, change := range map[string]func(*EvaluationReport){"release": func(r *EvaluationReport) { r.Release = "20990102" }, "build": func(r *EvaluationReport) { r.BuildManifestSHA256 = digest(nil) }, "dump": func(r *EvaluationReport) { r.DumpSHA256 = digest(nil) }, "edge": func(r *EvaluationReport) { r.RestoredEdges.EdgeCount++ }, "gap": func(r *EvaluationReport) { r.Gaps = []GapTotal{{Kind: "unknown", Count: 1}} }, "floor": func(r *EvaluationReport) { delete(r.Floors, "licensed") }, "recipe": func(r *EvaluationReport) { delete(r.RecipeHashes, "parse") }, "hash": func(r *EvaluationReport) { r.Noise = "altered" }} {
		t.Run(name, func(t *testing.T) {
			var report EvaluationReport
			require.NoError(t, json.Unmarshal(raw, &report))
			change(&report)
			altered, encodeErr := json.Marshal(report)
			require.NoError(t, encodeErr)
			require.NoError(t, os.WriteFile(file, altered, 0600))
			if name != "hash" {
				resealStepManifest(t, dir)
			}
			resumeErr := run()
			require.NoError(t, os.WriteFile(file, raw, 0600))
			resealStepManifest(t, dir)
			require.Error(t, resumeErr)
		})
	}
}
