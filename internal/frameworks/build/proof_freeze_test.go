//go:build frameworksproof

package build

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/lawinput"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/releaseverify"
	"github.com/stretchr/testify/require"
)

func TestProofFreeze_BuildParseRecipeAndLawSnapshotChecks(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	work := fixture(t)
	csv := "id,question,framework_code,version_label,citation_norm,expect_abstain,expect_fail,notes,adjudication,reason\n" +
		"c1,invented question,fw-beta,v1,A-2,false,false,,accepted,\n"
	goldenInput(t, "golden.csv", csv)
	goldenInput(t, "golden-review.yaml", goldenReview(digest([]byte(csv))))
	require.NoError(t, os.WriteFile("sources/frameworks-floors.yaml", []byte("baselines: []\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(os.Getenv("FRAMEWORKS_SOURCE_DIR"), "trachuan", "floors.yaml"), []byte("baselines: []\n"), 0o600))
	opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}
	require.NoError(t, ProofSnapshot(t.Context(), "20990105", withTestConfig(opts)))
	base, err := filepath.EvalSymlinks(filepath.Join(work, "20990105"))
	require.NoError(t, err)
	marker, err := os.ReadFile(filepath.Join(base, ".run-mode"))
	require.NoError(t, err)
	snapRaw, err := os.ReadFile(filepath.Join(base, "snapshot", "manifest.json"))
	require.NoError(t, err)
	view, err := ReadProofRelease(t.Context(), base, opts, marker, snapRaw, true)
	require.NoError(t, err)
	require.True(t, isLowerHex64(view.MappedCasesSHA256))
	require.NotEmpty(t, view.CaseCounts)
	parsed, err := steprecipe.DecodeStep("parse", view.Recipes["parse"], parse.Default())
	require.NoError(t, err)
	require.Equal(t, 8, parsed.Version)
	require.Contains(t, string(view.Recipes["build"]), `"schema_version":3`)
	require.Contains(t, parsed.Parameters, "parsers")
	require.Contains(t, parsed.Parameters, "ocr_gate")

	require.NoError(t, os.WriteFile("sources/vn-knowledge.yaml", []byte(syntheticControlLawEntry("link-1", "vn", "vn:vbpl:1", "dieu-5", "A-2", "synthetic exact quote text")), 0o600))
	lawManifest := []byte(`{"country":"vn","rel":"20990101","sequence":7,"schema_version":9}`)
	lawBundle := []byte(`{"bundle":"synthetic"}`)
	fakeLaw := syntheticLawRelease("vn", "20990101", lawManifest, lawBundle)
	lawVerify := func(context.Context, releaseverify.Kind, string, string, []byte, []byte) (*releaseverify.Result, error) {
		return syntheticLawVerifyResult(fakeLaw), nil
	}
	lawOpts := RunOptions{
		ParserTable: parse.Default(),
		OCRCapture:  &fakeCapture{},
		LawReleases: []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn"}},
		law: lawRunOptions{
			verify: func(context.Context, lawinput.Selection) (verifiedLawInput, error) { return fakeLaw, nil },
			restore: func(_ context.Context, _ verifiedLawInput, targets []lawinput.Target, _ lawinput.RestoreConfig) (lawinput.Result, error) {
				return lawinput.Result{Projection: syntheticProjectionForTargets(targets)}, nil
			},
			verifySignature: lawVerify,
		},
	}
	require.NoError(t, ProofSnapshot(t.Context(), "20990107", withTestConfig(lawOpts)))
	lawBase, err := filepath.EvalSymlinks(filepath.Join(work, "20990107"))
	require.NoError(t, err)
	lawMarker, err := os.ReadFile(filepath.Join(lawBase, ".run-mode"))
	require.NoError(t, err)
	lawSnapRaw, err := os.ReadFile(filepath.Join(lawBase, "snapshot", "manifest.json"))
	require.NoError(t, err)
	readLawOpts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}.WithPairVerifier(lawVerify)
	lawView, err := ReadProofRelease(t.Context(), lawBase, readLawOpts, lawMarker, lawSnapRaw, true)
	require.NoError(t, err)
	require.Contains(t, string(lawView.LawReleases), `"country":"vn"`)
	badLawOpts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}.WithPairVerifier(func(context.Context, releaseverify.Kind, string, string, []byte, []byte) (*releaseverify.Result, error) {
		return nil, errors.New("law signature rejected")
	})
	_, err = ReadProofRelease(t.Context(), lawBase, badLawOpts, lawMarker, lawSnapRaw, true)
	require.Equal(t, "input_changed", ProofFailureCode(err))
	require.NoError(t, os.Remove("sources/vn-knowledge.yaml"))

	sourceRegistry, err := os.ReadFile("sources/frameworks.yaml")
	require.NoError(t, err)
	pdfReg := []byte(strings.Replace(string(pdfFixtureRegistry(sourceRegistry)), "iso27002-2022-pdf", "invented-pdf", 1))
	require.NoError(t, os.WriteFile("sources/frameworks.yaml", pdfReg, 0o600))
	pdfTable := inventedTable()
	pdfID := strings.Repeat("a", 64)
	pdfOpts := RunOptions{ParserTable: pdfTable, OCRCapture: &fakeCapture{}, PDFRuntime: &fakePDFRuntime{identity: pdfID}}
	require.NoError(t, ProofSnapshot(t.Context(), "20990106", withTestConfig(pdfOpts)))
	pdfBase, err := filepath.EvalSymlinks(filepath.Join(work, "20990106"))
	require.NoError(t, err)
	pdfMarker, err := os.ReadFile(filepath.Join(pdfBase, ".run-mode"))
	require.NoError(t, err)
	pdfSnapRaw, err := os.ReadFile(filepath.Join(pdfBase, "snapshot", "manifest.json"))
	require.NoError(t, err)
	viewPDF, err := ReadProofRelease(t.Context(), pdfBase, pdfOpts, pdfMarker, pdfSnapRaw, true)
	require.NoError(t, err)
	parsedPDF, err := steprecipe.DecodeStep("parse", viewPDF.Recipes["parse"], pdfTable)
	require.NoError(t, err)
	require.Equal(t, pdfID, parsedPDF.Parameters["pdf_runtime_sha256"])
	pdfOpts.PDFRuntime = &fakePDFRuntime{identity: pdfID, failAt: 1}
	_, err = ReadProofRelease(t.Context(), pdfBase, pdfOpts, pdfMarker, pdfSnapRaw, true)
	require.Equal(t, "runtime", ProofFailureCode(err))
}

