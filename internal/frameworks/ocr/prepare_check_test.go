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

func TestPrepareCheck_MissingLeavesVerifiedVision(t *testing.T) {
	managed, work, reg, cap, client, calls, now := prepareVisionFixture(t)
	err := prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, prepareVisionImages(t), 2, 0, false, func() time.Time { return *now }, client)
	if err == nil || !strings.Contains(err.Error(), "checker reservation exceeds cap") {
		t.Fatalf("missing check: %v", err)
	}
	if *calls != 2 {
		t.Fatalf("Vision calls: %d", *calls)
	}
	l, err := openLedgerWithContext(context.Background(), managed, work, func() time.Time { return *now })
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	if err = verifyVisionBundle(l, filepath.Base(onlyVisionBundle(t, work)), reg.OCRProviderTerms); err != nil {
		t.Fatal(err)
	}
}

func TestPrepareCheck_ReusesVerifiedBundle(t *testing.T) {
	managed, work, reg, cap, client, calls, now := prepareVisionFixture(t)
	images := prepareVisionImages(t)
	if err := prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, images, 2, 0, false, func() time.Time { return *now }, client); err == nil || !strings.Contains(err.Error(), "checker reservation exceeds cap") {
		t.Fatalf("prepare Vision: %v", err)
	}
	visionKey := filepath.Base(onlyVisionBundle(t, work))
	l, err := openLedgerWithContext(context.Background(), managed, work, func() time.Time { return *now })
	if err != nil {
		t.Fatal(err)
	}
	vision, err := readBundle(work, "vision", visionKey)
	if err != nil {
		t.Fatal(err)
	}
	terms, err := json.Marshal(reg.OCRProviderTerms[claudeTermsID])
	if err != nil {
		t.Fatal(err)
	}
	recipe, digest, err := encodeCheckerRecipe()
	if err != nil {
		t.Fatal(err)
	}
	key := checkerKey{VisionManifest: hashLine(vision.Manifest), Recipe: digest, Terms: hashLine(terms)}
	checkKey, err := key.digest()
	if err != nil {
		t.Fatal(err)
	}
	pages := []Page{{Image: images[0], Text: "invented"}, {Image: images[1], Text: "invented"}}
	receipt, err := makeCountReceipt(l, cap, pages, key, 123)
	if err != nil {
		t.Fatal(err)
	}
	id, err := testBegin(l, "claude", cap, claudeTermsID, key.Terms, *now, 4640000, pageIdentity{CheckKey: checkKey, InputDigest: hashReceipt(receipt)})
	if err != nil {
		t.Fatal(err)
	}
	if err = testPaidSend(withLedgerScope(context.Background(), l, cap, id), "checker", claudeTermsID, key.Terms, *now); err != nil {
		t.Fatal(err)
	}
	result, err := validateCheckResponse(testMessage(t, `{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false},{"page":2,"readable":true,"missing_text":false}],"findings":[]}`), pages)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = saveCheckEvidence(l, id, key, receipt, pages, ClaudeUsage{Input: 123, Output: 45, Final: true}, &result, "", *now); err != nil {
		t.Fatal(err)
	}
	if err = l.complete(id, 123, 45, *now); err != nil {
		t.Fatal(err)
	}
	evidence, err := os.ReadFile(filepath.Join(work, "ocr", "calls", id+".json"))
	if err != nil {
		t.Fatal(err)
	}
	ref := func(data []byte) fileReference { return fileReference{SHA256: hashLine(data), Size: int64(len(data))} }
	manifest := checkManifest{SchemaVersion: 1, Code: cap.Code, Version: cap.Version, PDFSHA256: cap.SourceSHA256, VisionManifestSHA256: key.VisionManifest, Recipe: ref(recipe), TermsID: claudeTermsID, TermsSHA256: key.Terms, Ledger: ledgerPrefix{LedgerID: l.id, Sequence: int64(len(l.records) - 1), SHA256: l.head}, Evidence: ref(evidence)}
	manifestBytes, _, err := encodeCheckManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	sequence, err := l.beginWriteSequence()
	if err != nil {
		t.Fatal(err)
	}
	if err = sequence.publishBundle("check", checkKey, map[string][]byte{"manifest.json": manifestBytes, "recipe.json": recipe, "check.json": evidence}); err != nil {
		t.Fatal(err)
	}
	if _, err = proofCheck(l, visionKey, checkKey, reg.OCRProviderTerms); err != nil {
		t.Fatal(err)
	}
	if err = l.Close(); err != nil {
		t.Fatal(err)
	}
	if err = prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, images, 2, 4640000, false, func() time.Time { return *now }, client); err != nil || *calls != 2 {
		t.Fatalf("reuse: calls=%d error=%v", *calls, err)
	}
	if err = os.WriteFile(filepath.Join(work, "ocr", "check", checkKey, "check.json"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, images, 2, 4640000, false, func() time.Time { return *now }, client); err == nil || !strings.Contains(err.Error(), "check not published") || *calls != 2 {
		t.Fatalf("corrupt check: calls=%d error=%v", *calls, err)
	}
}
