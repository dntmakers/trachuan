package ocr

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func testCorrectionRecord() ledgerRecord {
	id, digest := strings.Repeat("a", 32), strings.Repeat("b", 64)
	return ledgerRecord{Kind: "ocr_correction", RunID: id, Sequence: 1, Previous: digest, AgentRunID: id, CorrectionKey: strings.Repeat("c", 64), ModelID: "model", VisionManifestSHA256: strings.Repeat("d", 64), SourceCheckManifestSHA256: strings.Repeat("e", 64), TermsID: "terms", TermsDigest: digest, Evidence: strings.Repeat("f", 64), At: "2026-12-01T00:00:00Z"}
}

func TestCorrectionRecord_RoundTripAndReplay(t *testing.T) {
	record := testCorrectionRecord()
	encoded, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	a, b, c, d, e, f := strings.Repeat("a", 32), strings.Repeat("b", 64), strings.Repeat("c", 64), strings.Repeat("d", 64), strings.Repeat("e", 64), strings.Repeat("f", 64)
	expected := `{"kind":"ocr_correction","run_id":"` + a + `","sequence":1,"previous":"` + b + `","agent_run_id":"` + a + `","correction_key":"` + c + `","model_id":"model","vision_manifest_sha256":"` + d + `","source_check_manifest_sha256":"` + e + `","terms_id":"terms","terms_digest":"` + b + `","evidence_sha256":"` + f + `","at":"2026-12-01T00:00:00Z"}`
	if string(encoded) != expected {
		t.Fatalf("unexpected encoding: %s", encoded)
	}
	var decoded ledgerRecord
	if err = json.Unmarshal(encoded, &decoded); err != nil || decoded != record {
		t.Fatalf("decoded=%+v err=%v", decoded, err)
	}
	if _, err = replayLedger([]ledgerRecord{{Kind: "init"}, record}); err != nil {
		t.Fatal(err)
	}
	sameKey := record
	sameKey.AgentRunID = strings.Repeat("1", 32)
	if _, err = replayLedger([]ledgerRecord{{Kind: "init"}, record, sameKey}); err == nil {
		t.Fatal("accepted duplicate correction key")
	}
	sameRun := record
	sameRun.CorrectionKey = strings.Repeat("2", 64)
	if _, err = replayLedger([]ledgerRecord{{Kind: "init"}, record, sameRun}); err == nil {
		t.Fatal("accepted duplicate correction run")
	}
	check := ledgerRecord{Kind: "agent_check", RunID: record.RunID, Sequence: 1, Previous: record.Previous, AgentRunID: record.AgentRunID, CheckKey: record.CorrectionKey, ModelID: "model", TermsID: "terms", TermsDigest: record.TermsDigest, Evidence: record.Evidence, At: record.At}
	if _, err = replayLedger([]ledgerRecord{{Kind: "init"}, check, record}); err == nil {
		t.Fatal("accepted a run ID shared with a Vision check")
	}
	check.AgentRunID = strings.Repeat("3", 32)
	if _, err = replayLedger([]ledgerRecord{{Kind: "init"}, check, record}); err != nil {
		t.Fatalf("rejected a correction key equal to a check key: %v", err)
	}
	for name, change := range map[string]func(*ledgerRecord){
		"kind":            func(r *ledgerRecord) { r.Kind = "agent_check" },
		"run":             func(r *ledgerRecord) { r.RunID = "bad" },
		"previous":        func(r *ledgerRecord) { r.Previous = "bad" },
		"agent run":       func(r *ledgerRecord) { r.AgentRunID = "bad" },
		"key":             func(r *ledgerRecord) { r.CorrectionKey = "bad" },
		"empty model":     func(r *ledgerRecord) { r.ModelID = "" },
		"long model":      func(r *ledgerRecord) { r.ModelID = strings.Repeat("x", 257) },
		"NUL model":       func(r *ledgerRecord) { r.ModelID = "a\x00b" },
		"vision":          func(r *ledgerRecord) { r.VisionManifestSHA256 = "bad" },
		"source":          func(r *ledgerRecord) { r.SourceCheckManifestSHA256 = "" },
		"terms":           func(r *ledgerRecord) { r.TermsID = "" },
		"terms digest":    func(r *ledgerRecord) { r.TermsDigest = "bad" },
		"evidence":        func(r *ledgerRecord) { r.Evidence = "bad" },
		"time":            func(r *ledgerRecord) { r.At = "2026-12-01T07:00:00+07:00" },
		"check key":       func(r *ledgerRecord) { r.CheckKey = strings.Repeat("c", 64) },
		"cost":            func(r *ledgerRecord) { r.Cost = 1 },
		"reservation":     func(r *ledgerRecord) { r.Reserved = 1 },
		"parent":          func(r *ledgerRecord) { r.Parent = "send" },
		"edition":         func(r *ledgerRecord) { r.Code = "example" },
		"usage reference": func(r *ledgerRecord) { r.InputDigest = strings.Repeat("c", 64) },
	} {
		bad := record
		change(&bad)
		if _, err = replayLedger([]ledgerRecord{{Kind: "init"}, bad}); err == nil {
			t.Errorf("%s: accepted invalid record %+v", name, bad)
		}
	}
	for name, change := range map[string]func(*ledgerRecord){
		"correction key on check": func(r *ledgerRecord) { r.CorrectionKey = strings.Repeat("c", 64) },
		"vision on check":         func(r *ledgerRecord) { r.VisionManifestSHA256 = strings.Repeat("d", 64) },
		"source on check":         func(r *ledgerRecord) { r.SourceCheckManifestSHA256 = strings.Repeat("e", 64) },
	} {
		bad := check
		change(&bad)
		if _, err = replayLedger([]ledgerRecord{{Kind: "init"}, bad}); err == nil {
			t.Errorf("%s: accepted correction fields", name)
		}
	}
	other := ledgerRecord{Kind: "uncertain", RunID: record.RunID, ID: strings.Repeat("4", 32), At: record.At, CorrectionKey: record.CorrectionKey}
	if _, err = replayLedger([]ledgerRecord{{Kind: "init"}, other}); err == nil {
		t.Fatal("accepted correction fields on another record kind")
	}
}