func TestProofFreeze_RecordedRunUsesBuildResumeReaders(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	work := fixture(t)
	require.NoError(t, os.WriteFile("sources/frameworks-floors.yaml", []byte("baselines: []\n"), 0o600))
	require.NoError(t, testRun(t.Context(), "20990101", &bytes.Buffer{}))
	base, err := filepath.EvalSymlinks(filepath.Join(work, "20990101"))
	require.NoError(t, err)
	steps := []string{"snapshot", "parse", "relate", "chunk", "embed", "build", "evaluate"}
	manifests := make(map[string][]byte, len(steps))
	for _, step := range steps {
		raw, readErr := os.ReadFile(filepath.Join(base, step, "manifest.json"))
		require.NoError(t, readErr)
		manifests[step] = raw
	}
	opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}
	info, err := ReadProofRecordedRun(t.Context(), base, "20990101", opts, manifests)
	require.NoError(t, err, "%v", errors.Unwrap(err))
	require.Equal(t, 2, info.RecipeVersion)
	require.True(t, isLowerHex64(info.DumpSHA256))
	require.True(t, isLowerHex64(info.ReportSHA256))
	require.True(t, isLowerHex64(info.IdentitySHA256))
	badManifests := map[string][]byte{}
	for k, v := range manifests {
		badManifests[k] = v
	}
	badManifests["parse"] = []byte(`{"invented":"parse"}`)
	_, err = ReadProofRecordedRun(t.Context(), base, "20990101", opts, badManifests)
	require.Equal(t, "binding", ProofFailureCode(err))
	var _ releaseverify.Manifest
}

