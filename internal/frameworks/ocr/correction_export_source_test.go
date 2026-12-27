package ocr

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/registry"
	"gopkg.in/yaml.v3"
)

func TestCorrectionExport_VerifiedSource(t *testing.T) {
	t.Parallel()
	finding := `{"page":1,"kind":"date","ocr":"synthetic","pdf":"replacement","note":"synthetic","affects_structure":"not_applicable"}`
	for _, tc := range []struct {
		name, response  string
		accept, expired bool
	}{
		{"flagged", `{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false}],"findings":[` + finding + `]}`, true, false},
		{"expired source", `{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false}],"findings":[` + finding + `]}`, true, true},
		{"wrong document", `{"wrong_document":true,"coverage":[{"page":1,"readable":true,"missing_text":false}],"findings":[` + finding + `]}`, false, false},
		{"no findings", `{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false}],"findings":[]}`, false, false},
		{"rejected eligible", `{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":true}],"findings":[{"page":1,"kind":"missing_text","ocr":"","pdf":"replacement","note":"synthetic","affects_structure":"no"}]}`, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) { testCorrectionExportSource(t, tc.response, tc.accept, tc.expired) })
	}
}

func testCorrectionExportSource(t *testing.T, response string, accept, expired bool) {
	t.Helper()
	s, work, v, files := testBundleStore(t)
	l := s.ledger
	var jpegBytes bytes.Buffer
	if err := jpeg.Encode(&jpegBytes, image.NewGray(image.Rect(0, 0, 1, 1)), nil); err != nil {
		t.Fatal(err)
	}
	files["images/1.jpg"] = jpegBytes.Bytes()
	v.Images[0] = fileReference{SHA256: hashLine(jpegBytes.Bytes()), Size: int64(jpegBytes.Len())}
	pageData, _, err := encodeBundlePages([]bundlePage{{Page: 1, Text: "synthetic", ImageSHA256: v.Images[0].SHA256}})
	if err != nil {
		t.Fatal(err)
	}
	files["pages.jsonl"] = pageData
	v.Pages = fileReference{SHA256: hashLine(pageData), Size: int64(len(pageData))}
	pdf := agentSyntheticPDF()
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
	rawRegistry, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	sourceRegistry, err := registry.ParseWithTable(bytes.NewReader(rawRegistry), parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	terms := sourceRegistry.OCRProviderTerms["claude-commercial-2026-11-28"]
	termID := "claude-commercial-2026-11-28"
	if expired {
		termID = "synthetic-terms"
		terms.ReviewUntil = "2026-12-01"
	}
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
	id, err := testBegin(l, "claude", cap, termID, termsDigest, now, 4_640_000, pageIdentity{CheckKey: keyDigest, InputDigest: hashReceipt(receipt)})
	if err != nil {
		t.Fatal(err)
	}
	if err = testPaidSend(withLedgerScope(context.Background(), l, cap, id), "checker", termID, termsDigest, now); err != nil {
		t.Fatal(err)
	}
	result, err := validateCheckResponse(testMessage(t, response), pages)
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
	manifest := checkManifest{SchemaVersion: 1, Code: v.Code, Version: v.Version, PDFSHA256: v.PDFSHA256, VisionManifestSHA256: key.VisionManifest, Recipe: ref(recipe), TermsID: termID, TermsSHA256: termsDigest, Ledger: ledgerPrefix{LedgerID: l.id, Sequence: int64(len(l.records) - 1), SHA256: hashLine(head)}, Evidence: ref(evidence)}
	manifestBytes, _, err := encodeCheckManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.publishBundle("check", keyDigest, map[string][]byte{"manifest.json": manifestBytes, "recipe.json": recipe, "check.json": evidence}); err != nil {
		t.Fatal(err)
	}

	reg := &registry.Registry{ParserTable: parse.Default(), Frameworks: []registry.Framework{{Code: v.Code, Version: v.Version, OCR: &registry.OCR{SchemaVersion: 3, Source: "source.pdf", VisionTerms: v.TermsID, Checkers: []registry.OCRChecker{{CheckerRecipe: "claude-opus-5-5/high/framework-ocr-check-1", CheckerTerms: "claude-commercial-2026-11-28"}}, Correction: &registry.OCRCorrection{Recipe: correctionRecipeID, Terms: correctionTermsID}}, Files: []registry.File{{Path: "source.pdf", Format: "pdf", Role: "guide", SHA256: hashLine(pdf), Size: int64(len(pdf))}}}}, OCRProviderTerms: map[string]registry.OCRTerms{v.TermsID: visionTerms, "claude-commercial-2026-11-28": sourceRegistry.OCRProviderTerms["claude-commercial-2026-11-28"], correctionTermsID: sourceRegistry.OCRProviderTerms[correctionTermsID]}}
	reg.OCRProviderTerms[openAITermsID] = sourceRegistry.OCRProviderTerms[openAITermsID]
	_, otherRecipe, err := encodeOpenAICheckerRecipe()
	if err != nil {
		t.Fatal(err)
	}
	otherTerms, ok := captureTerm(reg.OCRProviderTerms, openAITermsID, "openai")
	if !ok {
		t.Fatal("invalid synthetic OpenAI terms")
	}
	otherKey, err := (checkerKey{VisionManifest: hashLine(files["manifest.json"]), Recipe: otherRecipe, Terms: otherTerms}).digest()
	if err != nil {
		t.Fatal(err)
	}
	otherManifest := manifest
	otherManifest.Code = "other"
	otherManifestBytes, _, err := encodeCheckManifest(otherManifest)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.publishBundle("check", otherKey, map[string][]byte{"manifest.json": otherManifestBytes, "recipe.json": recipe, "check.json": evidence}); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(work, "ocr", "check", otherKey, "check.json"), []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	reg.Frameworks[0].OCR.Checkers = append([]registry.OCRChecker{{CheckerRecipe: "gpt-6-astra/high/framework-ocr-check-2", CheckerTerms: openAITermsID}}, reg.Frameworks[0].OCR.Checkers...)
	reg.OCRProviderTerms[agentTermsID] = sourceRegistry.OCRProviderTerms[agentTermsID]
	reg.Frameworks[0].OCR.Checkers = append(reg.Frameworks[0].OCR.Checkers, registry.OCRChecker{CheckerRecipe: agentRecipeID, CheckerTerms: agentTermsID})
	reg.Frameworks[0].OCR.Correction.Checkers = []registry.OCRChecker{{CheckerRecipe: "agent-sol/framework-ocr-check-corrected-1", CheckerTerms: correctionTermsID}}
	f := &reg.Frameworks[0]
	f.Name, f.Publisher, f.Language, f.Access = "Synthetic", "Example", "en", "licensed"
	f.Ordinal, f.CitationScheme, f.Aliases = 1, "shared", []string{"Synthetic Standard"}
	f.Files[0].Role = "guide"
	f.OCR.VisionRecipe = "vision-ocr/builtin-latest/framework-ocr-vision-1"
	encodedRegistry, err := yaml.Marshal(reg)
	if err != nil {
		t.Fatal(err)
	}
	reg, err = registry.ParseWithTable(bytes.NewReader(encodedRegistry), parse.Default())
	if err != nil {
		t.Fatalf("parse synthetic schema 3 registry: %v", err)
	}
	if expired {
		reg.OCRProviderTerms[termID] = terms
		for i := range reg.Frameworks[0].OCR.Checkers {
			if reg.Frameworks[0].OCR.Checkers[i].CheckerRecipe == "claude-opus-5-5/high/framework-ocr-check-1" {
				reg.Frameworks[0].OCR.Checkers[i].CheckerTerms = termID
			}
		}
	}
	handoff := strings.Repeat("b", 32)
	if err = os.Mkdir(filepath.Join(work, "ocr", "handoff"), 0700); err != nil {
		t.Fatal(err)
	}
	request, _ := json.Marshal(correctionRequest{1, v.Code, v.Version, "correction", hashLine(manifestBytes)})
	if err = os.WriteFile(filepath.Join(work, "ocr", "handoff", handoff+".json"), request, 0600); err != nil {
		t.Fatal(err)
	}
	renderer := &fakePrepareRenderer{dir: t.TempDir(), info: "26.12.0", raster: "26.12.0", pages: [][]byte{jpegBytes.Bytes()}}
	opts := AgentExportOptions{ReadPDF: func(registry.File) ([]byte, error) { return pdf, nil }, Count: func(context.Context, []byte) (int, error) { return 1, nil }, Layout: func(context.Context, []byte) ([]string, error) { return []string{""}, nil }, Renderer: renderer}
	if _, _, err = resolveCorrectionSourceBundle(l, visionKey, hashLine(files["manifest.json"]), strings.Repeat("f", 64), reg.Frameworks[0].OCR.Checkers, reg.OCRProviderTerms); err == nil {
		t.Fatal("accepted another source manifest")
	}
	if _, _, err = resolveCorrectionSourceBundle(l, visionKey, hashLine(files["manifest.json"]), hashLine(manifestBytes), nil, reg.OCRProviderTerms); err == nil {
		t.Fatal("accepted unregistered checker")
	}
	if _, _, err = exportCorrectionLocked(context.Background(), l, reg, v.Code, v.Version, handoff, opts, time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC)); err == nil {
		t.Fatal("accepted expired correction terms")
	}
	run, count, err := exportCorrectionLocked(context.Background(), l, reg, v.Code, v.Version, handoff, opts, now)
	if !accept {
		if err == nil {
			t.Fatal("accepted ineligible check")
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if !validHex(run, 32) || count != 1 {
		t.Fatalf("bad run %q %d", run, count)
	}
	if _, err = os.Stat(filepath.Join(work, "ocr", "correction", run, "batches", "1", "findings.json")); err != nil {
		t.Fatal(err)
	}
	if _, _, err = exportCorrectionLocked(context.Background(), l, reg, v.Code, v.Version, handoff, opts, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("expired Vision terms: %v", err)
	}
	checkPath := filepath.Join(work, "ocr", "check", keyDigest, "check.json")
	if err = os.WriteFile(checkPath, []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = exportCorrectionLocked(context.Background(), l, reg, v.Code, v.Version, handoff, opts, now); err == nil {
		t.Fatal("accepted damaged source check")
	}
	testCorrectionAgentSource(t, l, visionKey, work, handoff, reg, opts, now)
}
