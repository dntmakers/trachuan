package cli

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFrameworkBuildOptions_IncludesOCRCapture(t *testing.T) {
	options := newFrameworkBuildOptions(nil)
	require.NotNil(t, options.OCRCapture)
	require.NotNil(t, options.OCRPageCounter)
}
