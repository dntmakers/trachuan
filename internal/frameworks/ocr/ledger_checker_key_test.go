package ocr

import (
	"danny.vn/trachuan/internal/frameworks/registry"
	"testing"
)

func testCapRegistry(cap registry.OCRCap) *registry.Registry {
	return &registry.Registry{OCRCaps: []registry.OCRCap{cap}, Frameworks: []registry.Framework{{Code: cap.Code, Version: cap.Version, Files: []registry.File{{SHA256: cap.SourceSHA256, Format: "pdf"}}}}}
}

func fakeCheckerKey(terms string) checkerKey {
	return checkerKey{VisionManifest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Recipe: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Terms: terms}
}

func TestCheckerKey_BindsAllBundleInputs(t *testing.T) {
	a := checkerKey{VisionManifest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Recipe: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Terms: "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"}
	first, err := a.digest()
	if err != nil {
		t.Fatal(err)
	}
	for _, other := range []checkerKey{{VisionManifest: "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd", Recipe: a.Recipe, Terms: a.Terms}, {VisionManifest: a.VisionManifest, Recipe: "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd", Terms: a.Terms}, {VisionManifest: a.VisionManifest, Recipe: a.Recipe, Terms: "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"}} {
		got, err := other.digest()
		if err != nil || got == first {
			t.Fatalf("key=%v digest=%q error=%v", other, got, err)
		}
	}
	if _, testErr := (checkerKey{}).digest(); testErr == nil {
		t.Fatal("accepted invalid bundle key")
	}
}
