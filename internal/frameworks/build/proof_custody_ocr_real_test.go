//go:build frameworksproof

package build_test

import (
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/ocr"
)

func TestProofCustody_OCRMemberUsesReaderBound(t *testing.T) {
	build.ProofOCRMemberReaderBoundForTest(t, ocr.CaptureService{}.MemberLimit)
}
