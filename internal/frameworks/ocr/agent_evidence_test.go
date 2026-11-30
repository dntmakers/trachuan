package ocr

import (
	"strings"
	"testing"
)

func TestAgentEvidence_EncodesBoundResult(t *testing.T) {
	h := strings.Repeat("a", 64)
	receipt := agentReceipt{Batch: 1, ModelID: "model", SHA256: h, Size: 1, DispatchedAt: "2026-12-01T00:00:00Z"}
	evidence := agentEvidence{SchemaVersion: 1, RunID: strings.Repeat("a", 32), CheckKey: h, InputSHA256: h, ModelID: "model", BatchesSHA256: h, Receipts: []agentReceipt{receipt}, Replies: []fileReference{{SHA256: h, Size: 1}}, Result: validatedCheck{Coverage: []checkCoverage{{Page: 1, Readable: true}}, Findings: []checkFinding{}, Verdict: "clean"}}
	raw, err := encodeAgentEvidence(evidence)
	if err != nil || !strings.Contains(string(raw), `"batches_sha256"`) {
		t.Fatalf("raw=%s err=%v", raw, err)
	}
	evidence.Result.Findings = []checkFinding{{Note: strings.Repeat("x", 16*1024*1024)}}
	if _, err := encodeAgentEvidence(evidence); err == nil {
		t.Fatal("accepted oversized evidence")
	}
}

func TestDecodeAgentEvidence_RejectsNullResultArrays(t *testing.T) {
	h := strings.Repeat("a", 64)
	run := strings.Repeat("a", 32)
	receipt := agentReceipt{Batch: 1, ModelID: "model", SHA256: h, Size: 1, DispatchedAt: "2026-12-01T00:00:00Z"}
	for _, field := range []string{"coverage", "findings"} {
		t.Run(field, func(t *testing.T) {
			evidence := agentEvidence{SchemaVersion: 1, RunID: run, CheckKey: h, InputSHA256: h, ModelID: "model", BatchesSHA256: h, Receipts: []agentReceipt{receipt}, Replies: []fileReference{{SHA256: h, Size: 1}}, Result: validatedCheck{Coverage: []checkCoverage{}, Findings: []checkFinding{}, Verdict: "clean"}}
			if field == "coverage" {
				evidence.Result.Coverage = nil
			} else {
				evidence.Result.Findings = nil
			}
			raw, err := encodeAgentEvidence(evidence)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := decodeAgentEvidence(raw, run); err == nil {
				t.Fatalf("accepted null %s", field)
			}
		})
	}
}
