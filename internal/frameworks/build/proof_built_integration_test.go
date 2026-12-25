//go:build integration && frameworksproof

package build

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/retrieval/lexical"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func proofBuiltFixture(t *testing.T, trial bool) (string, RunOptions, ProofRelease) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	work := fixture(t)
	_, opener := inventedCalibration(t)
	floors := "baselines:\n" + floorEntry(50, "")
	goldenInput(t, "floors.yaml", floors)
	require.NoError(t, os.WriteFile("sources/frameworks-floors.yaml", []byte(floors), 0600))
	options := withTestConfig(RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}, TrialRetrieval4: trial})
	require.NoError(t, ProofSnapshot(t.Context(), proofRunRel, options))
	base, err := filepath.EvalSymlinks(filepath.Join(work, proofRunRel))
	require.NoError(t, err)
	marker, err := os.ReadFile(filepath.Join(base, runModeFile))
	require.NoError(t, err)
	snapshot, err := os.ReadFile(filepath.Join(base, "snapshot", "manifest.json"))
	require.NoError(t, err)
	frozen, err := ReadProofRelease(t.Context(), base, options, marker, snapshot, true)
	require.NoError(t, err)
	if trial {
		draft, decodeErr := steprecipe.DecodeRetrieval(frozen.RetrievalDraft)
		require.NoError(t, decodeErr)
		opener = func(context.Context, *pgx.Conn) (CalibrationEngine, func(), error) {
			return trialEngine{
				fourEngine: fourEngine{steprecipe.CalibrationHash(draft, denseRecipe(), lexical.Recipe1()), .2},
				entitled:   fourEngine{steprecipe.EntitledCalibrationHash(draft, denseRecipe(), lexical.Recipe1()), .4},
			}, nil, nil
		}
	}
	lock := holdRelease(t, work, proofRunRel)
	require.NoError(t, ProofRun(t.Context(), proofRunRel, lock, fakeEmbedder{}, fourDatabase{sourceTestDatabase{conn: frameworkDB(t)}}, options, opener))
	return base, options, frozen
}

func TestReadProofBuiltRun_ReturnsTheSealedRun(t *testing.T) {
	for _, trial := range []bool{false, true} {
		name, mode, proofMode := "retrieval 2", ProofBaselineMode, ProofBaselineMode
		if trial {
			name, mode, proofMode = "retrieval 4", ProofTrialMode, ""
		}
		t.Run(name, func(t *testing.T) {
			base, options, frozen := proofBuiltFixture(t, trial)
			run, err := ReadProofBuiltRun(t.Context(), base, proofRunRel, options)
			require.NoError(t, err)
			require.Equal(t, proofRunRel, run.Release)
			require.Equal(t, mode, run.Mode)
			require.Equal(t, proofMode, run.ProofMode)
			require.Len(t, run.Manifests, 7)
			require.Equal(t, frozen.ManifestSHA256, digest(run.Manifests["snapshot"]))
			require.Len(t, run.Recipes, 7)
			for step, recipe := range frozen.Recipes {
				require.JSONEq(t, string(recipe), string(run.Recipes[step]), step)
			}
			require.JSONEq(t, string(frozen.RetrievalDraft), string(run.RetrievalDraft))
			require.Equal(t, frozen.CalibrationPolicy, run.CalibrationPolicy)
			require.Equal(t, frozen.MappedCasesSHA256, run.MappedCasesSHA256)
			require.Equal(t, frozen.CaseCounts, run.CaseCounts)
			require.Equal(t, frozen.Cases, run.Cases)
			require.Equal(t, "invented positive", run.Cases[0].Question)
			require.NotEmpty(t, run.Controls)
			require.Equal(t, frozen.Outputs["trachuan/golden.csv"], run.CaseFileSHA256)
			require.Nil(t, run.Previous)
			require.Equal(t, embedding.QueryRecipe1().Hash(), run.Public.QueryEmbedderRecipeSHA256)
			require.Equal(t, trial, run.Entitled != nil)
			require.Equal(t, proofRunRel, run.Report.Release)
			require.Equal(t, lexicalRuntime(), run.LexicalRuntime)
			_, err = ReadProofRecordedRun(t.Context(), base, proofRunRel, options, run.Manifests)
			require.Equal(t, "binding", ProofFailureCode(err))

			var measured map[string]any
			require.NoError(t, json.Unmarshal(run.RetrievalRecipe, &measured))
			require.Equal(t, "measured", measured["status"])
			want := []string{"build/build.json", "build/calibration.json", "build/cases.jsonl", "build/changes.jsonl", "build/frameworks.dump", "build/identity.jsonl", "evaluate/changes.jsonl", "evaluate/identity.jsonl", "evaluate/report.json"}
			if trial {
				want = append(want, "evaluate/"+pairedAbstentionOutput)
			}
			for name, held := range map[string][]byte{"snapshot/trachuan/golden.csv": run.Golden, "evaluate/report.json": run.ReportRaw} {
				data, readErr := os.ReadFile(filepath.Join(base, filepath.FromSlash(name)))
				require.NoError(t, readErr)
				require.Equal(t, data, held, name)
			}
			require.Equal(t, run.CaseFileSHA256, digest(run.Golden))
			require.Equal(t, run.Artifacts["evaluate/report.json"].SHA256, digest(run.ReportRaw))
			require.Equal(t, trial, run.Sidecar != nil)
			if trial {
				require.Equal(t, run.Artifacts["evaluate/"+pairedAbstentionOutput].SHA256, digest(run.Sidecar))
			}
			require.Len(t, run.Artifacts, len(want))
			for _, name := range want {
				data, readErr := os.ReadFile(filepath.Join(base, filepath.FromSlash(name)))
				require.NoError(t, readErr)
				require.Equal(t, ProofArtifact{SHA256: digest(data), Size: int64(len(data))}, run.Artifacts[name], name)
			}
		})
	}
}

