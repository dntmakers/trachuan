package build_test

import (
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/ocr"
)

func TestSnapshotCapture_SelectionSwapRealVerifier(t *testing.T) {
	build.SelectionSwapWithVerifierForTest(t, (ocr.CaptureService{}).Verify)
}
