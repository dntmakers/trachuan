package ocr

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func publisherExport(t *testing.T, s *ledgerSequence, run, visionKey string, vision bundleContents, terms string, at time.Time) {
	t.Helper()
	_, recipe, err := encodeAgentCheckerRecipe()
	if err != nil {
		t.Fatal(err)
	}
	batches, _, err := encodeAgentBatches(run, vision, recipe, agentTermsID, terms)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.publishAgent(run, visionKey, vision, batches); err != nil {
		t.Fatal(err)
	}
	reply := []byte(`{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false}],"findings":[]}`)
	receipt, err := json.Marshal(agentReceipt{Batch: 1, ModelID: "model", SHA256: hashLine(reply), Size: int64(len(reply)), DispatchedAt: at.Format(time.RFC3339Nano)})
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(s.ledger.work, "ocr", "agent", run)
	if err = os.WriteFile(filepath.Join(root, "receipts.jsonl"), append(receipt, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "batches", "1", "reply.json"), reply, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestAgentPublisher_InterruptedBeforeAppend(t *testing.T) {
	s, work, vm, files := testBundleStore(t)
	recipeBytes, _, err := encodeVisionRecipe()
	if err != nil {
		t.Fatal(err)
	}
	vm.Recipe = fileReference{SHA256: hashLine(recipeBytes), Size: int64(len(recipeBytes))}
	files["recipe.json"] = recipeBytes
	files["manifest.json"], _, err = encodeVisionManifest(vm)
	if err != nil {
		t.Fatal(err)
	}
	visionKey, err := (visionBundleKey{Code: vm.Code, Version: vm.Version, PDF: vm.PDFSHA256, Recipe: vm.Recipe.SHA256, Terms: vm.TermsSHA256}).digest()
	if err != nil {
		t.Fatal(err)
	}
	if err = s.publishBundle("vision", visionKey, files); err != nil {
		t.Fatal(err)
	}
	vision, err := readBundle(work, "vision", visionKey)
	if err != nil {
		t.Fatal(err)
	}
	term := registry.OCRTerms{Provider: "coding-agents", Operations: []registry.OCROperation{}, AccountProfile: "coding-agents-chatgpt", Payload: "Batch JPEGs, exact Vision text, instruction, schema and edition identity.", TrainingUse: "none", Retention: "The public help pages give no Codex-specific retention period.", Exceptions: "Content reaches OpenAI through the subagent and can reach Anthropic through the orchestrating session. The operator verifies that Improve the model for everyone is off before each licensed run and submits no feedback.", TermsURLs: []string{"https://help.openai.com/en/articles/11369540-using-codex-with-your-chatgpt-plan", "https://help.openai.com/en/articles/5722486-how-your-data-is-used-to-improve-model-performance"}, ReadOn: "2026-11-30", ApprovedOn: "2026-11-30", ReviewUntil: "2027-02-28"}
	termBytes, err := json.Marshal(term)
	if err != nil {
		t.Fatal(err)
	}
	terms := hashLine(termBytes)
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	run := strings.Repeat("a", 32)
	publisherExport(t, s, run, visionKey, vision, terms, at)
	_, recipe, err := encodeAgentCheckerRecipe()
	if err != nil {
		t.Fatal(err)
	}
	key, err := (agentCheckerKey{VisionManifest: hashLine(vision.Manifest), Recipe: recipe, Terms: terms, ModelID: "model"}).digest()
	if err != nil {
		t.Fatal(err)
	}
	bundlePath := filepath.Join(work, "ocr", "agent-bundles", "vision_check", key, run)
	oldSync := syncDirectory
	oldSyncFile := syncFile
	t.Cleanup(func() { syncDirectory, syncFile = oldSync, oldSyncFile })
	syncFile = func(f *os.File) error {
		if e := oldSyncFile(f); e != nil {
			return e
		}
		if _, e := os.Stat(filepath.Join(bundlePath, "manifest.json")); e == nil {
			actual, e1 := f.Stat()
			ledgerInfo, e2 := s.ledger.file.Stat()
			if e1 == nil && e2 == nil && os.SameFile(actual, ledgerInfo) {
				return errors.New("interrupted before append")
			}
		}
		return nil
	}
	_, err = importAgentVerified(s.ledger, run, visionKey, vision, terms, at, at.AddDate(0, 0, 1), func() time.Time { return at })
	syncFile = oldSyncFile
	if err == nil {
		t.Fatal("expected interruption")
	}
	choices, err := checkerCandidates([]registry.OCRChecker{{CheckerRecipe: agentRecipeID, CheckerTerms: agentTermsID}}, hashLine(vision.Manifest), map[string]registry.OCRTerms{agentTermsID: term})
	if err != nil {
		t.Fatal(err)
	}
	if index, status, _, e := selectLiveChecker(s.ledger, visionKey, choices, map[string]registry.OCRTerms{agentTermsID: term}); e != nil || index != -1 || status != "missing" {
		t.Fatalf("uncommitted selection: %d %s %v", index, status, e)
	}
	second := strings.Repeat("b", 32)
	publisherExport(t, s, second, visionKey, vision, terms, at)
	result, err := importAgentVerified(s.ledger, second, visionKey, vision, terms, at, at.AddDate(0, 0, 1), func() time.Time { return at })
	if err != nil || result.Key != key {
		t.Fatalf("second run: %+v %v", result, err)
	}
	if index, status, _, e := selectLiveChecker(s.ledger, visionKey, choices, map[string]registry.OCRTerms{agentTermsID: term}); e != nil || index != 0 || status != "verified" {
		t.Fatalf("committed selection: %d %s %v", index, status, e)
	}
	if _, err = importAgentVerified(s.ledger, second, visionKey, vision, terms, at, at.AddDate(0, 0, 1), func() time.Time { return at }); err == nil {
		t.Fatal("accepted duplicate run")
	}
	third := strings.Repeat("c", 32)
	publisherExport(t, s, third, visionKey, vision, terms, at)
	if _, err = importAgentVerified(s.ledger, third, visionKey, vision, terms, at, at.AddDate(0, 0, 1), func() time.Time { return at }); err == nil {
		t.Fatal("accepted duplicate key")
	}
	tamperRun := strings.Repeat("e", 32)
	publisherExport(t, s, tamperRun, visionKey, vision, terms, at)
	tamperReceipt := filepath.Join(work, "ocr", "agent", tamperRun, "receipts.jsonl")
	tamperBytes, err := os.ReadFile(tamperReceipt)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(tamperReceipt, []byte(strings.Replace(string(tamperBytes), `"model_id":"model"`, `"model_id":"tamper"`, 1)), 0600); err != nil {
		t.Fatal(err)
	}
	changed := false
	previousCount := len(s.ledger.records)
	syncDirectory = func(f *os.File) error {
		parent := filepath.Join(work, "ocr", "agent-results")
		entries, e := os.ReadDir(parent)
		if e == nil && !changed {
			for _, entry := range entries {
				if !strings.HasPrefix(entry.Name(), ".bundle-") {
					continue
				}
				stage := filepath.Join(parent, entry.Name())
				actual, e1 := f.Stat()
				info, e2 := os.Stat(stage)
				replyDir, eReply := os.Stat(filepath.Join(stage, "replies"))
				_, e3 := os.Stat(filepath.Join(stage, "batches.json"))
				_, e4 := os.Stat(filepath.Join(stage, "replies", "1.json"))
				path := filepath.Join(stage, "check.json")
				data, e5 := os.ReadFile(path)
				if e1 == nil && e2 == nil && eReply == nil && e3 == nil && e4 == nil && e5 == nil && (os.SameFile(actual, info) || os.SameFile(actual, replyDir)) {
					var evidence agentEvidence
					if e = json.Unmarshal(data, &evidence); e != nil {
						return e
					}
					evidence.ModelID = "altered"
					for i := range evidence.Receipts {
						evidence.Receipts[i].ModelID = "altered"
					}
					data, e = encodeAgentEvidence(evidence)
					if e != nil {
						return e
					}
					if e = os.WriteFile(path, data, 0600); e != nil {
						return e
					}
					changed = true
				}
			}
		}
		return oldSync(f)
	}
	_, err = importAgentVerified(s.ledger, tamperRun, visionKey, vision, terms, at, at.AddDate(0, 0, 1), func() time.Time { return at })
	syncDirectory = oldSync
	if !changed || err == nil || len(s.ledger.records) != previousCount {
		t.Fatalf("altered stage: changed=%t error=%v", changed, err)
	}
	fourth := strings.Repeat("d", 32)
	publisherExport(t, s, fourth, visionKey, vision, terms, at)
	receiptsPath := filepath.Join(work, "ocr", "agent", fourth, "receipts.jsonl")
	receipts, err := os.ReadFile(receiptsPath)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(receiptsPath, []byte(strings.Replace(string(receipts), `"model_id":"model"`, `"model_id":"other"`, 1)), 0600); err != nil {
		t.Fatal(err)
	}
	previousCount = len(s.ledger.records)
	syncDirectory = func(f *os.File) error {
		if len(s.ledger.records) > previousCount {
			return errors.New("interrupted after append")
		}
		return oldSync(f)
	}
	_, err = importAgentVerified(s.ledger, fourth, visionKey, vision, terms, at, at.AddDate(0, 0, 1), func() time.Time { return at })
	syncDirectory = oldSync
	if err == nil || len(s.ledger.records) != previousCount+1 {
		t.Fatalf("post-append interruption: %v, records %d", err, len(s.ledger.records)-previousCount)
	}
	fourthRecord := s.ledger.records[len(s.ledger.records)-1]
	if fourthRecord.AgentRunID != fourth {
		t.Fatal("missing committed run")
	}
	if _, err = proofCheck(s.ledger, visionKey, fourthRecord.CheckKey, map[string]registry.OCRTerms{agentTermsID: term}); err != nil {
		t.Fatalf("committed run not visible: %v", err)
	}
	if _, err = importAgentVerified(s.ledger, fourth, visionKey, vision, terms, at, at.AddDate(0, 0, 1), func() time.Time { return at }); err == nil || len(s.ledger.records) != previousCount+1 {
		t.Fatalf("duplicate committed run: %v", err)
	}
	for i, member := range []string{"evidence", "bundle"} {
		runID := strings.Repeat(string(rune('6'+i)), 32)
		model := "published-" + member
		publisherExport(t, s, runID, visionKey, vision, terms, at)
		path := filepath.Join(work, "ocr", "agent", runID, "receipts.jsonl")
		data, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(path, []byte(strings.Replace(string(data), `"model_id":"model"`, `"model_id":"`+model+`"`, 1)), 0600); e != nil {
			t.Fatal(e)
		}
		newKey, e := (agentCheckerKey{VisionManifest: hashLine(vision.Manifest), Recipe: recipe, Terms: terms, ModelID: model}).digest()
		if e != nil {
			t.Fatal(e)
		}
		evidencePath := filepath.Join(work, "ocr", "agent-results", runID, "check.json")
		checkPath := filepath.Join(work, "ocr", "agent-bundles", "vision_check", newKey, runID, "check.json")
		count := len(s.ledger.records)
		changed := false
		syncDirectory = func(f *os.File) error {
			if !changed {
				_, e1 := os.Stat(evidencePath)
				_, e2 := os.Stat(checkPath)
				if e1 == nil && e2 == nil {
					target := evidencePath
					if member == "bundle" {
						target = checkPath
					}
					data, readErr := os.ReadFile(target)
					if readErr != nil {
						return readErr
					}
					data[0] ^= 1
					if writeErr := os.WriteFile(target, data, 0600); writeErr != nil {
						return writeErr
					}
					changed = true
				}
			}
			return oldSync(f)
		}
		_, e = importAgentVerified(s.ledger, runID, visionKey, vision, terms, at, at.AddDate(0, 0, 1), func() time.Time { return at })
		syncDirectory = oldSync
		if !changed || e == nil || len(s.ledger.records) != count {
			t.Fatalf("published %s altered: changed=%t error=%v", member, changed, e)
		}
	}
	syncModel := "sync-model"
	syncKey, err := (agentCheckerKey{VisionManifest: hashLine(vision.Manifest), Recipe: recipe, Terms: terms, ModelID: syncModel}).digest()
	if err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{strings.Repeat("8", 32), strings.Repeat("9", 32)} {
		publisherExport(t, s, id, visionKey, vision, terms, at)
		path := filepath.Join(work, "ocr", "agent", id, "receipts.jsonl")
		data, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(path, []byte(strings.Replace(string(data), `"model_id":"model"`, `"model_id":"`+syncModel+`"`, 1)), 0600); e != nil {
			t.Fatal(e)
		}
		root := filepath.Join(work, "ocr")
		parents := []string{root, filepath.Join(root, "agent-results"), filepath.Join(root, "agent-bundles"), filepath.Join(root, "agent-bundles", "vision_check"), filepath.Join(root, "agent-bundles", "vision_check", syncKey)}
		seen := make(map[string]bool)
		failed, barrier := false, false
		ledgerInfo, e := s.ledger.file.Stat()
		if e != nil {
			t.Fatal(e)
		}
		ledgerSize := ledgerInfo.Size()
		syncFile = func(f *os.File) error {
			info, statErr := f.Stat()
			if statErr != nil {
				return statErr
			}
			if i == 1 && os.SameFile(info, ledgerInfo) && info.Size() == ledgerSize && len(seen) == len(parents) {
				barrier = true
			}
			return oldSyncFile(f)
		}
		count := len(s.ledger.records)
		syncDirectory = func(f *os.File) error {
			actual, statErr := f.Stat()
			if statErr != nil {
				return statErr
			}
			for _, parent := range parents {
				info, statErr := os.Stat(parent)
				if statErr == nil && os.SameFile(actual, info) {
					if i == 0 && parent == parents[3] {
						if _, e = os.Stat(parents[4]); e == nil {
							failed = true
							return errors.New("ancestor sync failure")
						}
					}
					if i == 1 && len(s.ledger.records) == count {
						if _, e = os.Stat(filepath.Join(parents[4], id, "manifest.json")); e == nil {
							seen[parent] = true
						}
					}
				}
			}
			return oldSync(f)
		}
		_, e = importAgentVerified(s.ledger, id, visionKey, vision, terms, at, at.AddDate(0, 0, 1), func() time.Time { return at })
		syncDirectory, syncFile = oldSync, oldSyncFile
		if i == 0 && (!failed || e == nil) {
			t.Fatalf("expected ancestor sync failure: %v", e)
		}
		if i == 1 {
			if e != nil {
				t.Fatal(e)
			}
			if !barrier {
				t.Error("missing full sync after ancestor syncs before append")
			}
			for _, parent := range parents {
				if !seen[parent] {
					t.Errorf("ancestor not synced before append: %s", parent)
				}
			}
		}
	}
	parallelRuns := []string{strings.Repeat("1", 32), strings.Repeat("2", 32)}
	for _, parallelRun := range parallelRuns {
		publisherExport(t, s, parallelRun, visionKey, vision, terms, at)
		path := filepath.Join(work, "ocr", "agent", parallelRun, "receipts.jsonl")
		data, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(path, []byte(strings.Replace(string(data), `"model_id":"model"`, `"model_id":"racer"`, 1)), 0600); e != nil {
			t.Fatal(e)
		}
	}
	managed := s.ledger.lock.path
	if err = s.ledger.Close(); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, len(parallelRuns))
	for _, parallelRun := range parallelRuns {
		go func(runID string) {
			<-start
			l, e := openLedgerAt(managed, work, at)
			if e == nil {
				_, e = importAgentVerified(l, runID, visionKey, vision, terms, at, at.AddDate(0, 0, 1), func() time.Time { return at })
				e = errors.Join(e, l.Close())
			}
			results <- e
		}(parallelRun)
	}
	close(start)
	first, secondErr := <-results, <-results
	if (first == nil) == (secondErr == nil) {
		t.Fatalf("concurrent imports: %v, %v", first, secondErr)
	}
	failure := first
	if failure == nil {
		failure = secondErr
	}
	if failure.Error() != "agent check already completed" {
		t.Fatalf("concurrent failure: %v", failure)
	}
}
