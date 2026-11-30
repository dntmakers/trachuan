package ocr

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestAgentCheckRecord_RoundTripAndReplay(t *testing.T) {
	id := strings.Repeat("a", 32)
	digest := strings.Repeat("b", 64)
	record := ledgerRecord{Kind: "agent_check", RunID: id, Sequence: 1, Previous: digest, AgentRunID: id, CheckKey: digest, ModelID: "model", TermsID: "terms", TermsDigest: digest, Evidence: digest, At: "2026-11-30T00:00:00Z"}
	encoded, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	expected := `{"kind":"agent_check","run_id":"` + id + `","sequence":1,"previous":"` + digest + `","agent_run_id":"` + id + `","check_key":"` + digest + `","model_id":"model","terms_id":"terms","terms_digest":"` + digest + `","evidence_sha256":"` + digest + `","at":"2026-11-30T00:00:00Z"}`
	if string(encoded) != expected {
		t.Fatalf("unexpected encoding: %s", encoded)
	}
	var decoded ledgerRecord
	if err := json.Unmarshal(encoded, &decoded); err != nil || decoded != record {
		t.Fatalf("decoded=%+v err=%v", decoded, err)
	}
	if _, err := replayLedger([]ledgerRecord{{Kind: "init"}, record}); err != nil {
		t.Fatal(err)
	}
	if _, err := replayLedger([]ledgerRecord{{Kind: "init"}, record, record}); err == nil {
		t.Fatal("accepted duplicate check")
	}
	for _, change := range []func(*ledgerRecord){
		func(r *ledgerRecord) { r.Kind = "send" },
		func(r *ledgerRecord) { r.RunID = "bad" },
		func(r *ledgerRecord) { r.Previous = "bad" },
		func(r *ledgerRecord) { r.AgentRunID = "bad" },
		func(r *ledgerRecord) { r.CheckKey = "bad" },
		func(r *ledgerRecord) { r.ModelID = "" },
		func(r *ledgerRecord) { r.ModelID = strings.Repeat("x", 257) },
		func(r *ledgerRecord) { r.TermsID = "" },
		func(r *ledgerRecord) { r.TermsDigest = "bad" },
		func(r *ledgerRecord) { r.Evidence = "bad" },
		func(r *ledgerRecord) { r.At = "bad" },
		func(r *ledgerRecord) { r.Cost = 1 },
		func(r *ledgerRecord) { r.Reserved = 1 },
		func(r *ledgerRecord) { r.Parent = "send" },
	} {
		bad := record
		change(&bad)
		if _, err := replayLedger([]ledgerRecord{{Kind: "init"}, bad}); err == nil {
			t.Errorf("accepted invalid record %+v", bad)
		}
	}
}

func TestAgentCheckRecord_LedgerReopenWithVision(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	managed, work := filepath.Join(root, "managed"), filepath.Join(root, "work")
	if mkdirErr := os.Mkdir(managed, 0700); mkdirErr != nil {
		t.Fatal(mkdirErr)
	}
	if mkdirErr := os.Mkdir(work, 0700); mkdirErr != nil {
		t.Fatal(mkdirErr)
	}
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if initErr := initializeLedger(managed, work, now); initErr != nil {
		t.Fatal(initErr)
	}
	l, err := openLedger(managed, work)
	if err != nil {
		t.Fatal(err)
	}
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: strings.Repeat("a", 64), ApprovedOn: "2026-11-28", VisionRequests: 2, ClaudeUSD: "4.64"}
	if _, beginErr := testBegin(l, "vision", cap, "terms", strings.Repeat("b", 64), now, 4_640_000, pageIdentity{Bundle: strings.Repeat("c", 64), Page: 1, Image: strings.Repeat("d", 64)}); beginErr != nil {
		t.Fatal(beginErr)
	}
	sequence, err := l.beginWriteSequence()
	if err != nil {
		t.Fatal(err)
	}
	digest, run := strings.Repeat("e", 64), strings.Repeat("f", 32)
	info, err := l.file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	l.sizeLimit = info.Size() + 1
	if appendErr := sequence.appendAgentCheck(run, digest, "model", "terms", digest, digest, now.Format(time.RFC3339Nano)); appendErr == nil {
		t.Fatal("accepted agent check over ledger capacity")
	}
	l.sizeLimit = 0
	if appendErr := sequence.appendAgentCheck(run, digest, "model", "terms", digest, digest, now.Format(time.RFC3339Nano)); appendErr != nil {
		t.Fatal(appendErr)
	}
	if appendErr := sequence.appendAgentCheck(strings.Repeat("1", 32), digest, "model", "terms", digest, digest, now.Format(time.RFC3339Nano)); appendErr == nil {
		t.Fatal("accepted second check key")
	}
	if closeErr := l.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	l, err = openLedger(managed, work)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	if got := l.records[len(l.records)-1]; got.Kind != "agent_check" || got.AgentRunID != run {
		t.Fatalf("unexpected record: %+v", got)
	}
}

func TestAgentCheckRecord_RejectsNoncanonicalLedgerLine(t *testing.T) {
	id, work := strings.Repeat("a", 32), "/synthetic/work"
	at := "2026-11-30T00:00:00Z"
	genesis, err := json.Marshal(ledgerRecord{Kind: "init", Protocol: "body_approval_v1", RunID: id, LedgerID: id, WorkRoot: work, At: at})
	if err != nil {
		t.Fatal(err)
	}
	record := ledgerRecord{Kind: "agent_check", RunID: id, Sequence: 1, Previous: hashLine(genesis), AgentRunID: id, CheckKey: strings.Repeat("b", 64), ModelID: "model", TermsID: "terms", TermsDigest: strings.Repeat("c", 64), Evidence: strings.Repeat("d", 64), At: at}
	line, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	for _, mutated := range []string{
		strings.Replace(string(line), `"sequence":1`, `"sequence":2`, 1),
		strings.Replace(string(line), `"model_id":"model"`, `"model_id":"model","extra":1`, 1),
		strings.Replace(string(line), `"model_id":"model"`, `"model_id":"model","model_id":"model"`, 1),
	} {
		data := append(append(append([]byte{}, genesis...), '\n'), []byte(mutated+"\n")...)
		if _, _, readErr := readLedger(data, id, work, liveApprovalReader(work)); readErr == nil {
			t.Fatalf("accepted %s", mutated)
		}
	}
}
