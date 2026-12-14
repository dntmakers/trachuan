package cli

import (
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"github.com/stretchr/testify/require"
)

func TestFrameworkBuildOptions_IncludesOCRCapture(t *testing.T) {
	options := newFrameworkBuildOptions(nil, parse.Default())
	require.NotNil(t, options.OCRCapture)
	require.NotNil(t, options.OCRPageCounter)
}
