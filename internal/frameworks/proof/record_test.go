//go:build frameworksproof

package proof

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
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
	locks, err := LockProof(work, testID)
	require.NoError(t, err)
	defer locks.Close()
	r := Record{ID: testID, Stage: "check", Inputs: map[string]Member{}}
	files := map[string][]byte{"verdict.json": []byte(`{"pass":false}`)}
	require.NoError(t, Publish(t.Context(), locks, r, roots, files))
	stage := filepath.Join(work, "proof", testID, "check")
	info, err := os.Stat(stage)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o700), info.Mode().Perm())
	info, err = os.Stat(filepath.Join(stage, "verdict.json"))
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	require.ErrorIs(t, Publish(t.Context(), locks, r, roots, files), errPublished)
	vr, err := ReadRecord(t.Context(), locks, testID, "check", nil, fixedRoots(roots), 1<<20)
	require.NoError(t, err)
	stored, err := os.ReadFile(filepath.Join(stage, "manifest.json"))
	require.NoError(t, err)
	require.Equal(t, stored, vr.Raw)
	require.NoError(t, os.WriteFile(filepath.Join(stage, "verdict.json"), []byte(`{"pass":true}`), 0o600))
	_, err = ReadRecord(t.Context(), locks, testID, "check", nil, fixedRoots(roots), 1<<20)
	require.Equal(t, CodeInputChanged, Code(err))
	require.NoError(t, os.WriteFile(filepath.Join(stage, "verdict.json"), files["verdict.json"], 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(stage, "extra.json"), []byte(`{}`), 0o600))
	_, err = ReadRecord(t.Context(), locks, testID, "check", nil, fixedRoots(roots), 1<<20)
	require.Equal(t, CodeInputChanged, Code(err))
	require.NoError(t, os.Remove(filepath.Join(stage, "extra.json")))
	_, err = ReadRecord(t.Context(), locks, testID, "check", nil, fixedRoots(roots), 10)
	require.Equal(t, CodeInputChanged, Code(err))
}

