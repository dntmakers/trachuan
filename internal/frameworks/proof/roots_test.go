//go:build frameworksproof

package proof

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

const testID = "0123456789abcdef0123456789abcdef"

func testRoots() Roots {
	return Roots{ID: testID, Releases: []string{"20990101", "20990102"}, Active: "20990103"}
}

func fixedRoots(r Roots) RootsFunc {
	return func(map[string]json.RawMessage) (Roots, error) { return r, nil }
}

func TestProof_ManifestRoots(t *testing.T) {
	roots := testRoots()
	for _, key := range []string{
		"proof/" + testID + "/input/holdout.json",
		"proof/" + testID + "/freeze/manifest.json",
		"proof/spent/" + testID + ".json",
		"20990101/snapshot/manifest.json",
		"20990102/.run-mode",
		"release-inputs/frameworks-20990103/manifest.sigstore.json",
	} {
		require.NoError(t, roots.Check(key), key)
	}
	for _, key := range []string{
		"",
		"/proof/" + testID + "/input/holdout.json",
		"proof//" + testID + "/input",
		"proof/" + testID + "/input/",
		"proof/" + testID + "/./input/holdout.json",
		"proof/" + testID + "/input/../holdout.json",
		"proof/" + testID + `\input`,
		"proof/" + testID + "/input/h\u00f6ldout.json",
		"proof/" + testID + "/input/\x00",
		"proof/" + testID,
		"proof/fedcba9876543210fedcba9876543210/input/holdout.json",
		"proof/spent/fedcba9876543210fedcba9876543210.json",
		"proof/spent/" + testID + ".json/extra",
		"release-inputs/frameworks-20990101/manifest.json",
		"release-inputs/frameworks-20990103",
		"20990199/snapshot/manifest.json",
		"20990101",
		"PROOF/" + testID + "/input/holdout.json",
	} {
		require.Equal(t, CodeUnsafePath, Code(roots.Check(key)), key)
	}
	member := Member{Size: 1, SHA256: memberOf([]byte("a")).SHA256}
	for name, r := range map[string]Record{
		"own manifest":    {ID: testID, Stage: "freeze", Outputs: map[string]Member{"proof/" + testID + "/freeze/manifest.json": member}},
		"foreign output":  {ID: testID, Stage: "freeze", Outputs: map[string]Member{"proof/" + testID + "/run/pools.jsonl": member}},
		"output as input": {ID: testID, Stage: "freeze", Inputs: map[string]Member{"proof/" + testID + "/freeze/other.json": member}},
		"case alias": {ID: testID, Stage: "freeze", Inputs: map[string]Member{
			"proof/" + testID + "/input/a.json": member,
			"proof/" + testID + "/INPUT/a.json": member,
		}},
	} {
		raw, err := EncodeRecord(r)
		require.NoError(t, err, name)
		_, err = DecodeRecord(raw, testID, "freeze", nil, fixedRoots(roots))
		require.Equal(t, CodeUnsafePath, Code(err), name)
	}
	work := proofWork(t)
	data := map[string][]byte{"pools.jsonl": []byte("{}\n")}
	require.Equal(t, CodeUnsafePath, Code(Publish(t.Context(), work, Record{ID: testID, Stage: "run", Inputs: map[string]Member{"20990101/.run-mode": member}}, roots, map[string][]byte{"manifest.json": []byte("{}")})))
	require.Equal(t, CodeUnsafePath, Code(Publish(t.Context(), work, Record{ID: testID, Stage: "run", Inputs: map[string]Member{"20990199/.run-mode": member}}, roots, data)))
	require.NoError(t, Publish(t.Context(), work, Record{ID: testID, Stage: "run", Inputs: map[string]Member{"20990101/.run-mode": member}}, roots, data))
	r, _, err := ReadRecord(t.Context(), work, testID, "run", nil, fixedRoots(roots), 1<<20)
	require.NoError(t, err)
	require.Equal(t, map[string]Member{"proof/" + testID + "/run/pools.jsonl": memberOf(data["pools.jsonl"])}, r.Outputs)
	outside := filepath.Join(t.TempDir(), "outside")
	require.NoError(t, os.WriteFile(outside, []byte("a"), 0o600))
	require.NoError(t, os.Symlink(outside, filepath.Join(work, "proof", testID, "input", "linked.json")))
	_, err = BindFile(t.Context(), work, "proof/"+testID+"/input/linked.json")
	require.Equal(t, CodeUnsafePath, Code(err))
	require.NoError(t, os.Mkdir(filepath.Join(work, "proof", testID, "real"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(work, "proof", testID, "real", "a.json"), []byte("a"), 0o600))
	require.NoError(t, os.Symlink(filepath.Join(work, "proof", testID, "real"), filepath.Join(work, "proof", testID, "alias")))
	_, err = BindFile(t.Context(), work, "proof/"+testID+"/alias/a.json")
	require.Equal(t, CodeUnsafePath, Code(err))
	require.NoError(t, os.Link(filepath.Join(work, "proof", testID, "real", "a.json"), filepath.Join(work, "proof", testID, "real", "b.json")))
	_, err = BindFile(t.Context(), work, "proof/"+testID+"/real/a.json")
	require.Equal(t, CodeUnsafePath, Code(err))
}

func proofWork(t *testing.T) string {
	t.Helper()
	work, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.Chmod(work, 0o700))
	require.NoError(t, os.MkdirAll(filepath.Join(work, "proof", testID, "input"), 0o700))
	require.NoError(t, os.Chmod(filepath.Join(work, "proof"), 0o700))
	return work
}
