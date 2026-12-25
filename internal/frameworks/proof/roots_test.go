//go:build frameworksproof

package proof

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
	t.Run("filesystem", func(t *testing.T) {
		work := proofWork(t)
		locks, err := LockProof(work, testID)
		require.NoError(t, err)
		defer locks.Close()
		data := map[string][]byte{"pools.jsonl": []byte("{}\n")}
		require.Equal(t, CodeUnsafePath, Code(Publish(t.Context(), locks, Record{ID: testID, Stage: "run", Inputs: map[string]Member{"20990101/.run-mode": member}}, roots, map[string][]byte{"manifest.json": []byte("{}")})))
		require.Equal(t, CodeUnsafePath, Code(Publish(t.Context(), locks, Record{ID: testID, Stage: "run", Inputs: map[string]Member{"20990199/.run-mode": member}}, roots, data)))
		writePrivate(t, filepath.Join(work, "20990101", ".run-mode"), []byte("a"))
		require.NoError(t, Publish(t.Context(), locks, Record{ID: testID, Stage: "run", Inputs: map[string]Member{"20990101/.run-mode": member}}, roots, data))
		vr, err := ReadRecord(t.Context(), locks, testID, "run", nil, fixedRoots(roots), 1<<20)
		require.NoError(t, err)
		require.Equal(t, map[string]Member{"proof/" + testID + "/run/pools.jsonl": memberOf(data["pools.jsonl"])}, vr.Record.Outputs)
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
	})
}

func proofWork(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	work, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.Chmod(work, 0o700))
	require.NoError(t, os.MkdirAll(filepath.Join(work, "proof", testID, "input"), 0o700))
	require.NoError(t, os.Chmod(filepath.Join(work, "proof"), 0o700))
	return work
}

func TestProofCustody_ExactModeSyncAndACL(t *testing.T) {
	work := proofWork(t)
	file := filepath.Join(work, "proof", testID, "input", "sample.json")
	writePrivate(t, file, []byte("{}"))
	key := "proof/" + testID + "/input/sample.json"
	_, err := BindFile(t.Context(), work, key)
	require.NoError(t, err)
	for _, perm := range []os.FileMode{0o640, 0o400, 0o604} {
		require.NoError(t, os.Chmod(file, perm))
		_, err = BindFile(t.Context(), work, key)
		require.Equal(t, CodeUnsafePath, Code(err), "file mode %o", perm)
	}
	require.NoError(t, os.Chmod(file, 0o600))
	dir := filepath.Join(work, "proof", testID, "input")
	for _, perm := range []os.FileMode{0o750, 0o500} {
		require.NoError(t, os.Chmod(dir, perm))
		_, err = BindFile(t.Context(), work, key)
		require.Equal(t, CodeUnsafePath, Code(err), "dir mode %o", perm)
	}
	require.NoError(t, os.Chmod(dir, 0o700))
	syncMarker := filepath.Join(dir, ".dropbox")
	writePrivate(t, syncMarker, []byte{})
	_, err = BindFile(t.Context(), work, key)
	require.Equal(t, CodeUnsafePath, Code(err))
	require.NoError(t, os.Remove(syncMarker))
	if runtime.GOOS == "darwin" {
		out, aclErr := exec.Command("/bin/chmod", "+a", "everyone allow read", file).CombinedOutput()
		require.NoError(t, aclErr, string(out))
		_, err = BindFile(t.Context(), work, key)
		require.Equal(t, CodeUnsafePath, Code(err))
		out, aclErr = exec.Command("/bin/chmod", "-N", file).CombinedOutput()
		require.NoError(t, aclErr, string(out))
		_, err = BindFile(t.Context(), work, key)
		require.NoError(t, err)
	}
}
