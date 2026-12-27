package ocr

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func openAIDebitFixture(t *testing.T) (string, []Page, checkerKey, ledgerRecord) {
	t.Helper()
	requireOCRFS(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(filepath.Join(root, "ocr"), 0700); err != nil {
		t.Fatal(err)
	}
	a := activationFixture(t)
	a.PageCount = 1
	activation, err := writeOpenAIActivation(root, a)
	if err != nil {
		t.Fatal(err)
	}
	pages := []Page{{Image: []byte("image"), Text: "text"}}
	key := checkerKey{VisionManifest: strings.Repeat("e", 64), Recipe: a.RecipeSHA256, Terms: strings.Repeat("b", 64)}
	record, err := makeOpenAIDebit(root, pages, key, activation)
	if err != nil {
		t.Fatal(err)
	}
	return root, pages, key, record
}

func syntheticOpenAIDebit(t *testing.T) ledgerRecord {
	t.Helper()
	_, recipe, err := encodeOpenAICheckerRecipe()
	if err != nil {
		t.Fatal(err)
	}
	return ledgerRecord{CheckKey: strings.Repeat("c", 64), InputDigest: strings.Repeat("d", 64), RecipeSHA256: recipe, ActivationSHA256: strings.Repeat("e", 64), ImageCount: 1, VisionTextBytes: 4, AdmittedInputTokens: 30000, CreateBodySHA256: strings.Repeat("f", 64), Reserved: 1900000}
}

func TestOpenAIDebit_Bindings(t *testing.T) {
	root, pages, key, valid := openAIDebitFixture(t)
	changes := map[string]func(*ledgerRecord){
		"recipe":      func(r *ledgerRecord) { r.RecipeSHA256 = strings.Repeat("1", 64) },
		"activation":  func(r *ledgerRecord) { r.ActivationSHA256 = strings.Repeat("1", 64) },
		"images":      func(r *ledgerRecord) { r.ImageCount++ },
		"text":        func(r *ledgerRecord) { r.VisionTextBytes++ },
		"tokens":      func(r *ledgerRecord) { r.AdmittedInputTokens++ },
		"body":        func(r *ledgerRecord) { r.CreateBodySHA256 = strings.Repeat("1", 64) },
		"reservation": func(r *ledgerRecord) { r.Reserved++ },
		"checker key": func(r *ledgerRecord) { r.CheckKey = strings.Repeat("1", 64) },
		"page pairs":  func(r *ledgerRecord) { r.InputDigest = strings.Repeat("1", 64) },
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			record := valid
			change(&record)
			if err := validateOpenAIDebit(root, pages, key, record); err == nil {
				t.Fatal("accepted mismatched debit")
			}
		})
	}
	if err := validateOpenAIDebit(root, pages, key, valid); err != nil {
		t.Fatal(err)
	}
	tooLarge := activationFixture(t)
	tooLarge.PageCount = int64(len(pages))
	tooLarge.FramingInputTokens = int64(currentOpenAIRecipe().MaxInputTokens)
	largeDigest, err := writeOpenAIActivation(root, tooLarge)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := makeOpenAIDebit(root, pages, key, largeDigest); err == nil {
		t.Fatal("accepted input bound above recipe limit")
	}
	if err := os.Remove(filepath.Join(root, "ocr", "activation", valid.ActivationSHA256+".json")); err != nil {
		t.Fatal(err)
	}
	if err := validateOpenAIDebit(root, pages, key, valid); err == nil {
		t.Fatal("accepted missing activation")
	}
}

