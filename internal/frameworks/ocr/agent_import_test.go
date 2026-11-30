package ocr

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAgentImportVerified_PublishesEvidenceAndBundle(t *testing.T) {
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
	if err = s.publishAgent(run, visionKey, vision, batches); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(work, "ocr", "agent", run)
	reply := []byte(`{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false}],"findings":[]}`)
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
	result, err := importAgentVerified(s.ledger, run, visionKey, vision, terms, at, at.AddDate(0, 0, 1), func() time.Time { return at })
	if err != nil {
		t.Fatal(err)
	}
	if result.Verdict != "clean" {
		t.Fatalf("result=%+v", result)
	}
	if _, err = readBundle(work, "check", result.Key); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("export remains: %v", err)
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
}
