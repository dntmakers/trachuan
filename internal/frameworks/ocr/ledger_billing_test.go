package ocr

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestLedgerReplay_BillingRefusal(t *testing.T) {
	at := "2026-12-01T00:00:00Z"
	run := strings.Repeat("f", 32)
	send := ledgerRecord{Kind: "send", RunID: run, ID: strings.Repeat("1", 32), Operation: "preflight", Code: "example", Version: "2025", PDF: strings.Repeat("a", 64), TermsID: claudeTermsID, TermsDigest: strings.Repeat("b", 64), CheckKey: strings.Repeat("c", 64), InputDigest: strings.Repeat("d", 64), At: at}
	approval := ledgerRecord{Kind: "body_approved", RunID: run, Parent: send.ID, TermsDigest: send.TermsDigest, At: at}
	refusal := ledgerRecord{Kind: "not_sent", RunID: run, Parent: send.ID, Reason: "claude_credit_balance", At: at}
	if _, err := replayLedger([]ledgerRecord{{Kind: "init"}, send, approval, refusal}); err != nil {
		t.Fatalf("valid refusal: %v", err)
	}
	if _, err := replayLedger([]ledgerRecord{{Kind: "init"}, send, approval, refusal, refusal}); err == nil {
		t.Fatal("accepted duplicate refusal")
	}
}

func TestLedgerReplay_RejectsUnboundProviderSwitch(t *testing.T) {
	at := "2026-12-01T00:00:00Z"
	run := strings.Repeat("f", 32)
	send := ledgerRecord{Kind: "send", RunID: run, ID: strings.Repeat("1", 32), Operation: "preflight", Code: "example", Version: "2025", PDF: strings.Repeat("a", 64), TermsID: claudeTermsID, TermsDigest: strings.Repeat("b", 64), CheckKey: strings.Repeat("c", 64), InputDigest: strings.Repeat("d", 64), At: at}
	approval := ledgerRecord{Kind: "body_approved", RunID: run, Parent: send.ID, TermsDigest: send.TermsDigest, At: at}
	refusal := ledgerRecord{Kind: "not_sent", RunID: run, Parent: send.ID, Reason: "claude_credit_balance", At: at}
	alternate := send
	alternate.ID = strings.Repeat("2", 32)
	alternate.TermsID = openAITermsID
	if _, err := replayLedger([]ledgerRecord{{Kind: "init"}, send, approval, refusal, alternate}); err == nil {
		t.Fatal("accepted unbound alternate provider")
	}
}

func TestLedgerReplay_BoundProviderSwitch(t *testing.T) {
	at := "2026-12-01T00:00:00Z"
	run := strings.Repeat("f", 32)
	send := ledgerRecord{Kind: "send", RunID: run, ID: strings.Repeat("1", 32), Operation: "preflight", Code: "example", Version: "2025", PDF: strings.Repeat("a", 64), TermsID: claudeTermsID, TermsDigest: strings.Repeat("b", 64), CheckKey: strings.Repeat("c", 64), InputDigest: strings.Repeat("d", 64), At: at}
	approval := ledgerRecord{Kind: "body_approved", RunID: run, Parent: send.ID, TermsDigest: send.TermsDigest, At: at}
	refusal := ledgerRecord{Kind: "not_sent", RunID: run, Parent: send.ID, Reason: "claude_credit_balance", At: at}
	encoded, err := json.Marshal(refusal)
	if err != nil {
		t.Fatal(err)
	}
	alternate := send
	alternate.ID = strings.Repeat("2", 32)
	alternate.TermsID = openAITermsID
	alternate.SwitchedAfterSHA256 = hashLine(encoded)
	success := ledgerRecord{Kind: "preflight_ok", RunID: run, Parent: alternate.ID, At: at, SwitchedAfterSHA256: alternate.SwitchedAfterSHA256}
	if _, err := replayLedger([]ledgerRecord{{Kind: "init"}, send, approval, refusal, alternate, success}); err != nil {
		t.Fatalf("valid switch: %v", err)
	}
	for _, change := range []string{"digest", "run", "input", "edition", "pdf", "provider", "unknown terms", "success"} {
		t.Run(change, func(t *testing.T) {
			alt, ok := alternate, success
			switch change {
			case "digest":
				alt.SwitchedAfterSHA256 = strings.Repeat("e", 64)
			case "run":
				alt.RunID = strings.Repeat("e", 32)
			case "input":
				alt.InputDigest = strings.Repeat("e", 64)
			case "edition":
				alt.Version = "other"
			case "pdf":
				alt.PDF = strings.Repeat("e", 64)
			case "provider":
				alt.TermsID = claudeTermsID
			case "unknown terms":
				alt.TermsID = "other"
			case "success":
				ok.SwitchedAfterSHA256 = ""
			}
			if _, err := replayLedger([]ledgerRecord{{Kind: "init"}, send, approval, refusal, alt, ok}); err == nil {
				t.Fatal("accepted invalid switch")
			}
		})
	}
}

