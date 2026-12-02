package ocr

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func testCorrectionAgentSource(t *testing.T, l *ledger, visionKey, work, handoff string, reg *registry.Registry, opts AgentExportOptions, now time.Time) {
	t.Helper()
	vision, err := readBundle(work, "vision", visionKey)
	if err != nil {
		t.Fatal(err)
	}
	term, ok := captureTerm(reg.OCRProviderTerms, agentTermsID, "coding-agents")
	if !ok {
		t.Fatal("invalid agent terms")
	}
	run := strings.Repeat("a", 32)
	_, recipe, err := encodeAgentCheckerRecipe()
	if err != nil {
		t.Fatal(err)
	}
	batches, _, err := encodeAgentBatches(run, vision, recipe, agentTermsID, term)
	if err != nil {
		t.Fatal(err)
	}
	seq, err := l.beginWriteSequence()
	if err != nil {
		t.Fatal(err)
	}
	if err = seq.publishAgent(run, visionKey, vision, batches); err != nil {
		t.Fatal(err)
	}
	reply := []byte(`{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false}],"findings":[{"page":1,"kind":"date","ocr":"synthetic","pdf":"replacement","note":"synthetic","affects_structure":"not_applicable"}]}`)
	receipt, err := json.Marshal(agentReceipt{Batch: 1, ModelID: "synthetic-model", SHA256: hashLine(reply), Size: int64(len(reply)), DispatchedAt: now.Format(time.RFC3339Nano)})
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(work, "ocr", "agent", run)
	if err = os.WriteFile(filepath.Join(root, "receipts.jsonl"), append(receipt, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "batches", "1", "reply.json"), reply, 0600); err != nil {
		t.Fatal(err)
	}
	output, err := importAgentVerified(l, run, visionKey, vision, term, now.AddDate(0, 0, -1), now.AddDate(0, 0, 1), func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	record := agentCompletion(l, output.Key)
	if record == nil {
		t.Fatal("missing completion")
	}
	path, err := agentBundlePath(l, *record)
	if err != nil {
		t.Fatal(err)
	}
	check, err := readBundleDirectory(path, "check")
	if err != nil {
		t.Fatal(err)
	}
	edition := reg.Frameworks[0]
	request, err := json.Marshal(correctionRequest{1, edition.Code, edition.Version, "correction", hashLine(check.Manifest)})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(work, "ocr", "handoff", handoff+".json"), request, 0600); err != nil {
		t.Fatal(err)
	}
	exported, count, err := exportCorrectionLocked(context.Background(), l, reg, edition.Code, edition.Version, handoff, opts, now)
	if err != nil {
		t.Fatal(err)
	}
	if !validHex(exported, 32) || count != 1 {
		t.Fatal("agent source export failed")
	}
	legacy := filepath.Join(work, "ocr", "check", output.Key)
	if err = os.Rename(path, legacy); err != nil {
		t.Fatal(err)
	}
	if _, err = agentBundlePath(l, *record); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(legacy, "check.json"), []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	_, _, err = resolveCorrectionSourceBundle(l, visionKey, hashLine(vision.Manifest), strings.Repeat("f", 64), edition.OCR.Checkers, reg.OCRProviderTerms)
	if err == nil || err.Error() != "source check not found" {
		t.Fatalf("unrelated legacy check blocked lookup: %v", err)
	}
	_, _, err = resolveCorrectionSourceBundle(l, visionKey, hashLine(vision.Manifest), hashLine(check.Manifest), edition.OCR.Checkers, reg.OCRProviderTerms)
	if err == nil {
		t.Fatal("accepted damaged selected legacy check")
	}
	if err = os.Rename(legacy, filepath.Join(t.TempDir(), "removed")); err != nil {
		t.Fatal(err)
	}
	_, _, err = resolveCorrectionSourceBundle(l, visionKey, hashLine(vision.Manifest), strings.Repeat("f", 64), edition.OCR.Checkers, reg.OCRProviderTerms)
	if err == nil || err.Error() != "source check not found" {
		t.Fatalf("missing unrelated check blocked lookup: %v", err)
	}
}
