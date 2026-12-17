package build

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"github.com/stretchr/testify/require"
)

func appendProofMode(data []byte) []byte {
	trimmed := bytes.TrimSpace(data)
	result := bytes.Clone(trimmed[:len(trimmed)-1])
	return append(result, []byte(`,"proof_mode":"proof-retrieval-2"}`)...)
}

func TestProofMode_RecordBindings(t *testing.T) {
	work := fixture(t)
	ordinary := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}, projectDownstream: syntheticDownstreamProjector, inspectRestored: syntheticRestoredInspector}
	proof := ordinary
	proof.modeOverride = "proof-retrieval-2\n"
	for _, item := range []struct {
		rel  string
		opts RunOptions
	}{{"20990101", ordinary}, {"20990102", proof}} {
		require.NoError(t, RunWithOptions(t.Context(), item.rel, io.Discard, fakeEmbedder{}, fakeDatabase{}, item.opts))
	}
	ordinaryBase := filepath.Join(work, "20990101")
	proofBase := filepath.Join(work, "20990102")
	ordinaryData, err := os.ReadFile(filepath.Join(ordinaryBase, "build", "build.json"))
	require.NoError(t, err)
	proofData, err := os.ReadFile(filepath.Join(proofBase, "build", "build.json"))
	require.NoError(t, err)
	for _, tc := range []struct {
		name, base string
		data       []byte
		valid      bool
	}{
		{"ordinary unchanged", ordinaryBase, ordinaryData, true},
		{"proof unchanged", proofBase, proofData, true},
		{"proof copied to ordinary", ordinaryBase, proofData, false},
		{"ordinary copied to proof", proofBase, ordinaryData, false},
		{"key added to ordinary", ordinaryBase, appendProofMode(ordinaryData), false},
		{"proof key removed", proofBase, bytes.Replace(proofData, []byte(`,"proof_mode":"proof-retrieval-2"`), nil, 1), false},
		{"proof value changed", proofBase, bytes.Replace(proofData, []byte(`"proof-retrieval-2"`), []byte(`"other"`), 1), false},
		{"proof value null", proofBase, bytes.Replace(proofData, []byte(`"proof-retrieval-2"`), []byte(`null`), 1), false},
		{"proof duplicate", proofBase, appendProofMode(proofData), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manifestPath := filepath.Join(tc.base, "build", "manifest.json")
			original, readErr := os.ReadFile(manifestPath)
			require.NoError(t, readErr)
			var step manifest
			require.NoError(t, json.Unmarshal(original, &step))
			step.Outputs["build.json"] = digest(tc.data)
			raw, marshalErr := json.Marshal(step)
			require.NoError(t, marshalErr)
			require.NoError(t, os.WriteFile(filepath.Join(tc.base, "build", "build.json"), tc.data, 0600))
			require.NoError(t, os.WriteFile(manifestPath, raw, 0600))
			frozen, readErr := readSnapshotParseInputs(tc.base, parse.Default())
			require.NoError(t, readErr)
			_, readErr = storedBuildRecipe(tc.base, frozen)
			if tc.valid {
				require.NoError(t, readErr)
			} else {
				require.Error(t, readErr, fmt.Sprint(tc.name))
			}
			require.NoError(t, os.WriteFile(manifestPath, original, 0600))
			data := ordinaryData
			if tc.base == proofBase {
				data = proofData
			}
			require.NoError(t, os.WriteFile(filepath.Join(tc.base, "build", "build.json"), data, 0600))
		})
	}
	ordinaryFrozen, err := readSnapshotParseInputs(ordinaryBase, parse.Default())
	require.NoError(t, err)
	ordinaryFrozen.manifest.Inputs[runModeFile] = nil
	_, err = storedBuildRecipe(ordinaryBase, ordinaryFrozen)
	require.Error(t, err)
	frozen, err := readSnapshotParseInputs(proofBase, parse.Default())
	require.NoError(t, err)
	frozen.outputs[runModeFile] = digest([]byte("unknown\n"))
	_, err = storedBuildRecipe(proofBase, frozen)
	require.Error(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(proofBase, "snapshot", ".run-mode"), []byte(trialMode), 0600))
	frozen, err = readSnapshotParseInputs(proofBase, parse.Default())
	require.NoError(t, err)
	_, err = storedBuildRecipe(proofBase, frozen)
	require.Error(t, err)
}

func TestProofMode_BuildRecordIsBound(t *testing.T) {
	work := fixture(t)
	opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}, modeOverride: "proof-retrieval-2\n", projectDownstream: syntheticDownstreamProjector, inspectRestored: syntheticRestoredInspector}
	require.NoError(t, RunWithOptions(t.Context(), "20990101", io.Discard, fakeEmbedder{}, fakeDatabase{}, opts))
	data, err := os.ReadFile(filepath.Join(work, "20990101", "build", "build.json"))
	require.NoError(t, err)
	var record map[string]any
	require.NoError(t, json.Unmarshal(data, &record))
	require.Equal(t, "proof-retrieval-2", record["proof_mode"])
}
