package ocr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestAgentImportVerified_PublishesEvidenceAndBundle(t *testing.T) {
	s, work, vm, files := testBundleStore(t)
	visionRecipe, _, err := encodeVisionRecipe()
	if err != nil {
		t.Fatal(err)
	}
	vm.Recipe = fileReference{SHA256: hashLine(visionRecipe), Size: int64(len(visionRecipe))}
	files["recipe.json"] = visionRecipe
	files["manifest.json"], _, err = encodeVisionManifest(vm)
	if err != nil {
		t.Fatal(err)
	}
	visionKey, err := (visionBundleKey{Code: vm.Code, Version: vm.Version, PDF: vm.PDFSHA256, Recipe: vm.Recipe.SHA256, Terms: vm.TermsSHA256}).digest()
	if err != nil {
		t.Fatal(err)
	}
	run := strings.Repeat("a", 32)
	if err = s.publishBundle("vision", visionKey, files); err != nil {
		t.Fatal(err)
	}
	vision, err := readBundle(work, "vision", visionKey)
	if err != nil {
		t.Fatal(err)
	}
	_, recipe, err := encodeAgentCheckerRecipe()
	if err != nil {
		t.Fatal(err)
	}
	term := registry.OCRTerms{Provider: "coding-agents", Operations: []registry.OCROperation{}, AccountProfile: "coding-agents-chatgpt", Payload: "Batch JPEGs, exact Vision text, instruction, schema and edition identity.", TrainingUse: "none", Retention: "The public help pages give no Codex-specific retention period.", Exceptions: "Content reaches OpenAI through the subagent and can reach Anthropic through the orchestrating session. The operator verifies that Improve the model for everyone is off before each licensed run and submits no feedback.", TermsURLs: []string{"https://help.openai.com/en/articles/11369540-using-codex-with-your-chatgpt-plan", "https://help.openai.com/en/articles/5722486-how-your-data-is-used-to-improve-model-performance"}, ReadOn: "2026-11-30", ApprovedOn: "2026-11-30", ReviewUntil: "2027-02-28"}
	termBytes, err := json.Marshal(term)
	if err != nil {
		t.Fatal(err)
	}
	terms := hashLine(termBytes)
	batches, _, err := encodeAgentBatches(run, vision, recipe, agentTermsID, terms)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.publishAgent(run, visionKey, vision, batches); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(work, "ocr", "agent", run)
	reply := []byte(`{"wrong_document":true,"coverage":[{"page":1,"readable":true,"missing_text":false}],"findings":[{"page":1,"kind":"article_label","ocr":"synthetic","pdf":"different","note":"n","affects_structure":"not_applicable"}]}`)
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	receipt, err := json.Marshal(agentReceipt{Batch: 1, ModelID: "model", SHA256: hashLine(reply), Size: int64(len(reply)), DispatchedAt: at.Format(time.RFC3339Nano)})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "receipts.jsonl"), append(receipt, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "batches", "1", "reply.json"), reply, 0600); err != nil {
		t.Fatal(err)
	}
	oldExportSync := syncDirectory
	cleanupPath := filepath.Join(work, "ocr", "agent", ".cleanup-"+run)
	agentParentInfo, err := os.Stat(filepath.Dir(cleanupPath))
	if err != nil {
		t.Fatal(err)
	}
	syncDirectory = func(f *os.File) error {
		info, e := f.Stat()
		if e == nil && os.SameFile(info, agentParentInfo) {
			if _, e = os.Stat(cleanupPath); e == nil {
				return errors.New("rename sync failure")
			}
		}
		return oldExportSync(f)
	}
	_, err = importAgentVerified(s.ledger, run, visionKey, vision, terms, at, at.AddDate(0, 0, 1), func() time.Time { return at })
	if err == nil {
		syncDirectory = oldExportSync
		t.Fatal("import skipped rename sync")
	}
	err = cleanupAgentExport(s.ledger, run, hashLine(batches))
	syncDirectory = oldExportSync
	if err == nil {
		t.Fatal("retry skipped rename sync")
	}
	if _, err = os.Stat(filepath.Join(cleanupPath, "batches", "1", "reply.json")); err != nil {
		t.Fatalf("retry removed content before sync: %v", err)
	}
	if err = cleanupCompletedAgentExports(s.ledger); err != nil {
		t.Fatal(err)
	}
	completedEvidence, err := readAgentEvidenceDirectory(filepath.Join(work, "ocr", "agent-results", run), run)
	if err != nil {
		t.Fatal(err)
	}
	result := AgentImportResult{Key: completedEvidence.CheckKey, Verdict: completedEvidence.Result.Verdict}
	if _, err = proofCheck(s.ledger, visionKey, result.Key, map[string]registry.OCRTerms{agentTermsID: term}); err != nil {
		t.Fatalf("agent proof: %v", err)
	}
	newParent := filepath.Join(work, "ocr", "agent-bundles", "vision_check", result.Key)
	if err = os.MkdirAll(newParent, 0700); err != nil {
		t.Fatal(err)
	}
	oldPath := filepath.Join(work, "ocr", "check", result.Key)
	if err = os.MkdirAll(filepath.Dir(oldPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.RemoveAll(oldPath); err != nil {
		t.Fatal(err)
	}
	newPath := filepath.Join(newParent, run)
	copyAgentBundle(t, newPath, oldPath)
	manifestPath := filepath.Join(oldPath, "manifest.json")
	original, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := decodeCheckManifest(original)
	if err != nil {
		t.Fatal(err)
	}
	manifest.Ledger.SHA256 = strings.Repeat("0", 64)
	altered, _, err := encodeCheckManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(manifestPath, altered, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = proofCheck(s.ledger, visionKey, result.Key, map[string]registry.OCRTerms{agentTermsID: term}); err != nil {
		t.Fatalf("run-specific agent proof: %v", err)
	}
	choicesNew, err := checkerCandidates([]registry.OCRChecker{{CheckerRecipe: agentRecipeID, CheckerTerms: agentTermsID}}, hashLine(vision.Manifest), map[string]registry.OCRTerms{agentTermsID: term})
	if err != nil {
		t.Fatal(err)
	}
	if index, status, _, e := selectLiveChecker(s.ledger, visionKey, choicesNew, map[string]registry.OCRTerms{agentTermsID: term}); e != nil || index != 0 || status != "verified" {
		t.Fatalf("run-specific selection: %d %s %v", index, status, e)
	}
	if err = os.Rename(newPath, newPath+"-saved"); err != nil {
		t.Fatal(err)
	}
	if _, err = proofCheck(s.ledger, visionKey, result.Key, map[string]registry.OCRTerms{agentTermsID: term}); err == nil {
		t.Fatal("accepted legacy bundle bound to a different record")
	}
	oldParent := filepath.Dir(oldPath)
	if err = os.Rename(oldParent, oldParent+"-saved"); err != nil {
		t.Fatal(err)
	}
	if index, status, _, e := selectLiveChecker(s.ledger, visionKey, choicesNew, map[string]registry.OCRTerms{agentTermsID: term}); e != nil || index != -1 || status != "invalid" {
		t.Errorf("missing committed bundle: %d %s %v", index, status, e)
	}
	if err = os.Rename(oldParent+"-saved", oldParent); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(manifestPath, original, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = proofCheck(s.ledger, visionKey, result.Key, map[string]registry.OCRTerms{agentTermsID: term}); err != nil {
		t.Fatalf("legacy agent proof: %v", err)
	}
	if err = os.Symlink(filepath.Join(work, "absent"), newPath); err != nil {
		t.Fatal(err)
	}
	if _, err = proofCheck(s.ledger, visionKey, result.Key, map[string]registry.OCRTerms{agentTermsID: term}); err == nil {
		t.Error("accepted dangling run bundle link")
	}
	if err = os.Remove(newPath); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(newParent, newParent+"-saved"); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(filepath.Join(work, "missing-parent"), newParent); err != nil {
		t.Fatal(err)
	}
	if _, err = proofCheck(s.ledger, visionKey, result.Key, map[string]registry.OCRTerms{agentTermsID: term}); err == nil {
		t.Error("accepted dangling bundle ancestor")
	}
	if err = os.Remove(newParent); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(newParent+"-saved", newParent); err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(newParent, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err = proofCheck(s.ledger, visionKey, result.Key, map[string]registry.OCRTerms{agentTermsID: term}); err == nil {
		t.Error("accepted unsafe bundle ancestor")
	}
	if err = os.Chmod(newParent, 0700); err != nil {
		t.Fatal(err)
	}
	choices, err := checkerCandidates([]registry.OCRChecker{{CheckerRecipe: agentRecipeID, CheckerTerms: agentTermsID}}, hashLine(vision.Manifest), map[string]registry.OCRTerms{agentTermsID: term})
	if err != nil {
		t.Fatal(err)
	}
	index, status, selected, err := selectLiveChecker(s.ledger, visionKey, choices, map[string]registry.OCRTerms{agentTermsID: term})
	if err != nil || index != 0 || status != "verified" || selected == nil {
		t.Fatalf("agent selection: %d %s %v", index, status, err)
	}

	check, err := readBundle(work, "check", result.Key)
	if err != nil {
		t.Fatal(err)
	}
	source, err := os.Open(filepath.Join(work, "ocr"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = source.Close() }()
	sealRoot := t.TempDir()
	out, err := os.Open(sealRoot)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = out.Close() }()
	if _, err = sealBundle(source, out, "check", result.Key, hashLine(check.Manifest), false, map[string]fileReference{}); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(sealRoot, "check", hashLine(check.Manifest), "replies", "1.json")); err != nil {
		t.Fatalf("reply not sealed: %v", err)
	}

	for _, name := range []string{"check.json", "batches.json", "replies/1.json"} {
		path := filepath.Join(work, "ocr", "check", result.Key, name)
		original, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(path, append(bytes.Clone(original), 'x'), 0600); e != nil {
			t.Fatal(e)
		}
		if _, e = proofCheck(s.ledger, visionKey, result.Key, map[string]registry.OCRTerms{agentTermsID: term}); e == nil {
			t.Errorf("accepted tampered %s", name)
		}
		if e = os.WriteFile(path, original, 0600); e != nil {
			t.Fatal(e)
		}
	}

	for _, mutation := range []struct {
		name   string
		change func(*agentEvidence)
	}{
		{"receipt outside terms", func(e *agentEvidence) { e.Receipts[0].DispatchedAt = "2027-03-01T00:00:00Z" }},
		{"receipt digest", func(e *agentEvidence) { e.Receipts[0].SHA256 = strings.Repeat("f", 64) }},
	} {
		t.Run(mutation.name, func(t *testing.T) {
			original, readErr := os.ReadFile(filepath.Join(work, "ocr", "check", result.Key, "check.json"))
			if readErr != nil {
				t.Fatal(readErr)
			}
			var evidence agentEvidence
			if readErr = json.Unmarshal(original, &evidence); readErr != nil {
				t.Fatal(readErr)
			}
			mutation.change(&evidence)
			raw, encodeErr := encodeAgentEvidence(evidence)
			if encodeErr != nil {
				t.Fatal(encodeErr)
			}
			temp, readErr := filepath.EvalSymlinks(t.TempDir())
			if readErr != nil {
				t.Fatal(readErr)
			}
			if readErr = os.Chmod(temp, 0700); readErr != nil {
				t.Fatal(readErr)
			}
			if readErr = os.Mkdir(filepath.Join(temp, "replies"), 0700); readErr != nil {
				t.Fatal(readErr)
			}
			for _, name := range []string{"batches.json", "replies/1.json"} {
				data, e := os.ReadFile(filepath.Join(work, "ocr", "check", result.Key, name))
				if e != nil {
					t.Fatal(e)
				}
				if e = os.WriteFile(filepath.Join(temp, name), data, 0600); e != nil {
					t.Fatal(e)
				}
			}
			if readErr = os.WriteFile(filepath.Join(temp, "check.json"), raw, 0600); readErr != nil {
				t.Fatal(readErr)
			}
			forged := check
			forged.Check.Evidence = fileReference{SHA256: hashLine(raw), Size: int64(len(raw))}
			records := append([]ledgerRecord(nil), s.ledger.records[:forged.Check.Ledger.Sequence+1]...)
			records[len(records)-1].Evidence = hashLine(raw)
			prefix := &verifiedPrefix{reference: forged.Check.Ledger, kind: "check", key: result.Key, records: records}
			if mutation.name == "receipt outside terms" {
				livePath := filepath.Join(work, "ocr", "agent-results", run, "check.json")
				liveOriginal, e := os.ReadFile(livePath)
				if e != nil {
					t.Fatal(e)
				}
				if e = os.WriteFile(livePath, raw, 0600); e != nil {
					t.Fatal(e)
				}
				defer func() {
					if e = os.WriteFile(livePath, liveOriginal, 0600); e != nil {
						t.Error(e)
					}
				}()
			}
			_, readErr = proofAgentCheck(vision, forged, temp, visionKey, result.Key, map[string]registry.OCRTerms{agentTermsID: term}, prefix, nil, filepath.Join(work, "ocr"))
			if readErr == nil {
				t.Fatal("accepted forged receipt")
			}
			if mutation.name == "receipt outside terms" && readErr.Error() != "agent evidence mismatch" {
				t.Fatalf("receipt check not reached: %v", readErr)
			}
		})
	}
	if result.Verdict != "rejected" {
		t.Fatalf("result=%+v", result)
	}
	if _, err = readBundle(work, "check", result.Key); err != nil {
		t.Fatal(err)
	}
	finding := checkFinding{Page: 1, Kind: "article_label", OCR: "synthetic", PDF: "different", Note: "n", AffectsStructure: "not_applicable"}
	fd, err := findingDigest(finding)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := json.Marshal(reviewDocument{SchemaVersion: 1, Code: vm.Code, Version: vm.Version, PDFSHA256: vm.PDFSHA256, CheckManifestSHA256: hashLine(check.Manifest), Findings: []reviewFinding{{FindingSHA256: fd, Page: 1, Kind: "article_label"}}})
	if err != nil {
		t.Fatal(err)
	}
	queue, err := os.ReadFile(filepath.Join(work, "ocr", "review", hashLine(check.Manifest)+".json"))
	if err != nil || !bytes.Equal(queue, expected) {
		t.Fatalf("review queue mismatch: %s %v", queue, err)
	}
	if _, err = os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("export remains: %v", err)
	}

	cleanup := filepath.Join(work, "ocr", "agent", ".cleanup-"+run)
	if err = os.MkdirAll(filepath.Join(cleanup, "batches", "1"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(cleanup, "batches", "1", "reply.json"), reply, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(cleanup, "batches.json"), batches, 0600); err != nil {
		t.Fatal(err)
	}
	_, _, _ = exportAgentLocked(context.Background(), s.ledger, &registry.Registry{}, "", "", nil, nil, nil, nil, at)
	if _, err = os.Lstat(cleanup); !os.IsNotExist(err) {
		t.Fatalf("next command left cleanup: %v", err)
	}
	second := strings.Repeat("f", 32)
	batches, _, err = encodeAgentBatches(second, vision, recipe, agentTermsID, terms)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.publishAgent(second, visionKey, vision, batches); err != nil {
		t.Fatal(err)
	}
	root = filepath.Join(work, "ocr", "agent", second)
	if err = os.WriteFile(filepath.Join(root, "receipts.jsonl"), append(receipt, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "batches", "1", "reply.json"), reply, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = importAgentVerified(s.ledger, second, visionKey, vision, terms, at, at.AddDate(0, 0, 1), func() time.Time { return at }); err == nil {
		t.Fatal("accepted second completion")
	}
	if _, err = os.Stat(filepath.Join(work, "ocr", "agent-results", second)); !os.IsNotExist(err) {
		t.Fatalf("unexpected evidence: %v", err)
	}
	third := strings.Repeat("d", 32)
	batches, _, err = encodeAgentBatches(third, vision, recipe, agentTermsID, terms)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.publishAgent(third, visionKey, vision, batches); err != nil {
		t.Fatal(err)
	}
	thirdRoot := filepath.Join(work, "ocr", "agent", third)
	cleanReply := []byte(`{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false}],"findings":[]}`)
	secondReceipt, err := json.Marshal(agentReceipt{Batch: 1, ModelID: "another-model", SHA256: hashLine(cleanReply), Size: int64(len(cleanReply)), DispatchedAt: at.Format(time.RFC3339Nano)})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(thirdRoot, "receipts.jsonl"), append(secondReceipt, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(thirdRoot, "batches", "1", "reply.json"), cleanReply, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = importAgentVerified(s.ledger, third, visionKey, vision, terms, at, at.AddDate(0, 0, 1), func() time.Time { return at }); err != nil {
		t.Fatal(err)
	}
	choices, err = checkerCandidates([]registry.OCRChecker{{CheckerRecipe: agentRecipeID, CheckerTerms: agentTermsID}}, hashLine(vision.Manifest), map[string]registry.OCRTerms{agentTermsID: term})
	if err != nil {
		t.Fatal(err)
	}
	index, status, selected, err = selectLiveChecker(s.ledger, visionKey, choices, map[string]registry.OCRTerms{agentTermsID: term})
	if err != nil || index != 0 || status != "verified" || selected == nil || selected.result.Verdict != "rejected" || choices[0].selectedKey != result.Key {
		t.Fatalf("wrong first model selection: %d %s %v", index, status, err)
	}

}
