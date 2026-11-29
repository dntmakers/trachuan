package build

import (
	"context"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"github.com/stretchr/testify/require"
)

func TestCaptureSnapshot_RequiresSelection(t *testing.T) {
	dir := t.TempDir()
	capture := OCRCaptureFunc(func(context.Context, []byte, parse.Table, string, string, func(context.Context, []byte) (int, error)) ([]CapturedFile, error) {
		return nil, nil
	})
	require.Error(t, captureSnapshot(context.Background(), dir, "", nil, nil, capture, nil, newStagedOutputs(dir)))
}
