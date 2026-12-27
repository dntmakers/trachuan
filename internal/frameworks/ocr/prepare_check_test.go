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
	t.Parallel()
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
	t.Parallel()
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
	result, err := validateCheckResponse(testMessage(t, `{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false},{"page":2,"readable":true,"missing_text":false}],"findings":[{"page":1,"kind":"article_label","ocr":"invented","pdf":"private PDF text","note":"private note","affects_structure":"not_applicable"}]}`), pages)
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
	_, openAIRecipe, err := encodeOpenAICheckerRecipe()
	if err != nil {
		t.Fatal(err)
	}
	openAITerms, err := json.Marshal(reg.OCRProviderTerms[openAITermsID])
	if err != nil {
		t.Fatal(err)
	}
	wrongKey := checkerKey{VisionManifest: key.VisionManifest, Recipe: openAIRecipe, Terms: hashLine(openAITerms)}
	wrongFiles, err := buildCheckFiles(l, vision, cap, wrongKey, id)
	if err != nil {
		t.Fatal(err)
	}
	wrongDigest, err := wrongKey.digest()
	if err != nil {
		t.Fatal(err)
	}
	if err = publishCheckFiles(l, sequence, visionKey, wrongDigest, wrongFiles, reg.OCRProviderTerms, false); err == nil {
		t.Fatal("published Claude evidence under OpenAI key")
	}
	if err = l.Close(); err != nil {
		t.Fatal(err)
	}
	if err = prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, images, 2, 4640000, false, func() time.Time { return *now }, client); err != nil || *calls != 2 {
		t.Fatalf("reuse: calls=%d error=%v", *calls, err)
	}
	queuePath := filepath.Join(work, "ocr", "review", hashLine(manifestBytes)+".json")
	queue, err := os.ReadFile(queuePath)
	if err != nil {
		t.Fatalf("read review queue: %v", err)
	}
	expected, err := reviewQueue(waiverBinding{Code: cap.Code, Version: cap.Version, PDFSHA256: cap.SourceSHA256, CheckManifestSHA256: hashLine(manifestBytes)}, result.Findings)
	if err != nil || string(queue) != string(expected) {
		t.Fatalf("review queue mismatch: %s: %v", queue, err)
	}
	if strings.Contains(string(queue), "private") || !strings.Contains(string(queue), `"kind":"article_label"`) {
		t.Fatal("review queue leaked provider text or omitted finding")
	}
	for path, mode := range map[string]os.FileMode{queuePath: 0600, filepath.Dir(queuePath): 0700} {
		info, statErr := os.Stat(path)
		if statErr != nil || info.Mode().Perm() != mode {
			t.Fatalf("review mode %s: %v", path, statErr)
		}
	}
	stamp := time.Unix(1000000000, 0)
	if err = os.Chtimes(queuePath, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(queuePath)
	if err != nil {
		t.Fatal(err)
	}
	if err = prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, images, 2, 4640000, false, func() time.Time { return *now }, client); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(queuePath)
	if err != nil || !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) {
		t.Fatalf("queue rewritten: %v", err)
	}
	reused, err := os.ReadFile(queuePath)
	if err != nil || string(reused) != string(queue) {
		t.Fatalf("queue contents changed: %v", err)
	}
	if err = os.WriteFile(queuePath, []byte("different"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, images, 2, 4640000, false, func() time.Time { return *now }, client); err == nil {
		t.Fatal("different queue accepted")
	}
	if _, err = os.Stat(filepath.Join(work, "ocr", "check", checkKey, "manifest.json")); err != nil {
		t.Fatalf("check bundle lost after queue conflict: %v", err)
	}
	if err = os.Remove(queuePath); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(work, "ocr", "check", checkKey, "check.json"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, images, 2, 4640000, false, func() time.Time { return *now }, client); err != nil || *calls != 2 {
		t.Fatalf("corrupt check: calls=%d error=%v", *calls, err)
	}
}
