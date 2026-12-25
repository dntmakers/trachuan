//go:build frameworksproof

package proof

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

func TestOpenFrozenLocked_MatchesOpenFrozenAndLeavesLocksToCaller(t *testing.T) {
	f := newFreezeFixture(t)
	f.freeze(t)
	want, opened, err := OpenFrozen(t.Context(), f.env, VerifyOptions{SnapshotOnly: true})
	require.NoError(t, err)
	opened.Close()

	locks, err := LockProof(f.work, testID)
	require.NoError(t, err)
	defer locks.Close()
	got, err := OpenFrozenLocked(t.Context(), f.env, VerifyOptions{SnapshotOnly: true}, locks)
	require.NoError(t, err)
	require.Equal(t, want, got)
	for _, rel := range want.ReferencedReleases() {
		require.True(t, locks.Held(rel))
	}

	require.NoError(t, os.Mkdir(filepath.Join(f.work, f.pools[0].Trial, "build"), 0o700))
	_, err = OpenFrozenLocked(t.Context(), f.env, VerifyOptions{SnapshotOnly: true}, locks)
	require.Equal(t, CodeInputChanged, Code(err))
	require.NotNil(t, locks.ProofLock())
	_, err = LockProof(f.work, testID)
	require.Equal(t, CodeLocked, Code(err))
}

func TestOpenFrozenLocked_RefusesLocksOfAnotherProof(t *testing.T) {
	f := newFreezeFixture(t)
	f.freeze(t)
	check := func(t *testing.T, locks *Locks) {
		t.Helper()
		_, err := OpenFrozenLocked(t.Context(), f.env, VerifyOptions{SnapshotOnly: true}, locks)
		require.Equal(t, CodeInternal, Code(err))
	}
	t.Run("nil", func(t *testing.T) { check(t, nil) })
	t.Run("closed", func(t *testing.T) {
		locks, err := LockProof(f.work, testID)
		require.NoError(t, err)
		locks.Close()
		require.Nil(t, locks.ProofLock())
		check(t, locks)
	})
	t.Run("other proof", func(t *testing.T) {
		other := "fedcba9876543210fedcba9876543210"
		require.NoError(t, os.MkdirAll(filepath.Join(f.work, "proof", other), 0o700))
		locks, err := LockProof(f.work, other)
		require.NoError(t, err)
		defer locks.Close()
		check(t, locks)
	})
	t.Run("other work root", func(t *testing.T) {
		work := filepath.Join(f.root, "other-work")
		require.NoError(t, os.MkdirAll(filepath.Join(work, "proof", testID), 0o700))
		require.NoError(t, os.Chmod(work, 0o700))
		locks, err := LockProof(work, testID)
		require.NoError(t, err)
		defer locks.Close()
		check(t, locks)
	})
	t.Run("replaced lock file", func(t *testing.T) {
		locks, err := LockProof(f.work, testID)
		require.NoError(t, err)
		defer locks.Close()
		path := filepath.Join(f.work, "proof", testID, ".lock")
		require.NoError(t, os.Remove(path))
		require.NoError(t, os.WriteFile(path, nil, 0o600))
		check(t, locks)
	})
}

func TestOpenFrozenLocked_ChecksTheHeldLockFile(t *testing.T) {
	f := newFreezeFixture(t)
	f.freeze(t)
	path := filepath.Join(f.work, "proof", testID, ".lock")
	alias := filepath.Join(f.root, "invented-lock")
	for _, tc := range []struct {
		name            string
		change, restore func(*testing.T, *Locks)
		want            string
	}{
		{"mode", func(t *testing.T, _ *Locks) { require.NoError(t, os.Chmod(path, 0o644)) }, func(t *testing.T, _ *Locks) { require.NoError(t, os.Chmod(path, 0o600)) }, CodeUnsafePath},
		{"second link", func(t *testing.T, _ *Locks) { require.NoError(t, os.Link(path, alias)) }, func(t *testing.T, _ *Locks) { require.NoError(t, os.Remove(alias)) }, CodeUnsafePath},
		{"symlink", func(t *testing.T, _ *Locks) {
			require.NoError(t, os.Rename(path, alias))
			require.NoError(t, os.Symlink(alias, path))
		}, func(t *testing.T, _ *Locks) { require.NoError(t, os.Rename(alias, path)) }, CodeUnsafePath},
		{"directory", func(t *testing.T, _ *Locks) {
			require.NoError(t, os.Rename(path, alias))
			require.NoError(t, os.Mkdir(path, 0o700))
		}, func(t *testing.T, _ *Locks) {
			require.NoError(t, os.Remove(path))
			require.NoError(t, os.Rename(alias, path))
		}, CodeUnsafePath},
		{"held elsewhere", func(t *testing.T, locks *Locks) {
			other, err := os.OpenFile(path, os.O_RDWR, 0)
			require.NoError(t, err)
			locks.files = append([]*os.File{other}, locks.files...)
		}, func(*testing.T, *Locks) {}, CodeLocked},
	} {
		t.Run(tc.name, func(t *testing.T) {
			locks, err := LockProof(f.work, testID)
			require.NoError(t, err)
			defer locks.Close()
			tc.change(t, locks)
			_, err = OpenFrozenLocked(t.Context(), f.env, VerifyOptions{SnapshotOnly: true}, locks)
			tc.restore(t, locks)
			require.Equal(t, tc.want, Code(err))
		})
	}
	t.Run("released descriptor is locked again", func(t *testing.T) {
		locks, err := LockProof(f.work, testID)
		require.NoError(t, err)
		defer locks.Close()
		require.NoError(t, unix.Flock(int(locks.ProofLock().Fd()), unix.LOCK_UN))
		_, err = OpenFrozenLocked(t.Context(), f.env, VerifyOptions{SnapshotOnly: true}, locks)
		require.NoError(t, err)
		_, err = LockProof(f.work, testID)
		require.Equal(t, CodeLocked, Code(err))
	})
}

func TestPolicyRules_RequiresPoolsGate(t *testing.T) {
	gates := PolicyRules().RequiredGates
	require.Contains(t, gates, "pools")
	require.True(t, slices.IsSorted(gates))
}
