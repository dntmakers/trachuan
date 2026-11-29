package build

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCaptureSnapshot_RequiresSelection(t *testing.T) {
	dir := t.TempDir()
	capture := OCRCaptureFunc(func(context.Context, []byte, string, string, func(context.Context, []byte) (int, error)) ([]CapturedFile, error) {
		return nil, nil
	})
	require.Error(t, captureSnapshot(context.Background(), dir, "", nil, capture, nil, newStagedOutputs(dir)))
}
