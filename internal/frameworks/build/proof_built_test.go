//go:build frameworksproof

package build

import (
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReadProofBuiltRun_RequiresCalibration(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	work, options := proofRunFixture(t, false)
	lock := holdRelease(t, work, proofRunRel)
	require.NoError(t, ProofRun(t.Context(), proofRunRel, lock, fakeEmbedder{}, fakeDatabase{}, options, unusedOpener))
	base, err := filepath.EvalSymlinks(filepath.Join(work, proofRunRel))
	require.NoError(t, err)
	_, err = ReadProofBuiltRun(t.Context(), base, proofRunRel, options)
	require.Equal(t, "build", ProofFailureCode(err))
	require.ErrorContains(t, err.(*proofError).cause, "uncalibrated")
}
