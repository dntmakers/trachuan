//go:build frameworksproof

package proof

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

type commitCase struct {
	work  string
	locks *Locks
	roots Roots
	r     Record
	files map[string][]byte
}

func newCommitCase(t *testing.T) *commitCase {
	t.Helper()
	work := proofWork(t)
	locks, err := LockProof(work, testID)
	require.NoError(t, err)
	t.Cleanup(locks.Close)
	return &commitCase{
		work:  work,
		locks: locks,
		roots: testRoots(),
		r:     Record{ID: testID, Stage: "check", Inputs: map[string]Member{}},
		files: map[string][]byte{"verdict.json": []byte(`{"pass":true}`)},
	}
}

func (c *commitCase) read(t *testing.T) error {
	_, err := ReadRecord(t.Context(), c.locks, testID, "check", nil, fixedRoots(c.roots), 1<<20)
	return err
}

func (c *commitCase) recordPath() string {
	return filepath.Join(c.work, "proof", testID, ".committed-check")
}

func (c *commitCase) stagePath() string { return filepath.Join(c.work, "proof", testID, "check") }

func (c *commitCase) requireRepublished(t *testing.T) {
	t.Helper()
	c.locks.syncDir = nil
	c.locks.syncFile = nil
	require.NoError(t, Publish(t.Context(), c.locks, c.r, c.roots, c.files))
	vr, err := ReadRecord(t.Context(), c.locks, testID, "check", nil, fixedRoots(c.roots), 1<<20)
	require.NoError(t, err)
	got, err := vr.ReadOutput("proof/"+testID+"/check/verdict.json", 1024)
	require.NoError(t, err)
	require.Equal(t, c.files["verdict.json"], got)
}

func (c *commitCase) requireStageAbsent(t *testing.T) {
	t.Helper()
	err := c.read(t)
	require.Equal(t, CodeIO, Code(err))
	require.ErrorIs(t, err, unix.ENOENT)
}

func failNthSync(n int, failure error) func(int) error {
	calls := 0
	return func(fd int) error {
		calls++
		if calls == n {
			return failure
		}
		return unix.Fsync(fd)
	}
}

func TestProofPublish_WritesCommitRecord(t *testing.T) {
	c := newCommitCase(t)
	require.NoError(t, Publish(t.Context(), c.locks, c.r, c.roots, c.files))
	manifest, err := os.ReadFile(filepath.Join(c.stagePath(), "manifest.json"))
	require.NoError(t, err)
	sum := sha256.Sum256(manifest)
	record, err := os.ReadFile(c.recordPath())
	require.NoError(t, err)
	require.Equal(t, hex.EncodeToString(sum[:]), string(record))
	info, err := os.Lstat(c.recordPath())
	require.NoError(t, err)
	require.True(t, info.Mode().IsRegular())
	require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	require.NoError(t, c.read(t))
}

func TestProofPublish_StopAfterRenameLeavesStageUncommitted(t *testing.T) {
	c := newCommitCase(t)
	errSync := errors.New("stage sync failed")
	c.locks.syncDir = failNthSync(1, errSync)
	err := Publish(t.Context(), c.locks, c.r, c.roots, c.files)
	require.Equal(t, CodeIO, Code(err))
	require.ErrorIs(t, err, errSync)
	require.DirExists(t, c.stagePath())
	require.NoFileExists(t, c.recordPath())
	require.Equal(t, CodeInputChanged, Code(c.read(t)))
	c.requireRepublished(t)
}

func TestProofPublish_CrashBeforeRecordLeavesStageUncommitted(t *testing.T) {
	c := newCommitCase(t)
	require.NoError(t, Publish(t.Context(), c.locks, c.r, c.roots, c.files))
	require.NoError(t, os.Remove(c.recordPath()))
	require.Equal(t, CodeInputChanged, Code(c.read(t)))
	c.requireRepublished(t)
}

