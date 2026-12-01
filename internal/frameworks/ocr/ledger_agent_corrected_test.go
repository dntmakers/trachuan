package ocr

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCorrectedCheckRecord_RoundTripAndReplay(t *testing.T) {
	a, b, c, d := strings.Repeat("a", 32), strings.Repeat("b", 64), strings.Repeat("c", 64), strings.Repeat("d", 64)
	record := ledgerRecord{Kind: "agent_check", RunID: a, Sequence: 1, Previous: b, AgentRunID: a, CheckKey: c, ModelID: "model", CorrectedManifestSHA256: d, TermsID: "terms", TermsDigest: b, Evidence: c, At: "2026-12-01T00:00:00Z"}
	encoded, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	expected := `{"kind":"agent_check","run_id":"` + a + `","sequence":1,"previous":"` + b + `","agent_run_id":"` + a + `","check_key":"` + c + `","model_id":"model","corrected_manifest_sha256":"` + d + `","terms_id":"terms","terms_digest":"` + b + `","evidence_sha256":"` + c + `","at":"2026-12-01T00:00:00Z"}`
	if string(encoded) != expected {
		t.Fatalf("unexpected encoding: %s", encoded)
	}
	var decoded ledgerRecord
	if err = json.Unmarshal(encoded, &decoded); err != nil || decoded != record {
		t.Fatalf("decoded=%+v err=%v", decoded, err)
	}
	if operation, key, ok := agentCompletionOperation(record); !ok || operation != "corrected_check" || key != c {
		t.Fatalf("operation %s key %s", operation, key)
	}
	if _, err = replayLedger([]ledgerRecord{{Kind: "init"}, record}); err != nil {
		t.Fatal(err)
	}
	bad := record
	bad.CorrectedManifestSHA256 = "bad"
	if _, err = json.Marshal(bad); err == nil {
		t.Fatal("encoded an invalid corrected manifest")
	}
	other := ledgerRecord{Kind: "init", CorrectedManifestSHA256: d}
	if err = rejectAgentFields(other); err == nil {
		t.Fatal("accepted a corrected manifest outside an agent check")
	}
}