func TestProofFreeze_RejectsHardLinkedHistoricalFile(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	work := fixture(t)
	require.NoError(t, os.WriteFile("sources/frameworks-floors.yaml", []byte("baselines: []\n"), 0o600))
	require.NoError(t, testRun(t.Context(), "20990101", &bytes.Buffer{}))
	base, err := filepath.EvalSymlinks(filepath.Join(work, "20990101"))
	require.NoError(t, err)
	steps := []string{"snapshot", "parse", "relate", "chunk", "embed", "build", "evaluate"}
	manifests := make(map[string][]byte, len(steps))
	for _, step := range steps {
		raw, readErr := os.ReadFile(filepath.Join(base, step, "manifest.json"))
		require.NoError(t, readErr)
		manifests[step] = raw
	}
	controlsPath := filepath.Join(base, "parse", "controls.jsonl")
	aliasPath := filepath.Join(work, "controls-hardlink.jsonl")
	require.NoError(t, os.Link(controlsPath, aliasPath))
	opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}
	_, err = ReadProofRecordedRun(t.Context(), base, "20990101", opts, manifests)
	require.Equal(t, "unsafe_path", ProofFailureCode(err))
	require.NoError(t, os.Remove(aliasPath))
	_, err = ReadProofRecordedRun(t.Context(), base, "20990101", opts, manifests)
	require.NoError(t, err)
	snapFile := filepath.Join(base, "snapshot", "files", "fw-beta.json")
	snapAlias := filepath.Join(work, "snapshot-hardlink.json")
	require.NoError(t, os.Link(snapFile, snapAlias))
	_, err = ReadProofRecordedRun(t.Context(), base, "20990101", opts, manifests)
	require.Equal(t, "unsafe_path", ProofFailureCode(err))
	require.NoError(t, os.Remove(snapAlias))
}

func TestProofFreeze_RecordedRunAllowsDifferentSupportedLexicalRuntime(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	work := fixture(t)
	require.NoError(t, os.WriteFile("sources/frameworks-floors.yaml", []byte("baselines: []\n"), 0o600))
	require.NoError(t, testRun(t.Context(), "20990101", &bytes.Buffer{}))
	base, err := filepath.EvalSymlinks(filepath.Join(work, "20990101"))
	require.NoError(t, err)
	otherLex := map[string]string{"go": "go1.25.0", "golang.org/x/text": "v0.29.0"}
	if otherLex["go"] == runtime.Version() {
		otherLex["go"] = "go1.24.0"
	}
	rewriteRecordedLexicalRuntime(t, base, otherLex)
	steps := []string{"snapshot", "parse", "relate", "chunk", "embed", "build", "evaluate"}
	manifests := make(map[string][]byte, len(steps))
	for _, step := range steps {
		raw, readErr := os.ReadFile(filepath.Join(base, step, "manifest.json"))
		require.NoError(t, readErr)
		manifests[step] = raw
	}
	opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}
	info, err := ReadProofRecordedRun(t.Context(), base, "20990101", opts, manifests)
	require.NoError(t, err, "%v", errors.Unwrap(err))
	require.Equal(t, otherLex, info.LexicalRuntime)
	frozen, err := readSnapshotParseInputs(base, parse.Default())
	require.NoError(t, err)
	_, err = storedBuildRecipe(base, frozen)
	require.Error(t, err)
	rewriteRecordedLexicalRuntime(t, base, map[string]string{"go": "not-go", "golang.org/x/text": "v0.29.0"})
	for _, step := range steps {
		raw, readErr := os.ReadFile(filepath.Join(base, step, "manifest.json"))
		require.NoError(t, readErr)
		manifests[step] = raw
	}
	_, err = ReadProofRecordedRun(t.Context(), base, "20990101", opts, manifests)
	require.Equal(t, "binding", ProofFailureCode(err))
}

func TestProofFreeze_RejectsUnknownAndDuplicateStepManifestKeys(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	work := fixture(t)
	require.NoError(t, os.WriteFile("sources/frameworks-floors.yaml", []byte("baselines: []\n"), 0o600))
	require.NoError(t, testRun(t.Context(), "20990101", &bytes.Buffer{}))
	base, err := filepath.EvalSymlinks(filepath.Join(work, "20990101"))
	require.NoError(t, err)
	steps := []string{"snapshot", "parse", "relate", "chunk", "embed", "build", "evaluate"}
	orig := make(map[string][]byte, len(steps))
	for _, step := range steps {
		raw, readErr := os.ReadFile(filepath.Join(base, step, "manifest.json"))
		require.NoError(t, readErr)
		orig[step] = raw
	}
	opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}
	for _, step := range steps {
		t.Run("unknown_key_"+step, func(t *testing.T) {
			trimmed := bytes.TrimSpace(orig[step])
			mutated := append(append([]byte{}, trimmed[:len(trimmed)-1]...), []byte(`,"extra":1}`+"\n")...)
			path := filepath.Join(base, step, "manifest.json")
			require.NoError(t, os.WriteFile(path, mutated, 0o600))
			t.Cleanup(func() { require.NoError(t, os.WriteFile(path, orig[step], 0o600)) })
			manifests := map[string][]byte{}
			for k, v := range orig {
				manifests[k] = v
			}
			manifests[step] = mutated
			_, runErr := ReadProofRecordedRun(t.Context(), base, "20990101", opts, manifests)
			require.Equal(t, "binding", ProofFailureCode(runErr))
		})
	}
	t.Run("duplicate_key_evaluate", func(t *testing.T) {
		trimmed := bytes.TrimSpace(orig["evaluate"])
		idx := bytes.Index(trimmed, []byte(`"outputs":`))
		require.Greater(t, idx, 0)
		mutated := append(append([]byte{}, trimmed[:len(trimmed)-1]...), []byte(`,"outputs":{}}`+"\n")...)
		path := filepath.Join(base, "evaluate", "manifest.json")
		require.NoError(t, os.WriteFile(path, mutated, 0o600))
		t.Cleanup(func() { require.NoError(t, os.WriteFile(path, orig["evaluate"], 0o600)) })
		manifests := map[string][]byte{}
		for k, v := range orig {
			manifests[k] = v
		}
		manifests["evaluate"] = mutated
		_, runErr := ReadProofRecordedRun(t.Context(), base, "20990101", opts, manifests)
		require.Equal(t, "binding", ProofFailureCode(runErr))
	})
}

