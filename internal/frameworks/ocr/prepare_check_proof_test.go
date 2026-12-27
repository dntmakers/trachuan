package ocr

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPublishCheck_ProofFailureRetiresNothing(t *testing.T) {
	t.Parallel()
	managed, work, reg, cap, client, _, now := prepareVisionFixture(t)
	fake := &fakeCheckTransport{}
	client.http.Transport = fake
	images := prepareVisionImages(t)
	clock := func() time.Time { return *now }
	if err := prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, images, 2, 4640000, false, clock, client); err != nil {
		t.Fatal(err)
	}
	visionKey := filepath.Base(onlyVisionBundle(t, work))
	checks, err := os.ReadDir(filepath.Join(work, "ocr", "check"))
	if err != nil || len(checks) != 1 {
		t.Fatalf("checks: %v %v", checks, err)
	}
	keyDigest := checks[0].Name()
	l, err := openLedgerWithContext(context.Background(), managed, work, clock)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	vision, err := readBundle(work, "vision", visionKey)
	if err != nil {
		t.Fatal(err)
	}
	terms, err := json.Marshal(reg.OCRProviderTerms[claudeTermsID])
	if err != nil {
		t.Fatal(err)
	}
	_, recipe, err := encodeCheckerRecipe()
	if err != nil {
		t.Fatal(err)
	}
	key := checkerKey{VisionManifest: hashLine(vision.Manifest), Recipe: recipe, Terms: hashLine(terms)}
	id, err := successfulCheckAttempt(l, cap, key)
	if err != nil {
		t.Fatal(err)
	}
	files, err := buildCheckFiles(l, vision, cap, key, id)
	if err != nil {
		t.Fatal(err)
	}
	var evidence checkEvidence
	if err = json.Unmarshal(files["check.json"], &evidence); err != nil {
		t.Fatal(err)
	}
	evidence.Usage.Input++
	files["check.json"], err = json.Marshal(evidence)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := decodeCheckManifest(files["manifest.json"])
	if err != nil {
		t.Fatal(err)
	}
	manifest.Evidence = fileReference{SHA256: hashLine(files["check.json"]), Size: int64(len(files["check.json"]))}
	files["manifest.json"], _, err = encodeCheckManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	seq, err := l.beginWriteSequence()
	if err != nil {
		t.Fatal(err)
	}
	if err = publishCheckFiles(l, seq, visionKey, keyDigest, files, reg.OCRProviderTerms, true); err == nil || !strings.Contains(err.Error(), "checker proof mismatch") {
		t.Fatalf("proof rejection: %v", err)
	}
	if _, err = os.Stat(filepath.Join(work, "ocr", "check", keyDigest)); err != nil {
		t.Fatalf("retired live bundle: %v", err)
	}
	if _, err = os.Stat(filepath.Join(work, "ocr", "retired")); !os.IsNotExist(err) {
		t.Fatalf("unexpected retirement: %v", err)
	}
}
