package ocr

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProviderRefusal_ReplayAndRecovery(t *testing.T) {
	run := strings.Repeat("f", 32)
	at := "2026-12-01T00:00:00Z"
	debit := syntheticOpenAIDebit(t)
	pre := ledgerRecord{Kind: "send", RunID: run, ID: strings.Repeat("1", 32), Operation: "preflight", Code: "example", Version: "2025", PDF: strings.Repeat("a", 64), TermsID: openAITermsID, TermsDigest: strings.Repeat("b", 64), CheckKey: debit.CheckKey, InputDigest: debit.InputDigest, At: at}
	ok := ledgerRecord{Kind: "preflight_ok", RunID: run, Parent: pre.ID, At: at}
	debit.Kind = "openai"
	debit.RunID = run
	debit.ID = strings.Repeat("2", 32)
	debit.Code = pre.Code
	debit.Version = pre.Version
	debit.PDF = pre.PDF
	debit.TermsID = pre.TermsID
	debit.TermsDigest = pre.TermsDigest
	debit.PreflightID = pre.ID
	debit.At = at
	send := pre
	send.ID = strings.Repeat("3", 32)
	send.Parent = debit.ID
	send.Operation = "checker"
	send.PreflightID = pre.ID
	approval := ledgerRecord{Kind: "body_approved", RunID: run, Parent: send.ID, TermsDigest: send.TermsDigest, At: at}
	refusal := ledgerRecord{Kind: "unpriced", RunID: run, ID: debit.ID, At: at, Failure: "provider_refusal"}
	records := []ledgerRecord{{Kind: "init"}, pre, ok, debit, send, approval, refusal}
	attempts, err := replayLedger(records)
	if err != nil || attempts[debit.ID].state != stateUnpriced || attempts[debit.ID].cost != debit.Reserved {
		t.Fatalf("attempt=%+v err=%v", attempts[debit.ID], err)
	}
	if _, err = replayLedger([]ledgerRecord{{Kind: "init"}, pre, ok, debit, send, refusal}); err == nil {
		t.Fatal("accepted refusal without body approval")
	}
	retry := pre
	retry.ID = strings.Repeat("5", 32)
	if _, err = replayLedger(append(append([]ledgerRecord(nil), records...), retry)); err == nil {
		t.Fatal("accepted checker preflight after provider refusal")
	}
	encoded, err := json.Marshal(refusal)
	if err != nil {
		t.Fatal(err)
	}
	alternate := pre
	alternate.ID = strings.Repeat("4", 32)
	alternate.TermsID = claudeTermsID
	alternate.SwitchedAfterSHA256 = hashLine(encoded)
	if _, err = replayLedger(append(append([]ledgerRecord(nil), records...), alternate)); err == nil {
		t.Fatal("accepted switch after generating refusal")
	}
	forged := refusal
	forged.Evidence = strings.Repeat("a", 64)
	if _, err = replayLedger([]ledgerRecord{{Kind: "init"}, pre, ok, debit, send, approval, forged}); err == nil {
		t.Fatal("accepted refusal with evidence")
	}
	t.Run("recovery", func(t *testing.T) {
		requireOCRFS(t)
		work, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		if _, err = classifyLedgerEvidence(work, records); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(work, "ocr", "calls")
		if err = os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, debit.ID+".json"), []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
		classification, err := classifyLedgerEvidence(work, records)
		if err != nil || !classification.damaged[debit.ID] {
			t.Fatalf("refusal evidence not marked damaged: %+v %v", classification, err)
		}
		superseded := append(append([]ledgerRecord(nil), records...), ledgerRecord{Kind: "supersede", RunID: run, ID: debit.ID, At: at})
		if _, err = classifyLedgerEvidence(work, superseded); err != nil {
			t.Fatalf("superseded refusal blocked ledger: %v", err)
		}
	})
}