func TestLedgerReplay_OpenAIDebitConsumesPreflight(t *testing.T) {
	debit := syntheticOpenAIDebit(t)
	run := strings.Repeat("f", 32)
	at := "2026-12-01T00:00:00Z"
	pdf := strings.Repeat("a", 64)
	preflight := ledgerRecord{Kind: "send", RunID: run, ID: strings.Repeat("1", 32), Operation: "preflight", Code: "example", Version: "2025", PDF: pdf, TermsID: openAITermsID, TermsDigest: strings.Repeat("b", 64), CheckKey: debit.CheckKey, InputDigest: debit.InputDigest, At: at}
	ok := ledgerRecord{Kind: "preflight_ok", RunID: run, Parent: preflight.ID, At: at}
	debit.Kind = "openai"
	debit.RunID = run
	debit.ID = strings.Repeat("2", 32)
	debit.Code = preflight.Code
	debit.Version = preflight.Version
	debit.PDF = pdf
	debit.TermsID = openAITermsID
	debit.TermsDigest = preflight.TermsDigest
	debit.PreflightID = preflight.ID
	debit.At = at
	late := ok
	late.At = "2026-12-01T00:00:01Z"
	if _, err := replayLedger([]ledgerRecord{{Kind: "init"}, preflight, late, debit}); err == nil {
		t.Fatal("accepted debit before preflight success")
	}
	records := []ledgerRecord{{Kind: "init"}, preflight, ok, debit}
	if _, err := replayLedger(records); err != nil {
		t.Fatalf("valid OpenAI debit rejected: %v", err)
	}
	forged := debit
	forged.Reason = "long_context"
	if _, err := replayLedger([]ledgerRecord{{Kind: "init"}, preflight, ok, forged}); err == nil {
		t.Fatal("accepted breach reason on debit")
	}
	second := debit
	second.ID = strings.Repeat("3", 32)
	unsent := ledgerRecord{Kind: "not_sent", RunID: run, ID: debit.ID, At: at}
	if _, err := replayLedger(append(records, unsent)); err != nil {
		t.Fatalf("valid unsent debit rejected: %v", err)
	}
	if _, err := replayLedger(append(records, unsent, second)); err == nil {
		t.Fatal("accepted reused preflight")
	}
}

func TestOpenAIDebit_Admission(t *testing.T) {
	t.Parallel()
	testOpenAISettlement(t, `{}`, stateUnpriced, "unpriced_usage")
}

func TestOpenAIDebit_BillingRefusalDoesNotSwitch(t *testing.T) {
	t.Parallel()
	testOpenAISettlement(t, `{"error":{"code":"credit_balance_exhausted"}}`, stateUnpriced, "unpriced_usage", false, true)
}

func TestOpenAIDebit_EarlyRefusal(t *testing.T) {
	t.Parallel()
	testOpenAISettlement(t, `{}`, stateNotSent, "", false, true, true)
}

func TestOpenAIDebit_AuditFailureReleasesReservation(t *testing.T) {
	t.Parallel()
	testOpenAISettlement(t, ``, stateNotSent, "", false, false, false, true)
}

