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

func TestAgentRecovery_HandoffForMissingExportBatch(t *testing.T) {
	s, work, manifest, files := testBundleStore(t)
	image := files["images/1.jpg"]
	pages := make([]bundlePage, 9)
	manifest.Images = make([]fileReference, len(pages))
	for i := range pages {
		manifest.Images[i] = fileReference{SHA256: hashLine(image), Size: int64(len(image))}
		pages[i] = bundlePage{Page: i + 1, Text: "synthetic", ImageSHA256: hashLine(image)}
		files["images/"+strconv.Itoa(i+1)+".jpg"] = image
	}
	pageBytes, _, err := encodeBundlePages(pages)
	if err != nil {
		t.Fatal(err)
	}
	files["pages.jsonl"] = pageBytes
	manifest.Pages = fileReference{SHA256: hashLine(pageBytes), Size: int64(len(pageBytes))}
	files["manifest.json"], _, err = encodeVisionManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	visionKey, run := strings.Repeat("e", 64), strings.Repeat("a", 32)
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
	terms := strings.Repeat("c", 64)
	batches, _, err := encodeAgentBatches(run, vision, recipe, agentTermsID, terms)
	if err != nil {
		t.Fatal(err)
	}
	replies := make([][]byte, 2)
	receipts := make([]agentReceipt, 2)
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for i, count := range []int{8, 1} {
		coverage := make([]checkCoverage, count)
		for j := range coverage {
			coverage[j] = checkCoverage{Page: j + 1, Readable: true}
		}
		replies[i], err = json.Marshal(struct {
			WrongDocument bool            `json:"wrong_document"`
			Coverage      []checkCoverage `json:"coverage"`
			Findings      []checkFinding  `json:"findings"`
		}{Coverage: coverage, Findings: []checkFinding{}})
		if err != nil {
			t.Fatal(err)
		}
		receipts[i] = agentReceipt{Batch: i + 1, ModelID: "model", SHA256: hashLine(replies[i]), Size: int64(len(replies[i])), DispatchedAt: at.Format(time.RFC3339Nano)}
	}
	_, raw, err := recomputeAgentEvidence(run, vision, terms, batches, replies, receipts, at, at.AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	if err = s.publishBundle("agent-results", run, map[string][]byte{"check.json": raw, "batches.json": batches, "replies/1.json": replies[0], "replies/2.json": replies[1]}); err != nil {
		t.Fatal(err)
	}
	if err = s.publishAgent(run, visionKey, vision, batches); err != nil {
		t.Fatal(err)
	}
	export := filepath.Join(work, "ocr", "agent", run)
	var receiptLines []byte
	for i, receipt := range receipts {
		line, e := json.Marshal(receipt)
		if e != nil {
			t.Fatal(e)
		}
		receiptLines = append(receiptLines, append(line, '\n')...)
		if e = os.WriteFile(filepath.Join(export, "batches", strconv.Itoa(i+1), "reply.json"), replies[i], 0600); e != nil {
			t.Fatal(e)
		}
	}
	if err = os.WriteFile(filepath.Join(export, "receipts.jsonl"), receiptLines, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.RemoveAll(filepath.Join(export, "batches", "2")); err != nil {
		t.Fatal(err)
	}
	state := &verifiedAgentState{}
	prepare := func(data []byte) error {
		var parsed agentBatches
		if e := json.Unmarshal(data, &parsed); e != nil {
			return e
		}
		h, e := newAgentHandoff(parsed)
		if e != nil {
			return e
		}
		*state = verifiedAgentState{handoff: h, identityVerified: true, recovery: true}
		return prepareAgentHandoff(s.ledger, h)
	}
	output, result := recoverAgentVerified(s.ledger, run, visionKey, vision, terms, at, at.AddDate(0, 0, 1), func() time.Time { return at }, prepare)
	if result == nil {
		t.Fatal("accepted missing batch")
	}
	_, _ = finishAgentImport(s.ledger, state, output, result)
	resultBytes, err := os.ReadFile(filepath.Join(work, "ocr", "handoff-results", run+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var handoff agentHandoff
	if err = json.Unmarshal(resultBytes, &handoff); err != nil || len(handoff.FailedBatches) != 1 || handoff.FailedBatches[0] != 2 {
		t.Fatalf("missing batch outcome: %s %v", resultBytes, err)
	}
}
