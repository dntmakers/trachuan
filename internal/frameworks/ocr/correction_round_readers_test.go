package ocr

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (f *roundFixture) assertChainReadersFailClosed(t *testing.T, recheck ledgerRecord, digest string) {
	t.Helper()
	if _, err := liveCorrection(f.l, f.visionKey, hashLine(f.vision.Manifest), f.reg.Frameworks[0], f.reg.OCRProviderTerms, nil); err == nil || !strings.Contains(err.Error(), "correction chain is not supported") {
		t.Fatalf("selection accepted a correction chain: %v", err)
	}
	path, err := agentBundlePath(f.l, recheck)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := os.ReadFile(filepath.Join(path, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	out := privateOutput(t)
	sealedPath := filepath.Join(out, "ocr", "check", digest)
	if err = os.MkdirAll(sealedPath, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(sealedPath, "manifest.json"), manifest, 0600); err != nil {
		t.Fatal(err)
	}
	reader := sealedFileReader{root: out, bound: map[string]string{"ocr/check/" + digest + "/manifest.json": hashLine(manifest)}}
	state := sealedCorrectionState{source: sealedBundleSource{root: out, sealed: &reader}, vision: f.vision}
	if _, err = state.correctionInput(digest); err == nil || !strings.Contains(err.Error(), "correction chain is not supported") {
		t.Fatalf("replay accepted a correction chain: %v", err)
	}
}