func testOpenAISettlement(t *testing.T, response string, want attemptState, failure string, mutate ...bool) {
	t.Helper()
	managed, work, reg, cap, client, _, now := prepareVisionFixture(t)
	err := prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, prepareVisionImages(t), 2, 0, false, func() time.Time { return *now }, client)
	if err == nil || !strings.Contains(err.Error(), "checker reservation exceeds cap") {
		t.Fatalf("prepare: %v", err)
	}
	visionKey := filepath.Base(onlyVisionBundle(t, work))
	l, err := openLedgerWithContext(context.Background(), managed, work, func() time.Time { return *now })
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	l.registry = reg
	vision, err := readBundle(work, "vision", visionKey)
	if err != nil {
		t.Fatal(err)
	}
	pages, err := loadCheckPages(work, visionKey, vision)
	if err != nil {
		t.Fatal(err)
	}
	a := activationFixture(t)
	a.PageCount = int64(len(pages))
	activation, err := writeOpenAIActivation(work, a)
	if err != nil {
		t.Fatal(err)
	}
	termsBytes, err := json.Marshal(reg.OCRProviderTerms[openAITermsID])
	if err != nil {
		t.Fatal(err)
	}
	key := checkerKey{VisionManifest: hashLine(vision.Manifest), Recipe: a.RecipeSHA256, Terms: hashLine(termsBytes)}
	debit, err := makeOpenAIDebit(work, pages, key, activation)
	if err != nil {
		t.Fatal(err)
	}
	client.profiles = func() (map[string]Profile, error) {
		return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a@example.test", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}, "openai-frameworks-standard": {OrganizationID: "org", ProjectID: "project"}}, nil
	}
	posts := 0
	client.http = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "Bearer synthetic" || r.Header.Get("OpenAI-Organization") != "org" || r.Header.Get("OpenAI-Project") != "project" {
			t.Error("incorrect OpenAI identity headers")
		}
		if r.Method == http.MethodGet {
			return &http.Response{StatusCode: 200, Header: http.Header{"Openai-Organization": []string{"org"}}, Body: io.NopCloser(strings.NewReader(`{"id":"gpt-6-astra"}`)), Request: r}, nil
		}
		posts++
		if len(mutate) > 2 && mutate[2] {
			return &http.Response{StatusCode: 429, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(response)), Request: r}, nil
		}
		if r.Method != http.MethodPost || r.URL.String() != "https://api.openai.com/v1/responses" {
			t.Error("incorrect endpoint")
		}
		first := make([]byte, 1)
		n, readErr := r.Body.Read(first)
		if readErr != nil || n != 1 {
			t.Errorf("first body read: %d, %v", n, readErr)
		}
		if len(l.records) < 2 || l.records[len(l.records)-1].Kind != "body_approved" || l.records[len(l.records)-1].Parent != l.records[len(l.records)-2].ID {
			t.Error("body released before approval")
		} else if verifyErr := l.verifyState(l.head, len(l.records), l.head, uint64(len(l.records)-1)); verifyErr != nil {
			t.Errorf("approval not durable: %v", verifyErr)
		}
		rest, readErr := io.ReadAll(r.Body)
		body := append(first[:n], rest...)
		if readErr != nil || hashLine(body) != debit.CreateBodySHA256 {
			t.Errorf("incorrect body: %v", readErr)
		}
		if len(mutate) != 0 && mutate[0] {
			pages[0].Text = "counterfeit"
		}
		status := http.StatusOK
		if len(mutate) > 1 && mutate[1] {
			status = http.StatusTooManyRequests
		}
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(response)), Request: r}, nil
	})}
	ctx := withCheckerScope(context.Background(), l, cap, "", debit.CheckKey, debit.InputDigest)
	if err = client.openaiPreflight(ctx, "synthetic"); err != nil {
		t.Fatal(err)
	}
	identity := pageIdentity{CheckKey: debit.CheckKey, InputDigest: debit.InputDigest, PreflightID: ctx.Value(ledgerScopeKey{}).(*ledgerScope).preflightID, OpenAIKey: key, OpenAIVisionKey: visionKey, OpenAIDebit: debit}
	mutations := map[string]func(*ledgerRecord){
		"recipe":      func(r *ledgerRecord) { r.RecipeSHA256 = strings.Repeat("1", 64) },
		"activation":  func(r *ledgerRecord) { r.ActivationSHA256 = strings.Repeat("1", 64) },
		"images":      func(r *ledgerRecord) { r.ImageCount++ },
		"text":        func(r *ledgerRecord) { r.VisionTextBytes++ },
		"tokens":      func(r *ledgerRecord) { r.AdmittedInputTokens++ },
		"body":        func(r *ledgerRecord) { r.CreateBodySHA256 = strings.Repeat("1", 64) },
		"reservation": func(r *ledgerRecord) { r.Reserved++ },
		"checker key": func(r *ledgerRecord) { r.CheckKey = strings.Repeat("1", 64) },
		"page pairs":  func(r *ledgerRecord) { r.InputDigest = strings.Repeat("1", 64) },
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			changed := identity
			mutate(&changed.OpenAIDebit)
			if _, beginErr := l.begin("openai", cap, openAITermsID, key.Terms, *now, 4640000, changed); beginErr == nil {
				t.Fatal("accepted mismatched debit")
			}
		})
	}
	if _, err = l.begin("openai", cap, openAITermsID, key.Terms, *now, debit.Reserved-1, identity); err == nil {
		t.Fatal("accepted lowered cap")
	}
	id, err := l.begin("openai", cap, openAITermsID, key.Terms, *now, 4640000, identity)
	if err != nil {
		t.Fatal(err)
	}
	attempts, err := l.attempts()
	if err != nil {
		t.Fatal(err)
	}
	if attempts[id].cost != debit.Reserved || attempts[id].state != stateInFlight {
		t.Fatal("reservation not recorded")
	}
	ctx.Value(ledgerScopeKey{}).(*ledgerScope).parent = id
	changed := clonePages(pages)
	changed[0].Text += "changed"
	if err = client.openaiSend(ctx, "synthetic", changed); err == nil || posts != 0 {
		t.Fatal("sent mismatched body")
	}
	if len(mutate) > 3 && mutate[3] {
		client.terms = nil
		err = client.openaiSend(ctx, "synthetic", pages)
		if err == nil || posts != 0 {
			t.Fatalf("audit failure sent request: %v", err)
		}
		attempts, err = l.attempts()
		if err != nil {
			t.Fatalf("replay after audit failure: %v", err)
		}
		last := l.records[len(l.records)-1]
		if attempts[id].state != stateNotSent || attempts[id].cost != 0 || last.Kind != "not_sent" || last.Parent != "" {
			t.Fatalf("reservation not released: %+v %+v", last, attempts[id])
		}
		return
	}
	err = client.openaiSend(ctx, "synthetic", pages)
	billing := len(mutate) > 1 && mutate[1]
	if billing {
		if err == nil || errors.Is(err, errOpenAIBillingRefusal) {
			t.Fatalf("billing POST did not stop: %v", err)
		}
		for _, record := range l.records {
			if record.Kind == "not_sent" && record.Reason != "" {
				t.Fatal("generating response authorized a switch")
			}
		}
	} else if err != nil {
		t.Fatal(err)
	}
	if posts != 1 {
		t.Fatalf("POST count = %d", posts)
	}
	attempts, err = l.attempts()
	if err != nil {
		t.Fatal(err)
	}
	if attempts[id].state != want {
		t.Fatalf("state = %s, want %s", attempts[id].state, want)
	}
	if len(mutate) > 2 && mutate[2] {
		last := l.records[len(l.records)-1]
		if attempts[id].cost != 0 || last.Kind != "not_sent" || last.Reason != "" {
			t.Fatalf("early refusal settlement: %+v %+v", last, attempts[id])
		}
		return
	}
	if billing {
		if attempts[id].cost != debit.Reserved || attempts[id].evidence != "" {
			t.Fatal("billing refusal did not retain reservation without evidence")
		}
		last := l.records[len(l.records)-1]
		if last.Kind != "unpriced" || last.Failure != "provider_refusal" || last.ID != id {
			t.Fatalf("wrong refusal settlement: %+v", last)
		}
		return
	}
	evidence, digest, err := readOpenAIEvidence(work, attempts[id].record)
	if err != nil || digest != attempts[id].evidence || evidence.Failure != failure {
		t.Fatalf("evidence = %+v, digest = %s, error = %v", evidence, digest, err)
	}
	if (evidence.Result != nil) != (want == stateSucceeded) || (evidence.Usage == nil) != (want == stateUnpriced) {
		t.Fatalf("incorrect evidence: %+v", evidence)
	}
	if want == stateSucceeded {
		files, buildErr := buildCheckFiles(l, vision, cap, key, id)
		if buildErr != nil {
			t.Fatal(buildErr)
		}
		sequence, sequenceErr := l.beginWriteSequence()
		if sequenceErr != nil {
			t.Fatal(sequenceErr)
		}
		if publishErr := publishCheckFiles(l, sequence, visionKey, debit.CheckKey, files, reg.OCRProviderTerms, false); publishErr != nil {
			t.Fatalf("publish OpenAI bundle: %v", publishErr)
		}
		testSealOpenAIActivation(t, l, reg, cap, visionKey, debit.CheckKey, hashLine(files["manifest.json"]), activation)
		if _, proofErr := proofCheck(l, visionKey, debit.CheckKey, reg.OCRProviderTerms); proofErr != nil {
			t.Fatalf("verify OpenAI bundle: %v", proofErr)
		}
		reg.Frameworks[0].OCR = &registry.OCR{SchemaVersion: 2, VisionRecipe: registry.CurrentVisionRecipe, Checkers: []registry.OCRChecker{
			{CheckerRecipe: "claude-opus-5-5/high/framework-ocr-check-1", CheckerTerms: claudeTermsID},
			{CheckerRecipe: "gpt-6-astra/high/framework-ocr-check-2", CheckerTerms: openAITermsID},
		}}
		reg.Frameworks[0].OCR.VisionTerms = googleTermsID
		captureCheck := func() captureRow {
			t.Helper()
			row, selectionErr := captureEditionSelection(context.Background(), l, captureEdition{
				row:     captureRow{Code: cap.Code, Version: cap.Version, PDFSHA256: cap.SourceSHA256},
				edition: reg.Frameworks[0], pdf: []byte("synthetic"),
			}, reg.OCRProviderTerms, func(context.Context, []byte) (int, error) { return 1, nil }, func(context.Context, []byte) ([]string, error) { return []string{""}, nil }, nil)
			if selectionErr != nil {
				t.Fatal(selectionErr)
			}
			return row
		}
		row := captureCheck()
		if row.Checker.Status != "verified" || row.checkKey != debit.CheckKey {
			t.Fatalf("capture OpenAI selection: %+v", row)
		}
		bothCheckers := reg.Frameworks[0].OCR.Checkers
		reg.Frameworks[0].OCR.Checkers = bothCheckers[1:]
		row = captureCheck()
		if row.Checker.Status != "verified" || row.checkKey != debit.CheckKey {
			t.Fatalf("capture OpenAI-only selection: %+v", row)
		}
		reg.Frameworks[0].OCR.Checkers = bothCheckers
		openAIPath := filepath.Join(work, "ocr", "check", debit.CheckKey)
		if renameErr := os.Rename(openAIPath, openAIPath+"-hidden"); renameErr != nil {
			t.Fatal(renameErr)
		}
		row = captureCheck()
		if row.Checker.Status != "missing" {
			t.Fatalf("capture missing candidates: %+v", row)
		}
		if renameErr := os.Rename(openAIPath+"-hidden", openAIPath); renameErr != nil {
			t.Fatal(renameErr)
		}
		selectedKeys, selectionErr := prepareCheckerKeys(reg, cap, hashLine(vision.Manifest))
		if selectionErr != nil {
			t.Fatal(selectionErr)
		}
		candidates := []checkerCandidate{{key: selectedKeys[0], termsID: claudeTermsID, valid: true}, {key: selectedKeys[1], termsID: openAITermsID, valid: true}}
		for _, tc := range []struct {
			name  string
			items []checkerCandidate
			want  int
		}{
			{"missing Claude then OpenAI", candidates, 1},
			{"OpenAI only", candidates[1:], 0},
		} {
			t.Run(tc.name, func(t *testing.T) {
				index, status, bound, selectErr := selectLiveChecker(l, visionKey, tc.items, reg.OCRProviderTerms)
				if selectErr != nil || status != "verified" || index != tc.want || bound == nil {
					t.Fatalf("index=%d status=%s bound=%v error=%v", index, status, bound, selectErr)
				}
			})
		}
		claudeKey, keyErr := selectedKeys[0].digest()
		if keyErr != nil {
			t.Fatal(keyErr)
		}
		invalidPath := filepath.Join(work, "ocr", "check", claudeKey)
		if mkdirErr := os.Mkdir(invalidPath, 0700); mkdirErr != nil {
			t.Fatal(mkdirErr)
		}
		row = captureCheck()
		if row.Checker.Status != "verified" || row.checkKey != debit.CheckKey {
			t.Fatalf("capture invalid Claude then OpenAI: %+v", row)
		}
		index, status, _, selectErr := selectLiveChecker(l, visionKey, candidates, reg.OCRProviderTerms)
		if selectErr != nil || index != 1 || status != "verified" {
			t.Fatalf("invalid Claude then OpenAI: index=%d status=%s error=%v", index, status, selectErr)
		}
		if removeErr := os.Remove(invalidPath); removeErr != nil {
			t.Fatal(removeErr)
		}
		if reuseErr := prepareCheck(context.Background(), l, visionKey, reg, cap, 2, 4640000, false, func() time.Time { return *now }, client); reuseErr != nil || posts != 1 {
			t.Fatalf("reuse OpenAI checker: posts=%d error=%v", posts, reuseErr)
		}
		savedClaudeTerms := reg.OCRProviderTerms[claudeTermsID]
		delete(reg.OCRProviderTerms, claudeTermsID)
		if reuseErr := prepareCheck(context.Background(), l, visionKey, reg, cap, 2, 4640000, false, func() time.Time { return *now }, client); reuseErr != nil || posts != 1 {
			t.Fatalf("reuse after invalid first terms: posts=%d error=%v", posts, reuseErr)
		}
		reg.OCRProviderTerms[claudeTermsID] = savedClaudeTerms
		reg.Frameworks[0].OCR = nil
		visionPath := filepath.Join(work, "ocr", "vision", visionKey)
		activationPath := filepath.Join(work, "ocr", "activation", activation+".json")
		sealedRoot, pathErr := filepath.EvalSymlinks(t.TempDir())
		if pathErr != nil {
			t.Fatal(pathErr)
		}
		copyTree := func(src, dst string) {
			t.Helper()
			copyErr := filepath.WalkDir(src, func(path string, entry fs.DirEntry, walkErr error) error {
				if walkErr != nil {
					return walkErr
				}
				rel, relErr := filepath.Rel(src, path)
				if relErr != nil {
					return relErr
				}
				target := filepath.Join(dst, rel)
				if entry.IsDir() {
					return os.MkdirAll(target, 0700)
				}
				data, readErr := os.ReadFile(path)
				if readErr != nil {
					return readErr
				}
				return os.WriteFile(target, data, 0600)
			})
			if copyErr != nil {
				t.Fatal(copyErr)
			}
		}
		visionDigest := hashLine(vision.Manifest)
		checkDigest := hashLine(files["manifest.json"])
		copyTree(visionPath, filepath.Join(sealedRoot, "ocr", "vision", visionDigest))
		copyTree(filepath.Join(work, "ocr", "check", debit.CheckKey), filepath.Join(sealedRoot, "ocr", "check", checkDigest))
		copyTree(filepath.Join(work, "ocr", "activation"), filepath.Join(sealedRoot, "ocr", "activation"))
		verified, verifyErr := l.verifyStateRecords(l.head, len(l.records), l.head, uint64(len(l.records)-1))
		if verifyErr != nil {
			t.Fatal(verifyErr)
		}
		sealed := testSealedReader(t, sealedRoot)
		source := sealedBundleSource{root: sealedRoot, sealed: &sealed}
		if _, proofErr := proofCheckFromSource(source, "vision", visionDigest, checkDigest, verified, sealedApprovalReader(sealed), reg.OCRProviderTerms); proofErr != nil {
			t.Fatalf("sealed OpenAI proof: %v", proofErr)
		}
		delete(sealed.bound, "ocr/activation/"+activation+".json")
		if _, proofErr := proofCheckFromSource(source, "vision", visionDigest, checkDigest, verified, sealedApprovalReader(sealed), reg.OCRProviderTerms); proofErr == nil {
			t.Fatal("sealed proof accepted unbound activation")
		}
		activationBytes, readErr := os.ReadFile(activationPath)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if writeErr := os.WriteFile(activationPath, []byte("{}"), 0600); writeErr != nil {
			t.Fatal(writeErr)
		}
		if _, proofErr := proofCheck(l, visionKey, debit.CheckKey, reg.OCRProviderTerms); proofErr == nil {
			t.Fatal("proof accepted altered activation")
		}
		if writeErr := os.WriteFile(activationPath, activationBytes, 0600); writeErr != nil {
			t.Fatal(writeErr)
		}
		for name, change := range mutations {
			t.Run("proof "+name, func(t *testing.T) {
				changed := attempts[id].record
				change(&changed)
				if proofErr := proofOpenAIDebit(vision, visionPath, nil, key, changed); proofErr == nil {
					t.Fatal("proof accepted mismatched debit")
				}
			})
		}
		_, claudeRecipe, recipeErr := encodeCheckerRecipe()
		if recipeErr != nil {
			t.Fatal(recipeErr)
		}
		wrongKey := key
		wrongKey.Recipe = claudeRecipe
		claudeTerms, marshalErr := json.Marshal(reg.OCRProviderTerms[claudeTermsID])
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		wrongKey.Terms = hashLine(claudeTerms)
		if proofErr := proofOpenAIDebit(vision, visionPath, nil, wrongKey, attempts[id].record); proofErr == nil {
			t.Fatal("proof accepted Claude recipe for OpenAI debit")
		}
		wrongFiles, buildErr := buildCheckFiles(l, vision, cap, wrongKey, id)
		if buildErr != nil {
			t.Fatal(buildErr)
		}
		wrongDigest, digestErr := wrongKey.digest()
		if digestErr != nil {
			t.Fatal(digestErr)
		}
		if publishErr := publishCheckFiles(l, sequence, visionKey, wrongDigest, wrongFiles, reg.OCRProviderTerms, false); publishErr == nil {
			t.Fatal("published OpenAI evidence under Claude key")
		}
	}
	if want == stateUnpriced {
		if attempts[id].cost != debit.Reserved || evidence.Reason == "" {
			t.Fatalf("unpriced cost = %d, reason = %q", attempts[id].cost, evidence.Reason)
		}
	} else {
		_, usage, _ := parseOpenAIResponse([]byte(response), pages)
		cost, priced := openAIPrice(usage)
		if !priced || attempts[id].cost != cost || evidence.Usage == nil || evidence.Usage.Input != usage.Input || evidence.Usage.Output != usage.Output || evidence.Usage.Total != usage.Total {
			t.Fatalf("cost = %d, usage = %+v", attempts[id].cost, evidence.Usage)
		}
	}
	_, parsedUsage, _ := parseOpenAIResponse([]byte(response), pages)
	if parsedUsage.InputValid {
		reason := inputBreachReason(parsedUsage.Input, debit.AdmittedInputTokens)
		if reason != "" {
			breachIndex, evidenceIndex := -1, -1
			for i, record := range l.records {
				if record.Kind == "input_bound_breach" && record.ID == id {
					breachIndex = i
					if record.Input != parsedUsage.Input || record.Reason != reason {
						t.Fatalf("wrong breach: %+v", record)
					}
				}
				if record.Kind == "evidence" && record.ID == id {
					evidenceIndex = i
				}
			}
			if breachIndex < 0 || evidenceIndex <= breachIndex {
				t.Fatal("breach not recorded before evidence")
			}
		}
	}
	sendIndex, approvalIndex := -1, -1
	for i, record := range l.records {
		if record.Kind == "send" && record.Operation == "checker" && record.Parent == id {
			sendIndex = i
		}
	}
	if sendIndex >= 0 {
		for i, record := range l.records {
			if record.Kind == "body_approved" && record.Parent == l.records[sendIndex].ID {
				approvalIndex = i
			}
		}
	}
	if sendIndex < 0 || approvalIndex < 0 {
		t.Fatal("missing OpenAI send audit")
	}
	send, approval := l.records[sendIndex], l.records[approvalIndex]
	if send.Kind != "send" || send.Operation != "checker" || send.Parent != id || send.PreflightID != identity.PreflightID || approval.Kind != "body_approved" || approval.Parent != send.ID || send.TermsID != openAITermsID || send.TermsDigest != key.Terms {
		t.Fatal("missing OpenAI send audit")
	}
	changes := map[string]func(*ledgerRecord){
		"input":        func(r *ledgerRecord) { r.InputDigest = strings.Repeat("1", 64) },
		"checker key":  func(r *ledgerRecord) { r.CheckKey = strings.Repeat("1", 64) },
		"preflight":    func(r *ledgerRecord) { r.PreflightID = strings.Repeat("1", 32) },
		"terms digest": func(r *ledgerRecord) { r.TermsDigest = strings.Repeat("1", 64) },
		"terms id":     func(r *ledgerRecord) { r.TermsID = claudeTermsID },
		"parent":       func(r *ledgerRecord) { r.Parent = strings.Repeat("1", 32) },
	}
	for name, change := range changes {
		t.Run("replay "+name, func(t *testing.T) {
			tampered := append([]ledgerRecord(nil), l.records...)
			change(&tampered[sendIndex])
			if _, replayErr := replayLedger(tampered); replayErr == nil {
				t.Fatal("replay accepted changed send binding")
			}
		})
	}
	if (want == stateFailed && len(mutate) == 0) || want == stateSucceeded {
		if err = l.Close(); err != nil {
			t.Fatal(err)
		}
		l, err = openLedgerWithContext(context.Background(), managed, work, func() time.Time { return *now })
		if err != nil {
			t.Fatal(err)
		}
		testCaptureClaudeAfterOpenAI(t, l, reg, cap, visionKey, vision, pages, activation, *now, want == stateSucceeded)
	}
	if parsedUsage.InputValid && inputBreachReason(parsedUsage.Input, debit.AdmittedInputTokens) != "" {
		if err = l.Close(); err != nil {
			t.Fatal(err)
		}
		l, err = openLedgerWithContext(context.Background(), managed, work, func() time.Time { return *now })
		if err != nil {
			t.Fatal(err)
		}
		if latestOverrun(l.records, cap) != id {
			t.Fatal("breach stop not reconstructed")
		}
		attempts, err = l.attempts()
		if err != nil || attempts[id].state != want {
			t.Fatalf("reopened attempt state: %v", err)
		}
	}
}

