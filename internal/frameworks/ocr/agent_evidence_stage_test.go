package ocr

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentEvidenceStage_ClosedAndExclusive(t *testing.T) {
	t.Parallel()
	s, work, _, _ := testBundleStore(t)
	run, h := strings.Repeat("a", 32), strings.Repeat("b", 64)
	batches, reply := []byte("batches"), []byte("reply")
	ref := fileReference{SHA256: hashLine(reply), Size: int64(len(reply))}
	evidence := agentEvidence{SchemaVersion: 1, RunID: run, CheckKey: h, InputSHA256: h, ModelID: "model", BatchesSHA256: hashLine(batches), Receipts: []agentReceipt{{Batch: 1, ModelID: "model", SHA256: ref.SHA256, Size: ref.Size, DispatchedAt: "2026-12-01T00:00:00Z"}}, Replies: []fileReference{ref}, Result: validatedCheck{Coverage: []checkCoverage{{Page: 1, Readable: true}}, Findings: []checkFinding{}, Verdict: "clean"}}
	for i := 0; i < 151200; i++ {
		evidence.Result.Findings = append(evidence.Result.Findings, checkFinding{Page: 1, Kind: "article_label", OCR: "a", PDF: "b", Note: "c", AffectsStructure: "not_applicable"})
	}
	raw, err := encodeAgentEvidence(evidence)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{"check.json": raw, "batches.json": batches, "replies/1.json": reply}
	if err = s.publishBundle("agent-results", run, files); err != nil {
		t.Fatal(err)
	}
	if _, err = readAgentEvidenceDirectory(filepath.Join(work, "ocr", "agent-results", run), run); err != nil {
		t.Fatal(err)
	}
	if err = s.publishBundle("agent-results", run, files); err == nil {
		t.Fatal("replaced evidence")
	}
	if err = os.WriteFile(filepath.Join(work, "ocr", "agent-results", run, "replies", "2.json"), []byte("extra"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = readAgentEvidenceDirectory(filepath.Join(work, "ocr", "agent-results", run), run); err == nil {
		t.Fatal("accepted extra reply")
	}
}
