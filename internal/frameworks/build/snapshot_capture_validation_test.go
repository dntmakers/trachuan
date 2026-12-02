package build

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCaptureSnapshot_RequiresSelection(t *testing.T) {
	dir := t.TempDir()
	capture := OCRCaptureFunc(func(context.Context, OCRCaptureRequest) ([]CapturedFile, error) {
		return nil, nil
	})
	require.Error(t, captureSnapshot(context.Background(), OCRCaptureRequest{Output: dir, Selection: 1}, capture, newStagedOutputs(dir)))
}