func TestCorrectionRecord_LedgerAppendAndReopen(t *testing.T) {
	managed, work := testOCRRoots(t)
	if err := initializeLedger(managed, work, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	l, err := openLedger(managed, work)
	if err != nil {
		t.Fatal(err)
	}
	sequence, err := l.beginWriteSequence()
	if err != nil {
		t.Fatal(err)
	}
	entry := testCorrectionRecord()
	entry.RunID, entry.Sequence, entry.Previous = "", 0, ""
	if err = sequence.append(entry); err != nil {
		t.Fatal(err)
	}
	entry.AgentRunID = strings.Repeat("9", 32)
	if err = sequence.append(entry); err == nil {
		t.Fatal("accepted a second completion for one correction key")
	}
	if err = l.Close(); err != nil {
		t.Fatal(err)
	}
	l, err = openLedgerAt(managed, work, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	if got := l.records[len(l.records)-1]; got.Kind != "ocr_correction" || got.AgentRunID != strings.Repeat("a", 32) {
		t.Fatalf("unexpected record: %+v", got)
	}
}

func TestCorrectionRecord_RejectsNoncanonicalLedgerLine(t *testing.T) {
	id, work := strings.Repeat("a", 32), "/synthetic/work"
	at := "2026-12-01T00:00:00Z"
	genesis, err := json.Marshal(ledgerRecord{Kind: "init", Protocol: "body_approval_v1", RunID: id, LedgerID: id, WorkRoot: work, At: at})
	if err != nil {
		t.Fatal(err)
	}
	record := testCorrectionRecord()
	record.Previous = hashLine(genesis)
	line, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	valid := append(append(append([]byte{}, genesis...), '\n'), append(line, '\n')...)
	if _, _, err = readLedger(valid, id, work, liveApprovalReader(work)); err != nil {
		t.Fatalf("rejected canonical record: %v", err)
	}
	for _, mutated := range []string{
		strings.Replace(string(line), `"model_id":"model","vision_manifest_sha256"`, `"vision_manifest_sha256"`, 1),
		strings.Replace(string(line), `"model_id":"model"`, `"model_id":"model","extra":1`, 1),
		strings.Replace(string(line), `"model_id":"model"`, `"model_id":"model","model_id":"model"`, 1),
		strings.Replace(string(line), `"terms_id":"terms",`, ``, 1),
	} {
		data := append(append(append([]byte{}, genesis...), '\n'), []byte(mutated+"\n")...)
		if _, _, readErr := readLedger(data, id, work, liveApprovalReader(work)); readErr == nil {
			t.Fatalf("accepted %s", mutated)
		}
	}
}
