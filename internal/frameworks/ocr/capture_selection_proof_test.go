package ocr

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/releaseverify"
)

func TestCaptureSelection_VerifiedBundles(t *testing.T) {
	s, work, v, files := testBundleStore(t)
	l := s.ledger
	pdf := []byte("synthetic PDF")
	v.PDFSHA256 = hashLine(pdf)
	visionRecipe, visionDigest, recipeErr := encodeVisionRecipe()
	if recipeErr != nil {
		t.Fatal(recipeErr)
	}
	v.Recipe = fileReference{SHA256: visionDigest, Size: int64(len(visionRecipe))}
	files["recipe.json"] = visionRecipe
	visionTerms := registry.OCRTerms{Provider: "google-vision", AccountProfile: "google-vision-trachuan", Operations: []registry.OCROperation{{Origin: "https://vision.googleapis.com", Method: "POST", Path: "/v1/images:annotate"}}, Payload: "synthetic", TrainingUse: "none", Retention: "synthetic", Exceptions: "synthetic", TermsURLs: []string{"https://cloud.google.com/vision"}, ReadOn: "2026-11-27", ApprovedOn: "2026-11-28", ReviewUntil: "2026-12-01"}
	visionTermsBytes, err := json.Marshal(visionTerms)
	if err != nil {
		t.Fatal(err)
	}
	v.TermsID = "vision-terms"
	v.TermsSHA256 = hashLine(visionTermsBytes)
	visionKey, err := (visionBundleKey{Code: v.Code, Version: v.Version, PDF: v.PDFSHA256, Recipe: v.Recipe.SHA256, Terms: v.TermsSHA256}).digest()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	cap := registry.OCRCap{Code: v.Code, Version: v.Version, SourceSHA256: v.PDFSHA256, ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	visionID, err := testBegin(l, "vision", cap, v.TermsID, v.TermsSHA256, now, 4_640_000, pageIdentity{Bundle: visionKey, Page: 1, Image: v.Images[0].SHA256})
	if err != nil {
		t.Fatal(err)
	}
	if err = testPaidSend(withLedgerScope(context.Background(), l, cap, visionID), "vision", v.TermsID, v.TermsSHA256, now); err != nil {
		t.Fatal(err)
	}
	attempts, err := l.attempts()
	if err != nil {
		t.Fatal(err)
	}
	if err = savePage(l, attempts[visionID].record, "synthetic", now); err != nil {
		t.Fatal(err)
	}
	visionHead, err := json.Marshal(l.records[len(l.records)-1])
	if err != nil {
		t.Fatal(err)
	}
	v.Ledger = ledgerPrefix{LedgerID: l.id, Sequence: int64(len(l.records) - 1), SHA256: hashLine(visionHead)}
	files["manifest.json"], _, recipeErr = encodeVisionManifest(v)
	if recipeErr != nil {
		t.Fatal(recipeErr)
	}
	if publishErr := s.publishBundle("vision", visionKey, files); publishErr != nil {
		t.Fatal(publishErr)
	}
	terms := registry.OCRTerms{Provider: "claude", AccountProfile: "claude-commercial-standard", Operations: []registry.OCROperation{{Origin: "https://api.anthropic.com", Method: "POST", Path: "/v1/messages"}, {Origin: "https://api.anthropic.com", Method: "POST", Path: "/v1/messages/count_tokens"}}, Payload: "synthetic", TrainingUse: "none", Retention: "synthetic", Exceptions: "synthetic", TermsURLs: []string{"https://www.anthropic.com"}, ReadOn: "2026-11-27", ApprovedOn: "2026-11-28", ReviewUntil: "2026-12-01"}
	tb, err := json.Marshal(terms)
	if err != nil {
		t.Fatal(err)
	}
	termsDigest := hashLine(tb)
	recipe, _, recipeErr := encodeCheckerRecipe()
	if recipeErr != nil {
		t.Fatal(recipeErr)
	}
	key := checkerKey{VisionManifest: hashLine(files["manifest.json"]), Recipe: hashLine(recipe), Terms: termsDigest}
	keyDigest, err := key.digest()
	if err != nil {
		t.Fatal(err)
	}
	pages := []Page{{Image: files["images/1.jpg"], Text: "synthetic"}}
	receipt, err := makeCountReceipt(l, cap, pages, key, 123)
	if err != nil {
		t.Fatal(err)
	}
	id, err := testBegin(l, "claude", cap, "synthetic-terms", termsDigest, now, 4_640_000, pageIdentity{CheckKey: keyDigest, InputDigest: hashReceipt(receipt)})
	if err != nil {
		t.Fatal(err)
	}
	if err = testPaidSend(withLedgerScope(context.Background(), l, cap, id), "checker", "synthetic-terms", termsDigest, now); err != nil {
		t.Fatal(err)
	}
	result, err := validateCheckResponse(testMessage(t, `{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false}],"findings":[]}`), pages)
	if err != nil {
		t.Fatal(err)
	}
	_, err = saveCheckEvidence(l, id, key, receipt, pages, ClaudeUsage{Input: 123, Output: 45, Final: true}, &result, "", now)
	if err != nil {
		t.Fatal(err)
	}
	if err = l.complete(id, 123, 45, now); err != nil {
		t.Fatal(err)
	}
	evidence, err := os.ReadFile(filepath.Join(work, "ocr", "calls", id+".json"))
	if err != nil {
		t.Fatal(err)
	}
	head, err := json.Marshal(l.records[len(l.records)-1])
	if err != nil {
		t.Fatal(err)
	}
	ref := func(b []byte) fileReference { return fileReference{SHA256: hashLine(b), Size: int64(len(b))} }
	manifest := checkManifest{SchemaVersion: 1, Code: v.Code, Version: v.Version, PDFSHA256: v.PDFSHA256, VisionManifestSHA256: key.VisionManifest, Recipe: ref(recipe), TermsID: "synthetic-terms", TermsSHA256: termsDigest, Ledger: ledgerPrefix{LedgerID: l.id, Sequence: int64(len(l.records) - 1), SHA256: hashLine(head)}, Evidence: ref(evidence)}
	manifestBytes, _, err := encodeCheckManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.publishBundle("check", keyDigest, map[string][]byte{"manifest.json": manifestBytes, "recipe.json": recipe, "check.json": evidence}); err != nil {
		t.Fatal(err)
	}
	managed := l.lock.path
	if err = l.Close(); err != nil {
		t.Fatal(err)
	}
	reg := &registry.Registry{Frameworks: []registry.Framework{{Code: v.Code, Version: v.Version, Parser: "parser", OCR: &registry.OCR{Source: "source.pdf", VisionTerms: v.TermsID, CheckerTerms: "synthetic-terms"}, Files: []registry.File{{Path: "source.pdf", SHA256: hashLine(pdf), Size: int64(len(pdf))}}}}, OCRProviderTerms: map[string]registry.OCRTerms{v.TermsID: visionTerms, "synthetic-terms": terms}}
	options := &captureOptions{Managed: managed, Work: work}
	reader := func(registry.File) ([]byte, error) { return pdf, nil }
	count := func(context.Context, []byte) (int, error) { return 1, nil }
	layout := func(context.Context, []byte) ([]string, error) { return []string{""}, nil }
	capture := func() captureRow {
		t.Helper()
		rows, e := captureSelection(context.Background(), options, reg, reader, count, layout)
		if e != nil {
			t.Fatal(e)
		}
		return rows[0]
	}
	row := capture()
	if row.Vision.Status != "verified" || row.Checker.Status != "verified" || row.Vision.ManifestSHA256 == nil || row.Checker.ManifestSHA256 == nil {
		t.Fatalf("pair: %+v", row)
	}
	sealed := t.TempDir()
	source, err := releaseverify.OpenPrivateDirectory(filepath.Join(work, "ocr"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = source.Close() }()
	output, err := os.Open(sealed)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = output.Close() }()
	refs, err := sealCapture([]captureRow{row}, source, output)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"ocr/selection.jsonl",
		"ocr/vision/" + *row.Vision.ManifestSHA256 + "/manifest.json",
		"ocr/vision/" + *row.Vision.ManifestSHA256 + "/recipe.json",
		"ocr/vision/" + *row.Vision.ManifestSHA256 + "/pages.jsonl",
		"ocr/vision/" + *row.Vision.ManifestSHA256 + "/images/1.jpg",
		"ocr/check/" + *row.Checker.ManifestSHA256 + "/manifest.json",
		"ocr/check/" + *row.Checker.ManifestSHA256 + "/recipe.json",
		"ocr/check/" + *row.Checker.ManifestSHA256 + "/check.json",
	} {
		data, readErr := os.ReadFile(filepath.Join(sealed, name))
		if readErr != nil || refs[name] != (fileReference{SHA256: hashLine(data), Size: int64(len(data))}) {
			t.Fatalf("sealed %s: %v", name, readErr)
		}
	}
	encoded, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	withoutKeys := row
	withoutKeys.visionKey, withoutKeys.checkKey = "", ""
	plain, err := json.Marshal(withoutKeys)
	if err != nil || string(encoded) != string(plain) {
		t.Fatal("bundle keys changed canonical row")
	}
	emptyOutput, err := os.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = emptyOutput.Close() }()
	emptyRefs, err := sealCapture(nil, source, emptyOutput)
	if err != nil || len(emptyRefs) != 1 || emptyRefs["ocr/selection.jsonl"] != (fileReference{SHA256: hashLine(nil), Size: 0}) {
		t.Fatalf("empty: %v %+v", err, emptyRefs)
	}
	checkPath := filepath.Join(work, "ocr", "check", keyDigest, "check.json")
	corrupt := append([]byte(nil), evidence...)
	corrupt[0] ^= 1
	if err = os.WriteFile(checkPath, corrupt, 0600); err != nil {
		t.Fatal(err)
	}
	brokenOutput, err := os.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = brokenOutput.Close() }()
	if _, err = sealCapture([]captureRow{row}, source, brokenOutput); err == nil {
		t.Fatal("accepted changed source")
	}
	if err = os.WriteFile(checkPath, evidence, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(checkPath); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink("recipe.json", checkPath); err != nil {
		t.Fatal(err)
	}
	_, err = captureSelection(context.Background(), options, reg, reader, count, layout)
	if !errors.Is(err, releaseverify.ErrUnsafePath) {
		t.Fatalf("symlink: %v", err)
	}
	if err = os.Remove(checkPath); err != nil {
		t.Fatal(err)
	}
	row = capture()
	if row.Vision.Status != "verified" || row.Checker.Status != "invalid" {
		t.Fatalf("missing check member: %+v", row)
	}
	if err = os.WriteFile(checkPath, evidence, 0600); err != nil {
		t.Fatal(err)
	}
	checkDir := filepath.Dir(checkPath)
	if err = os.Rename(checkDir, checkDir+"-hidden"); err != nil {
		t.Fatal(err)
	}
	row = capture()
	if row.Vision.Status != "verified" || row.Checker.Status != "missing" {
		t.Fatalf("missing check: %+v", row)
	}
	if err = os.Rename(checkDir+"-hidden", checkDir); err != nil {
		t.Fatal(err)
	}
	visionPage := filepath.Join(work, "ocr", "vision", visionKey, "pages.jsonl")
	if err = os.WriteFile(visionPage, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	row = capture()
	if row.Vision.Status != "invalid" || row.Checker.Status != "invalid" {
		t.Fatalf("broken checker input: %+v", row)
	}
	if err = os.WriteFile(visionPage, files["pages.jsonl"], 0600); err != nil {
		t.Fatal(err)
	}
	layout = func(context.Context, []byte) ([]string, error) { return []string{"text"}, nil }
	row = capture()
	if row.Vision.Status != "invalid" || row.Checker.Status != "verified" {
		t.Fatalf("ineligible: %+v", row)
	}
	inputOutput, err := os.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = inputOutput.Close() }()
	inputRefs, err := sealCapture([]captureRow{row}, source, inputOutput)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := inputRefs["ocr/check-input/"+key.VisionManifest+"/images/1.jpg"]; !ok {
		t.Fatal("missing checker input image")
	}
	if _, ok := inputRefs["ocr/vision/"+key.VisionManifest+"/manifest.json"]; ok {
		t.Fatal("unexpected vision bundle")
	}
	visionManifestPath := filepath.Join(work, "ocr", "vision", visionKey, "manifest.json")
	if err = os.WriteFile(visionManifestPath, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	row = capture()
	if row.Vision.Status != "invalid" || row.Checker.Status != "missing" {
		t.Fatalf("manifest: %+v", row)
	}
	v.Ledger.SHA256 = strings.Repeat("f", 64)
	broken, _, err := encodeVisionManifest(v)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(visionManifestPath, broken, 0600); err != nil {
		t.Fatal(err)
	}
	row = capture()
	if row.Vision.Status != "invalid" || row.Checker.Status != "missing" {
		t.Fatalf("broken proof: %+v", row)
	}
	visionDir := filepath.Dir(visionManifestPath)
	if err = os.Rename(visionDir, visionDir+"-hidden"); err != nil {
		t.Fatal(err)
	}
	row = capture()
	if row.Vision.Status != "missing" || row.Checker.Status != "missing" {
		t.Fatalf("missing vision: %+v", row)
	}
	pending := filepath.Join(managed, ".ocr-state-"+strings.Repeat("a", 32))
	if err = os.WriteFile(pending, []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err = captureSelection(context.Background(), options, reg, reader, count, layout)
	if err == nil {
		t.Fatal("accepted ledger needing cleanup")
	}
}
