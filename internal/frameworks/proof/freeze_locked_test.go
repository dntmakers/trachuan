//go:build frameworksproof

package proof

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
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

func TestPolicyRules_RequiresPoolsGate(t *testing.T) {
	gates := PolicyRules().RequiredGates
	require.Contains(t, gates, "pools")
	require.True(t, slices.IsSorted(gates))
}
