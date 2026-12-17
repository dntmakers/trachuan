//go:build frameworksproof

package proof

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProofRecord_RejectsOpenJSON(t *testing.T) {
	digest := strings.Repeat("a", 64)
	valid := `{"id":"` + testID + `","inputs":{"20990101/.run-mode":{"sha256":"` + digest + `","size":1}},"outputs":{},"stage":"freeze","version":1}`
	_, err := DecodeRecord([]byte(valid), testID, "freeze", nil, fixedRoots(testRoots()))
	require.NoError(t, err)
	for name, raw := range map[string]string{
		"extra key":      strings.Replace(valid, `"version":1`, `"version":1,"extra":1`, 1),
		"missing key":    strings.Replace(valid, `,"outputs":{}`, ``, 1),
		"spacing":        strings.Replace(valid, `"outputs":{}`, `"outputs": {}`, 1),
		"duplicate":      strings.Replace(valid, `"version":1`, `"version":1,"version":1`, 1),
		"trailing":       valid + "\n",
		"trailing value": valid + "{}",
		"version float":  strings.Replace(valid, `"version":1`, `"version":1.0`, 1),
		"version two":    strings.Replace(valid, `"version":1`, `"version":2`, 1),
		"negative size":  strings.Replace(valid, `"size":1`, `"size":-1`, 1),
		"exponent size":  strings.Replace(valid, `"size":1`, `"size":1e2`, 1),
		"string size":    strings.Replace(valid, `"size":1`, `"size":"1"`, 1),
		"upper digest":   strings.Replace(valid, digest, strings.ToUpper(digest), 1),
		"member extra":   strings.Replace(valid, `"size":1}`, `"size":1,"x":1}`, 1),
		"wrong id":       strings.Replace(valid, testID, strings.Repeat("f", 32), 1),
		"wrong stage":    strings.Replace(valid, `"stage":"freeze"`, `"stage":"run"`, 1),
	} {
		_, err = DecodeRecord([]byte(raw), testID, "freeze", nil, fixedRoots(testRoots()))
		require.Equal(t, CodeInputChanged, Code(err), name)
	}
}

func TestProofRecord_PublishOnceAndVerify(t *testing.T) {
	work := proofWork(t)
	roots := testRoots()
	r := Record{ID: testID, Stage: "check", Inputs: map[string]Member{}}
	files := map[string][]byte{"verdict.json": []byte(`{"pass":false}`)}
	require.NoError(t, Publish(t.Context(), work, r, roots, files))
	stage := filepath.Join(work, "proof", testID, "check")
	info, err := os.Stat(stage)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o700), info.Mode().Perm())
	info, err = os.Stat(filepath.Join(stage, "verdict.json"))
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	require.ErrorIs(t, Publish(t.Context(), work, r, roots, files), errPublished)
	_, raw, err := ReadRecord(t.Context(), work, testID, "check", nil, fixedRoots(roots), 1<<20)
	require.NoError(t, err)
	stored, err := os.ReadFile(filepath.Join(stage, "manifest.json"))
	require.NoError(t, err)
	require.Equal(t, stored, raw)
	require.NoError(t, os.WriteFile(filepath.Join(stage, "verdict.json"), []byte(`{"pass":true}`), 0o600))
	_, _, err = ReadRecord(t.Context(), work, testID, "check", nil, fixedRoots(roots), 1<<20)
	require.Equal(t, CodeInputChanged, Code(err))
	require.NoError(t, os.WriteFile(filepath.Join(stage, "verdict.json"), files["verdict.json"], 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(stage, "extra.json"), []byte(`{}`), 0o600))
	_, _, err = ReadRecord(t.Context(), work, testID, "check", nil, fixedRoots(roots), 1<<20)
	require.Equal(t, CodeInputChanged, Code(err))
	require.NoError(t, os.Remove(filepath.Join(stage, "extra.json")))
	_, _, err = ReadRecord(t.Context(), work, testID, "check", nil, fixedRoots(roots), 10)
	require.Equal(t, CodeInputChanged, Code(err))
}

func TestProofLock_ExclusiveAndCleansStaging(t *testing.T) {
	work := proofWork(t)
	stale := filepath.Join(work, "proof", testID, ".tmp-run-0011223344556677")
	require.NoError(t, os.Mkdir(stale, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(stale, "pools.jsonl"), []byte("{}\n"), 0o600))
	locks, err := LockProof(work, testID)
	require.NoError(t, err)
	require.NoDirExists(t, stale)
	_, err = LockProof(work, testID)
	require.Equal(t, CodeLocked, Code(err))
	locks.Close()
	locks, err = LockProof(work, testID)
	require.NoError(t, err)
	locks.Close()
	require.NoError(t, os.Chmod(filepath.Join(work, "proof", testID), 0o755))
	_, err = LockProof(work, testID)
	require.Equal(t, CodeUnsafePath, Code(err))
}