func TestProofPublish_RecordSyncFailureLeavesStageUncommitted(t *testing.T) {
	t.Run("record file sync", func(t *testing.T) {
		c := newCommitCase(t)
		errSync := errors.New("record sync failed")
		c.locks.syncFile = func(*os.File) error { return errSync }
		err := Publish(t.Context(), c.locks, c.r, c.roots, c.files)
		require.Equal(t, CodeIO, Code(err))
		require.ErrorIs(t, err, errSync)
		require.NoFileExists(t, c.recordPath())
		require.NoDirExists(t, c.stagePath())
		c.locks.syncFile = nil
		c.requireStageAbsent(t)
		c.requireRepublished(t)
	})
	t.Run("directory sync after record", func(t *testing.T) {
		c := newCommitCase(t)
		errSync := errors.New("record directory sync failed")
		c.locks.syncDir = failNthSync(2, errSync)
		err := Publish(t.Context(), c.locks, c.r, c.roots, c.files)
		require.Equal(t, CodeIO, Code(err))
		require.ErrorIs(t, err, errSync)
		require.NoFileExists(t, c.recordPath())
		require.NoDirExists(t, c.stagePath())
		c.locks.syncDir = nil
		c.requireStageAbsent(t)
		c.requireRepublished(t)
	})
	t.Run("cleanup directory sync fails too", func(t *testing.T) {
		c := newCommitCase(t)
		errFirst := errors.New("record directory sync failed")
		errCleanup := errors.New("cleanup directory sync failed")
		calls := 0
		c.locks.syncDir = func(fd int) error {
			calls++
			switch calls {
			case 2:
				return errFirst
			case 3:
				return errCleanup
			}
			return unix.Fsync(fd)
		}
		err := Publish(t.Context(), c.locks, c.r, c.roots, c.files)
		require.Equal(t, CodeIO, Code(err))
		require.ErrorIs(t, err, errFirst)
		require.ErrorIs(t, err, errCleanup)
		require.NoDirExists(t, c.stagePath())
		c.locks.syncDir = nil
		c.requireRepublished(t)
	})
	t.Run("record unlink fails", func(t *testing.T) {
		c := newCommitCase(t)
		errSync := errors.New("record directory sync failed")
		errUnlink := errors.New("record unlink failed")
		c.locks.syncDir = failNthSync(2, errSync)
		c.locks.unlink = func(fd int, name string, flags int) error {
			if name == commitRecordName("check") {
				return errUnlink
			}
			return unix.Unlinkat(fd, name, flags)
		}
		err := Publish(t.Context(), c.locks, c.r, c.roots, c.files)
		require.Equal(t, CodeIO, Code(err))
		require.ErrorIs(t, err, errSync)
		require.ErrorIs(t, err, errUnlink)
		require.NoDirExists(t, c.stagePath())
		c.locks.syncDir = nil
		c.requireStageAbsent(t)
		c.locks.unlink = nil
		c.requireRepublished(t)
	})
	t.Run("record create fails", func(t *testing.T) {
		c := newCommitCase(t)
		c.locks.syncDir = func(fd int) error {
			require.NoError(t, os.WriteFile(c.recordPath(), []byte("x"), 0o600))
			c.locks.syncDir = nil
			return unix.Fsync(fd)
		}
		err := Publish(t.Context(), c.locks, c.r, c.roots, c.files)
		require.Equal(t, CodeIO, Code(err))
		require.ErrorIs(t, err, unix.EEXIST)
		require.NoFileExists(t, c.recordPath())
		require.NoDirExists(t, c.stagePath())
		c.requireRepublished(t)
	})
	t.Run("record create and unlink fail", func(t *testing.T) {
		c := newCommitCase(t)
		errUnlink := errors.New("record unlink failed")
		c.locks.unlink = func(fd int, name string, flags int) error {
			if name == commitRecordName("check") {
				return errUnlink
			}
			return unix.Unlinkat(fd, name, flags)
		}
		c.locks.syncDir = func(fd int) error {
			require.NoError(t, os.WriteFile(c.recordPath(), []byte("x"), 0o600))
			c.locks.syncDir = nil
			return unix.Fsync(fd)
		}
		err := Publish(t.Context(), c.locks, c.r, c.roots, c.files)
		require.Equal(t, CodeIO, Code(err))
		require.ErrorIs(t, err, unix.EEXIST)
		require.ErrorIs(t, err, errUnlink)
		require.NoDirExists(t, c.stagePath())
		c.locks.unlink = nil
		c.requireRepublished(t)
	})
}

func TestProofPublish_ManifestIOErrorKeepsCommittedStage(t *testing.T) {
	c := newCommitCase(t)
	require.NoError(t, Publish(t.Context(), c.locks, c.r, c.roots, c.files))
	errStat := errors.New("manifest fstat failed")
	c.locks.validatePrivate = func(file *os.File) error {
		if file.Name() == "proof stage manifest" {
			return fail(CodeIO, errStat)
		}
		return validatePrivateRegular(file)
	}
	err := Publish(t.Context(), c.locks, c.r, c.roots, c.files)
	require.Equal(t, CodeIO, Code(err))
	require.ErrorIs(t, err, errStat)
	require.DirExists(t, c.stagePath())
	require.FileExists(t, c.recordPath())
	c.locks.validatePrivate = nil
	require.NoError(t, c.read(t))
}

