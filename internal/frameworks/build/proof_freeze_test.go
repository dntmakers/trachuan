//go:build frameworksproof

package build

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/lawinput"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/releaseverify"
	"github.com/stretchr/testify/require"
)

func TestProofFreeze_BuildParseRecipeAndLawSnapshotChecks(t *testing.T) {
	work := fixture(t)
	csv := "id,question,framework_code,version_label,citation_norm,expect_abstain,expect_fail,notes,adjudication,reason\n" +
		"c1,invented question,fw-beta,v1,A-2,false,false,,accepted,\n"
	goldenInput(t, "golden.csv", csv)
	goldenInput(t, "golden-review.yaml", goldenReview(digest([]byte(csv))))
	require.NoError(t, os.WriteFile("sources/frameworks-floors.yaml", []byte("baselines: []\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(os.Getenv("FRAMEWORKS_SOURCE_DIR"), "trachuan", "floors.yaml"), []byte("baselines: []\n"), 0o600))
	opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}
	require.NoError(t, ProofSnapshot(t.Context(), "20990105", opts))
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
	require.Equal(t, 7, parsed.Version)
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
	require.NoError(t, ProofSnapshot(t.Context(), "20990107", lawOpts))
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
	require.NoError(t, ProofSnapshot(t.Context(), "20990106", pdfOpts))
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
	require.NoError(t, err)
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