func TestProofRecord_VerifiesInputsAndStreamsMembers(t *testing.T) {
	work := proofWork(t)
	roots := testRoots()
	inKey := "proof/" + testID + "/input/note.json"
	inData := []byte(`{"ok":true}`)
	writePrivate(t, filepath.Join(work, inKey), inData)
	outKey := "proof/" + testID + "/run/pools.jsonl"
	outData := []byte(`{"pool":"base"}` + "\n")
	locks, err := LockProof(work, testID)
	require.NoError(t, err)
	defer locks.Close()
	r := Record{ID: testID, Stage: "run", Inputs: map[string]Member{inKey: memberOf(inData)}}
	require.NoError(t, Publish(t.Context(), locks, r, roots, map[string][]byte{"pools.jsonl": outData}))
	vr, err := ReadRecord(t.Context(), locks, testID, "run", nil, fixedRoots(roots), 1<<20)
	require.NoError(t, err)
	gotIn, err := vr.ReadInput(inKey, 1024)
	require.NoError(t, err)
	require.Equal(t, inData, gotIn)
	gotOut, err := vr.ReadOutput(outKey, 1024)
	require.NoError(t, err)
	require.Equal(t, outData, gotOut)
	reader, err := vr.OpenOutput(outKey)
	require.NoError(t, err)
	streamed, err := io.ReadAll(reader)
	require.NoError(t, err)
	require.NoError(t, reader.Close())
	require.Equal(t, outData, streamed)
	require.NoError(t, os.WriteFile(filepath.Join(work, outKey), []byte(`{"pool":"base"}`+"\nextra"), 0o600))
	reader, err = vr.OpenOutput(outKey)
	require.NoError(t, err)
	_, err = io.ReadAll(reader)
	require.Equal(t, CodeInputChanged, Code(err))
	_ = reader.Close()
	sameLen := []byte(`{"pool":"fake"}` + "\n")
	require.Equal(t, len(outData), len(sameLen))
	require.NoError(t, os.WriteFile(filepath.Join(work, outKey), sameLen, 0o600))
	reader, err = vr.OpenOutput(outKey)
	require.NoError(t, err)
	buf := make([]byte, len(sameLen))
	_, readErr := io.ReadFull(reader, buf)
	closeErr := reader.Close()
	require.True(t, Code(readErr) == CodeInputChanged || Code(closeErr) == CodeInputChanged)
	require.Equal(t, CodeInputChanged, Code(closeErr))
	reader, err = vr.OpenOutput(outKey)
	require.NoError(t, err)
	var decoded map[string]string
	decErr := json.NewDecoder(reader).Decode(&decoded)
	closeErr = reader.Close()
	require.True(t, Code(decErr) == CodeInputChanged || Code(closeErr) == CodeInputChanged)
	require.Equal(t, CodeInputChanged, Code(closeErr))
	require.NoError(t, os.WriteFile(filepath.Join(work, outKey), outData[:3], 0o600))
	reader, err = vr.OpenOutput(outKey)
	require.NoError(t, err)
	_, err = io.ReadAll(reader)
	require.Equal(t, CodeInputChanged, Code(err))
	_ = reader.Close()
	require.NoError(t, os.WriteFile(filepath.Join(work, outKey), outData, 0o600))
	reader, err = vr.OpenOutput(outKey)
	require.NoError(t, err)
	partial := make([]byte, 2)
	_, err = io.ReadFull(reader, partial)
	require.NoError(t, err)
	require.Equal(t, CodeInputChanged, Code(reader.Close()))
	require.NoError(t, os.WriteFile(filepath.Join(work, inKey), []byte(`{"ok":false}`), 0o600))
	_, err = ReadRecord(t.Context(), locks, testID, "run", nil, fixedRoots(roots), 1<<20)
	require.Equal(t, CodeInputChanged, Code(err))
	require.NoError(t, os.Truncate(filepath.Join(work, inKey), 65<<20))
	_, err = ReadRecord(t.Context(), locks, testID, "run", nil, fixedRoots(roots), 1<<20)
	require.Equal(t, CodeInputChanged, Code(err))
	require.NoError(t, os.Remove(filepath.Join(work, inKey)))
	_, err = ReadRecord(t.Context(), locks, testID, "run", nil, fixedRoots(roots), 1<<20)
	require.Equal(t, CodeInputChanged, Code(err))
}

