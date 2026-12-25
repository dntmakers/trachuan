//go:build frameworksproof

package proofdb

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	stagebuild "danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/internal/frameworks/proof"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

const (
	heldID  = "0123456789abcdef0123456789abcdef"
	otherID = "fedcba9876543210fedcba9876543210"
)

func heldWork(t *testing.T) (string, stagebuild.Config) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("private filesystem ACL checks require Darwin")
	}
	work, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.Chmod(work, 0700))
	for _, id := range []string{heldID, otherID} {
		require.NoError(t, os.MkdirAll(filepath.Join(work, "proof", id), 0700))
	}
	return work, stagebuild.Config{BuilderURL: canonicalBuilder(t, "postgres://invented:secret@127.0.0.1:25433/postgres")}
}

func lockHeld(t *testing.T, work, id string) *proof.Locks {
	t.Helper()
	locks, err := proof.LockProof(work, id)
	require.NoError(t, err)
	t.Cleanup(locks.Close)
	return locks
}

func requireLocked(t *testing.T, work string) {
	t.Helper()
	other, err := proof.LockProof(work, heldID)
	if other != nil {
		other.Close()
	}
	require.Equal(t, proof.CodeLocked, proof.Code(err))
}

func TestAcquireHeld_CleanCloseThenLocksCloseReleases(t *testing.T) {
	work, cfg := heldWork(t)
	locks := lockHeld(t, work, heldID)
	session, err := AcquireHeld(t.Context(), work, heldID, cfg, locks.ProofLock())
	require.NoError(t, err)
	requireLocked(t, work)
	require.NoError(t, session.Close())
	requireLocked(t, work)
	second, err := AcquireHeld(t.Context(), work, heldID, cfg, locks.ProofLock())
	require.NoError(t, err)
	require.NoError(t, second.Close())
	locks.Close()
	again, err := proof.LockProof(work, heldID)
	require.NoError(t, err)
	again.Close()
}

func TestAcquireHeld_FailedCloserKeepsLockAfterLocksClose(t *testing.T) {
	work, cfg := heldWork(t)
	locks := lockHeld(t, work, heldID)
	session, err := AcquireHeld(t.Context(), work, heldID, cfg, locks.ProofLock())
	require.NoError(t, err)
	session.closerFailed = true
	require.ErrorIs(t, session.Close(), ErrCleanup)
	locks.Close()
	runtime.GC()
	runtime.GC()
	requireLocked(t, work)
}

func TestAcquireHeld_RefusesInvalidLock(t *testing.T) {
	for _, name := range []string{"nil", "closed", "other proof", "other file", "replaced", "missing"} {
		t.Run(name, func(t *testing.T) {
			work, cfg := heldWork(t)
			path := filepath.Join(work, "proof", heldID, ".lock")
			var held *os.File
			switch name {
			case "closed":
				locks := lockHeld(t, work, heldID)
				held = locks.ProofLock()
				locks.Close()
			case "other proof":
				held = lockHeld(t, work, otherID).ProofLock()
			case "other file":
				lockHeld(t, work, heldID).Close()
				file, err := os.OpenFile(filepath.Join(work, "invented"), os.O_CREATE|os.O_RDWR, 0600)
				require.NoError(t, err)
				t.Cleanup(func() { _ = file.Close() })
				held = file
			case "replaced":
				held = lockHeld(t, work, heldID).ProofLock()
				require.NoError(t, os.Remove(path))
				require.NoError(t, os.WriteFile(path, nil, 0600))
			case "missing":
				held = lockHeld(t, work, heldID).ProofLock()
				require.NoError(t, os.Remove(path))
			}
			session, err := AcquireHeld(t.Context(), work, heldID, cfg, held)
			require.Nil(t, session)
			require.Equal(t, proof.CodeInternal, proof.Code(err))
			require.NoDirExists(t, filepath.Join(work, "proof", heldID, "cleanup"))
			if name == "missing" {
				require.NoFileExists(t, path)
			}
		})
	}
}

