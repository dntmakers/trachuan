//go:build frameworksproof

package build

import (
	"testing"

	"danny.vn/trachuan/internal/frameworks/downstream"
	"github.com/stretchr/testify/require"
)

func TestProofCustodyMemberSpec_DownstreamOutputsUseReaderLimit(t *testing.T) {
	for _, step := range []string{"build", "evaluate"} {
		for _, name := range []string{downstreamIdentityOutput, downstreamChangesOutput} {
			spec, err := proofCustodyMemberSpec(step, name, nil, nil, nil, nil)
			require.NoError(t, err, step+" "+name)
			require.EqualValues(t, downstream.MaxFileBytes, spec.maxSize, step+" "+name)
		}
	}
}
