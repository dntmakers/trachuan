package cli

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCorrectionImport_Usage(t *testing.T) {
	var out, errout bytes.Buffer
	status := runCorrectionImport(context.Background(), nil, &out, &errout)
	require.Equal(t, 2, status)
	require.Contains(t, errout.String(), "correction-import")
}
