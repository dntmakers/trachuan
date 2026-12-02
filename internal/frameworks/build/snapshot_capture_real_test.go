package build_test

import (
	"runtime"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/ocr"
)

func TestSnapshotCapture_SelectionSwapRealVerifier(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	build.SelectionSwapWithVerifierForTest(t, (ocr.CaptureService{}).Verify)
}

func TestSnapshotFour_NonOCRAcceptanceRealVerifier(t *testing.T) {
	build.NonOCRSnapshotFourAcceptanceForTest(t, ocr.CaptureService{})
}