func TestAcquireHeld_RefusesLockHeldElsewhere(t *testing.T) {
	work, cfg := heldWork(t)
	lockHeld(t, work, heldID)
	file, err := os.OpenFile(filepath.Join(work, "proof", heldID, ".lock"), os.O_RDWR, 0)
	require.NoError(t, err)
	defer func() { require.NoError(t, file.Close()) }()
	_, err = AcquireHeld(t.Context(), work, heldID, cfg, file)
	require.ErrorIs(t, err, ErrLocked)
	require.Equal(t, proof.CodeLocked, proof.Code(err))
}

func TestAcquireHeld_FailureLeavesLockWithCaller(t *testing.T) {
	work, cfg := heldWork(t)
	locks := lockHeld(t, work, heldID)
	remote := stagebuild.Config{BuilderURL: canonicalBuilder(t, "postgres://invented:secret@example.invalid:5432/postgres")}
	_, err := AcquireHeld(t.Context(), work, heldID, remote, locks.ProofLock())
	require.Equal(t, proof.CodeBinding, proof.Code(err))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = AcquireHeld(ctx, work, heldID, cfg, locks.ProofLock())
	require.Equal(t, proof.CodeCancelled, proof.Code(err))
	cleanup := filepath.Join(work, "proof", heldID, "cleanup")
	require.NoError(t, os.Mkdir(cleanup, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(cleanup, "next"), []byte("invented"), 0600))
	_, err = AcquireHeld(t.Context(), work, heldID, cfg, locks.ProofLock())
	require.Equal(t, proof.CodeCleanup, proof.Code(err))
	_, err = locks.ProofLock().Stat()
	require.NoError(t, err)
	requireLocked(t, work)
	locks.Close()
	again, err := proof.LockProof(work, heldID)
	require.NoError(t, err)
	again.Close()
}

func TestAcquire_UnsafeLockFile(t *testing.T) {
	for _, name := range []string{"symlink", "dangling symlink", "directory", "pipe", "hard link", "mode"} {
		t.Run(name, func(t *testing.T) {
			work, cfg := heldWork(t)
			path, alias := filepath.Join(work, "proof", heldID, ".lock"), filepath.Join(work, "invented")
			locks := lockHeld(t, work, heldID)
			switch name {
			case "symlink":
				require.NoError(t, os.Rename(path, alias))
				require.NoError(t, os.Symlink(alias, path))
			case "dangling symlink":
				require.NoError(t, os.Remove(path))
				require.NoError(t, os.Symlink(alias, path))
			case "directory":
				require.NoError(t, os.Remove(path))
				require.NoError(t, os.Mkdir(path, 0700))
			case "pipe":
				require.NoError(t, os.Remove(path))
				require.NoError(t, unix.Mkfifo(path, 0600))
			case "hard link":
				require.NoError(t, os.Link(path, alias))
			case "mode":
				require.NoError(t, os.Chmod(path, 0644))
			}
			for operation, acquire := range map[string]func() (*Session, error){
				"Acquire":     func() (*Session, error) { return Acquire(t.Context(), work, heldID, cfg) },
				"AcquireHeld": func() (*Session, error) { return AcquireHeld(t.Context(), work, heldID, cfg, locks.ProofLock()) },
			} {
				session, err := acquire()
				require.Nil(t, session, operation)
				require.Equal(t, proof.CodeUnsafePath, proof.Code(err), operation)
			}
			require.NoDirExists(t, filepath.Join(work, "proof", heldID, "cleanup"))
			if name == "dangling symlink" {
				require.NoFileExists(t, alias)
			}
		})
	}
}

func TestSentinels_CarryProofCodes(t *testing.T) {
	require.Equal(t, proof.CodeCleanup, proof.Code(ErrCleanup))
	require.Equal(t, proof.CodeLocked, proof.Code(ErrLocked))
	require.Equal(t, proof.CodeBinding, proof.Code(ErrBinding))
	require.Equal(t, "cleanup", ErrCleanup.Error())
	require.Equal(t, "locked", ErrLocked.Error())
	require.Equal(t, "binding", ErrBinding.Error())
}

func TestResources_OpenPoolWithRefusesClosedResources(t *testing.T) {
	var resources Resources
	require.NoError(t, resources.close())
	pool, err := resources.OpenPoolWith(t.Context(), PoolSettings{MaxConns: 1})
	require.Nil(t, pool)
	require.ErrorIs(t, err, ErrCleanup)
}
