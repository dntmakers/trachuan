package ocr

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestBundleProof_VerifiedStateUsesDiskRecords(t *testing.T) {
	s, _, _, _ := testBundleStore(t)
	l := s.ledger
	original := l.records[0]
	l.records[0].RunID = strings.Repeat("f", 32)
	t.Cleanup(func() { l.records[0] = original })
	verified, err := l.verifyStateRecords(l.head, len(l.records), l.head, uint64(len(l.records)-1))
	if err != nil {
		t.Fatal(err)
	}
	if len(verified.records) != len(l.records) || verified.records[0] != original {
		t.Fatal("verified records differ from on-disk ledger")
	}
}

func TestBundleProof_PrefixBinding(t *testing.T) {
	s, _, _, _ := testBundleStore(t)
	l := s.ledger
	data, err := json.Marshal(l.records[0])
	if err != nil {
		t.Fatal(err)
	}
	prefix := ledgerPrefix{LedgerID: l.id, Sequence: 0, SHA256: hashLine(data)}
	key := strings.Repeat("a", 64)
	if _, err = proofRecordsPrefix(testVerifiedGenesis(t, l), prefix, "vision", key); err != nil {
		t.Fatal(err)
	}
	if _, err = proofRecordsPrefix(nil, prefix, "vision", key); err == nil {
		t.Fatal("accepted missing prefix records")
	}
	if _, err = proofPrefix(l, prefix, "vision", key); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []ledgerPrefix{{LedgerID: strings.Repeat("b", 32), Sequence: 0, SHA256: prefix.SHA256}, {LedgerID: l.id, Sequence: 1, SHA256: prefix.SHA256}, {LedgerID: l.id, Sequence: 0, SHA256: strings.Repeat("c", 64)}} {
		if _, err = proofPrefix(l, bad, "vision", key); err == nil {
			t.Fatal("accepted invalid prefix")
		}
	}
	checkpoint, err := readCheckpointAt(l.lock.dir)
	if err != nil {
		t.Fatal(err)
	}
	checkpoint.SHA256 = strings.Repeat("f", 64)
	changed, err := json.Marshal(checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(l.lock.path, "ledger-checkpoint.json"), changed, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = proofPrefix(l, prefix, "vision", key); err == nil {
		t.Fatal("accepted replaced checkpoint")
	}
}

func TestBundleProof_ApprovalWindow(t *testing.T) {
	terms := registry.OCRTerms{Provider: "google-vision", AccountProfile: "google-vision-trachuan", Operations: []registry.OCROperation{{Origin: "https://vision.googleapis.com", Method: "POST", Path: "/v1/images:annotate"}}, Payload: "synthetic", TrainingUse: "none", Retention: "synthetic", Exceptions: "synthetic", TermsURLs: []string{"https://cloud.google.com/vision"}, ReadOn: "2026-11-27", ApprovedOn: "2026-11-28", ReviewUntil: "2026-12-01"}
	data, err := json.Marshal(terms)
	if err != nil {
		t.Fatal(err)
	}
	digest := hashLine(data)
	key := strings.Repeat("a", 64)
	id := strings.Repeat("b", 32)
	send := strings.Repeat("c", 32)
	attempt := ledgerRecord{Kind: "vision", ID: id, Bundle: key, Code: "example", Version: "1", PDF: strings.Repeat("d", 64), TermsID: "synthetic-terms", TermsDigest: digest}
	intent := ledgerRecord{Kind: "send", ID: send, Parent: id, Operation: "vision", Code: attempt.Code, Version: attempt.Version, PDF: attempt.PDF, TermsID: attempt.TermsID, TermsDigest: digest}
	approval := ledgerRecord{Kind: "body_approved", Parent: send, TermsDigest: digest, At: "2026-12-01T23:59:59Z"}
	for _, tc := range []struct {
		name    string
		records []ledgerRecord
		ok      bool
	}{
		{"valid", []ledgerRecord{attempt, intent, approval}, true},
		{"first instant", []ledgerRecord{attempt, intent, {Kind: "body_approved", Parent: send, TermsDigest: digest, At: "2026-11-28T00:00:00Z"}}, true},
		{"before window", []ledgerRecord{attempt, intent, {Kind: "body_approved", Parent: send, TermsDigest: digest, At: "2026-11-27T23:59:59Z"}}, false},
		{"wrong digest", []ledgerRecord{attempt, intent, {Kind: "body_approved", Parent: send, TermsDigest: strings.Repeat("e", 64), At: approval.At}}, false},
		{"missing approval", []ledgerRecord{attempt, intent}, false},
		{"superseded without approval", []ledgerRecord{attempt, intent, {Kind: "supersede", ID: id}}, false},
		{"failed without approval", []ledgerRecord{attempt, intent, {Kind: "vision_failed", ID: id}}, false},
		{"not sent", []ledgerRecord{attempt, intent, {Kind: "not_sent", Parent: send, ID: id}}, true},
		{"outside window", []ledgerRecord{attempt, intent, {Kind: "body_approved", Parent: send, TermsDigest: digest, At: "2026-12-02T00:00:00Z"}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := proofApprovals(tc.records, "vision", key, attempt.Code, attempt.Version, attempt.PDF, attempt.TermsID, digest, map[string]registry.OCRTerms{attempt.TermsID: terms})
			if (err == nil) != tc.ok {
				t.Fatalf("approval: %v", err)
			}
		})
	}
	altered := terms
	altered.Retention = "changed"
	for _, bad := range []map[string]registry.OCRTerms{nil, {attempt.TermsID: altered}} {
		if err := proofApprovals([]ledgerRecord{attempt, intent, approval}, "vision", key, attempt.Code, attempt.Version, attempt.PDF, attempt.TermsID, digest, bad); err == nil {
			t.Fatal("accepted missing or altered terms")
		}
	}
}

func TestBundleProof_VisionSuccess(t *testing.T) {
	t.Parallel()
	for _, id := range []string{registry.VisionRecipeV1, registry.VisionRecipeV2} {
		t.Run(id, func(t *testing.T) { testBundleProofVisionSuccess(t, id) })
	}
}

func testBundleProofVisionSuccess(t *testing.T, recipeID string) {
	t.Helper()
	s, _, manifest, files := testBundleStore(t)
	l := s.ledger
	recipe, recipeDigest, recipeErr := encodeVisionRecipeID(recipeID)
	if recipeErr != nil {
		t.Fatal(recipeErr)
	}
	manifest.Recipe = fileReference{SHA256: recipeDigest, Size: int64(len(recipe))}
	files["recipe.json"] = recipe
	terms := registry.OCRTerms{Provider: "google-vision", AccountProfile: "google-vision-trachuan", Operations: []registry.OCROperation{{Origin: "https://vision.googleapis.com", Method: "POST", Path: "/v1/images:annotate"}}, Payload: "synthetic", TrainingUse: "none", Retention: "synthetic", Exceptions: "synthetic", TermsURLs: []string{"https://cloud.google.com/vision"}, ReadOn: "2026-11-27", ApprovedOn: "2026-11-28", ReviewUntil: "2026-12-01"}
	termBytes, err := json.Marshal(terms)
	if err != nil {
		t.Fatal(err)
	}
	manifest.TermsID = "synthetic-terms"
	manifest.TermsSHA256 = hashLine(termBytes)
	key, err := (visionBundleKey{Code: manifest.Code, Version: manifest.Version, PDF: manifest.PDFSHA256, Recipe: manifest.Recipe.SHA256, Terms: manifest.TermsSHA256}).digest()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	cap := registry.OCRCap{Code: manifest.Code, Version: manifest.Version, SourceSHA256: manifest.PDFSHA256, ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	id, err := testBegin(l, "vision", cap, manifest.TermsID, manifest.TermsSHA256, now, 4_640_000, pageIdentity{Bundle: key, Page: 1, Image: manifest.Images[0].SHA256})
	if err != nil {
		t.Fatal(err)
	}
	if err = testPaidSend(withLedgerScope(context.Background(), l, cap, id), "vision", manifest.TermsID, manifest.TermsSHA256, now); err != nil {
		t.Fatal(err)
	}
	attempts, err := l.attempts()
	if err != nil {
		t.Fatal(err)
	}
	if err = savePage(l, attempts[id].record, "synthetic", now); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(l.records[len(l.records)-1])
	if err != nil {
		t.Fatal(err)
	}
	manifest.Ledger = ledgerPrefix{LedgerID: l.id, Sequence: int64(len(l.records) - 1), SHA256: hashLine(encoded)}
	rows, err := decodeBundlePages(files["pages.jsonl"])
	if err != nil {
		t.Fatal(err)
	}
	termsMap := map[string]registry.OCRTerms{manifest.TermsID: terms}
	if err = proofVision(l, manifest, rows, termsMap); err != nil {
		t.Fatal(err)
	}
	manifestBytes, _, encodeErr := encodeVisionManifest(manifest)
	if encodeErr != nil {
		t.Fatal(encodeErr)
	}
	files["manifest.json"] = manifestBytes
	if publishErr := s.publishBundle("vision", key, files); publishErr != nil {
		t.Fatal(publishErr)
	}
	if verifyErr := verifyVisionBundle(l, key, termsMap); verifyErr != nil {
		t.Fatal(verifyErr)
	}
	sealed := filepath.Join(filepath.Dir(l.work), "sealed")
	bundlePath := filepath.Join(sealed, "ocr", "vision", hashLine(manifestBytes))
	for name, data := range files {
		path := filepath.Join(bundlePath, name)
		if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	var ledgerBytes []byte
	for _, record := range l.records {
		line, marshalErr := json.Marshal(record)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		ledgerBytes = append(append(ledgerBytes, line...), '\n')
	}
	ledgerPath := filepath.Join(sealed, "ocr", "ledger.jsonl")
	if err = os.WriteFile(ledgerPath, ledgerBytes, 0600); err != nil {
		t.Fatal(err)
	}
	sealedRecords, err := readSealedLedger(testSealedReader(t, sealed), l.id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = readSealedLedger(testSealedReader(t, sealed), strings.Repeat("f", 32)); err == nil {
		t.Fatal("accepted wrong sealed ledger ID")
	}
	validLedger := append([]byte(nil), ledgerBytes...)
	broken := append([]ledgerRecord(nil), l.records...)
	broken[len(broken)-1].Previous = strings.Repeat("f", 64)
	ledgerBytes = nil
	for _, record := range broken {
		line, marshalErr := json.Marshal(record)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		ledgerBytes = append(append(ledgerBytes, line...), '\n')
	}
	if err = os.WriteFile(ledgerPath, ledgerBytes, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = readSealedLedger(testSealedReader(t, sealed), l.id); err == nil {
		t.Fatal("accepted broken sealed ledger chain")
	}
	if err = os.WriteFile(ledgerPath, validLedger, 0600); err != nil {
		t.Fatal(err)
	}
	offlineWork := l.work + "-offline"
	if err = os.Rename(l.work, offlineWork); err != nil {
		t.Fatal(err)
	}
	offlineManaged := l.lock.path + "-offline"
	if err = os.Rename(l.lock.path, offlineManaged); err != nil {
		_ = os.Rename(offlineWork, l.work)
		t.Fatal(err)
	}
	proofErr := verifyVisionFromSource(sealedBundleSource{root: sealed, sealed: testSealedReaderPtr(t, sealed)}, hashLine(manifestBytes), sealedRecords, sealedApprovalReader(testSealedReader(t, sealed)), termsMap)
	if err = os.Rename(offlineManaged, l.lock.path); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(offlineWork, l.work); err != nil {
		t.Fatal(err)
	}
	if proofErr != nil {
		t.Fatal(proofErr)
	}
	if err = verifyVisionFromSource(sealedBundleSource{root: sealed, sealed: testSealedReaderPtr(t, sealed)}, hashLine(manifestBytes), testVerifiedGenesis(t, l), sealedApprovalReader(testSealedReader(t, sealed)), termsMap); err == nil {
		t.Fatal("accepted incomplete ledger prefix")
	}
	if err = os.WriteFile(filepath.Join(bundlePath, "pages.jsonl"), []byte("altered"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = verifyVisionFromSource(sealedBundleSource{root: sealed, sealed: testSealedReaderPtr(t, sealed)}, hashLine(manifestBytes), sealedRecords, sealedApprovalReader(testSealedReader(t, sealed)), termsMap); err == nil {
		t.Fatal("accepted altered sealed pages")
	}
	withoutGate := make([]ledgerRecord, 0, len(l.records))
	for _, record := range l.records {
		if record.Kind != "body_approved" {
			withoutGate = append(withoutGate, record)
		}
	}
	if _, replayErr := replayLedger(withoutGate); replayErr == nil {
		t.Fatal("accepted Vision result without body approval")
	}
	rows[0].Text = "altered"
	alteredPages, alteredDigest, err := encodeBundlePages(rows)
	if err != nil {
		t.Fatal(err)
	}
	manifest.Pages = fileReference{SHA256: alteredDigest, Size: int64(len(alteredPages))}
	if err = proofVision(l, manifest, rows, termsMap); err == nil || err.Error() != "vision proof reading mismatch" {
		t.Fatalf("accepted altered reading or missed anchor: %v", err)
	}
	attempts, err = l.attempts()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(filepath.Join(l.work, "ocr", "pages", attempts[id].reading+".json")); err != nil {
		t.Fatal(err)
	}
	if err = l.supersede(id, now); err != nil {
		t.Fatal(err)
	}
	if err = verifyVisionBundle(l, key, termsMap); err == nil {
		t.Fatal("accepted later supersession")
	}
}

func TestBundleProof_InputDigest(t *testing.T) {
	s, work, _, files := testBundleStore(t)
	key := strings.Repeat("e", 64)
	if err := s.publishBundle("vision", key, files); err != nil {
		t.Fatal(err)
	}
	contents, err := readBundle(work, "vision", key)
	if err != nil {
		t.Fatal(err)
	}
	got := contents.InputSHA256
	expected, err := pageSetHash([]Page{{Image: files["images/1.jpg"], Text: "synthetic"}})
	if err != nil {
		t.Fatal(err)
	}
	if got != hex.EncodeToString(expected[:]) {
		t.Fatal("input framing mismatch")
	}
	if err = os.WriteFile(filepath.Join(work, "ocr", "vision", key, "images", "1.jpg"), []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = readBundle(work, "vision", key); err == nil {
		t.Fatal("accepted changed image")
	}
}

func TestBundleProof_CheckSuccess(t *testing.T) {
	t.Parallel()
	s, work, v, files := testBundleStore(t)
	l := s.ledger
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
	bound, err := proofCheck(l, visionKey, keyDigest, map[string]registry.OCRTerms{"synthetic-terms": terms})
	if err != nil || bound == nil {
		t.Fatalf("check proof: %v", err)
	}
	visionContents, err := readCheckerInput(filepath.Join(work, "ocr", "vision", visionKey), true)
	if err != nil {
		t.Fatal(err)
	}
	checkPath := filepath.Join(work, "ocr", "check", keyDigest)
	checkContents, err := readBundleDirectory(checkPath, "check")
	if err != nil {
		t.Fatal(err)
	}
	prefix, err := proofPrefix(l, manifest.Ledger, "check", keyDigest)
	if err != nil {
		t.Fatal(err)
	}
	run := strings.Repeat("f", 32)
	at := "2026-12-01T00:00:00Z"
	debit := syntheticOpenAIDebit(t)
	debit.Kind, debit.RunID, debit.ID = "openai", run, strings.Repeat("2", 32)
	debit.Code, debit.Version, debit.PDF = v.Code, v.Version, v.PDFSHA256
	debit.TermsID, debit.TermsDigest, debit.CheckKey = openAITermsID, strings.Repeat("b", 64), keyDigest
	debit.PreflightID, debit.At = strings.Repeat("1", 32), at
	preflight := ledgerRecord{Kind: "send", RunID: run, ID: debit.PreflightID, Operation: "preflight", Code: debit.Code, Version: debit.Version, PDF: debit.PDF, TermsID: debit.TermsID, TermsDigest: debit.TermsDigest, CheckKey: keyDigest, InputDigest: debit.InputDigest, At: at}
	ok := ledgerRecord{Kind: "preflight_ok", RunID: run, Parent: debit.PreflightID, At: at}
	prefix.records = append(append([]ledgerRecord{}, prefix.records...), preflight, ok, debit)
	if _, err = replayLedger(prefix.records); err != nil {
		t.Fatalf("fixture replay: %v", err)
	}
	if _, err = proofCheckRecords(visionContents, checkContents, filepath.Join(work, "ocr", "vision", visionKey), checkPath, visionKey, keyDigest, map[string]registry.OCRTerms{"synthetic-terms": terms}, prefix, nil); err == nil {
		t.Fatal("accepted other provider attempt for checker key")
	}
	sealed := filepath.Join(filepath.Dir(work), "sealed-check")
	for name, data := range files {
		if name == "recipe.json" {
			continue
		}
		path := filepath.Join(sealed, "ocr", "check-input", key.VisionManifest, name)
		if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	visionSealed := filepath.Join(sealed, "ocr", "vision", key.VisionManifest)
	for name, data := range files {
		path := filepath.Join(visionSealed, name)
		if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	checkDigest := hashLine(manifestBytes)
	checkDir := filepath.Join(sealed, "ocr", "check", checkDigest)
	if err = os.MkdirAll(checkDir, 0700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"manifest.json": manifestBytes, "recipe.json": recipe, "check.json": evidence} {
		if err = os.WriteFile(filepath.Join(checkDir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	sealedApproval := filepath.Join(sealed, "ocr", "overrun-approvals", approvalName)
	if err = os.MkdirAll(sealedApproval, 0700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"approval.json": approvalData, "cap.json": capData} {
		if err = os.WriteFile(filepath.Join(sealedApproval, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	var sealedLedger []byte
	for _, record := range l.records {
		line, marshalErr := json.Marshal(record)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		sealedLedger = append(append(sealedLedger, line...), '\n')
	}
	if err = os.WriteFile(filepath.Join(sealed, "ocr", "ledger.jsonl"), sealedLedger, 0600); err != nil {
		t.Fatal(err)
	}
	offlineWork := work + "-offline"
	if err = os.Rename(work, offlineWork); err != nil {
		t.Fatal(err)
	}
	offlineManaged := l.lock.path + "-offline"
	if err = os.Rename(l.lock.path, offlineManaged); err != nil {
		_ = os.Rename(offlineWork, work)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Rename(offlineManaged, l.lock.path)
		_ = os.Rename(offlineWork, work)
	})
	sealedRecords, readErr := readSealedLedger(testSealedReader(t, sealed), l.id)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if err = os.Rename(sealedApproval, sealedApproval+"-missing"); err != nil {
		t.Fatal(err)
	}
	if _, readErr = readSealedLedger(testSealedReader(t, sealed), l.id); readErr == nil {
		t.Fatal("accepted missing unrelated sealed approval")
	}
	if err = os.Rename(sealedApproval+"-missing", sealedApproval); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(sealedApproval, "approval.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, readErr = readSealedLedger(testSealedReader(t, sealed), l.id); readErr == nil {
		t.Fatal("accepted incorrect unrelated sealed approval")
	}
	if err = os.WriteFile(filepath.Join(sealedApproval, "approval.json"), approvalData, 0600); err != nil {
		t.Fatal(err)
	}
	visionErr := verifyVisionFromSource(sealedBundleSource{root: sealed, sealed: testSealedReaderPtr(t, sealed)}, key.VisionManifest, sealedRecords, sealedApprovalReader(testSealedReader(t, sealed)), map[string]registry.OCRTerms{v.TermsID: visionTerms})
	sealedBound, sealedErr := proofCheckFromSource(sealedBundleSource{root: sealed, sealed: testSealedReaderPtr(t, sealed)}, "check-input", key.VisionManifest, checkDigest, sealedRecords, sealedApprovalReader(testSealedReader(t, sealed)), map[string]registry.OCRTerms{"synthetic-terms": terms})
	if err = os.Rename(offlineManaged, l.lock.path); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(offlineWork, work); err != nil {
		t.Fatal(err)
	}
	if visionErr != nil {
		t.Fatal(visionErr)
	}
	if sealedErr != nil || !reflect.DeepEqual(bound, sealedBound) {
		t.Fatalf("sealed checker differs: %v", sealedErr)
	}
	wrongDigest := strings.Repeat("f", 64)
	wrongVision := filepath.Join(sealed, "ocr", "vision", wrongDigest)
	if err = os.Rename(visionSealed, wrongVision); err != nil {
		t.Fatal(err)
	}
	if err = verifyVisionFromSource(sealedBundleSource{root: sealed, sealed: testSealedReaderPtr(t, sealed)}, wrongDigest, sealedRecords, sealedApprovalReader(testSealedReader(t, sealed)), map[string]registry.OCRTerms{v.TermsID: visionTerms}); err == nil {
		t.Fatal("accepted Vision bundle under wrong digest")
	}
	if err = os.Rename(wrongVision, visionSealed); err != nil {
		t.Fatal(err)
	}
	wrongCheck := filepath.Join(sealed, "ocr", "check", wrongDigest)
	if err = os.Rename(checkDir, wrongCheck); err != nil {
		t.Fatal(err)
	}
	if _, err = proofCheckFromSource(sealedBundleSource{root: sealed, sealed: testSealedReaderPtr(t, sealed)}, "check-input", key.VisionManifest, wrongDigest, sealedRecords, sealedApprovalReader(testSealedReader(t, sealed)), map[string]registry.OCRTerms{"synthetic-terms": terms}); err == nil {
		t.Fatal("accepted checker bundle under wrong digest")
	}
	if err = os.Rename(wrongCheck, checkDir); err != nil {
		t.Fatal(err)
	}
	inputPath := filepath.Join(sealed, "ocr", "check-input", key.VisionManifest)
	wrongInput := filepath.Join(sealed, "ocr", "check-input", wrongDigest)
	if err = os.Rename(inputPath, wrongInput); err != nil {
		t.Fatal(err)
	}
	if _, err = proofCheckFromSource(sealedBundleSource{root: sealed, sealed: testSealedReaderPtr(t, sealed)}, "check-input", wrongDigest, checkDigest, sealedRecords, sealedApprovalReader(testSealedReader(t, sealed)), map[string]registry.OCRTerms{"synthetic-terms": terms}); err == nil {
		t.Fatal("accepted checker input under wrong Vision digest")
	}
	if err = os.Rename(wrongInput, inputPath); err != nil {
		t.Fatal(err)
	}
	inputRoot := filepath.Join(sealed, "ocr", "check-input")
	if err = os.Rename(inputRoot, inputRoot+"-held"); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(t.TempDir(), inputRoot); err != nil {
		t.Fatal(err)
	}
	if _, err = proofCheckFromSource(sealedBundleSource{root: sealed, sealed: testSealedReaderPtr(t, sealed)}, "check-input", key.VisionManifest, checkDigest, sealedRecords, sealedApprovalReader(testSealedReader(t, sealed)), map[string]registry.OCRTerms{"synthetic-terms": terms}); err == nil {
		t.Fatal("accepted symlinked checker input parent")
	}
	if err = os.Remove(inputRoot); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(inputRoot+"-held", inputRoot); err != nil {
		t.Fatal(err)
	}
	if err = os.RemoveAll(filepath.Join(sealed, "ocr", "check-input", key.VisionManifest)); err != nil {
		t.Fatal(err)
	}
	if _, err = proofCheckFromSource(sealedBundleSource{root: sealed, sealed: testSealedReaderPtr(t, sealed)}, "vision", key.VisionManifest, checkDigest, sealedRecords, sealedApprovalReader(testSealedReader(t, sealed)), map[string]registry.OCRTerms{"synthetic-terms": terms}); err != nil {
		t.Fatalf("checker from sealed Vision bundle: %v", err)
	}
	if _, err = proofCheckFromSource(sealedBundleSource{root: sealed, sealed: testSealedReaderPtr(t, sealed)}, "vision", key.VisionManifest, checkDigest, testVerifiedGenesis(t, l), sealedApprovalReader(testSealedReader(t, sealed)), map[string]registry.OCRTerms{"synthetic-terms": terms}); err == nil {
		t.Fatal("accepted incomplete checker ledger prefix")
	}
	if err = os.WriteFile(filepath.Join(checkDir, "check.json"), []byte("altered"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = proofCheckFromSource(sealedBundleSource{root: sealed, sealed: testSealedReaderPtr(t, sealed)}, "vision", key.VisionManifest, checkDigest, sealedRecords, sealedApprovalReader(testSealedReader(t, sealed)), map[string]registry.OCRTerms{"synthetic-terms": terms}); err == nil {
		t.Fatal("accepted altered sealed evidence")
	}
	visionRecipePath := filepath.Join(work, "ocr", "vision", visionKey, "recipe.json")
	if err = os.WriteFile(visionRecipePath, []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = readBundle(work, "vision", visionKey); err == nil {
		t.Fatal("accepted corrupt vision recipe")
	}
	if bound, err = proofCheck(l, visionKey, keyDigest, map[string]registry.OCRTerms{"synthetic-terms": terms}); err != nil || bound == nil {
		t.Fatalf("check depends on corrupt vision recipe: %v", err)
	}
	if err = os.Remove(visionRecipePath); err != nil {
		t.Fatal(err)
	}
	if bound, err = proofCheck(l, visionKey, keyDigest, map[string]registry.OCRTerms{"synthetic-terms": terms}); err != nil || bound == nil {
		t.Fatalf("check depends on missing vision recipe: %v", err)
	}
	visionPath := filepath.Join(work, "ocr", "vision", visionKey)
	if _, err = readCheckerInput(visionPath, false); err != nil {
		t.Fatalf("sealed checker input: %v", err)
	}
	extraPath := filepath.Join(visionPath, "extra")
	if err = os.WriteFile(extraPath, []byte("extra"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = readCheckerInput(visionPath, false); err == nil {
		t.Fatal("accepted extra sealed input")
	}
	if err = os.Remove(extraPath); err != nil {
		t.Fatal(err)
	}
	pagesPath := filepath.Join(visionPath, "pages.jsonl")
	if err = os.WriteFile(pagesPath, []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if bound, err = proofCheck(l, visionKey, keyDigest, map[string]registry.OCRTerms{"synthetic-terms": terms}); err == nil || bound != nil {
		t.Fatal("accepted changed page row")
	}
	if err = os.WriteFile(pagesPath, files["pages.jsonl"], 0600); err != nil {
		t.Fatal(err)
	}
	imagePath := filepath.Join(work, "ocr", "vision", visionKey, "images", "1.jpg")
	if err = os.WriteFile(imagePath, []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if bound, err = proofCheck(l, visionKey, keyDigest, map[string]registry.OCRTerms{"synthetic-terms": terms}); err == nil || bound != nil {
		t.Fatal("accepted changed checker input")
	}
}

func TestBundleProof_ValidFilesWithWrongInputDigest(t *testing.T) {
	s, work, v, files := testBundleStore(t)
	l := s.ledger
	visionRecipe, visionDigest, recipeErr := encodeVisionRecipe()
	if recipeErr != nil {
		t.Fatal(recipeErr)
	}
	v.Recipe = fileReference{SHA256: visionDigest, Size: int64(len(visionRecipe))}
	files["recipe.json"] = visionRecipe
	files["manifest.json"], _, recipeErr = encodeVisionManifest(v)
	if recipeErr != nil {
		t.Fatal(recipeErr)
	}
	visionKey, err := (visionBundleKey{Code: v.Code, Version: v.Version, PDF: v.PDFSHA256, Recipe: v.Recipe.SHA256, Terms: v.TermsSHA256}).digest()
	if err != nil {
		t.Fatal(err)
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
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	cap := registry.OCRCap{Code: v.Code, Version: v.Version, SourceSHA256: v.PDFSHA256, ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	pages := []Page{{Image: files["images/1.jpg"], Text: "synthetic"}}
	receipt, err := makeCountReceipt(l, cap, []Page{{Image: files["images/1.jpg"], Text: "different"}}, key, 123)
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
	if bound, proofErr := proofCheck(l, visionKey, keyDigest, map[string]registry.OCRTerms{"synthetic-terms": terms}); proofErr == nil || proofErr.Error() != "checker proof mismatch" || bound != nil {
		t.Fatalf("input digest not checked: %v", proofErr)
	}
}

func TestBundleProof_ValidEvidenceWithWrongTerminalUsage(t *testing.T) {
	s, work, v, files := testBundleStore(t)
	l := s.ledger
	visionRecipe, visionDigest, recipeErr := encodeVisionRecipe()
	if recipeErr != nil {
		t.Fatal(recipeErr)
	}
	v.Recipe = fileReference{SHA256: visionDigest, Size: int64(len(visionRecipe))}
	files["recipe.json"] = visionRecipe
	files["manifest.json"], _, recipeErr = encodeVisionManifest(v)
	if recipeErr != nil {
		t.Fatal(recipeErr)
	}
	visionKey, err := (visionBundleKey{Code: v.Code, Version: v.Version, PDF: v.PDFSHA256, Recipe: v.Recipe.SHA256, Terms: v.TermsSHA256}).digest()
	if err != nil {
		t.Fatal(err)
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
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	cap := registry.OCRCap{Code: v.Code, Version: v.Version, SourceSHA256: v.PDFSHA256, ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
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
	evidence, err := os.ReadFile(filepath.Join(work, "ocr", "calls", id+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = l.append(ledgerRecord{Kind: "complete", ID: id, At: now.Format(time.RFC3339Nano), Input: 124, Output: 45, Cost: 1396, Evidence: hashLine(evidence)}); err != nil {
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
	if bound, proofErr := proofCheck(l, visionKey, keyDigest, map[string]registry.OCRTerms{"synthetic-terms": terms}); proofErr == nil || proofErr.Error() != "checker reconciliation mismatch" || bound != nil {
		t.Fatalf("terminal usage not checked: %v", proofErr)
	}
}

func TestBundleProof_PrefixRejectsLaterAttempt(t *testing.T) {
	s, _, v, _ := testBundleStore(t)
	l := s.ledger
	genesis, err := json.Marshal(l.records[0])
	if err != nil {
		t.Fatal(err)
	}
	prefix := ledgerPrefix{LedgerID: l.id, SHA256: hashLine(genesis)}
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	cap := registry.OCRCap{Code: v.Code, Version: v.Version, SourceSHA256: v.PDFSHA256, ApprovedOn: "2026-11-28", VisionRequests: 2, ClaudeUSD: "4.64"}
	key := strings.Repeat("e", 64)
	other := strings.Repeat("f", 64)
	if _, err = testBegin(l, "vision", cap, "synthetic-terms", v.TermsSHA256, now, 4_640_000, pageIdentity{Bundle: key, Page: 1, Image: v.Images[0].SHA256}); err != nil {
		t.Fatal(err)
	}
	if _, err = proofPrefix(l, prefix, "vision", other); err != nil {
		t.Fatalf("unrelated attempt: %v", err)
	}
	if _, err = proofPrefix(l, prefix, "vision", key); err == nil {
		t.Fatal("accepted later attempt")
	}
}

func TestBundleProof_PrefixRejectsLaterPaidSend(t *testing.T) {
	s, _, v, _ := testBundleStore(t)
	l := s.ledger
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	cap := registry.OCRCap{Code: v.Code, Version: v.Version, SourceSHA256: v.PDFSHA256, ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	key := strings.Repeat("e", 64)
	id, err := testBegin(l, "vision", cap, "synthetic-terms", v.TermsSHA256, now, 4_640_000, pageIdentity{Bundle: key, Page: 1, Image: v.Images[0].SHA256})
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(l.records[len(l.records)-1])
	if err != nil {
		t.Fatal(err)
	}
	prefix := ledgerPrefix{LedgerID: l.id, Sequence: int64(len(l.records) - 1), SHA256: hashLine(b)}
	if err = testPaidSend(withLedgerScope(context.Background(), l, cap, id), "vision", "synthetic-terms", v.TermsSHA256, now); err != nil {
		t.Fatal(err)
	}
	if _, err = proofPrefix(l, prefix, "vision", key); err == nil {
		t.Fatal("accepted later paid send")
	}
}

func TestBundleProof_UnrelatedAttemptCannotProveVision(t *testing.T) {
	s, _, v, files := testBundleStore(t)
	l := s.ledger
	recipe, digest, err := encodeVisionRecipe()
	if err != nil {
		t.Fatal(err)
	}
	v.Recipe = fileReference{SHA256: digest, Size: int64(len(recipe))}
	terms := registry.OCRTerms{Provider: "google-vision", AccountProfile: "google-vision-trachuan", Operations: []registry.OCROperation{{Origin: "https://vision.googleapis.com", Method: "POST", Path: "/v1/images:annotate"}}, Payload: "synthetic", TrainingUse: "none", Retention: "synthetic", Exceptions: "synthetic", TermsURLs: []string{"https://cloud.google.com/vision"}, ReadOn: "2026-11-27", ApprovedOn: "2026-11-28", ReviewUntil: "2026-12-01"}
	data, err := json.Marshal(terms)
	if err != nil {
		t.Fatal(err)
	}
	v.TermsID = "synthetic-terms"
	v.TermsSHA256 = hashLine(data)
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	cap := registry.OCRCap{Code: v.Code, Version: v.Version, SourceSHA256: v.PDFSHA256, ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	id, err := testBegin(l, "vision", cap, v.TermsID, v.TermsSHA256, now, 4_640_000, pageIdentity{Bundle: strings.Repeat("f", 64), Page: 1, Image: v.Images[0].SHA256})
	if err != nil {
		t.Fatal(err)
	}
	if err = testPaidSend(withLedgerScope(context.Background(), l, cap, id), "vision", v.TermsID, v.TermsSHA256, now); err != nil {
		t.Fatal(err)
	}
	attempts, err := l.attempts()
	if err != nil {
		t.Fatal(err)
	}
	if err = savePage(l, attempts[id].record, "synthetic", now); err != nil {
		t.Fatal(err)
	}
	head, err := json.Marshal(l.records[len(l.records)-1])
	if err != nil {
		t.Fatal(err)
	}
	v.Ledger = ledgerPrefix{LedgerID: l.id, Sequence: int64(len(l.records) - 1), SHA256: hashLine(head)}
	rows, err := decodeBundlePages(files["pages.jsonl"])
	if err != nil {
		t.Fatal(err)
	}
	if err = proofVision(l, v, rows, map[string]registry.OCRTerms{v.TermsID: terms}); err == nil || err.Error() != "vision proof missing success" {
		t.Fatalf("unrelated success supplied authority: %v", err)
	}
}

func testVerifiedGenesis(t *testing.T, l *ledger) *verifiedRecords {
	t.Helper()
	data, err := json.Marshal(l.records[0])
	if err != nil {
		t.Fatal(err)
	}
	verified, _, err := readLedger(append(data, '\n'), l.id, l.work, liveApprovalReader(l.work))
	if err != nil {
		t.Fatal(err)
	}
	return verified
}

func testUnrelatedOverrun(t *testing.T, l *ledger, now time.Time) (string, []byte, []byte) {
	return testNamedOverrun(t, l, now, "other")
}

func testNamedOverrun(t *testing.T, l *ledger, now time.Time, code string) (string, []byte, []byte) {
	t.Helper()
	cap := registry.OCRCap{Code: code, Version: "1", SourceSHA256: strings.Repeat("d", 64), ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	digest := strings.Repeat("b", 64)
	id, err := testBegin(l, "claude", cap, "other-terms", digest, now, 4_640_000, pageIdentity{CheckKey: hashLine([]byte(code + "check")), InputDigest: hashLine([]byte(code + "input"))})
	if err != nil {
		t.Fatal(err)
	}
	if err = testPaidSend(withLedgerScope(context.Background(), l, cap, id), "checker", "other-terms", digest, now); err != nil {
		t.Fatal(err)
	}
	storeFailureEvidence(t, l, id, 1_000_001, 32_000)
	if err = l.complete(id, 1_000_001, 32_000, now); err != nil {
		t.Fatal(err)
	}
	cap.ClaudeUSD = "10.00"
	capData, err := capBytes(cap)
	if err != nil {
		t.Fatal(err)
	}
	approvalData, err := json.Marshal(overrunApproval{SchemaVersion: 1, Code: cap.Code, Version: cap.Version, PDF: cap.SourceSHA256, Cap: hashLine(capData), Attempt: id})
	if err != nil {
		t.Fatal(err)
	}
	name := hashLine(approvalData)
	dir := filepath.Join(l.work, "ocr", "overrun-approvals", name)
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for file, data := range map[string][]byte{"approval.json": approvalData, "cap.json": capData} {
		if err = os.WriteFile(filepath.Join(dir, file), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = testBegin(l, "claude", cap, "other-terms", digest, now, 10_000_000, pageIdentity{CheckKey: hashLine([]byte(code + "new-check")), InputDigest: hashLine([]byte(code + "new-input"))}); err != nil {
		t.Fatal(err)
	}
	return name, approvalData, capData
}
