//go:build frameworksproof

package proofdb

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestIdentity_RejectsInvalidInputs(t *testing.T) {
	id := "0123456789abcdef0123456789abcdef"
	attempt := "fedcba9876543210fedcba9876543210"
	for _, tc := range []struct{ work, proof, release, attempt string }{
		{"relative", id, "20990101", attempt},
		{"/invented/\xff", id, "20990101", attempt},
		{"/invented/../work", id, "20990101", attempt},
		{"/invented/work", "0123456789ABCDEF0123456789ABCDEF", "20990101", attempt},
		{"/invented/work", id, "../20990101", attempt},
		{"/invented/work", id, "20990101", "invalid"},
	} {
		_, err := newEntry(tc.work, tc.proof, tc.release, tc.attempt, 0)
		require.Error(t, err)
	}
}

func TestIdentity_UsesFreshNonce(t *testing.T) {
	id := "0123456789abcdef0123456789abcdef"
	first, err := newEntry("/invented/work", id, "20990101", id, 0)
	require.NoError(t, err)
	second, err := newEntry("/invented/work", id, "20990101", id, 0)
	require.NoError(t, err)
	require.Equal(t, first.Name, second.Name)
	require.NotEqual(t, first.Marker, second.Marker)
}

func TestIdentity_BindsAllInputs(t *testing.T) {
	id := "0123456789abcdef0123456789abcdef"
	attempt := "fedcba9876543210fedcba9876543210"
	entry, err := newEntry("/invented/work", id, "20990101", attempt, 7)
	require.NoError(t, err)
	require.Equal(t, "frameworks_proof_"+id+"_7", entry.Name)
	for _, other := range []struct {
		work, proof, release, attempt string
		slot                          uint32
	}{
		{"/invented/other", id, "20990101", attempt, 7},
		{"/invented/work", "1123456789abcdef0123456789abcdef", "20990101", attempt, 7},
		{"/invented/work", id, "20990102", attempt, 7},
		{"/invented/work", id, "20990101", "aedcba9876543210fedcba9876543210", 7},
		{"/invented/work", id, "20990101", attempt, 8},
	} {
		changed, changedErr := entryWithNonce(other.work, other.proof, other.release, other.attempt, other.slot, entry.Nonce)
		require.NoError(t, changedErr)
		if changed.Name == entry.Name {
			require.NotEqual(t, entry.Marker, changed.Marker)
		}
	}
}

func TestIdentity_ValidatesClusterAsSignedInt64(t *testing.T) {
	for _, id := range []string{"1", "7468734563419820032", "-1", "-7468734563419820032", "9223372036854775807", "-9223372036854775808"} {
		require.True(t, validCluster(id), id)
	}
	for _, id := range []string{"", "0", "-0", "+1", "01", "-01", " 1", "1 ", "9223372036854775808", "-9223372036854775809", "18446744073709551615", "1e3", "0x1"} {
		require.False(t, validCluster(id), id)
	}
}
