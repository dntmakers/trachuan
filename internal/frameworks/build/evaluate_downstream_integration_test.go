//go:build integration

package build

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"github.com/stretchr/testify/require"
)

func TestEvaluate_DownstreamBootstrapPredecessorAndRefusalsPostgreSQL(t *testing.T) {
	t.Run("pass with predecessor", func(t *testing.T) {
		fixture(t)
		source, checkedWork, err := prepare()
		require.NoError(t, err)
		pred := stagePredecessor(t, source, checkedWork, "20990101")
		verifiedManifest := []byte(`{"rel":"20990101","verified":"manifest-bytes"}`)
		verifiedBundle := []byte(`{"verified":"bundle-bytes"}`)
		calls := 0
		m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity))
		opts := RunOptions{
			ParserTable:       parse.Default(),
			OCRCapture:        &fakeCapture{},
			verifyPredecessor: fakePredecessorVerifier(t, pred.rel, m, verifiedManifest, verifiedBundle, &calls),
		}
		ctx := context.Background()
		conn := frameworkDB(t)
		db := restoredEvalDatabase{t: t, buildDB: conn}
		require.NoError(t, testRunWithOptions(ctx, "20990102", &bytes.Buffer{}, fakeEmbedder{}, db, opts))

		buildDir := filepath.Join(checkedWork, "20990102", "build")
		evalDir := filepath.Join(checkedWork, "20990102", "evaluate")
		buildID, err := os.ReadFile(filepath.Join(buildDir, "identity.jsonl"))
		require.NoError(t, err)
		evalID, err := os.ReadFile(filepath.Join(evalDir, "identity.jsonl"))
		require.NoError(t, err)
		require.Equal(t, buildID, evalID)

		buildCh, err := os.ReadFile(filepath.Join(buildDir, "changes.jsonl"))
		require.NoError(t, err)
		evalCh, err := os.ReadFile(filepath.Join(evalDir, "changes.jsonl"))
		require.NoError(t, err)
		require.Equal(t, buildCh, evalCh)

		reports := readRows[EvaluationReport](t, filepath.Join(evalDir, "report.json"))
		require.Len(t, reports, 1)
		require.Equal(t, DownstreamCheckResult{
			Version:        1,
			IdentitySHA256: digest(evalID),
			ChangesSHA256:  digest(evalCh),
			Previous: &DownstreamPrevious{
				Rel:            "20990101",
				ManifestSHA256: digest(verifiedManifest),
				IdentitySHA256: digest(pred.identity),
			},
			Pass: true,
		}, reports[0].Downstream)
	})

	t.Run("predecessor build.json previous differs both non-nil", func(t *testing.T) {
		fixture(t)
		source, checkedWork, err := prepare()
		require.NoError(t, err)
		pred := stagePredecessor(t, source, checkedWork, "20990101")
		verifiedManifest := []byte(`{"rel":"20990101","verified":"manifest-bytes"}`)
		verifiedBundle := []byte(`{"verified":"bundle-bytes"}`)
		calls := 0
		m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity))
		opts := RunOptions{
			ParserTable:       parse.Default(),
			OCRCapture:        &fakeCapture{},
			verifyPredecessor: fakePredecessorVerifier(t, pred.rel, m, verifiedManifest, verifiedBundle, &calls),
		}
		ctx := context.Background()
		base := filepath.Join(checkedWork, "20990102")
		require.NoError(t, os.MkdirAll(base, 0700))
		conn := frameworkDB(t)
		db := restoredEvalDatabase{t: t, buildDB: conn}
		request := DatabaseRequest{WorkDir: checkedWork, Rel: "20990102", RunID: "invented"}
		for _, step := range []string{"snapshot", "parse", "relate", "chunk", "embed", "build"} {
			require.NoError(t, testRunStep(ctx, base, step, request, source, &bytes.Buffer{}, fakeEmbedder{}, db, opts), step)
		}

		buildDir := filepath.Join(base, "build")
		bm := readRows[buildManifest](t, filepath.Join(buildDir, "build.json"))[0]
		mutatedDigest := strings.Repeat("d", 64)
		bm.Downstream.Previous.ManifestSHA256 = mutatedDigest
		bmRaw, err := json.Marshal(bm)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(buildDir, "build.json"), append(bmRaw, '\n'), 0600))
		resealStepManifest(t, buildDir)

		evalOpts := opts
		evalOpts.state = &runState{}
		evalReq := DatabaseRequest{WorkDir: checkedWork, Rel: "20990102", RunID: "invented-eval"}
		err = testRunStep(ctx, base, "evaluate", evalReq, source, &bytes.Buffer{}, fakeEmbedder{}, restoredEvalDatabase{t: t}, evalOpts)
		require.ErrorContains(t, err, "evaluated downstream previous mismatch")
		require.NotContains(t, err.Error(), mutatedDigest)
		require.NotContains(t, err.Error(), "20990101")
		require.NoDirExists(t, filepath.Join(base, "evaluate"))
	})

	t.Run("tampered identity.jsonl", func(t *testing.T) {
		env, _ := setupAllThreeKindsRun(t, false)
		buildDir := filepath.Join(env.base, "build")
		idPath := filepath.Join(buildDir, "identity.jsonl")
		rawID, err := os.ReadFile(idPath)
		require.NoError(t, err)
		marker := "TAMPERED_IDENTITY_SENTINEL_11"
		tamperedID := append(bytes.Clone(rawID), []byte(marker+"\n")...)
		require.NoError(t, os.WriteFile(idPath, tamperedID, 0600))
		bm := readRows[buildManifest](t, filepath.Join(buildDir, "build.json"))[0]
		bm.Downstream.IdentitySHA256 = digest(tamperedID)
		bmRaw, err := json.Marshal(bm)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(buildDir, "build.json"), append(bmRaw, '\n'), 0600))
		resealStepManifest(t, buildDir)

		err = runEvaluateWithTamper(t, env, nil)
		require.ErrorContains(t, err, "evaluated downstream identity mismatch")
		require.NotContains(t, err.Error(), marker)
		require.NoDirExists(t, filepath.Join(env.base, "evaluate"))
	})

	t.Run("tampered changes.jsonl", func(t *testing.T) {
		env, _ := setupAllThreeKindsRun(t, false)
		buildDir := filepath.Join(env.base, "build")
		chPath := filepath.Join(buildDir, "changes.jsonl")
		rawCh, err := os.ReadFile(chPath)
		require.NoError(t, err)
		marker := "TAMPERED_CHANGES_SENTINEL_22"
		tamperedCh := append(bytes.Clone(rawCh), []byte(marker+"\n")...)
		require.NoError(t, os.WriteFile(chPath, tamperedCh, 0600))
		bm := readRows[buildManifest](t, filepath.Join(buildDir, "build.json"))[0]
		bm.Downstream.ChangesSHA256 = digest(tamperedCh)
		bmRaw, err := json.Marshal(bm)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(buildDir, "build.json"), append(bmRaw, '\n'), 0600))
		resealStepManifest(t, buildDir)

		err = runEvaluateWithTamper(t, env, nil)
		require.ErrorContains(t, err, "evaluated downstream changes mismatch")
		require.NotContains(t, err.Error(), marker)
		require.NoDirExists(t, filepath.Join(env.base, "evaluate"))
	})

	t.Run("build.json identity_sha256 differs before restore", func(t *testing.T) {
		env, _ := setupAllThreeKindsRun(t, false)
		buildDir := filepath.Join(env.base, "build")
		bm := readRows[buildManifest](t, filepath.Join(buildDir, "build.json"))[0]
		mutated := strings.Repeat("0", 64)
		bm.Downstream.IdentitySHA256 = mutated
		bmRaw, err := json.Marshal(bm)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(buildDir, "build.json"), append(bmRaw, '\n'), 0600))
		resealStepManifest(t, buildDir)

		restoredCount := 0
		err = runEvaluateWithCount(t, env, nil, &restoredCount)
		require.ErrorContains(t, err, "build manifest mismatch")
		require.NotContains(t, err.Error(), mutated)
		require.Zero(t, restoredCount)
		require.NoDirExists(t, filepath.Join(env.base, "evaluate"))
	})

	t.Run("build.json changes_sha256 differs before restore", func(t *testing.T) {
		env, _ := setupAllThreeKindsRun(t, false)
		buildDir := filepath.Join(env.base, "build")
		bm := readRows[buildManifest](t, filepath.Join(buildDir, "build.json"))[0]
		mutated := strings.Repeat("1", 64)
		bm.Downstream.ChangesSHA256 = mutated
		bmRaw, err := json.Marshal(bm)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(buildDir, "build.json"), append(bmRaw, '\n'), 0600))
		resealStepManifest(t, buildDir)

		restoredCount := 0
		err = runEvaluateWithCount(t, env, nil, &restoredCount)
		require.ErrorContains(t, err, "build manifest mismatch")
		require.NotContains(t, err.Error(), mutated)
		require.Zero(t, restoredCount)
		require.NoDirExists(t, filepath.Join(env.base, "evaluate"))
	})

	t.Run("build.json previous differs on bootstrap", func(t *testing.T) {
		env, _ := setupAllThreeKindsRun(t, false)
		buildDir := filepath.Join(env.base, "build")
		bm := readRows[buildManifest](t, filepath.Join(buildDir, "build.json"))[0]
		mutatedManifest := strings.Repeat("a", 64)
		mutatedIdentity := strings.Repeat("b", 64)
		bm.Downstream.Previous = &DownstreamPrevious{
			Rel:            "20990102",
			ManifestSHA256: mutatedManifest,
			IdentitySHA256: mutatedIdentity,
		}
		bmRaw, err := json.Marshal(bm)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(buildDir, "build.json"), append(bmRaw, '\n'), 0600))
		resealStepManifest(t, buildDir)

		err = runEvaluateWithTamper(t, env, nil)
		require.ErrorContains(t, err, "evaluated downstream previous mismatch")
		require.NotContains(t, err.Error(), "20990102")
		require.NotContains(t, err.Error(), mutatedManifest)
		require.NotContains(t, err.Error(), mutatedIdentity)
		require.NoDirExists(t, filepath.Join(env.base, "evaluate"))
	})
}