func TestPreflightConsumption_ProviderAndOperation(t *testing.T) {
	for _, tc := range []struct {
		kind, operation, terms string
		valid                  bool
	}{
		{"openai", "", openAITermsID, true},
		{"claude", "", openAITermsID, false},
		{"send", "count", openAITermsID, false},
		{"claude", "", claudeTermsID, true},
		{"send", "count", claudeTermsID, true},
		{"openai", "", claudeTermsID, false},
	} {
		t.Run(tc.kind+tc.operation+tc.terms, func(t *testing.T) {
			at := "2026-12-01T00:00:00Z"
			preflight := ledgerRecord{Kind: "send", ID: "p", Operation: "preflight", TermsID: tc.terms, At: at}
			record := ledgerRecord{Kind: tc.kind, Operation: tc.operation, PreflightID: "p", TermsID: tc.terms, At: at}
			s := sendReplay{preflights: map[string]ledgerRecord{"p": preflight}, preflightOK: map[string]bool{"p": true}, consumed: map[string]bool{}, preflightAt: map[string]time.Time{}}
			err := s.consumePreflight(record)
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v error=%v", tc.valid, err)
			}
		})
	}
}

func TestProofOpenAIDebit_RejectsOversizeBeforeReadingImages(t *testing.T) {
	root, _, key, record := openAIDebitFixture(t)
	activation := activationFixture(t)
	activation.PageCount = 11
	var err error
	record.ActivationSHA256, err = writeOpenAIActivation(root, activation)
	if err != nil {
		t.Fatal(err)
	}
	vision := bundleContents{Pages: make([]bundlePage, 11)}
	vision.Vision.Images = make([]fileReference, 11)
	for i := range vision.Pages {
		vision.Vision.Images[i].Size = maxPageBytes
	}
	err = proofOpenAIDebit(vision, filepath.Join(root, "ocr", "vision", "missing"), nil, key, record)
	if err == nil || !strings.Contains(err.Error(), "checker request exceeds limit") {
		t.Fatalf("oversize proof: %v", err)
	}
}