func TestProofPublish_RequiresLockAndWithdrawsOnSyncFailure(t *testing.T) {
	work := proofWork(t)
	roots := testRoots()
	r := Record{ID: testID, Stage: "check", Inputs: map[string]Member{}}
	files := map[string][]byte{"verdict.json": []byte(`{"pass":true}`)}
	require.Equal(t, CodeLocked, Code(Publish(t.Context(), nil, r, roots, files)))
	otherID := "fedcba9876543210fedcba9876543210"
	require.NoError(t, os.MkdirAll(filepath.Join(work, "proof", otherID), 0o700))
	otherLock, err := LockProof(work, otherID)
	require.NoError(t, err)
	require.Equal(t, CodeLocked, Code(Publish(t.Context(), otherLock, r, roots, files)))
	otherLock.Close()
	locks, err := LockProof(work, testID)
	require.NoError(t, err)
	locks.syncParent = func(int) error { return unix.EIO }
	err = Publish(t.Context(), locks, r, roots, files)
	require.Equal(t, CodeIO, Code(err))
	_, err = ReadRecord(t.Context(), locks, testID, "check", nil, fixedRoots(roots), 1<<20)
	require.Error(t, err)
	locks.withdrawStage = func(int, string) error { return unix.EIO }
	err = Publish(t.Context(), locks, r, roots, files)
	require.Equal(t, CodeIO, Code(err))
	require.FileExists(t, filepath.Join(work, "proof", testID, "check", "manifest.json"))
	_, err = ReadRecord(t.Context(), locks, testID, "check", nil, fixedRoots(roots), 1<<20)
	require.Equal(t, CodeInputChanged, Code(err))
	locks.syncParent = nil
	err = Publish(t.Context(), locks, r, roots, files)
	require.Equal(t, CodeIO, Code(err))
	_, err = ReadRecord(t.Context(), locks, testID, "check", nil, fixedRoots(roots), 1<<20)
	require.Equal(t, CodeInputChanged, Code(err))
	locks.withdrawStage = nil
	require.NoError(t, Publish(t.Context(), locks, r, roots, files))
	vr, err := ReadRecord(t.Context(), locks, testID, "check", nil, fixedRoots(roots), 1<<20)
	require.NoError(t, err)
	got, err := vr.ReadOutput("proof/"+testID+"/check/verdict.json", 1024)
	require.NoError(t, err)
	require.Equal(t, files["verdict.json"], got)
	locks.Close()
	require.Equal(t, CodeLocked, Code(Publish(t.Context(), locks, Record{ID: testID, Stage: "run", Inputs: map[string]Member{}}, roots, nil)))
	work2 := proofWork(t)
	locks2, err := LockProof(work2, testID)
	require.NoError(t, err)
	defer locks2.Close()
	syncCalls := 0
	locks2.syncParent = func(fd int) error {
		syncCalls++
		if syncCalls == 1 {
			return unix.EIO
		}
		return unix.Fsync(fd)
	}
	locks2.withdrawStage = func(int, string) error { return unix.EIO }
	err = Publish(t.Context(), locks2, r, roots, files)
	require.Equal(t, CodeIO, Code(err))
	_, err = ReadRecord(t.Context(), locks2, testID, "check", nil, fixedRoots(roots), 1<<20)
	require.Equal(t, CodeInputChanged, Code(err))
	locks2.withdrawStage = nil
	require.NoError(t, Publish(t.Context(), locks2, r, roots, files))
	vr2, err := ReadRecord(t.Context(), locks2, testID, "check", nil, fixedRoots(roots), 1<<20)
	require.NoError(t, err)
	got2, err := vr2.ReadOutput("proof/"+testID+"/check/verdict.json", 1024)
	require.NoError(t, err)
	require.Equal(t, files["verdict.json"], got2)
}

func TestProofPublish_CommitPointFailureKeepsUnsettledMarker(t *testing.T) {
	roots := testRoots()
	r := Record{ID: testID, Stage: "check", Inputs: map[string]Member{}}
	files := map[string][]byte{"verdict.json": []byte(`{"pass":true}`)}

	t.Run("commit sync fails then marker restored", func(t *testing.T) {
		work := proofWork(t)
		locks, err := LockProof(work, testID)
		require.NoError(t, err)
		defer locks.Close()
		errCommit := errors.New("commit sync failed")
		syncCalls := 0
		locks.syncParent = func(fd int) error {
			syncCalls++
			if syncCalls == 2 {
				return errCommit
			}
			return unix.Fsync(fd)
		}
		err = Publish(t.Context(), locks, r, roots, files)
		require.Equal(t, CodeIO, Code(err))
		require.ErrorIs(t, err, errCommit)
		require.FileExists(t, filepath.Join(work, "proof", testID, unsettledMarker("check")))
		_, err = ReadRecord(t.Context(), locks, testID, "check", nil, fixedRoots(roots), 1<<20)
		require.Equal(t, CodeInputChanged, Code(err))
		locks.syncParent = nil
		require.NoError(t, Publish(t.Context(), locks, r, roots, files))
	})

	t.Run("commit sync fails and marker recreation fails", func(t *testing.T) {
		work := proofWork(t)
		locks, err := LockProof(work, testID)
		require.NoError(t, err)
		defer locks.Close()
		errCommit := errors.New("commit sync failed")
		errRestore := errors.New("marker recreate failed")
		syncCalls := 0
		locks.syncParent = func(fd int) error {
			syncCalls++
			if syncCalls == 2 {
				return errCommit
			}
			return unix.Fsync(fd)
		}
		createCalls := 0
		locks.createMarker = func(fd int, name string, data []byte) error {
			createCalls++
			if createCalls == 2 {
				return errRestore
			}
			return writeSynced(fd, name, data)
		}
		err = Publish(t.Context(), locks, r, roots, files)
		require.Equal(t, CodeIO, Code(err))
		require.ErrorIs(t, err, errCommit)
		require.ErrorIs(t, err, errRestore)
		_, readErr := ReadRecord(t.Context(), locks, testID, "check", nil, fixedRoots(roots), 1<<20)
		require.Error(t, readErr)
	})

	t.Run("unlink fails then marker kept", func(t *testing.T) {
		work := proofWork(t)
		locks, err := LockProof(work, testID)
		require.NoError(t, err)
		defer locks.Close()
		errUnlink := errors.New("unlink failed")
		locks.unlinkMarker = func(int, string) error { return errUnlink }
		err = Publish(t.Context(), locks, r, roots, files)
		require.Equal(t, CodeIO, Code(err))
		require.ErrorIs(t, err, errUnlink)
		_, err = ReadRecord(t.Context(), locks, testID, "check", nil, fixedRoots(roots), 1<<20)
		require.Equal(t, CodeInputChanged, Code(err))
		locks.unlinkMarker = nil
		require.NoError(t, Publish(t.Context(), locks, r, roots, files))
	})

	t.Run("unlink fails and restore sync fails", func(t *testing.T) {
		work := proofWork(t)
		locks, err := LockProof(work, testID)
		require.NoError(t, err)
		defer locks.Close()
		errUnlink := errors.New("unlink failed")
		errRestore := errors.New("restore sync failed")
		locks.unlinkMarker = func(int, string) error { return errUnlink }
		syncCalls := 0
		locks.syncParent = func(fd int) error {
			syncCalls++
			if syncCalls == 2 {
				return errRestore
			}
			return unix.Fsync(fd)
		}
		err = Publish(t.Context(), locks, r, roots, files)
		require.Equal(t, CodeIO, Code(err))
		require.ErrorIs(t, err, errUnlink)
		require.ErrorIs(t, err, errRestore)
	})
}