func TestReadProofBuiltRun_RefusesAChangedRun(t *testing.T) {
	base, options, _ := proofBuiltFixture(t, true)
	write := func(t *testing.T, name string, data []byte) {
		t.Helper()
		path := filepath.Join(base, filepath.FromSlash(name))
		original, err := os.ReadFile(path)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(path, data, 0600))
		t.Cleanup(func() { require.NoError(t, os.WriteFile(path, original, 0600)) })
	}
	for _, tc := range []struct {
		name   string
		change func(*testing.T)
		want   string
	}{
		{"dump", func(t *testing.T) { write(t, "build/frameworks.dump", []byte("altered dump!!")) }, "build"},
		{"sidecar", func(t *testing.T) { write(t, "evaluate/"+pairedAbstentionOutput, []byte("{}\n")) }, "build"},
		{"resealed verdict", func(t *testing.T) {
			report := readRows[EvaluationReport](t, filepath.Join(base, "evaluate", "report.json"))[0]
			report.QualityPass = !report.QualityPass
			raw, err := json.Marshal(report)
			require.NoError(t, err)
			manifest, err := os.ReadFile(filepath.Join(base, "evaluate", "manifest.json"))
			require.NoError(t, err)
			write(t, "evaluate/manifest.json", manifest)
			write(t, "evaluate/report.json", raw)
			resealStepManifest(t, filepath.Join(base, "evaluate"))
		}, "build"},
		{"marker", func(t *testing.T) { write(t, runModeFile, []byte(ProofBaselineMode+"\n")) }, "build"},
		{"unfinished step", func(t *testing.T) {
			path := filepath.Join(base, ".tmp-build-invented")
			require.NoError(t, os.Mkdir(path, 0700))
			t.Cleanup(func() { require.NoError(t, os.Remove(path)) })
		}, "build"},
		{"missing step", func(t *testing.T) {
			from, to := filepath.Join(base, "evaluate"), filepath.Join(filepath.Dir(base), "moved")
			require.NoError(t, os.Rename(from, to))
			t.Cleanup(func() { require.NoError(t, os.Rename(to, from)) })
		}, "build"},
		{"linked entry", func(t *testing.T) {
			path := filepath.Join(base, "invented")
			require.NoError(t, os.Symlink(base, path))
			t.Cleanup(func() { require.NoError(t, os.Remove(path)) })
		}, "unsafe_path"},
		{"readable artifact", func(t *testing.T) {
			path := filepath.Join(base, "evaluate", "report.json")
			require.NoError(t, os.Chmod(path, 0644))
			t.Cleanup(func() { require.NoError(t, os.Chmod(path, 0600)) })
		}, "unsafe_path"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.change(t)
			run, err := ReadProofBuiltRun(t.Context(), base, proofRunRel, options)
			require.Equal(t, tc.want, ProofFailureCode(err))
			require.Empty(t, run)
		})
	}
	_, err := ReadProofBuiltRun(t.Context(), base, proofRunRel, options)
	require.NoError(t, err)
	_, err = ReadProofBuiltRun(t.Context(), base, "20990109", options)
	require.Equal(t, "build", ProofFailureCode(err))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = ReadProofBuiltRun(ctx, base, proofRunRel, options)
	require.Equal(t, "cancelled", ProofFailureCode(err))
}
