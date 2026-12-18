package ocr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/pdftext"
	"danny.vn/trachuan/internal/releaseverify"
)

func TestCaptureSelection_VerifiedBundles(t *testing.T) {
	for _, recipeID := range []string{registry.VisionRecipeV1, registry.VisionRecipeV2} {
		t.Run(recipeID, func(t *testing.T) { testCaptureSelectionVerifiedBundles(t, recipeID) })
	}
}

func testCaptureSelectionVerifiedBundles(t *testing.T, recipeID string) {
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
	pdf := []byte("synthetic PDF")
	v.PDFSHA256 = hashLine(pdf)
	visionRecipe, visionDigest, recipeErr := encodeVisionRecipeID(recipeID)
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
	approvalName, approvalData, capData := testUnrelatedOverrun(t, l, now)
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
	lateApproval, _, _ := testNamedOverrun(t, l, now, "later")
	recoveryReg := &registry.Registry{ParserTable: parse.Default(), Frameworks: []registry.Framework{{Code: v.Code, Version: v.Version, OCR: &registry.OCR{Source: "source.pdf", VisionRecipe: recipeID, VisionTerms: v.TermsID}, Files: []registry.File{{Path: "source.pdf", Format: "pdf", Role: "guide", SHA256: v.PDFSHA256}}}}, OCRProviderTerms: map[string]registry.OCRTerms{v.TermsID: visionTerms}}
	if _, recoveredKey, _, recoveryErr := recoveryVision(l, recoveryReg, v.Code, v.Version, "vision_check"); recoveryErr != nil || recoveredKey != visionKey {
		t.Fatalf("recovery recipe selection: %q %v", recoveredKey, recoveryErr)
	}
	otherRecovery := registry.VisionRecipeV1
	if recipeID == otherRecovery {
		otherRecovery = registry.VisionRecipeV2
	}
	recoveryReg.Frameworks[0].OCR.VisionRecipe = otherRecovery
	if _, _, _, recoveryErr := recoveryVision(l, recoveryReg, v.Code, v.Version, "vision_check"); recoveryErr == nil {
		t.Fatal("recovery fell back to another Vision key")
	}
	managed := l.lock.path
	if err = l.Close(); err != nil {
		t.Fatal(err)
	}
	reg := &registry.Registry{ParserTable: parse.Default(), Frameworks: []registry.Framework{{Code: v.Code, Version: v.Version, Parser: "parser", OCR: &registry.OCR{SchemaVersion: 1, Source: "source.pdf", VisionRecipe: recipeID, VisionTerms: v.TermsID, CheckerTerms: "synthetic-terms"}, Files: []registry.File{{Path: "source.pdf", Role: "text", Format: "pdf", SHA256: hashLine(pdf), Size: int64(len(pdf))}}}}, OCRProviderTerms: map[string]registry.OCRTerms{v.TermsID: visionTerms, "synthetic-terms": terms}}
	renderer := &fakePrepareRenderer{dir: t.TempDir(), info: "26.12.0", raster: "26.12.0", pages: [][]byte{jpegBytes.Bytes()}}
	options := &captureOptions{Managed: managed, Work: work, Renderer: renderer, clock: func() time.Time { return now }}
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
	originalOCR := reg.Frameworks[0].OCR
	reg.Frameworks[0].OCR = &registry.OCR{SchemaVersion: 2, Source: originalOCR.Source, VisionRecipe: originalOCR.VisionRecipe, VisionTerms: originalOCR.VisionTerms, Checkers: []registry.OCRChecker{
		{CheckerRecipe: "claude-opus-5-5/high/framework-ocr-check-1", CheckerTerms: "synthetic-terms"},
		{CheckerRecipe: "gpt-6-astra/high/framework-ocr-check-2", CheckerTerms: openAITermsID},
	}}
	listRow := capture()
	if listRow.Checker.Status != "verified" || listRow.checkKey != keyDigest {
		t.Fatalf("first verified checker: %+v", listRow)
	}
	reg.Frameworks[0].OCR = originalOCR
	if renderer.calls != 2 || !renderer.cleaned {
		t.Fatal("render not called and released")
	}
	renderer.renderErr = pdftext.ErrRenderedPageCount
	mismatch := capture()
	if mismatch.Vision.Status != "invalid" || mismatch.Checker.Status != "verified" || mismatch.Checker.ManifestSHA256 == nil || *mismatch.Checker.ManifestSHA256 != *row.Checker.ManifestSHA256 {
		t.Fatalf("renderer page count error: %+v", mismatch)
	}
	renderFailure := errors.New("synthetic renderer failure")
	renderer.renderErr = renderFailure
	if _, failure := captureSelection(context.Background(), options, reg, reader, count, layout); !errors.Is(failure, renderFailure) {
		t.Fatalf("renderer failure not propagated: %v", failure)
	}
	renderer.renderErr = nil
	renderer.pages = [][]byte{append(bytes.Clone(jpegBytes.Bytes()), 0)}
	mismatch = capture()
	if mismatch.Vision.Status != "invalid" || mismatch.Checker.Status != "verified" {
		t.Fatalf("render mismatch: %+v", mismatch)
	}
	renderer.pages = [][]byte{jpegBytes.Bytes()}
	renderer.info = "wrong"
	if _, err = captureSelection(context.Background(), options, reg, reader, count, layout); err == nil {
		t.Fatal("accepted wrong renderer version")
	}
	renderer.info = "26.12.0"
	count = func(context.Context, []byte) (int, error) { return 2, nil }
	layout = func(context.Context, []byte) ([]string, error) { return []string{"", ""}, nil }
	mismatch = capture()
	if mismatch.Vision.Status != "invalid" || mismatch.Checker.Status != "verified" {
		t.Fatalf("page count mismatch: %+v", mismatch)
	}
	count = func(context.Context, []byte) (int, error) { return 1, nil }
	layout = func(context.Context, []byte) ([]string, error) { return []string{""}, nil }
	renderer.pages = nil
	mismatch = capture()
	if mismatch.Vision.Status != "invalid" || mismatch.Checker.Status != "verified" {
		t.Fatalf("rendered page count mismatch: %+v", mismatch)
	}
	renderer.pages = [][]byte{jpegBytes.Bytes()}
	renderer.dir = filepath.Join(t.TempDir(), "missing")
	if _, err = captureSelection(context.Background(), options, reg, reader, count, layout); err == nil {
		t.Fatal("accepted render failure")
	}
	renderer.dir = t.TempDir()
	if row.Vision.Status != "verified" || row.Checker.Status != "verified" || row.Vision.ManifestSHA256 == nil || row.Checker.ManifestSHA256 == nil {
		t.Fatalf("pair: %+v", row)
	}
	sealed := filepath.Join(filepath.Dir(work), "sealed")
	if err = os.Mkdir(sealed, 0700); err != nil {
		t.Fatal(err)
	}
	source, err := releaseverify.OpenPrivateDirectory(filepath.Join(work, "ocr"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = source.Close() }()
	ledgerFile, err := openPrivateAt(source, "ledger.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ledgerFile.Close() }()
	output, err := os.Open(sealed)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = output.Close() }()
	refs, err := sealCapture([]captureRow{row}, source, ledgerFile, liveApprovalReader(work), output)
	if err != nil {
		t.Fatal(err)
	}
	requireSealedLimits(t, refs)
	if _, gateErr := OCRGate(sealed, reg, testSealedBindings(t, sealed), []byte("invalid")); gateErr == nil {
		t.Fatal("accepted malformed waivers")
	}
	decisions, gateErr := OCRGate(sealed, reg, testSealedBindings(t, sealed), nil)
	if gateErr != nil || !decisions[EditionKey{Code: v.Code, Version: v.Version}].Admitted || decisions[EditionKey{Code: v.Code, Version: v.Version}].Flagged || len(decisions[EditionKey{Code: v.Code, Version: v.Version}].Pages) != 1 || decisions[EditionKey{Code: v.Code, Version: v.Version}].Pages[0] != "synthetic" {
		t.Fatalf("gate decision: %+v, %v", decisions, gateErr)
	}
	local, localErr := localGateParsed(context.Background(), managed, work, reg, nil, reader, count, layout, renderer, options.clock)
	if localErr != nil || !reflect.DeepEqual(local, decisions) {
		t.Fatalf("local gate differs from sealed: %+v vs %+v, %v", local, decisions, localErr)
	}
	selectionTwo, err := captureSelectionWith(context.Background(), options, nil, false, reg, reader, count, layout, renderer, selectionPolicy{version: 2})
	if err != nil || len(selectionTwo) != 1 || selectionTwo[0].SchemaVersion != 2 {
		t.Fatalf("selection 2 capture: %+v %v", selectionTwo, err)
	}
	sealedTwo := filepath.Join(filepath.Dir(work), "sealed-two")
	if err = os.Mkdir(sealedTwo, 0700); err != nil {
		t.Fatal(err)
	}
	outputTwo, err := os.Open(sealedTwo)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = outputTwo.Close() }()
	if _, err = sealCapture(selectionTwo, source, ledgerFile, liveApprovalReader(work), outputTwo); err != nil {
		t.Fatal(err)
	}
	boundTwo := testSealedBindings(t, sealedTwo)
	edition := EditionKey{Code: v.Code, Version: v.Version}
	gateTwo, err := ocrGateVersion(sealedTwo, reg, boundTwo, nil, 2)
	if err != nil || !gateTwo[edition].Admitted || gateTwo[edition].PagesSHA256 != hashLine(pageData) {
		t.Fatalf("Vision v1 OCR gate at selection 2: %+v %v", gateTwo, err)
	}
	if blocked, e := (CaptureService{}).Gate(sealedTwo, reg, boundTwo, nil, nil, 2); e != nil || !reflect.DeepEqual(blocked, map[EditionKey]GateDecision{edition: {}}) {
		t.Fatalf("Vision v1 without approval: %+v %v", blocked, e)
	}
	approved, err := (CaptureService{}).Gate(sealedTwo, reg, boundTwo, nil, approvalYAML(approvalFor(v.Code, v.Version, hashLine(pdf), hashLine(pageData))), 2)
	if err != nil || !reflect.DeepEqual(approved[edition], gateTwo[edition]) || !reflect.DeepEqual(approved[edition].Pages, []string{"synthetic"}) {
		t.Fatalf("Vision v1 with approval: %+v %v", approved, err)
	}
	largeWaiver := []byte("schema_version: 1\nwaivers: []\n#")
	largeWaiver = append(largeWaiver, bytes.Repeat([]byte("x"), 16*1024*1024-len(largeWaiver))...)
	for _, size := range []int{16 * 1024 * 1024, 16*1024*1024 + 1} {
		input := append(bytes.Clone(largeWaiver), 'x')[:size]
		_, localLimitErr := localGateParsed(context.Background(), managed, work, reg, input, reader, count, layout, renderer, options.clock)
		_, sealedLimitErr := OCRGate(sealed, reg, testSealedBindings(t, sealed), input)
		if (localLimitErr != nil) != (size > 16*1024*1024) || (sealedLimitErr != nil) != (size > 16*1024*1024) {
			t.Fatalf("waiver size %d: local %v sealed %v", size, localLimitErr, sealedLimitErr)
		}
	}
	renderer.pages = [][]byte{append(bytes.Clone(jpegBytes.Bytes()), 0)}
	waiver := waiverYAML(waiverBinding{Code: v.Code, Version: v.Version, PDFSHA256: v.PDFSHA256, CheckManifestSHA256: *row.Checker.ManifestSHA256}, strings.Repeat("a", 64), "reading", "reason")
	if _, err = localGateParsed(context.Background(), managed, work, reg, waiver, reader, count, layout, renderer, options.clock); err == nil {
		t.Fatal("accepted invalid waiver coverage with blocked Vision")
	}
	renderer.pages = [][]byte{jpegBytes.Bytes()}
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
	liveLedger, err := os.ReadFile(filepath.Join(work, "ocr", "ledger.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitAfter(liveLedger, []byte("\n"))
	wantLedger := bytes.Join(lines[:manifest.Ledger.Sequence+1], nil)
	actualLedger, err := os.ReadFile(filepath.Join(sealed, "ocr", "ledger.jsonl"))
	if err != nil || !bytes.Equal(actualLedger, wantLedger) || len(actualLedger) >= len(liveLedger) {
		t.Fatalf("incorrect ledger prefix: %v", err)
	}
	if refs["ocr/ledger.jsonl"] != (fileReference{SHA256: hashLine(wantLedger), Size: int64(len(wantLedger))}) {
		t.Fatal("incorrect ledger reference")
	}
	for name, want := range map[string][]byte{"approval.json": approvalData, "cap.json": capData} {
		path := "ocr/overrun-approvals/" + approvalName + "/" + name
		got, e := os.ReadFile(filepath.Join(sealed, path))
		if e != nil || !bytes.Equal(got, want) || refs[path] != (fileReference{SHA256: hashLine(want), Size: int64(len(want))}) {
			t.Fatalf("approval %s: %v", path, e)
		}
	}
	if _, err = os.Stat(filepath.Join(sealed, "ocr", "overrun-approvals", lateApproval)); !os.IsNotExist(err) {
		t.Fatalf("late approval copied: %v", err)
	}
	if err = os.Rename(work, work+"-offline"); err != nil {
		t.Fatal(err)
	}
	replay, ok := any(VerifyReplay).(func(string, *registry.Registry, map[string]string) (map[EditionKey]*BoundCheck, error))
	if !ok {
		t.Fatal("replay verifier takes a clock")
	}
	if visionTerms.ReviewUntil != now.Format("2006-01-02") || terms.ReviewUntil != now.Format("2006-01-02") {
		t.Fatal("terms do not end on the send day")
	}
	bound := testSealedBindings(t, sealed)
	checks, replayErr := replay(sealed, reg, bound)
	if replayErr != nil || checks[EditionKey{Code: v.Code, Version: v.Version}] == nil {
		t.Fatalf("replay sealed capture: %v", replayErr)
	}
	otherRecipe := registry.VisionRecipeV1
	if recipeID == otherRecipe {
		otherRecipe = registry.VisionRecipeV2
	}
	reg.Frameworks[0].OCR.VisionRecipe = otherRecipe
	if _, replayErr = replay(sealed, reg, bound); replayErr == nil {
		t.Fatal("accepted Vision bundle under a different registered recipe")
	}
	reg.Frameworks[0].OCR.VisionRecipe = recipeID
	t.Run("verified selection swapped for missing", func(t *testing.T) {
		path := filepath.Join(sealed, "ocr", "selection.jsonl")
		original, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() {
			if restoreErr := os.WriteFile(path, original, 0600); restoreErr != nil {
				t.Error(restoreErr)
			}
		})
		missing := row
		missing.Vision = captureStatus{Status: "missing"}
		missing.Checker = captureStatus{Status: "missing"}
		replacement, e := json.Marshal(missing)
		if e != nil {
			t.Fatal(e)
		}
		replacement = append(replacement, '\n')
		if e = os.WriteFile(path, replacement, 0600); e != nil {
			t.Fatal(e)
		}
		changed := make(map[string]string, len(bound))
		for name, digest := range bound {
			changed[name] = digest
		}
		changed["ocr/selection.jsonl"] = hashLine(replacement)
		if _, e = VerifyReplay(sealed, reg, changed); e != nil {
			t.Fatalf("replacement should be valid: %v", e)
		}
		if _, e = VerifyReplay(sealed, reg, bound); e == nil || !strings.Contains(e.Error(), "size or digest mismatch") {
			t.Fatalf("expected selection integrity error: %v", e)
		}
	})
	for _, path := range []string{
		"ocr/selection.jsonl",
		"ocr/vision/" + *row.Vision.ManifestSHA256 + "/manifest.json",
		"ocr/vision/" + *row.Vision.ManifestSHA256 + "/recipe.json",
		"ocr/vision/" + *row.Vision.ManifestSHA256 + "/pages.jsonl",
		"ocr/vision/" + *row.Vision.ManifestSHA256 + "/images/1.jpg",
		"ocr/check/" + *row.Checker.ManifestSHA256 + "/manifest.json",
		"ocr/check/" + *row.Checker.ManifestSHA256 + "/recipe.json",
		"ocr/check/" + *row.Checker.ManifestSHA256 + "/check.json",
	} {
		t.Run("bound "+path, func(t *testing.T) {
			bad := make(map[string]string, len(bound))
			for name, digest := range bound {
				bad[name] = digest
			}
			bad[path] = strings.Repeat("0", 64)
			if _, e := VerifyReplay(sealed, reg, bad); e == nil {
				t.Fatal("accepted unbound file bytes")
			}
		})
	}
	verified, proofErr := readSealedLedger(testSealedReader(t, sealed), l.id)
	if proofErr == nil {
		proofErr = verifyVisionFromSource(sealedBundleSource{root: sealed, sealed: testSealedReaderPtr(t, sealed)}, *row.Vision.ManifestSHA256, verified, sealedApprovalReader(testSealedReader(t, sealed)), reg.OCRProviderTerms)
	}
	if proofErr == nil {
		_, proofErr = proofCheckFromSource(sealedBundleSource{root: sealed, sealed: testSealedReaderPtr(t, sealed)}, "vision", *row.Vision.ManifestSHA256, *row.Checker.ManifestSHA256, verified, sealedApprovalReader(testSealedReader(t, sealed)), reg.OCRProviderTerms)
	}
	if err = os.Rename(work+"-offline", work); err != nil {
		t.Fatal(err)
	}
	if proofErr != nil {
		t.Fatal(proofErr)
	}
	missingBundle := row
	missingDigest := strings.Repeat("0", 64)
	missingBundle.Vision.ManifestSHA256 = &missingDigest
	missingBytes, err := json.Marshal(missingBundle)
	if err != nil {
		t.Fatal(err)
	}
	originalRow, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	earlier := row
	earlier.Code = "a"
	earlierBytes, err := json.Marshal(earlier)
	if err != nil {
		t.Fatal(err)
	}
	swappedApproval, err := os.ReadFile(filepath.Join(work, "ocr", "overrun-approvals", lateApproval, "approval.json"))
	if err != nil {
		t.Fatal(err)
	}
	tamperedLedger := bytes.Clone(actualLedger)
	tamperedLedger[0] ^= 1
	for _, tc := range []struct {
		name, path  string
		replacement []byte
	}{
		{"member", "ocr/vision/" + *row.Vision.ManifestSHA256 + "/images/1.jpg", []byte("damaged")},
		{"approval", "ocr/overrun-approvals/" + approvalName + "/approval.json", swappedApproval},
		{"approval missing", "ocr/overrun-approvals/" + approvalName + "/approval.json", nil},
		{"ledger", "ocr/ledger.jsonl", tamperedLedger},
		{"ledger truncated", "ocr/ledger.jsonl", []byte("truncated")},
		{"missing bundle", "ocr/selection.jsonl", append(missingBytes, '\n')},
		{"reordered", "ocr/selection.jsonl", append(append(append([]byte{}, originalRow...), '\n'), append(earlierBytes, '\n')...)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(sealed, tc.path)
			original, e := os.ReadFile(path)
			if e != nil {
				t.Fatal(e)
			}
			if tc.replacement == nil {
				e = os.Remove(path)
			} else {
				e = os.WriteFile(path, tc.replacement, 0600)
			}
			if e != nil {
				t.Fatal(e)
			}
			_, e = VerifyReplay(sealed, reg, bound)
			if e == nil || !strings.Contains(e.Error(), "integrity") {
				t.Fatalf("expected integrity error: %v", e)
			}
			if (tc.name == "approval" || tc.name == "ledger") && !strings.Contains(e.Error(), "size or digest mismatch") {
				t.Fatalf("expected bound digest mismatch: %v", e)
			}
			if e = os.WriteFile(path, original, 0600); e != nil {
				t.Fatal(e)
			}
		})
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
	emptyRefs, err := sealCapture(nil, source, ledgerFile, liveApprovalReader(work), emptyOutput)
	if err != nil || len(emptyRefs) != 1 || emptyRefs["ocr/selection.jsonl"] != (fileReference{SHA256: hashLine(nil), Size: 0}) {
		t.Fatalf("empty: %v %+v", err, emptyRefs)
	}
	visionOnly := row
	visionOnly.Checker = captureStatus{Status: "missing"}
	visionRoot := filepath.Join(filepath.Dir(work), "sealed-vision")
	if err = os.Mkdir(visionRoot, 0700); err != nil {
		t.Fatal(err)
	}
	visionOutput, err := os.Open(visionRoot)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = visionOutput.Close() }()
	visionRefs, err := sealCapture([]captureRow{visionOnly}, source, ledgerFile, liveApprovalReader(work), visionOutput)
	if err != nil {
		t.Fatal(err)
	}
	visionLedger := bytes.Join(lines[:v.Ledger.Sequence+1], nil)
	if visionRefs["ocr/ledger.jsonl"] != (fileReference{SHA256: hashLine(visionLedger), Size: int64(len(visionLedger))}) {
		t.Fatal("incorrect Vision-only prefix")
	}
	if _, ok := visionRefs["ocr/overrun-approvals/"+approvalName+"/approval.json"]; ok {
		t.Fatal("copied approval after Vision prefix")
	}
	missingRow := row
	missingRow.Vision = captureStatus{Status: "missing"}
	missingRow.Checker = captureStatus{Status: "invalid"}
	missingOutput, err := os.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = missingOutput.Close() }()
	missingRefs, err := sealCapture([]captureRow{missingRow}, source, ledgerFile, liveApprovalReader(work), missingOutput)
	if err != nil || len(missingRefs) != 1 {
		t.Fatalf("unverified: %v %+v", err, missingRefs)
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
	if _, err = sealCapture([]captureRow{row}, source, ledgerFile, liveApprovalReader(work), brokenOutput); err == nil {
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
	inputRoot := filepath.Join(filepath.Dir(work), "sealed-input")
	if err = os.Mkdir(inputRoot, 0700); err != nil {
		t.Fatal(err)
	}
	inputOutput, err := os.Open(inputRoot)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = inputOutput.Close() }()
	inputRefs, err := sealCapture([]captureRow{row}, source, ledgerFile, liveApprovalReader(work), inputOutput)
	if err != nil {
		t.Fatal(err)
	}
	requireSealedLimits(t, inputRefs)
	if _, ok := inputRefs["ocr/check-input/"+key.VisionManifest+"/images/1.jpg"]; !ok {
		t.Fatal("missing checker input image")
	}
	if _, ok := inputRefs["ocr/vision/"+key.VisionManifest+"/manifest.json"]; ok {
		t.Fatal("unexpected vision bundle")
	}
	if err = os.Rename(work, work+"-offline"); err != nil {
		t.Fatal(err)
	}
	inputChecks, inputReplayErr := VerifyReplay(inputRoot, reg, testSealedBindings(t, inputRoot))
	if inputReplayErr != nil || inputChecks[EditionKey{Code: v.Code, Version: v.Version}] == nil {
		t.Fatalf("replay checker-only capture: %v", inputReplayErr)
	}
	reg.Frameworks[0].OCR.VisionRecipe = otherRecipe
	if _, inputReplayErr = VerifyReplay(inputRoot, reg, testSealedBindings(t, inputRoot)); inputReplayErr == nil {
		t.Fatal("accepted checker-only input under a different registered recipe")
	}
	reg.Frameworks[0].OCR.VisionRecipe = recipeID
	for _, member := range []string{"manifest.json", "pages.jsonl", "images/1.jpg"} {
		t.Run("bound check input "+member, func(t *testing.T) {
			inputBound := testSealedBindings(t, inputRoot)
			inputBound["ocr/check-input/"+key.VisionManifest+"/"+member] = strings.Repeat("0", 64)
			if _, e := VerifyReplay(inputRoot, reg, inputBound); e == nil {
				t.Fatal("accepted unbound checker input")
			}
		})
	}
	changedReg := *reg
	changedReg.OCRProviderTerms = map[string]registry.OCRTerms{v.TermsID: visionTerms, "synthetic-terms": terms}
	changedVisionTerms := visionTerms
	changedVisionTerms.Payload = "different"
	changedReg.OCRProviderTerms[v.TermsID] = changedVisionTerms
	if _, err = VerifyReplay(inputRoot, &changedReg, testSealedBindings(t, inputRoot)); err == nil {
		t.Fatal("accepted checker input with mismatched Vision terms")
	}
	inputRecords, inputErr := readSealedLedger(testSealedReader(t, inputRoot), l.id)
	if inputErr == nil {
		_, inputErr = proofCheckFromSource(sealedBundleSource{root: inputRoot, sealed: testSealedReaderPtr(t, inputRoot)}, "check-input", key.VisionManifest, *row.Checker.ManifestSHA256, inputRecords, sealedApprovalReader(testSealedReader(t, inputRoot)), reg.OCRProviderTerms)
	}
	if err = os.Rename(work+"-offline", work); err != nil {
		t.Fatal(err)
	}
	if inputErr != nil {
		t.Fatal(inputErr)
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
