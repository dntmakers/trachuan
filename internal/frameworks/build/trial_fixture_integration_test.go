//go:build integration

package build

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func TestTrialRetrievalFour_RequiresReviewedCases(t *testing.T) {
	work := fixture(t)
	opts := RunOptions{TrialRetrieval4: true, ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}
	err := testRunWithOptions(t.Context(), "20990101", io.Discard, fakeEmbedder{}, sourceTestDatabase{frameworkDB(t)}, opts)
	require.ErrorContains(t, err, "requires reviewed cases")
	require.NoDirExists(t, filepath.Join(work, "20990101/build"))
}

type trialEvaluator struct {
	dumpingDatabase
	t        *testing.T
	copies   int
	evaluate func(context.Context, EvaluationRequest, []*pgx.Conn) (EvaluationResult, error)
}

func (d trialEvaluator) Evaluate(ctx context.Context, req EvaluationRequest) (EvaluationResult, error) {
	copies := make([]*pgx.Conn, d.copies)
	for i := range copies {
		copies[i] = frameworkDB(d.t)
		restoreDump(d.t, req.DumpPath, copies[i])
	}
	return d.evaluate(ctx, req, copies)
}

func TrialRetrievalFourForTest(t *testing.T, allFree, filteredError bool, opener CalibrationOpener, evaluate func(context.Context, EvaluationRequest, []*pgx.Conn) (EvaluationResult, error)) {
	t.Helper()
	deploy, err := filepath.Abs(filepath.Join("..", "..", "..", "deploy", "github"))
	require.NoError(t, err)
	env := setupTypedRelateEnv(t, typedRelateConfig{reviewedEdges: `{"from":{"code":"ciscontrols","version":"v8.1","citation":"CIS-1"},"to":{"code":"iso27001","version":"2022","citation":"A.5.2"},"relation":"equivalent","source":"cis-v8.1-mappings"}` + "\n"})
	csv := "id,question,framework_code,version_label,citation_norm,expect_abstain,notes,adjudication,reason,expect_fail\n" +
		"semantic,NIST AC-1 body,nist80053,r5,AC-1,false,,accepted,reviewed,false\n" +
		"pin,Explain nist80053 AC-1?,nist80053,r5,AC-1,false,,accepted,reviewed,false\n" +
		"negative,absent,absent,,,true,,accepted,reviewed,false\n"
	copies := 4
	if allFree {
		copies = 1
		editRegistry(t, func(reg *registry.Registry) {
			for i := range reg.Frameworks {
				reg.Frameworks[i].Access = "free"
				reg.Frameworks[i].LicenceKind = "public-domain"
			}
		})
	} else {
		csv += "cis,CIS 1 licensed body,ciscontrols,v8.1,CIS-1,false,,accepted,reviewed,false\n" +
			"iso,ISO A.5.2 licensed body,iso27001,2022,A.5.2,false,,accepted,reviewed,false\n"
	}
	goldenInput(t, "golden.csv", csv)
	goldenInput(t, "golden-review.yaml", goldenReview(digest([]byte(csv))))
	floors := "baselines:\n" + floorEntry(50, "")
	goldenInput(t, "floors.yaml", floors)
	require.NoError(t, os.WriteFile("sources/frameworks-floors.yaml", []byte(floors), 0600))
	opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}
	var active *pgx.Conn
	run := func(rel string) error {
		conn := frameworkDB(t)
		_, extensionErr := conn.Exec(t.Context(), `CREATE EXTENSION IF NOT EXISTS ltree`)
		require.NoError(t, extensionErr)
		db := trialEvaluator{dumpingDatabase{conn}, t, copies, evaluate}
		active = db.conn
		return testRunWithOptions(t.Context(), rel, io.Discard, fakeEmbedder{}, db, opts, opener)
	}
	if !allFree {
		const prior = "20990101"
		require.NoError(t, run(prior))
		prev := stagePredecessor(t, env.source, env.work, prior)
		read := func(name string) []byte {
			raw, readErr := os.ReadFile(filepath.Join(env.work, prior, "evaluate", name))
			require.NoError(t, readErr)
			return raw
		}
		report, identity := read("report.json"), read(downstreamIdentityOutput)
		goldenInput(t, "previous-report.json", string(report))
		goldenInput(t, "previous-identity.jsonl", string(identity))
		m := fakePredecessorManifest(prior, digest(report), digest(identity))
		opts.verifyPredecessor = fakePredecessorVerifier(t, prior, m, prev.manifest, prev.bundle, nil)
	}
	opts.TrialRetrieval4 = true
	const rel = "20990102"
	require.NoError(t, run(rel))
	base := filepath.Join(env.work, rel)
	built := readRows[buildManifest](t, filepath.Join(base, "build/build.json"))[0]
	require.Equal(t, 4, built.Recipe.Version)
	if allFree {
		require.Equal(t, signerVerdict(t, deploy, buildSchemaVersion, buildSchemaVersion), signerDumpCheck(t, deploy, filepath.Join(base, "build/frameworks.dump"), buildSchemaVersion, built.RetrievalRecipe))
	} else {
		checkTrialBundle(t, deploy, base, active)
	}
	calibration := readRows[calibrationPair](t, filepath.Join(base, "build/calibration.json"))[0]
	require.Equal(t, 2, calibration.Version)
	require.NotEqual(t, calibration.Public.EngineRecipeSHA256, calibration.Entitled.EngineRecipeSHA256)
	require.Len(t, calibration.Public.Scores, 3)
	require.Len(t, calibration.Entitled.Scores, 3)
	require.NotEqual(t, calibration.Public.Threshold, calibration.Entitled.Threshold)
	require.Zero(t, calibration.Public.LookupCount)
	require.Equal(t, 1, calibration.Entitled.LookupCount)
	report := readRows[EvaluationReport](t, filepath.Join(base, "evaluate/report.json"))[0]
	require.Equal(t, &calibration.Public.Threshold, report.Threshold)
	require.True(t, report.Restored && report.RestoredEdges.Pass && report.Downstream.Pass)
	require.Equal(t, !filteredError, report.Invariant.Pass, "%+v", report.Invariant.Callers)
	if filteredError {
		require.Len(t, report.Invariant.Callers, 1)
		caller := report.Invariant.Callers[0]
		require.False(t, caller.Pass)
		require.Equal(t, InvariantClass{Status: "not_applicable", Pass: true}, caller.Classes["body_index"])
		require.Equal(t, []InvariantFailure{{Operation: "free_hit_retention", Class: "body_index", CaseID: "semantic", Mode: "filtered"}}, caller.Failures)
	}
	for _, caller := range report.Invariant.Callers {
		require.Equal(t, "pass", caller.Calibration)
	}
	if !allFree {
		require.Len(t, report.Invariant.Callers, 3)
		require.Equal(t, "evaluated", report.Invariant.MixedCoverage)
		require.True(t, report.Floors["public"].Pass && report.Floors["licensed"].Pass)
	}
	file := filepath.Join(base, "evaluate", pairedAbstentionOutput)
	info, err := os.Stat(file)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), info.Mode().Perm())
	evidence := readRows[pairedEvidence](t, file)[0]
	require.Equal(t, !allFree, evidence.Pass, "%+v", evidence)
	require.Equal(t, !allFree, report.PreviousDiff.Pass, "%+v", report.PreviousDiff)
	require.Equal(t, !allFree, report.QualityPass)
	resume := func(id string) error {
		return testRunWithOptions(t.Context(), id, io.Discard, fakeEmbedder{}, nil, opts)
	}
	require.NoError(t, resume(rel))
	if !allFree {
		require.ErrorContains(t, resume("20990101"), "run mode")
	}
	opts.TrialRetrieval4 = false
	require.ErrorContains(t, resume(rel), "run mode")
	require.NoError(t, os.Remove(filepath.Join(base, ".run-mode")))
	require.ErrorContains(t, resume(rel), "run mode")
	opts.TrialRetrieval4 = true
	require.ErrorContains(t, resume(rel), "run mode")
}
