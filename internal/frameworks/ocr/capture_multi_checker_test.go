package ocr

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/releaseverify"
)

func testCaptureClaudeAfterOpenAI(t *testing.T, l *ledger, reg *registry.Registry, cap registry.OCRCap, visionKey string, vision bundleContents, pages []Page, activation string, now time.Time, openAISucceeded bool) {
	t.Helper()
	_, recipe, err := encodeCheckerRecipe()
	if err != nil {
		t.Fatal(err)
	}
	terms, err := json.Marshal(reg.OCRProviderTerms[claudeTermsID])
	if err != nil {
		t.Fatal(err)
	}
	key := checkerKey{VisionManifest: hashLine(vision.Manifest), Recipe: recipe, Terms: hashLine(terms)}
	digest, err := key.digest()
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := makeCountReceipt(l, cap, pages, key, 123)
	if err != nil {
		t.Fatal(err)
	}
	cap.ClaudeUSD, cap.CheckerUSD = "", "10.00"
	id, err := testBegin(l, "claude", cap, claudeTermsID, key.Terms, now, 10000000, pageIdentity{CheckKey: digest, InputDigest: hashReceipt(receipt)})
	if err != nil {
		t.Fatal(err)
	}
	if err = testPaidSend(withLedgerScope(context.Background(), l, cap, id), "checker", claudeTermsID, key.Terms, now); err != nil {
		t.Fatal(err)
	}
	result, err := validateCheckResponse(testMessage(t, `{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false},{"page":2,"readable":true,"missing_text":false}],"findings":[{"page":1,"kind":"article_label","ocr":"invented","pdf":"changed","note":"x","affects_structure":"not_applicable"}]}`), pages)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = saveCheckEvidence(l, id, key, receipt, pages, ClaudeUsage{Input: 123, Output: 45, Final: true}, &result, "", now); err != nil {
		t.Fatal(err)
	}
	if err = l.complete(id, 123, 45, now); err != nil {
		t.Fatal(err)
	}
	files, err := buildCheckFiles(l, vision, cap, key, id)
	if err != nil {
		t.Fatal(err)
	}
	sequence, err := l.beginWriteSequence()
	if err != nil {
		t.Fatal(err)
	}
	if err = publishCheckFiles(l, sequence, visionKey, digest, files, reg.OCRProviderTerms, false); err != nil {
		t.Fatal(err)
	}
	reg.Frameworks[0].Parser = "parser"
	reg.Frameworks[0].OCR = &registry.OCR{SchemaVersion: 2, Source: "input.pdf", VisionRecipe: registry.CurrentVisionRecipe, VisionTerms: googleTermsID, Checkers: []registry.OCRChecker{{CheckerRecipe: "claude-opus-5-5/high/framework-ocr-check-1", CheckerTerms: claudeTermsID}, {CheckerRecipe: "gpt-6-astra/high/framework-ocr-check-2", CheckerTerms: openAITermsID}}}
	reg.Frameworks[0].Files = []registry.File{{Path: "input.pdf", Role: "text", Format: "pdf", SHA256: cap.SourceSHA256}}
	renderer := &fakePrepareRenderer{dir: t.TempDir(), info: "26.12.0", raster: "26.12.0", pages: [][]byte{pages[0].Image, pages[1].Image}}
	checkPath := filepath.Join(l.work, "ocr", "check")
	if err = os.Rename(checkPath, checkPath+"-held"); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(checkPath, []byte("unrelated"), 0600); err != nil {
		t.Fatal(err)
	}
	visionRow, visionErr := captureVisionSelection(context.Background(), l, captureEdition{row: captureRow{SchemaVersion: 1, Code: cap.Code, Version: cap.Version, PDFSHA256: cap.SourceSHA256}, edition: reg.Frameworks[0]}, reg.OCRProviderTerms, func(context.Context, []byte) (int, error) { return 2, nil }, func(context.Context, []byte) ([]string, error) { return []string{"", ""}, nil }, renderer)
	if err = os.Remove(checkPath); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(checkPath+"-held", checkPath); err != nil {
		t.Fatal(err)
	}
	if visionErr != nil || visionRow.Vision.Status != "verified" {
		t.Fatalf("vision selection: %+v %v", visionRow.Vision, visionErr)
	}
	row, err := captureEditionSelection(context.Background(), l, captureEdition{row: captureRow{SchemaVersion: 1, Code: cap.Code, Version: cap.Version, PDFSHA256: cap.SourceSHA256}, edition: reg.Frameworks[0]}, reg.OCRProviderTerms, func(context.Context, []byte) (int, error) { return 2, nil }, func(context.Context, []byte) ([]string, error) { return []string{"", ""}, nil }, renderer)
	if err != nil {
		t.Fatal(err)
	}
	if row.checkKey != digest {
		t.Fatalf("selected %s, want Claude %s", row.checkKey, digest)
	}
	claude, err := proofCheck(l, visionKey, digest, reg.OCRProviderTerms)
	if err != nil || claude == nil || claude.result == nil || len(claude.result.Findings) == 0 {
		t.Fatalf("Claude findings: %+v, %v", claude, err)
	}
	if openAISucceeded {
		var openAIKey string
		for _, record := range l.records {
			if record.Kind == "openai" {
				openAIKey = record.CheckKey
			}
		}
		openAI, proofErr := proofCheck(l, visionKey, openAIKey, reg.OCRProviderTerms)
		if proofErr != nil || openAI == nil || openAI.result == nil || openAI.result.Verdict != "clean" {
			t.Fatalf("OpenAI clean proof: %+v, %v", openAI, proofErr)
		}
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	source, err := releaseverify.OpenPrivateDirectory(filepath.Join(l.work, "ocr"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = source.Close() }()
	output, err := releaseverify.OpenPrivateDirectory(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = output.Close() }()
	if _, err = sealCapture([]captureRow{row}, source, l.file, liveApprovalReader(l.work), output); err != nil {
		t.Fatal(err)
	}
	bound := testSealedBindings(t, root)
	if _, err = VerifyReplay(root, reg, bound); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "ocr", "activation", activation+".json")
	activationBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err = VerifyReplay(root, reg, bound); err == nil {
		t.Error("replay accepted missing unrelated OpenAI activation")
	}
	if err = os.WriteFile(path, activationBytes, 0600); err != nil {
		t.Fatal(err)
	}
	testWrongUnselectedOpenAIBound(t, root, reg, row)
}

func testWrongUnselectedOpenAIBound(t *testing.T, root string, reg *registry.Registry, row captureRow) {
	t.Helper()
	ledgerPath := filepath.Join(root, "ocr", "ledger.jsonl")
	data, err := os.ReadFile(ledgerPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(bytes.TrimSuffix(data, []byte("\n")), []byte("\n"))
	var rebuilt bytes.Buffer
	var previous string
	var hashes []string
	changed := false
	for i, line := range lines {
		var record ledgerRecord
		if err = json.Unmarshal(line, &record); err != nil {
			t.Fatal(err)
		}
		if i > 0 {
			record.Previous = previous
		}
		if record.Kind == "openai" {
			record.AdmittedInputTokens++
			record.Reserved += 10
			changed = true
		}
		line, err = json.Marshal(record)
		if err != nil {
			t.Fatal(err)
		}
		previous = hashLine(line)
		hashes = append(hashes, previous)
		rebuilt.Write(line)
		rebuilt.WriteByte('\n')
	}
	if !changed {
		t.Fatal("missing OpenAI debit")
	}
	if err = os.WriteFile(ledgerPath, rebuilt.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	checkDir := filepath.Join(root, "ocr", "check", *row.Checker.ManifestSHA256)
	manifestPath := filepath.Join(checkDir, "manifest.json")
	manifestBytes, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := decodeCheckManifest(manifestBytes)
	if err != nil {
		t.Fatal(err)
	}
	manifest.Ledger.SHA256 = hashes[manifest.Ledger.Sequence]
	manifestBytes, digest, err := encodeCheckManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(manifestPath, manifestBytes, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(checkDir, filepath.Join(root, "ocr", "check", digest)); err != nil {
		t.Fatal(err)
	}
	row.Checker.ManifestSHA256 = &digest
	selection, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	selection = append(selection, '\n')
	if err = os.WriteFile(filepath.Join(root, "ocr", "selection.jsonl"), selection, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = VerifyReplay(root, reg, testSealedBindings(t, root)); err == nil || !strings.Contains(err.Error(), "OpenAI admission mismatch") {
		t.Fatalf("wrong admission: %v", err)
	}
}