func TestLedgerReplay_SwitchDigestStaysFixed(t *testing.T) {
	at := "2026-12-01T00:00:00Z"
	run := strings.Repeat("f", 32)
	pre := ledgerRecord{Kind: "send", RunID: run, ID: strings.Repeat("1", 32), Operation: "preflight", Code: "example", Version: "2025", PDF: strings.Repeat("a", 64), TermsID: openAITermsID, TermsDigest: strings.Repeat("b", 64), CheckKey: strings.Repeat("c", 64), InputDigest: strings.Repeat("d", 64), At: at}
	first := ledgerRecord{Kind: "not_sent", RunID: run, Parent: pre.ID, Reason: "credit_balance_exhausted", At: at}
	pre2 := pre
	pre2.ID = strings.Repeat("2", 32)
	second := first
	second.Parent = pre2.ID
	firstData, _ := json.Marshal(first)
	secondData, _ := json.Marshal(second)
	alternate := pre
	alternate.ID = strings.Repeat("3", 32)
	alternate.TermsID = claudeTermsID
	alternate.SwitchedAfterSHA256 = hashLine(firstData)
	alternate2 := alternate
	alternate2.ID = strings.Repeat("4", 32)
	alternate2.SwitchedAfterSHA256 = hashLine(secondData)
	if _, err := replayLedger([]ledgerRecord{{Kind: "init"}, pre, pre2, first, second, alternate, alternate2}); err == nil {
		t.Fatal("accepted a different switch digest")
	}
}

func TestLedgerReplay_UnknownTermsAfterOpenAIRefusal(t *testing.T) {
	at := "2026-12-01T00:00:00Z"
	run := strings.Repeat("f", 32)
	pre := ledgerRecord{Kind: "send", RunID: run, ID: strings.Repeat("1", 32), Operation: "preflight", Code: "example", Version: "2025", PDF: strings.Repeat("a", 64), TermsID: openAITermsID, TermsDigest: strings.Repeat("b", 64), CheckKey: strings.Repeat("c", 64), InputDigest: strings.Repeat("d", 64), At: at}
	refusal := ledgerRecord{Kind: "not_sent", RunID: run, Parent: pre.ID, Reason: "credit_balance_exhausted", At: at}
	data, err := json.Marshal(refusal)
	if err != nil {
		t.Fatal(err)
	}
	alternate := pre
	alternate.ID = strings.Repeat("2", 32)
	alternate.TermsID = "unknown"
	alternate.SwitchedAfterSHA256 = hashLine(data)
	if _, err := replayLedger([]ledgerRecord{{Kind: "init"}, pre, refusal, alternate}); err == nil {
		t.Fatal("accepted unknown alternate terms")
	}
}

