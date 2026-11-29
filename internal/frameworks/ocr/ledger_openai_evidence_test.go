package ocr

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOpenAIReplay_EvidenceAnchor(t *testing.T) {
	debit := syntheticOpenAIDebit(t)
	run, at := strings.Repeat("f", 32), "2026-12-01T00:00:00Z"
	preflight := ledgerRecord{Kind: "send", RunID: run, ID: strings.Repeat("1", 32), Operation: "preflight", Code: "example", Version: "2025", PDF: strings.Repeat("a", 64), TermsID: openAITermsID, TermsDigest: strings.Repeat("b", 64), CheckKey: debit.CheckKey, InputDigest: debit.InputDigest, At: at}
	debit.Kind, debit.RunID, debit.ID, debit.At = "openai", run, strings.Repeat("2", 32), at
	debit.Code, debit.Version, debit.PDF = preflight.Code, preflight.Version, preflight.PDF
	debit.TermsID, debit.TermsDigest, debit.PreflightID = preflight.TermsID, preflight.TermsDigest, preflight.ID
	send := preflight
	send.ID, send.Operation, send.Parent, send.PreflightID = strings.Repeat("3", 32), "checker", debit.ID, preflight.ID
	records := []ledgerRecord{{Kind: "init"}, preflight, {Kind: "preflight_ok", RunID: run, Parent: preflight.ID, At: at}, debit, send, {Kind: "body_approved", RunID: run, Parent: send.ID, TermsDigest: debit.TermsDigest, At: at}, {Kind: "evidence", RunID: run, ID: debit.ID, At: at, Evidence: strings.Repeat("c", 64)}}
	if _, err := replayLedger(records); err != nil {
		t.Fatalf("valid OpenAI evidence rejected: %v", err)
	}
	l := receiptTestLedger(t)
	l.records = records[:len(records)-1]
	plan, err := l.classifyRecovery(time.Date(2026, 12, 1, 0, 11, 0, 0, time.UTC), false)
	if err != nil {
		t.Fatal(err)
	}
	defer plan.close()
	if len(plan.uncertain) != 1 || plan.uncertain[0].ID != debit.ID {
		t.Fatal("approved OpenAI send did not become uncertain")
	}
	l.records = records
	anchored, err := l.classifyRecovery(time.Date(2026, 12, 1, 0, 11, 0, 0, time.UTC), false)
	if err != nil {
		t.Fatal(err)
	}
	defer anchored.close()
	if len(anchored.uncertain) != 0 {
		t.Fatal("anchored OpenAI attempt became uncertain")
	}
	usage := OpenAIUsage{Input: 100, Output: 10, Total: 110, Model: currentOpenAIRecipe().Model, ServiceTier: currentOpenAIRecipe().ServiceTier, PriceVersion: currentOpenAIRecipe().PriceVersion, Final: true}
	cost, ok := openAIPrice(usage)
	if !ok {
		t.Fatal("fixture cannot be priced")
	}
	data, err := json.Marshal(openAICheckEvidence{Version: 2, Attempt: debit.ID, CheckKey: debit.CheckKey, InputDigest: debit.InputDigest, Usage: &usage, Failure: "invalid_result"})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(filepath.Join(l.work, "ocr", "calls"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(l.work, "ocr", "calls", debit.ID+".json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	records[len(records)-1].Evidence = hashLine(data)
	l.records = records
	recovered, err := l.classifyRecovery(time.Date(2026, 12, 1, 0, 11, 0, 0, time.UTC), false)
	if err != nil {
		t.Fatal(err)
	}
	defer recovered.close()
	if len(recovered.results) != 1 || recovered.results[0].Kind != "complete" || recovered.results[0].Cost != cost {
		t.Fatal("published OpenAI evidence was not reconciled")
	}
	complete := ledgerRecord{Kind: "complete", RunID: run, ID: debit.ID, At: at, Evidence: hashLine(data), Usage: &usage, Cost: cost}
	attempts, err := replayLedger(append(records, complete))
	if err != nil {
		t.Fatalf("valid OpenAI completion rejected: %v", err)
	}
	if attempts[debit.ID].state != stateSucceeded || attempts[debit.ID].cost != cost {
		t.Fatal("incorrect OpenAI settlement")
	}
	for name, change := range map[string]func(*OpenAIUsage){
		"output ceiling": func(u *OpenAIUsage) { u.Output = 32001; u.Total = u.Input + u.Output },
		"cache lifetime": func(u *OpenAIUsage) { u.TTL12hTokens = 1 },
	} {
		t.Run(name, func(t *testing.T) {
			bad := usage
			change(&bad)
			badCost, priced := openAIPrice(bad)
			if !priced {
				t.Fatal("fixture is unpriced")
			}
			entry := complete
			entry.Usage, entry.Cost = &bad, badCost
			if _, replayErr := replayLedger(append(records, entry)); replayErr == nil {
				t.Fatal("accepted invalid successful usage")
			}
		})
	}
	complete.Cost++
	if _, replayErr := replayLedger(append(records, complete)); replayErr == nil {
		t.Fatal("accepted wrong OpenAI cost")
	}
	complete.Cost = cost
	complete.Input = 1
	if _, replayErr := replayLedger(append(records, complete)); replayErr == nil {
		t.Fatal("accepted legacy counters")
	}
	complete.Input = 0
	complete.Failure = "invalid_result"
	attempts, err = replayLedger(append(records, complete))
	if err != nil || attempts[debit.ID].state != stateFailed {
		t.Fatalf("invalid result: %v", err)
	}
	unpriced := ledgerRecord{Kind: "unpriced", RunID: run, ID: debit.ID, At: at, Evidence: hashLine(data)}
	attempts, err = replayLedger(append(records, unpriced))
	if err != nil || attempts[debit.ID].state != stateUnpriced || attempts[debit.ID].cost != debit.Reserved {
		t.Fatalf("unpriced: %v", err)
	}
	huge := usage
	huge.Input = 272001
	huge.Total = huge.Input + huge.Output
	hugeCost, ok := openAIPrice(huge)
	if !ok || hugeCost <= debit.Reserved {
		t.Fatal("overrun fixture")
	}
	complete.Usage, complete.Cost = &huge, hugeCost
	breach := ledgerRecord{Kind: "input_bound_breach", RunID: run, ID: debit.ID, Parent: send.ID, At: at, Input: huge.Input, Reason: "long_context"}
	breached := append(append([]ledgerRecord(nil), records[:len(records)-1]...), breach, records[len(records)-1])
	attempts, err = replayLedger(append(breached, complete))
	if err != nil || attempts[debit.ID].state != stateOverrun {
		t.Fatalf("overrun: %v", err)
	}
	for name, change := range map[string]func(*ledgerRecord){
		"reason": func(r *ledgerRecord) { r.Reason = "input_bound_exceeded" },
		"parent": func(r *ledgerRecord) { r.Parent = preflight.ID },
		"tokens": func(r *ledgerRecord) { r.Input = debit.AdmittedInputTokens },
		"run":    func(r *ledgerRecord) { r.RunID = strings.Repeat("a", 32) },
	} {
		t.Run("breach "+name, func(t *testing.T) {
			bad := breach
			change(&bad)
			if _, replayErr := replayLedger(append(append([]ledgerRecord(nil), records[:len(records)-1]...), bad)); replayErr == nil {
				t.Fatal("accepted invalid breach")
			}
		})
	}
	if _, replayErr := replayLedger(append(append([]ledgerRecord(nil), records[:len(records)-1]...), breach, breach)); replayErr == nil {
		t.Fatal("accepted duplicate breach")
	}
	if _, replayErr := replayLedger(append(records, breach)); replayErr == nil {
		t.Fatal("accepted breach after evidence")
	}
	unsent := ledgerRecord{Kind: "not_sent", RunID: run, ID: debit.ID, Parent: send.ID, At: at}
	if _, replayErr := replayLedger(append(append([]ledgerRecord(nil), records[:len(records)-1]...), breach, unsent)); replayErr == nil {
		t.Fatal("accepted unsent after breach")
	}
	otherPreflight := preflight
	otherPreflight.ID = strings.Repeat("4", 32)
	otherPreflight.Code = "other"
	otherDebit := debit
	otherDebit.ID = strings.Repeat("5", 32)
	otherDebit.Code = otherPreflight.Code
	otherDebit.PreflightID = otherPreflight.ID
	otherOK := ledgerRecord{Kind: "preflight_ok", RunID: run, Parent: otherPreflight.ID, At: at}
	if _, replayErr := replayLedger(append(breached, otherPreflight, otherOK, otherDebit)); replayErr == nil {
		t.Fatal("accepted disabled recipe in another edition")
	}
	uncertain := ledgerRecord{Kind: "uncertain", RunID: run, ID: debit.ID, At: at}
	attempts, err = replayLedger(append(records[:len(records)-1], uncertain))
	if err != nil || attempts[debit.ID].state != stateUncertain || attempts[debit.ID].cost != debit.Reserved {
		t.Fatalf("uncertain: %v", err)
	}
}
