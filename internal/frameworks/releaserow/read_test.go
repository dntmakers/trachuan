package releaserow

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRelease_RejectsWrongKindSchemaAndUnsealed(t *testing.T) {
	require.NoError(t, validateIdentity("frameworks", "20990101", 2, true))
	require.NoError(t, validateIdentity("frameworks", "20990101", 3, true))
	for _, tc := range []struct {
		kind, rel string
		schema    int
		sealed    bool
	}{
		{"law", "20990101", 2, true}, {"frameworks", "", 2, true},
		{"frameworks", "../20990101", 2, true}, {"frameworks", "20990101", 1, true},
		{"frameworks", "20990101", 4, true}, {"frameworks", "20990101", 0, true},
		{"frameworks", "20990101", 2, false},
	} {
		require.Error(t, validateIdentity(tc.kind, tc.rel, tc.schema, tc.sealed))
	}
}