func rewriteRecordedLexicalRuntime(t *testing.T, base string, lex map[string]string) {
	t.Helper()
	buildPath := filepath.Join(base, "build", "build.json")
	raw, err := os.ReadFile(buildPath)
	require.NoError(t, err)
	var buildObj map[string]any
	require.NoError(t, json.Unmarshal(raw, &buildObj))
	recipeObj := buildObj["recipe"].(map[string]any)
	recipeObj["parameters"].(map[string]any)["lexical_runtime"] = lex
	newBuild, err := json.Marshal(buildObj)
	require.NoError(t, err)
	newBuild = append(newBuild, '\n')
	require.NoError(t, os.WriteFile(buildPath, newBuild, 0o600))

	buildManPath := filepath.Join(base, "build", "manifest.json")
	raw, err = os.ReadFile(buildManPath)
	require.NoError(t, err)
	var buildMan map[string]any
	require.NoError(t, json.Unmarshal(raw, &buildMan))
	buildMan["recipe"] = recipeObj
	buildMan["outputs"].(map[string]any)["build.json"] = digest(newBuild)
	newBuildMan, err := json.Marshal(buildMan)
	require.NoError(t, err)
	newBuildMan = append(newBuildMan, '\n')
	require.NoError(t, os.WriteFile(buildManPath, newBuildMan, 0o600))

	reportPath := filepath.Join(base, "evaluate", "report.json")
	raw, err = os.ReadFile(reportPath)
	require.NoError(t, err)
	var reportObj map[string]any
	require.NoError(t, json.Unmarshal(raw, &reportObj))
	reportObj["build_manifest_sha256"] = digest(newBuild)
	reportObj["recipe_hashes"].(map[string]any)["build"] = RecipeSHA256(recipeObj)
	newReport, err := json.Marshal(reportObj)
	require.NoError(t, err)
	newReport = append(newReport, '\n')
	require.NoError(t, os.WriteFile(reportPath, newReport, 0o600))

	evalManPath := filepath.Join(base, "evaluate", "manifest.json")
	raw, err = os.ReadFile(evalManPath)
	require.NoError(t, err)
	var evalMan map[string]any
	require.NoError(t, json.Unmarshal(raw, &evalMan))
	evalMan["inputs"].(map[string]any)["build/manifest.json"] = digest(newBuildMan)
	evalMan["outputs"].(map[string]any)["report.json"] = digest(newReport)
	newEvalMan, err := json.Marshal(evalMan)
	require.NoError(t, err)
	newEvalMan = append(newEvalMan, '\n')
	require.NoError(t, os.WriteFile(evalManPath, newEvalMan, 0o600))
}