func TestProofReadRecord_RequiresHeldProofLock(t *testing.T) {
	work := proofWork(t)
	roots := testRoots()
	locks, err := LockProof(work, testID)
	require.NoError(t, err)
	r := Record{ID: testID, Stage: "check", Inputs: map[string]Member{}}
	require.NoError(t, Publish(t.Context(), locks, r, roots, map[string][]byte{"verdict.json": []byte(`{"pass":true}`)}))
	vr, err := ReadRecord(t.Context(), locks, testID, "check", nil, fixedRoots(roots), 1<<20)
	require.NoError(t, err)
	outKey := "proof/" + testID + "/check/verdict.json"
	stream, err := vr.OpenOutput(outKey)
	require.NoError(t, err)
	fullStream, err := vr.OpenOutput(outKey)
	require.NoError(t, err)
	fullBuf := make([]byte, len(`{"pass":true}`))
	_, err = io.ReadFull(fullStream, fullBuf)
	require.NoError(t, err)
	_, err = ReadRecord(t.Context(), nil, testID, "check", nil, fixedRoots(roots), 1<<20)
	require.Equal(t, CodeLocked, Code(err))
	otherID := "fedcba9876543210fedcba9876543210"
	require.NoError(t, os.MkdirAll(filepath.Join(work, "proof", otherID), 0o700))
	otherLock, err := LockProof(work, otherID)
	require.NoError(t, err)
	defer otherLock.Close()
	_, err = ReadRecord(t.Context(), otherLock, testID, "check", nil, fixedRoots(roots), 1<<20)
	require.Equal(t, CodeLocked, Code(err))
	locks.Close()
	_, err = ReadRecord(t.Context(), locks, testID, "check", nil, fixedRoots(roots), 1<<20)
	require.Equal(t, CodeLocked, Code(err))
	_, err = vr.ReadOutput(outKey, 1024)
	require.Equal(t, CodeLocked, Code(err))
	_, err = vr.OpenOutput(outKey)
	require.Equal(t, CodeLocked, Code(err))
	_, err = stream.Read(make([]byte, 4))
	require.Equal(t, CodeLocked, Code(err))
	require.Equal(t, CodeLocked, Code(stream.Close()))
	require.Equal(t, CodeLocked, Code(fullStream.Close()))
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
