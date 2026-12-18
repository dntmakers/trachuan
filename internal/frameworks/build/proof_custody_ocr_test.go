//go:build frameworksproof

package build

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"github.com/stretchr/testify/require"
)

func ProofOCRMemberReaderBoundForTest(t *testing.T, limits func(string) (int64, bool)) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	member := "ocr/vision/" + strings.Repeat("a", 64) + "/pages.jsonl"
	bound, ok := limits(member)
	require.True(t, ok)
	require.Greater(t, bound, int64(70<<20))
	work := fixture(t)
	require.NoError(t, os.WriteFile("sources/frameworks-floors.yaml", []byte("baselines: []\n"), 0o600))
	capture := &fakeCapture{extraPath: member, extraData: make([]byte, 70<<20), limits: limits}
	require.NoError(t, testCaptureRun(t.Context(), "20990101", &bytes.Buffer{}, fakeEmbedder{}, fakeDatabase{}, capture))
	base, err := filepath.EvalSymlinks(filepath.Join(work, "20990101"))
	require.NoError(t, err)
	manifests := map[string][]byte{}
	for _, step := range []string{"snapshot", "parse", "relate", "chunk", "embed", "build", "evaluate"} {
		raw, readErr := os.ReadFile(filepath.Join(base, step, "manifest.json"))
		require.NoError(t, readErr)
		manifests[step] = raw
	}
	opts := RunOptions{ParserTable: parse.Default(), OCRCapture: capture}
	_, err = ReadProofRecordedRun(t.Context(), base, "20990101", opts, manifests)
	require.NoError(t, err)
	require.NoError(t, os.Truncate(filepath.Join(base, "snapshot", member), bound+1))
	_, err = ReadProofRecordedRun(t.Context(), base, "20990101", opts, manifests)
	require.Equal(t, "binding", ProofFailureCode(err))
	require.ErrorContains(t, errors.Unwrap(err), "size")
}

func TestProofCustody_OCRMemberWithoutReaderBoundFails(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	work := fixture(t)
	require.NoError(t, os.WriteFile("sources/frameworks-floors.yaml", []byte("baselines: []\n"), 0o600))
	require.NoError(t, testRun(t.Context(), "20990101", &bytes.Buffer{}))
	base, err := filepath.EvalSymlinks(filepath.Join(work, "20990101"))
	require.NoError(t, err)
	manifests := map[string][]byte{}
	for _, step := range []string{"snapshot", "parse", "relate", "chunk", "embed", "build", "evaluate"} {
		raw, readErr := os.ReadFile(filepath.Join(base, step, "manifest.json"))
		require.NoError(t, readErr)
		manifests[step] = raw
	}
	unbounded := &fakeCapture{limits: func(path string) (int64, bool) {
		if path == "ocr/selection.jsonl" {
			return 1 << 20, true
		}
		return 0, false
	}}
	_, err = ReadProofRecordedRun(t.Context(), base, "20990101", RunOptions{ParserTable: parse.Default(), OCRCapture: unbounded}, manifests)
	require.Equal(t, "binding", ProofFailureCode(err))
	require.ErrorContains(t, errors.Unwrap(err), "bound")
	_, err = ReadProofRecordedRun(t.Context(), base, "20990101", RunOptions{ParserTable: parse.Default(), OCRCapture: OCRCaptureFunc(nil)}, manifests)
	require.Equal(t, "binding", ProofFailureCode(err))
}