func TestLedgerReplay_SwitchedDebitAndSend(t *testing.T) {
	at := "2026-12-01T00:00:00Z"
	run := strings.Repeat("f", 32)
	debit := syntheticOpenAIDebit(t)
	first := ledgerRecord{Kind: "send", RunID: run, ID: strings.Repeat("1", 32), Operation: "preflight", Code: "example", Version: "2025", PDF: strings.Repeat("a", 64), TermsID: claudeTermsID, TermsDigest: strings.Repeat("b", 64), CheckKey: debit.CheckKey, InputDigest: debit.InputDigest, At: at}
	approval := ledgerRecord{Kind: "body_approved", RunID: run, Parent: first.ID, TermsDigest: first.TermsDigest, At: at}
	refusal := ledgerRecord{Kind: "not_sent", RunID: run, Parent: first.ID, Reason: "claude_credit_balance", At: at}
	encoded, err := json.Marshal(refusal)
	if err != nil {
		t.Fatal(err)
	}
	binding := hashLine(encoded)
	next := first
	next.ID = strings.Repeat("2", 32)
	next.TermsID = openAITermsID
	next.SwitchedAfterSHA256 = binding
	ok := ledgerRecord{Kind: "preflight_ok", RunID: run, Parent: next.ID, At: at, SwitchedAfterSHA256: binding}
	debit.Kind = "openai"
	debit.RunID = run
	debit.ID = strings.Repeat("3", 32)
	debit.Code = next.Code
	debit.Version = next.Version
	debit.PDF = next.PDF
	debit.TermsID = next.TermsID
	debit.TermsDigest = next.TermsDigest
	debit.PreflightID = next.ID
	debit.At = at
	debit.SwitchedAfterSHA256 = binding
	paid := next
	paid.ID = strings.Repeat("4", 32)
	paid.Parent = debit.ID
	paid.Operation = "checker"
	paid.PreflightID = next.ID
	records := []ledgerRecord{{Kind: "init"}, first, approval, refusal, next, ok, debit, paid}
	if _, err := replayLedger(records); err != nil {
		t.Fatalf("valid switched send: %v", err)
	}
	paidRefusal := ledgerRecord{Kind: "not_sent", RunID: run, Parent: paid.ID, Reason: "credit_balance_exhausted", At: at}
	if _, err := replayLedger(append(append([]ledgerRecord(nil), records...), paidRefusal)); err == nil {
		t.Fatal("accepted billing refusal on generating send")
	}
	for _, idx := range []int{6, 7} {
		for _, binding := range []string{"", strings.Repeat("e", 64)} {
			altered := append([]ledgerRecord(nil), records...)
			altered[idx].SwitchedAfterSHA256 = binding
			if _, err := replayLedger(altered); err == nil {
				t.Fatalf("accepted invalid binding on record %d", idx)
			}
		}
	}
}

func TestLedgerReplay_RejectsInvalidBillingRefusal(t *testing.T) {
	at := "2026-12-01T00:00:00Z"
	run := strings.Repeat("f", 32)
	send := ledgerRecord{Kind: "send", RunID: run, ID: strings.Repeat("1", 32), Operation: "preflight", Code: "example", Version: "2025", PDF: strings.Repeat("a", 64), TermsID: claudeTermsID, TermsDigest: strings.Repeat("b", 64), CheckKey: strings.Repeat("c", 64), InputDigest: strings.Repeat("d", 64), At: at}
	approval := ledgerRecord{Kind: "body_approved", RunID: run, Parent: send.ID, TermsDigest: send.TermsDigest, At: at}
	refusal := ledgerRecord{Kind: "not_sent", RunID: run, Parent: send.ID, Reason: "claude_credit_balance", At: at}
	for _, tc := range []struct {
		name  string
		alter func(*ledgerRecord, *ledgerRecord)
	}{
		{"wrong provider", func(s, r *ledgerRecord) { s.TermsID = openAITermsID }},
		{"paid id", func(s, r *ledgerRecord) { r.ID = strings.Repeat("2", 32) }},
		{"wrong run", func(s, r *ledgerRecord) { r.RunID = strings.Repeat("e", 32) }},
		{"other reason", func(s, r *ledgerRecord) { r.Reason = "unknown" }},
		{"count", func(s, r *ledgerRecord) { s.Operation = "count" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, r := send, refusal
			tc.alter(&s, &r)
			if _, err := replayLedger([]ledgerRecord{{Kind: "init"}, s, approval, r}); err == nil {
				t.Fatal("accepted invalid refusal")
			}
		})
	}
	if _, err := replayLedger([]ledgerRecord{{Kind: "init"}, send, refusal}); err == nil {
		t.Fatal("accepted refusal without body approval")
	}
}
