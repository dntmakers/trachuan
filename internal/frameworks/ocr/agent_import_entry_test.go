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
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/releaseverify"
)

func TestAgentImportForHome_WritesLedger(t *testing.T) {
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

	term := registry.OCRTerms{Provider: "coding-agents", Operations: []registry.OCROperation{}, AccountProfile: "coding-agents-chatgpt", Payload: "Batch JPEGs, exact Vision text, instruction, schema and edition identity.", TrainingUse: "none", Retention: "The public help pages give no Codex-specific retention period.", Exceptions: "Content reaches OpenAI through the subagent and can reach Anthropic through the orchestrating session. The operator verifies that Improve the model for everyone is off before each licensed run and submits no feedback.", TermsURLs: []string{"https://help.openai.com/en/articles/11369540-using-codex-with-your-chatgpt-plan", "https://help.openai.com/en/articles/5722486-how-your-data-is-used-to-improve-model-performance"}, ReadOn: "2026-11-30", ApprovedOn: "2026-11-30", ReviewUntil: "2027-02-28"}
	rawTerm, err := json.Marshal(term)
	if err != nil {
		t.Fatal(err)
	}
	run := strings.Repeat("a", 32)
	vision, err := readBundle(work, "vision", visionKey)
	if err != nil {
		t.Fatal(err)
	}
	_, recipe, err := encodeAgentCheckerRecipe()
	if err != nil {
		t.Fatal(err)
	}
	batches, _, err := encodeAgentBatches(run, vision, recipe, agentTermsID, hashLine(rawTerm))
	if err != nil {
		t.Fatal(err)
	}
	if err = s.publishAgent(run, visionKey, vision, batches); err != nil {
		t.Fatal(err)
	}
	reply := []byte(`{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false}],"findings":[]}`)
	receipt, err := json.Marshal(agentReceipt{Batch: 1, ModelID: "model", SHA256: hashLine(reply), Size: int64(len(reply)), DispatchedAt: now.Format(time.RFC3339Nano)})
	if err != nil {
		t.Fatal(err)
	}
	export := filepath.Join(work, "ocr", "agent", run)
	if err = os.WriteFile(filepath.Join(export, "receipts.jsonl"), append(receipt, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(export, "batches", "1", "reply.json"), reply, 0600); err != nil {
		t.Fatal(err)
	}
	second := strings.Repeat("b", 32)
	secondBatches, _, err := encodeAgentBatches(second, vision, recipe, agentTermsID, hashLine(rawTerm))
	if err != nil {
		t.Fatal(err)
	}
	if err = s.publishAgent(second, visionKey, vision, secondBatches); err != nil {
		t.Fatal(err)
	}
	secondExport := filepath.Join(work, "ocr", "agent", second)
	if err = os.WriteFile(filepath.Join(secondExport, "receipts.jsonl"), append(receipt, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(secondExport, "batches", "1", "reply.json"), reply, 0600); err != nil {
		t.Fatal(err)
	}
	invalidRun, failedRun := strings.Repeat("c", 32), strings.Repeat("d", 32)
	for _, testRun := range []string{invalidRun, failedRun} {
		b, _, e := encodeAgentBatches(testRun, vision, recipe, agentTermsID, hashLine(rawTerm))
		if e != nil {
			t.Fatal(e)
		}
		if e = s.publishAgent(testRun, visionKey, vision, b); e != nil {
			t.Fatal(e)
		}
		dir := filepath.Join(work, "ocr", "agent", testRun)
		if e = os.WriteFile(filepath.Join(dir, "receipts.jsonl"), append(receipt, '\n'), 0600); e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(dir, "batches", "1", "reply.json"), reply, 0600); e != nil {
			t.Fatal(e)
		}
	}
	managed := l.lock.path
	if err = l.Close(); err != nil {
		t.Fatal(err)
	}
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	target, err := managedForHome(home, true)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(managed, target); err != nil {
		t.Fatal(err)
	}
	reg := &registry.Registry{ParserTable: parse.Default(), Frameworks: []registry.Framework{{Code: v.Code, Version: v.Version, Parser: "parser", OCR: &registry.OCR{SchemaVersion: 2, Source: "source.pdf", VisionRecipe: registry.VisionRecipeV1, VisionTerms: v.TermsID, Checkers: []registry.OCRChecker{{CheckerRecipe: agentRecipeID, CheckerTerms: agentTermsID}}}, Files: []registry.File{{Path: "source.pdf", Format: "pdf", Role: "text", SHA256: hashLine(pdf), Size: int64(len(pdf))}}}}, OCRProviderTerms: map[string]registry.OCRTerms{v.TermsID: visionTerms, agentTermsID: term}}
	opts := AgentExportOptions{ReadPDF: func(registry.File) ([]byte, error) { return pdf, nil }, Count: func(context.Context, []byte) (int, error) { return 1, nil }, Layout: func(context.Context, []byte) ([]string, error) { return []string{""}, nil }, Renderer: &fakePrepareRenderer{dir: t.TempDir(), info: "26.12.0", raster: "26.12.0", pages: [][]byte{jpegBytes.Bytes()}}}
	process := agentImportProcess(t, home, work, reg, pdf, jpegBytes.Bytes())
	process(v.Code, v.Version, strings.Repeat("f", 32), 1)
	handoffPath := filepath.Join(export, "handoff.json")
	handoffBytes, err := os.ReadFile(handoffPath)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(handoffPath); err != nil {
		t.Fatal(err)
	}
	process(v.Code, v.Version, run, 1)
	if _, err = os.Stat(filepath.Join(work, "ocr", "handoff-results", run+".json")); !os.IsNotExist(err) {
		t.Fatalf("legacy export produced handoff: %v", err)
	}
	if err = os.WriteFile(handoffPath, handoffBytes, 0600); err != nil {
		t.Fatal(err)
	}
	resultPath := filepath.Join(work, "ocr", "handoff-results", run+".json")
	if err = os.MkdirAll(filepath.Dir(resultPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(resultPath, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	process(v.Code, v.Version, run, 1)
	if _, err = os.Stat(export); err != nil {
		t.Fatalf("export removed after invalid result: %v", err)
	}
	if err = os.Remove(resultPath); err != nil {
		t.Fatal(err)
	}
	batchPath := filepath.Join(export, "batches.json")
	originalBatches, err := os.ReadFile(batchPath)
	if err != nil {
		t.Fatal(err)
	}
	wrongDigest := strings.Repeat("f", 64)
	badBatches := bytes.Replace(originalBatches, []byte(hashLine(vision.Manifest)), []byte(wrongDigest), 1)
	badHandoff := bytes.Replace(handoffBytes, []byte(hashLine(vision.Manifest)), []byte(wrongDigest), 1)
	if err = os.WriteFile(batchPath, badBatches, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(handoffPath, badHandoff, 0600); err != nil {
		t.Fatal(err)
	}
	process(v.Code, v.Version, run, 1)
	if _, err = os.Stat(resultPath); !os.IsNotExist(err) {
		t.Fatalf("unverified vision wrote result: %v", err)
	}
	if err = os.WriteFile(handoffPath, handoffBytes, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(batchPath, originalBatches, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(batchPath, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	process(v.Code, v.Version, run, 1)
	if err = os.WriteFile(batchPath, originalBatches, 0600); err != nil {
		t.Fatal(err)
	}
	invalidExport := filepath.Join(work, "ocr", "agent", invalidRun)
	if err = os.WriteFile(filepath.Join(invalidExport, "receipts.jsonl"), []byte("invalid\n"), 0600); err != nil {
		t.Fatal(err)
	}
	process(v.Code, v.Version, invalidRun, 1)
	unknownBytes, err := os.ReadFile(filepath.Join(work, "ocr", "handoff-results", invalidRun+".json"))
	if err != nil || !bytes.Contains(unknownBytes, []byte(`"failed_batches":null`)) {
		t.Fatalf("invalid file-level failure: %s %v", unknownBytes, err)
	}
	badReply := []byte(`{"invalid":true}`)
	badReceipt, err := json.Marshal(agentReceipt{Batch: 1, ModelID: "model", SHA256: hashLine(badReply), Size: int64(len(badReply)), DispatchedAt: now.Format(time.RFC3339Nano)})
	if err != nil {
		t.Fatal(err)
	}
	failedExport := filepath.Join(work, "ocr", "agent", failedRun)
	if err = os.WriteFile(filepath.Join(failedExport, "receipts.jsonl"), append(badReceipt, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(failedExport, "batches", "1", "reply.json"), badReply, 0600); err != nil {
		t.Fatal(err)
	}
	process(v.Code, v.Version, failedRun, 1)
	failedBytes, err := os.ReadFile(filepath.Join(work, "ocr", "handoff-results", failedRun+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var failed agentHandoff
	if err = json.Unmarshal(failedBytes, &failed); err != nil || len(failed.FailedBatches) != 1 || failed.FailedBatches[0] != 1 || failed.OutputKey != nil {
		t.Fatalf("invalid failed handoff: %s %v", failedBytes, err)
	}
	if err = os.WriteFile(filepath.Join(failedExport, "receipts.jsonl"), append(receipt, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(failedExport, "batches", "1", "reply.json"), reply, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = importAgentForHome(context.Background(), home, work, reg, v.Code, v.Version, failedRun, opts); err == nil {
		t.Fatal("accepted retry of failed run")
	}
	orphanKey, err := (agentCheckerKey{VisionManifest: hashLine(vision.Manifest), Recipe: recipe, Terms: hashLine(rawTerm), ModelID: "model"}).digest()
	if err != nil {
		t.Fatal(err)
	}
	orphanPath := filepath.Join(work, "ocr", "agent-bundles", "vision_check", orphanKey, second)
	oldSyncFile := syncFile
	interrupted := false
	syncFile = func(f *os.File) error {
		if e := oldSyncFile(f); e != nil {
			return e
		}
		if !interrupted && f.Name() == "OCR ledger" {
			if _, e := os.Stat(filepath.Join(orphanPath, "manifest.json")); e == nil {
				interrupted = true
				return errors.New("interrupted before append")
			}
		}
		return nil
	}
	_, interruptedErr := importAgentForHome(context.Background(), home, work, reg, v.Code, v.Version, second, opts)
	syncFile = oldSyncFile
	if !interrupted || interruptedErr == nil {
		t.Fatalf("expected interruption: %v", interruptedErr)
	}
	oldSyncDir := syncDirectory
	cleanupPath := filepath.Join(work, "ocr", "agent", ".cleanup-"+run)
	syncDirectory = func(f *os.File) error {
		if _, e := os.Stat(cleanupPath); e == nil {
			actual, e1 := f.Stat()
			parent, e2 := os.Stat(filepath.Dir(cleanupPath))
			if e1 == nil && e2 == nil && os.SameFile(actual, parent) {
				return errors.New("cleanup failure")
			}
		}
		return oldSyncDir(f)
	}
	_, cleanupErr := importAgentForHome(context.Background(), home, work, reg, v.Code, v.Version, run, opts)
	syncDirectory = oldSyncDir
	if cleanupErr == nil {
		t.Fatal("expected cleanup failure")
	}
	committedResult, err := os.ReadFile(resultPath)
	if err != nil || !bytes.Contains(committedResult, []byte(`"verdict":"clean"`)) {
		t.Fatalf("success handoff lost after cleanup failure: %s %v", committedResult, err)
	}
	process(v.Code, v.Version, second, 1)
	duplicateResult, err := os.ReadFile(filepath.Join(work, "ocr", "handoff-results", second+".json"))
	if err != nil || !bytes.Contains(duplicateResult, []byte(`"failed_batches":[]`)) {
		t.Fatalf("duplicate result: %s %v", duplicateResult, err)
	}

	if _, err = importAgentForHome(context.Background(), home, work, reg, v.Code, v.Version, run, opts); err == nil {
		t.Fatal("accepted duplicate run")
	}
	resultBytes, err := os.ReadFile(filepath.Join(work, "ocr", "handoff-results", run+".json"))
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(filepath.Join(work, "ocr", "handoff-results", run+".json"))
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > 1024*1024 {
		t.Fatalf("invalid result file: %v", err)
	}
	if _, err = readOCRPrivateFile(filepath.Join(work, "ocr", "handoff-results", run+".json"), 1024*1024); err != nil {
		t.Fatalf("unsafe result file: %v", err)
	}
	var handoff agentHandoff
	if err = json.Unmarshal(resultBytes, &handoff); err != nil || handoff.OutputKey == nil || handoff.OutputManifestSHA256 == nil || handoff.Verdict == nil || handoff.FindingCount == nil || handoff.DroppedEqual == nil || handoff.FailedBatches == nil || len(handoff.FailedBatches) != 0 {
		t.Fatalf("invalid import handoff: %s %v", resultBytes, err)
	}

	l, err = openLedgerWithContext(context.Background(), target, work, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	apiTerms := registry.OCRTerms{Provider: "claude", AccountProfile: "claude-commercial-standard", Operations: []registry.OCROperation{{Origin: "https://api.anthropic.com", Method: "POST", Path: "/v1/messages"}, {Origin: "https://api.anthropic.com", Method: "POST", Path: "/v1/messages/count_tokens"}}, Payload: "synthetic", TrainingUse: "none", Retention: "synthetic", Exceptions: "synthetic", TermsURLs: []string{"https://www.anthropic.com"}, ReadOn: "2026-11-27", ApprovedOn: "2026-11-28", ReviewUntil: "2026-12-01"}
	reg.OCRProviderTerms["synthetic-terms"] = apiTerms
	apiTermsRaw, err := json.Marshal(apiTerms)
	if err != nil {
		t.Fatal(err)
	}
	_, apiRecipe, err := encodeCheckerRecipe()
	if err != nil {
		t.Fatal(err)
	}
	apiKey := checkerKey{VisionManifest: hashLine(vision.Manifest), Recipe: apiRecipe, Terms: hashLine(apiTermsRaw)}
	apiDigest, err := apiKey.digest()
	if err != nil {
		t.Fatal(err)
	}
	pages := []Page{{Image: jpegBytes.Bytes(), Text: "synthetic"}}
	count, err := makeCountReceipt(l, cap, pages, apiKey, 123)
	if err != nil {
		t.Fatal(err)
	}
	id, err := testBegin(l, "claude", cap, "synthetic-terms", apiKey.Terms, now, 4_640_000, pageIdentity{CheckKey: apiDigest, InputDigest: hashReceipt(count)})
	if err != nil {
		t.Fatal(err)
	}
	if err = testPaidSend(withLedgerScope(context.Background(), l, cap, id), "checker", "synthetic-terms", apiKey.Terms, now); err != nil {
		t.Fatal(err)
	}
	apiResult, err := validateCheckResponse(testMessage(t, string(reply)), pages)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = saveCheckEvidence(l, id, apiKey, count, pages, ClaudeUsage{Input: 123, Output: 45, Final: true}, &apiResult, "", now); err != nil {
		t.Fatal(err)
	}
	if err = l.complete(id, 123, 45, now); err != nil {
		t.Fatal(err)
	}
	apiFiles, err := buildCheckFiles(l, vision, cap, apiKey, id)
	if err != nil {
		t.Fatal(err)
	}
	apiManifest, err := decodeCheckManifest(apiFiles["manifest.json"])
	if err != nil {
		t.Fatal(err)
	}
	apiManifest.TermsID = "synthetic-terms"
	apiFiles["manifest.json"], _, err = encodeCheckManifest(apiManifest)
	if err != nil {
		t.Fatal(err)
	}
	seq, err := l.beginWriteSequence()
	if err != nil {
		t.Fatal(err)
	}
	if err = publishCheckFiles(l, seq, visionKey, apiDigest, apiFiles, reg.OCRProviderTerms, false); err != nil {
		t.Fatal(err)
	}
	apiPair := registry.OCRChecker{CheckerRecipe: "claude-opus-5-5/high/framework-ocr-check-1", CheckerTerms: "synthetic-terms"}
	agentPair := reg.Frameworks[0].OCR.Checkers[0]
	agentKey := ""
	for _, record := range l.records {
		if record.Kind == "agent_check" && record.AgentRunID == run {
			agentKey = record.CheckKey
		}
	}
	for _, order := range [][]registry.OCRChecker{{apiPair, agentPair}, {agentPair, apiPair}} {
		wantKey := apiDigest
		if order[0] == agentPair {
			wantKey = agentKey
		}
		want, e := proofCheck(l, visionKey, wantKey, reg.OCRProviderTerms)
		if e != nil || want == nil {
			t.Fatalf("missing proof: %v", e)
		}
		choices, e := checkerCandidates(order, hashLine(vision.Manifest), reg.OCRProviderTerms)
		if e != nil {
			t.Fatal(e)
		}
		index, status, selected, e := selectLiveChecker(l, visionKey, choices, reg.OCRProviderTerms)
		if e != nil || index != 0 || status != "verified" || selected == nil || selected.binding.CheckManifestSHA256 != want.binding.CheckManifestSHA256 {
			t.Fatalf("registry order selection: %d %s %v", index, status, e)
		}
	}
	pairs := reg.Frameworks[0].OCR.Checkers
	reg.Frameworks[0].OCR.Checkers = append(pairs, registry.OCRChecker{CheckerRecipe: "claude-opus-5-5/high/framework-ocr-check-1", CheckerTerms: "absent-claude"}, registry.OCRChecker{CheckerRecipe: "gpt-6-astra/high/framework-ocr-check-2", CheckerTerms: "absent-openai"})
	if err = prepareCheck(context.Background(), l, visionKey, reg, registry.OCRCap{Code: v.Code, Version: v.Version}, 1, 0, false, time.Now, nil); err != nil {
		t.Fatalf("prepare with agent among three pairs: %v", err)
	}
	reg.Frameworks[0].OCR.Checkers = pairs
	rows, err := captureSelectionState(context.Background(), nil, l, true, reg, opts.ReadPDF, opts.Count, opts.Layout, opts.Renderer)
	if err != nil || len(rows) != 1 || rows[0].Checker.Status != "verified" {
		t.Fatalf("capture selection: %+v %v", rows, err)
	}
	orphanManifest, err := os.ReadFile(filepath.Join(orphanPath, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(rows[0].checkPath) != run || *rows[0].Checker.ManifestSHA256 == hashLine(orphanManifest) {
		t.Fatal("capture selected orphan bundle")
	}
	evidencePath := filepath.Join(work, "ocr", "agent-results", run, "check.json")
	originalEvidence, err := os.ReadFile(evidencePath)
	if err != nil {
		t.Fatal(err)
	}
	otherEvidence, err := decodeAgentEvidence(originalEvidence, run)
	if err != nil {
		t.Fatal(err)
	}
	otherEvidence.RunID = strings.Repeat("b", 32)
	substituted, err := encodeAgentEvidence(otherEvidence)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		data []byte
	}{{"missing", nil}, {"altered", append(bytes.Clone(originalEvidence), 'x')}, {"other run", substituted}} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.data == nil {
				if e := os.Remove(evidencePath); e != nil {
					t.Fatal(e)
				}
			} else if e := os.WriteFile(evidencePath, tc.data, 0600); e != nil {
				t.Fatal(e)
			}
			defer func() {
				if e := os.WriteFile(evidencePath, originalEvidence, 0600); e != nil {
					t.Error(e)
				}
			}()
			if _, e := proofCheck(l, visionKey, agentKey, reg.OCRProviderTerms); e == nil {
				t.Error("proof accepted invalid evidence")
			}
			selected, e := captureSelectionState(context.Background(), nil, l, true, reg, opts.ReadPDF, opts.Count, opts.Layout, opts.Renderer)
			if e != nil || len(selected) != 1 || selected[0].Checker.Status != "invalid" {
				t.Errorf("capture selection accepted invalid evidence: %+v %v", selected, e)
			}
		})
	}
	evidenceBatches := filepath.Join(work, "ocr", "agent-results", run, "batches.json")
	if err = os.Rename(evidenceBatches, evidenceBatches+"-saved"); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(evidenceBatches+"-saved", evidenceBatches); err != nil {
		t.Fatal(err)
	}
	_, unsafeErr := readAgentEvidenceDirectory(filepath.Dir(evidenceBatches), run)
	if err = os.Remove(evidenceBatches); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(evidenceBatches+"-saved", evidenceBatches); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(unsafeErr, releaseverify.ErrUnsafePath) {
		t.Errorf("lost unsafe evidence error: %v", unsafeErr)
	}
	evidenceParent := filepath.Join(work, "ocr", "agent-results")
	if err = os.Rename(evidenceParent, evidenceParent+"-saved"); err != nil {
		t.Fatal(err)
	}
	missingRows, missingErr := captureSelectionState(context.Background(), nil, l, true, reg, opts.ReadPDF, opts.Count, opts.Layout, opts.Renderer)
	if err = os.Rename(evidenceParent+"-saved", evidenceParent); err != nil {
		t.Fatal(err)
	}
	if missingErr != nil || len(missingRows) != 1 || missingRows[0].Checker.Status != "invalid" {
		t.Errorf("missing evidence parent: %+v %v", missingRows, missingErr)
	}
	sealed, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source, err := os.Open(filepath.Join(work, "ocr"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = source.Close() }()
	output, err := os.Open(sealed)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = output.Close() }()
	if _, err = sealCapture(rows, source, l.file, liveApprovalReader(work), output); err != nil {
		t.Fatal(err)
	}
	sealedCheck, err := os.ReadFile(filepath.Join(sealed, "ocr", "check", *rows[0].Checker.ManifestSHA256, "manifest.json"))
	if err != nil || hashLine(sealedCheck) != *rows[0].Checker.ManifestSHA256 || bytes.Equal(sealedCheck, orphanManifest) {
		t.Fatalf("capture sealed orphan: %v", err)
	}
	bound := testSealedBindings(t, sealed)
	checks, err := VerifyReplay(sealed, reg, bound)
	if err != nil || checks[EditionKey{Code: v.Code, Version: v.Version}] == nil {
		t.Fatalf("replay: %v", err)
	}
	sealedReader := testSealedReader(t, sealed)
	records, err := readSealedLedger(sealedReader, l.id)
	if err != nil {
		t.Fatal(err)
	}
	duplicate := records.records[len(records.records)-1]
	duplicate.Sequence++
	records.records = append(records.records, duplicate)
	if _, err = proofCheckFromSource(sealedBundleSource{root: sealed, sealed: &sealedReader}, "vision", hashLine(vision.Manifest), *rows[0].Checker.ManifestSHA256, records, sealedApprovalReader(sealedReader), reg.OCRProviderTerms); err == nil {
		t.Fatal("accepted duplicate completion after bundle prefix")
	}
	replyPath := filepath.Join(sealed, "ocr", "check", *rows[0].Checker.ManifestSHA256, "replies", "1.json")
	if err = os.WriteFile(replyPath, []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = VerifyReplay(sealed, reg, bound); err == nil {
		t.Fatal("accepted tampered reply")
	}
	if err = l.Close(); err != nil {
		t.Fatal(err)
	}
	decisions, err := localGateParsed(context.Background(), target, work, reg, nil, opts.ReadPDF, opts.Count, opts.Layout, opts.Renderer, func() time.Time { return now })
	if err != nil || len(decisions) != 1 {
		t.Fatalf("local gate for agent bundle: %+v %v", decisions, err)
	}
}
