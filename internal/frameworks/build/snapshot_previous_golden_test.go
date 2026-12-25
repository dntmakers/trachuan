package build

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"github.com/stretchr/testify/require"
)

func TestSnapshotPreviousGolden_FrozenOnceWhenNeeded(t *testing.T) {
	for _, mode := range []string{"same", "different", "missing", "mismatch"} {
		t.Run(mode, func(t *testing.T) {
			fixture(t)
			source, work, err := prepare()
			require.NoError(t, err)
			pred := stagePredecessor(t, source, work, "20990101")
			current := "invented-current"
			old := "invented-previous"
			if mode == "same" {
				old = current
			}
			goldenInput(t, "golden.csv", current)
			goldenInput(t, "golden-review.yaml", goldenReview(digest([]byte(current))))
			hash := digest([]byte(old))
			pred.report, err = json.Marshal(previousReport{Rel: pred.rel, CaseFileSHA256: hash, Version: 1, QualityPass: true, Cases: []CaseResult{}})
			require.NoError(t, err)
			goldenInput(t, "previous-report.json", string(pred.report))
			if mode == "mismatch" {
				old = "incorrect"
			}
			prior := filepath.Join(work, pred.rel, "snapshot", "trachuan", "golden.csv")
			if mode != "missing" {
				require.NoError(t, os.MkdirAll(filepath.Dir(prior), 0700))
				require.NoError(t, os.WriteFile(prior, []byte(old), 0600))
			}
			calls := 0
			m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity))
			opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}, verifyPredecessor: fakePredecessorVerifier(t, pred.rel, m, pred.verifiedM, pred.verifiedB, &calls)}
			base := filepath.Join(work, "20990102")
			require.NoError(t, os.MkdirAll(base, 0700))
			req := DatabaseRequest{RunID: "invented", WorkDir: work, Rel: "20990102"}
			run := func() error {
				return testRunStep(t.Context(), base, "snapshot", req, source, io.Discard, nil, nil, opts)
			}
			require.NoError(t, run())
			snap, err := readSnapshotParseInputs(base, parse.Default())
			require.NoError(t, err)
			if mode == "different" || mode == "same" {
				path := filepath.Join(base, "snapshot", "manifest.json")
				original, readErr := os.ReadFile(path)
				require.NoError(t, readErr)
				goldPath := filepath.Join(base, "snapshot", previousGoldenInput)
				corrupt := []byte("wrong content")
				if mode == "same" {
					corrupt = []byte(current)
				}
				require.NoError(t, os.WriteFile(goldPath, corrupt, 0600))
				rebound := digest(corrupt)
				m := snap.manifest
				m.Inputs[previousGoldenInput] = &rebound
				m.Outputs[previousGoldenInput] = rebound
				raw, marshalErr := json.Marshal(m)
				require.NoError(t, marshalErr)
				require.NoError(t, os.WriteFile(path, raw, 0600))
				require.Error(t, run(), "accepted a rehashed unexpected previous CSV")
				require.NoError(t, os.WriteFile(path, original, 0600))
				if mode == "same" {
					require.NoError(t, os.Remove(goldPath))
				} else {
					require.NoError(t, os.WriteFile(goldPath, []byte(old), 0600))
				}
				snap, err = readSnapshotParseInputs(base, parse.Default())
				require.NoError(t, err)
			}
			if mode == "different" {
				require.Equal(t, hash, *snap.manifest.Inputs[previousGoldenInput])
				require.Equal(t, hash, snap.outputs[previousGoldenInput])
				require.NoError(t, os.Remove(prior))
				require.NoError(t, run())
				file := filepath.Join(base, "snapshot", previousGoldenInput)
				info, err := os.Stat(file)
				require.NoError(t, err)
				require.Equal(t, os.FileMode(0600), info.Mode().Perm())
				require.NoError(t, os.WriteFile(file, []byte("tampered"), 0600))
				require.Error(t, run())
			} else {
				require.NotContains(t, snap.manifest.Inputs, previousGoldenInput)
				require.NotContains(t, snap.outputs, previousGoldenInput)
				require.NoError(t, run())
			}
		})
	}
}