func TestProofFreeze_RejectsOversizedHashOnlyAndConsumedMembers(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	work := fixture(t)
	require.NoError(t, os.WriteFile("sources/frameworks-floors.yaml", []byte("baselines: []\n"), 0o600))
	require.NoError(t, testRun(t.Context(), "20990101", &bytes.Buffer{}))
	base, err := filepath.EvalSymlinks(filepath.Join(work, "20990101"))
	require.NoError(t, err)
	steps := []string{"snapshot", "parse", "relate", "chunk", "embed", "build", "evaluate"}
	manifests := make(map[string][]byte, len(steps))
	for _, step := range steps {
		raw, readErr := os.ReadFile(filepath.Join(base, step, "manifest.json"))
		require.NoError(t, readErr)
		manifests[step] = raw
	}
	opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}
	t.Run("oversized consumed snapshot source", func(t *testing.T) {
		path := filepath.Join(base, "snapshot", "files", "fw-alpha.json")
		orig, readErr := os.ReadFile(path)
		require.NoError(t, readErr)
		t.Cleanup(func() { require.NoError(t, os.WriteFile(path, orig, 0o600)) })
		require.NoError(t, os.Truncate(path, 65<<20))
		_, runErr := ReadProofRecordedRun(t.Context(), base, "20990101", opts, manifests)
		require.Equal(t, "binding", ProofFailureCode(runErr))
		require.ErrorContains(t, errors.Unwrap(runErr), "size")
	})
	t.Run("oversized hash-only dump member", func(t *testing.T) {
		path := filepath.Join(base, "build", "frameworks.dump")
		orig, readErr := os.ReadFile(path)
		require.NoError(t, readErr)
		t.Cleanup(func() { require.NoError(t, os.WriteFile(path, orig, 0o600)) })
		require.NoError(t, os.Truncate(path, 65<<20))
		_, runErr := ReadProofRecordedRun(t.Context(), base, "20990101", opts, manifests)
		require.Equal(t, "binding", ProofFailureCode(runErr))
		require.ErrorContains(t, errors.Unwrap(runErr), "size")
	})
	t.Run("oversized consumed step file", func(t *testing.T) {
		path := filepath.Join(base, "parse", "controls.jsonl")
		orig, readErr := os.ReadFile(path)
		require.NoError(t, readErr)
		t.Cleanup(func() { require.NoError(t, os.WriteFile(path, orig, 0o600)) })
		require.NoError(t, os.Truncate(path, 65<<20))
		_, runErr := ReadProofRecordedRun(t.Context(), base, "20990101", opts, manifests)
		require.Equal(t, "binding", ProofFailureCode(runErr))
		require.ErrorContains(t, errors.Unwrap(runErr), "size")
	})
	t.Run("oversized hash-only embed vectors", func(t *testing.T) {
		matches, globErr := filepath.Glob(filepath.Join(base, "embed", "artifacts", "*", "vectors.f32"))
		require.NoError(t, globErr)
		require.NotEmpty(t, matches)
		path := matches[0]
		orig, readErr := os.ReadFile(path)
		require.NoError(t, readErr)
		t.Cleanup(func() { require.NoError(t, os.WriteFile(path, orig, 0o600)) })
		require.NoError(t, os.Truncate(path, 257<<20))
		_, runErr := ReadProofRecordedRun(t.Context(), base, "20990101", opts, manifests)
		require.Equal(t, "binding", ProofFailureCode(runErr))
		require.ErrorContains(t, errors.Unwrap(runErr), "size")
	})
	t.Run("hash-only members are not buffered", func(t *testing.T) {
		frozen, loadErr := loadCustodySnapshot(base, parse.Default(), manifests["snapshot"], false, opts.OCRCapture)
		require.NoError(t, loadErr)
		_, bufferedTitles := frozen.files["trachuan/titles.csv"]
		require.False(t, bufferedTitles)
		require.NotEmpty(t, frozen.hashes["trachuan/titles.csv"])
		_, bufferedOCR := frozen.files["ocr/evidence"]
		require.False(t, bufferedOCR)
		require.NotEmpty(t, frozen.hashes["ocr/evidence"])
		state := frozen.artifactState()
		_, loadErr = loadCustodyStep(base, "embed", state, manifests["embed"])
		require.NoError(t, loadErr)
		for name := range state.steps["embed"].data.files {
			require.Equal(t, "gaps.jsonl", name)
		}
		_, loadErr = loadCustodyStep(base, "build", state, manifests["build"])
		require.NoError(t, loadErr)
		_, bufferedDump := state.steps["build"].data.files["frameworks.dump"]
		require.False(t, bufferedDump)
		require.NotEmpty(t, state.steps["build"].data.hashes["frameworks.dump"])
	})
}

