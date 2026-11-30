package ocr

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestAgentRecovery_Interruptions(t *testing.T) {
	for _, withRecord := range []bool{false, true} {
		t.Run(strconv.FormatBool(withRecord), func(t *testing.T) {
			s, work, _, files := testBundleStore(t)
			visionKey, run := strings.Repeat("e", 64), strings.Repeat("a", 32)
			if err := s.publishBundle("vision", visionKey, files); err != nil {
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
			terms := strings.Repeat("c", 64)
			batches, _, err := encodeAgentBatches(run, vision, recipe, agentTermsID, terms)
			if err != nil {
				t.Fatal(err)
			}
			reply := []byte(`{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false}],"findings":[]}`)
			at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
			receipt := agentReceipt{Batch: 1, ModelID: "model", SHA256: hashLine(reply), Size: int64(len(reply)), DispatchedAt: at.Format(time.RFC3339Nano)}
			key, err := (agentCheckerKey{VisionManifest: hashLine(vision.Manifest), Recipe: recipe, Terms: terms, ModelID: "model"}).digest()
			if err != nil {
				t.Fatal(err)
			}
			check := validatedCheck{Coverage: []checkCoverage{{Page: 1, Readable: true}}, Findings: []checkFinding{}, Verdict: "clean"}
			evidence := agentEvidence{SchemaVersion: 1, RunID: run, CheckKey: key, InputSHA256: vision.InputSHA256, ModelID: "model", BatchesSHA256: hashLine(batches), Receipts: []agentReceipt{receipt}, Replies: []fileReference{{SHA256: hashLine(reply), Size: int64(len(reply))}}, Result: check}
			raw, err := json.Marshal(evidence)
			if err != nil {
				t.Fatal(err)
			}
			if err = s.publishBundle("agent-results", run, map[string][]byte{"check.json": raw, "batches.json": batches, "replies/1.json": reply}); err != nil {
				t.Fatal(err)
			}
			if !withRecord {
				if err = s.publishAgent(run, visionKey, vision, batches); err != nil {
					t.Fatal(err)
				}
				exportPath := filepath.Join(work, "ocr", "agent", run)
				receiptBytes, marshalErr := json.Marshal(receipt)
				if marshalErr != nil {
					t.Fatal(marshalErr)
				}
				if err = os.WriteFile(filepath.Join(exportPath, "receipts.jsonl"), append(receiptBytes, '\n'), 0600); err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(filepath.Join(exportPath, "batches", "1", "reply.json"), reply, 0600); err != nil {
					t.Fatal(err)
				}
				altered := evidence
				altered.Result.Verdict = "flagged"
				bad, marshalErr := json.Marshal(altered)
				if marshalErr != nil {
					t.Fatal(marshalErr)
				}
				path := filepath.Join(work, "ocr", "agent-results", run, "check.json")
				if err = os.WriteFile(path, bad, 0600); err != nil {
					t.Fatal(err)
				}
				if _, err = recoverAgentVerified(s.ledger, run, visionKey, vision, terms, at, at.AddDate(0, 0, 1), func() time.Time { return at }); err == nil {
					t.Fatal("accepted altered result")
				}
				if err = os.WriteFile(path, raw, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if withRecord {
				if err = s.appendAgentCheck(run, key, "model", agentTermsID, terms, hashLine(raw), at.Format(time.RFC3339Nano)); err != nil {
					t.Fatal(err)
				}
			}
			got, err := recoverAgentVerified(s.ledger, run, visionKey, vision, terms, at, at.AddDate(0, 0, 1), func() time.Time { return at.AddDate(1, 0, 0) })
			if err != nil || got.Key != key {
				t.Fatalf("got=%+v err=%v", got, err)
			}
			if _, err = readBundle(work, "check", key); err != nil {
				t.Fatal(err)
			}
			if _, err = os.Stat(filepath.Join(work, "ocr", "agent", run)); !os.IsNotExist(err) {
				t.Fatalf("unexpected export: %v", err)
			}
			otherRun, otherKey := strings.Repeat("2", 32), strings.Repeat("3", 64)
			if err = s.appendAgentCheck(otherRun, otherKey, "model", agentTermsID, terms, hashLine(raw), at.Format(time.RFC3339Nano)); err != nil {
				t.Fatal(err)
			}
			if _, err = recoverAgentVerified(s.ledger, run, visionKey, vision, terms, at, at.AddDate(0, 0, 1), func() time.Time { return at.AddDate(2, 0, 0) }); err != nil {
				t.Fatalf("repeated recovery: %v", err)
			}
			secondRun := strings.Repeat("4", 32)
			secondBatches, _, secondErr := encodeAgentBatches(secondRun, vision, recipe, agentTermsID, terms)
			if secondErr != nil {
				t.Fatal(secondErr)
			}
			secondEvidence := evidence
			secondEvidence.RunID, secondEvidence.BatchesSHA256 = secondRun, hashLine(secondBatches)
			secondRaw, secondErr := json.Marshal(secondEvidence)
			if secondErr != nil {
				t.Fatal(secondErr)
			}
			if secondErr = s.publishBundle("agent-results", secondRun, map[string][]byte{"check.json": secondRaw, "batches.json": secondBatches, "replies/1.json": reply}); secondErr != nil {
				t.Fatal(secondErr)
			}
			if _, secondErr = recoverAgentVerified(s.ledger, secondRun, visionKey, vision, terms, at, at.AddDate(0, 0, 1), func() time.Time { return at }); secondErr == nil {
				t.Fatal("accepted second completion")
			}
			if err = os.WriteFile(filepath.Join(work, "ocr", "agent-results", run, "replies", "1.json"), []byte("tamper"), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err = recoverAgentVerified(s.ledger, run, visionKey, vision, terms, at, at.AddDate(0, 0, 1), func() time.Time { return at }); err == nil {
				t.Fatal("accepted tampered evidence")
			}
		})
	}
}