func TestProofReadRecord_RefusesInvalidCommitRecord(t *testing.T) {
	t.Run("wrong hash", func(t *testing.T) {
		c := newCommitCase(t)
		require.NoError(t, Publish(t.Context(), c.locks, c.r, c.roots, c.files))
		require.NoError(t, os.WriteFile(c.recordPath(), []byte(strings.Repeat("a", 64)), 0o600))
		require.Equal(t, CodeInputChanged, Code(c.read(t)))
		c.requireRepublished(t)
	})
	t.Run("trailing newline", func(t *testing.T) {
		c := newCommitCase(t)
		require.NoError(t, Publish(t.Context(), c.locks, c.r, c.roots, c.files))
		record, err := os.ReadFile(c.recordPath())
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(c.recordPath(), append(record, '\n'), 0o600))
		require.Equal(t, CodeInputChanged, Code(c.read(t)))
		c.requireRepublished(t)
	})
	t.Run("symlink", func(t *testing.T) {
		c := newCommitCase(t)
		require.NoError(t, Publish(t.Context(), c.locks, c.r, c.roots, c.files))
		record, err := os.ReadFile(c.recordPath())
		require.NoError(t, err)
		target := filepath.Join(c.work, "proof", testID, "record-target")
		require.NoError(t, os.WriteFile(target, record, 0o600))
		require.NoError(t, os.Remove(c.recordPath()))
		require.NoError(t, os.Symlink(target, c.recordPath()))
		require.Equal(t, CodeUnsafePath, Code(c.read(t)))
		c.requireRepublished(t)
		info, err := os.Lstat(c.recordPath())
		require.NoError(t, err)
		require.True(t, info.Mode().IsRegular())
	})
	t.Run("not private", func(t *testing.T) {
		c := newCommitCase(t)
		require.NoError(t, Publish(t.Context(), c.locks, c.r, c.roots, c.files))
		require.NoError(t, os.Chmod(c.recordPath(), 0o644))
		require.Equal(t, CodeUnsafePath, Code(c.read(t)))
		c.requireRepublished(t)
	})
}

func TestProofReadRecord_RefusesWhenCommitSyncFails(t *testing.T) {
	c := newCommitCase(t)
	require.NoError(t, Publish(t.Context(), c.locks, c.r, c.roots, c.files))
	errSync := errors.New("reader sync failed")
	c.locks.syncFile = func(*os.File) error { return errSync }
	err := c.read(t)
	require.Equal(t, CodeIO, Code(err))
	require.ErrorIs(t, err, errSync)
	c.locks.syncFile = nil
	c.locks.syncDir = func(int) error { return errSync }
	err = c.read(t)
	require.Equal(t, CodeIO, Code(err))
	require.ErrorIs(t, err, errSync)
	c.locks.syncDir = nil
	require.NoError(t, c.read(t))
}

func TestProofPublish_WithdrawsUncommittedStageBeforePublishing(t *testing.T) {
	t.Run("stage without record", func(t *testing.T) {
		c := newCommitCase(t)
		require.NoError(t, Publish(t.Context(), c.locks, c.r, c.roots, map[string][]byte{"verdict.json": []byte(`{"pass":false}`)}))
		require.NoError(t, os.Remove(c.recordPath()))
		c.requireRepublished(t)
	})
	t.Run("record without stage", func(t *testing.T) {
		c := newCommitCase(t)
		require.NoError(t, os.WriteFile(c.recordPath(), []byte(strings.Repeat("b", 64)), 0o600))
		c.requireRepublished(t)
	})
	t.Run("withdrawal sync fails", func(t *testing.T) {
		c := newCommitCase(t)
		require.NoError(t, Publish(t.Context(), c.locks, c.r, c.roots, c.files))
		require.NoError(t, os.Remove(c.recordPath()))
		errSync := errors.New("withdrawal sync failed")
		c.locks.syncDir = failNthSync(1, errSync)
		err := Publish(t.Context(), c.locks, c.r, c.roots, c.files)
		require.Equal(t, CodeIO, Code(err))
		require.ErrorIs(t, err, errSync)
		require.NoDirExists(t, c.stagePath())
		require.NoFileExists(t, c.recordPath())
		c.requireRepublished(t)
	})
	t.Run("unsafe manifest", func(t *testing.T) {
		c := newCommitCase(t)
		require.NoError(t, Publish(t.Context(), c.locks, c.r, c.roots, c.files))
		require.NoError(t, os.Chmod(filepath.Join(c.stagePath(), "manifest.json"), 0o644))
		c.requireRepublished(t)
	})
	t.Run("committed stage stays published", func(t *testing.T) {
		c := newCommitCase(t)
		require.NoError(t, Publish(t.Context(), c.locks, c.r, c.roots, c.files))
		require.ErrorIs(t, Publish(t.Context(), c.locks, c.r, c.roots, c.files), errPublished)
		require.NoError(t, c.read(t))
	})
}

func TestProofOpenFrozen_RefusesUncommittedFreeze(t *testing.T) {
	f := newFreezeFixture(t)
	f.freeze(t)
	record := filepath.Join(f.work, "proof", testID, ".committed-freeze")
	require.FileExists(t, record)
	require.NoError(t, os.Remove(record))
	_, _, err := OpenFrozen(t.Context(), f.env, VerifyOptions{SnapshotOnly: true})
	require.Equal(t, CodeInputChanged, Code(err))
}