func TestProofFreeze_HistoricalLexicalRuntimeValidation(t *testing.T) {
	for _, tc := range []struct {
		name  string
		goVer string
		text  string
		valid bool
	}{
		{"valid release", "go1.27.5", "v0.31.0", true},
		{"valid prerelease", "go1.27rc1", "v0.31.0", true},
		{"valid pseudo-version", "go1.27.5", "v0.31.1-0.20260101120000-0123456789ab", true},
		{"malformed go dots", "go1.27...", "v0.31.0", false},
		{"custom go toolchain suffix", "go1.27.5-custom", "v0.31.0", false},
		{"build metadata rejected", "go1.27.5", "v1.2.3+.", false},
		{"leading zero rejected", "go1.27.5", "v01.2.3", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := validHistoricalLexicalRuntime(map[string]string{"go": tc.goVer, "golang.org/x/text": tc.text})
			if tc.valid {
				require.NoError(t, err)
				require.Equal(t, tc.goVer, got["go"])
				require.Equal(t, tc.text, got["golang.org/x/text"])
			} else {
				require.Error(t, err)
			}
		})
	}
}

func TestProofFreeze_RejectsWrongCaseStepManifestName(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	work := fixture(t)
	require.NoError(t, os.WriteFile("sources/frameworks-floors.yaml", []byte("baselines: []\n"), 0o600))
	require.NoError(t, testRun(t.Context(), "20990101", &bytes.Buffer{}))
	base, err := filepath.EvalSymlinks(filepath.Join(work, "20990101"))
	require.NoError(t, err)
	steps := []string{"snapshot", "parse", "relate", "chunk", "embed", "build", "evaluate"}
	manifests := make(map[string][]byte, len(steps))
	for _, step := range steps {
		raw, readErr := os.ReadFile(filepath.Join(base, step, "manifest.json"))
		require.NoError(t, readErr)
		manifests[step] = raw
	}
	embedDir := filepath.Join(base, "embed")
	require.NoError(t, os.Rename(filepath.Join(embedDir, "manifest.json"), filepath.Join(embedDir, "manifest.tmp")))
	require.NoError(t, os.Rename(filepath.Join(embedDir, "manifest.tmp"), filepath.Join(embedDir, "MANIFEST.JSON")))
	opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}
	_, err = ReadProofRecordedRun(t.Context(), base, "20990101", opts, manifests)
	require.Equal(t, "binding", ProofFailureCode(err))
}

func TestProofFreeze_ReportSizeLimitReusesSixteenMiB(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	work := fixture(t)
	require.NoError(t, os.WriteFile("sources/frameworks-floors.yaml", []byte("baselines: []\n"), 0o600))
	require.NoError(t, testRun(t.Context(), "20990101", &bytes.Buffer{}))
	base, err := filepath.EvalSymlinks(filepath.Join(work, "20990101"))
	require.NoError(t, err)
	steps := []string{"snapshot", "parse", "relate", "chunk", "embed", "build", "evaluate"}
	manifests := make(map[string][]byte, len(steps))
	for _, step := range steps {
		raw, readErr := os.ReadFile(filepath.Join(base, step, "manifest.json"))
		require.NoError(t, readErr)
		manifests[step] = raw
	}
	rewriteReport := func(noiseLen int) {
		reportPath := filepath.Join(base, "evaluate", "report.json")
		raw, readErr := os.ReadFile(reportPath)
		require.NoError(t, readErr)
		var reportObj map[string]any
		require.NoError(t, json.Unmarshal(raw, &reportObj))
		reportObj["noise"] = strings.Repeat("a", noiseLen)
		newReport, marshalErr := json.Marshal(reportObj)
		require.NoError(t, marshalErr)
		newReport = append(newReport, '\n')
		require.NoError(t, os.WriteFile(reportPath, newReport, 0o600))
		evalManPath := filepath.Join(base, "evaluate", "manifest.json")
		manRaw, readErr := os.ReadFile(evalManPath)
		require.NoError(t, readErr)
		var evalMan map[string]any
		require.NoError(t, json.Unmarshal(manRaw, &evalMan))
		evalMan["outputs"].(map[string]any)["report.json"] = digest(newReport)
		newEvalMan, marshalErr := json.Marshal(evalMan)
		require.NoError(t, marshalErr)
		newEvalMan = append(newEvalMan, '\n')
		require.NoError(t, os.WriteFile(evalManPath, newEvalMan, 0o600))
		manifests["evaluate"] = newEvalMan
	}
	opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}
	rewriteReport(9 << 20)
	_, err = ReadProofRecordedRun(t.Context(), base, "20990101", opts, manifests)
	require.NoError(t, err, "%v", errors.Unwrap(err))
	rewriteReport(17 << 20)
	_, err = ReadProofRecordedRun(t.Context(), base, "20990101", opts, manifests)
	require.Equal(t, "binding", ProofFailureCode(err))
	require.ErrorContains(t, errors.Unwrap(err), "size")
}
