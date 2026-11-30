package ocr

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

func (s *sendReplay) billingRefusal(record ledgerRecord) error {
	send, ok := s.preflights[record.Parent]
	if !ok || send.RunID != record.RunID || s.closed[record.Parent] || s.preflightOK[record.Parent] || send.Parent != "" || record != (ledgerRecord{Kind: "not_sent", RunID: record.RunID, Sequence: record.Sequence, Previous: record.Previous, Parent: record.Parent, Reason: record.Reason, At: record.At}) {
		return errors.New("invalid billing refusal")
	}
	valid := send.TermsID == claudeTermsID && record.Reason == "claude_credit_balance" && s.approved[record.Parent]
	if send.TermsID == openAITermsID {
		switch record.Reason {
		case "credit_balance_exhausted", "organization_spend_limit_exceeded", "project_spend_limit_exceeded", "organization_usage_limit_exceeded":
			valid = true
		}
	}
	at, err := utcTime(record.At)
	start, startErr := utcTime(send.At)
	if !valid || err != nil || startErr != nil || at.Before(start) || at.Before(s.approvalAt[record.Parent]) {
		return errors.New("invalid billing refusal")
	}
	s.closed[record.Parent] = true
	data, err := json.Marshal(record)
	if err != nil {
		return errors.New("invalid billing refusal")
	}
	s.refusals[hashLine(data)] = send
	return nil
}

func recordBillingRefusal(ctx context.Context, reason string, at time.Time, required bool) error {
	if ctx == nil {
		if required {
			return errors.New("missing preflight scope")
		}
		return nil
	}
	scope, ok := ctx.Value(ledgerScopeKey{}).(*ledgerScope)
	if !ok || scope.ledger == nil {
		if required {
			return errors.New("missing preflight scope")
		}
		return nil
	}
	return scope.ledger.appendOne(ledgerRecord{Kind: "not_sent", Parent: scope.sendID, Reason: reason, At: at.UTC().Format(time.RFC3339Nano)})
}

func (s *sendReplay) validateSwitch(record ledgerRecord) error {
	if s.stopped[record.RunID] {
		return errors.New("checker run stopped after provider refusal")
	}
	provider := claudeTermsID
	if record.TermsID == openAITermsID {
		provider = openAITermsID
	}
	first := s.providers[record.RunID]
	for _, refused := range s.refusals {
		if refused.RunID == record.RunID && refused.TermsID == provider {
			return errors.New("refused provider excluded")
		}
	}
	if first == "" {
		s.providers[record.RunID] = provider
		first = provider
	}
	if first == provider && record.SwitchedAfterSHA256 == "" {
		return nil
	}
	if record.TermsID != claudeTermsID && record.TermsID != openAITermsID {
		return errors.New("unknown alternate checker terms")
	}
	refused, ok := s.refusals[record.SwitchedAfterSHA256]
	if !ok || refused.RunID != record.RunID || refused.TermsID == provider || refused.Code != record.Code || refused.Version != record.Version || refused.PDF != record.PDF || refused.InputDigest == "" || refused.InputDigest != record.InputDigest {
		return errors.New("invalid provider switch")
	}
	if binding := s.switches[record.RunID]; binding != "" && binding != record.SwitchedAfterSHA256 {
		return errors.New("inconsistent provider switch")
	}
	s.switches[record.RunID] = record.SwitchedAfterSHA256
	return nil
}

func switchBinding(records []ledgerRecord, run, provider string) string {
	for i := len(records) - 1; i >= 0; i-- {
		r := records[i]
		if r.RunID != run || r.Kind != "not_sent" || r.Reason == "" {
			continue
		}
		for j := i - 1; j >= 0; j-- {
			send := records[j]
			if send.Kind == "send" && send.ID == r.Parent && send.TermsID != provider {
				data, err := json.Marshal(r)
				if err != nil {
					return ""
				}
				return hashLine(data)
			}
		}
	}
	return ""
}

func preflightBinding(records []ledgerRecord, id string) string {
	for i := len(records) - 1; i >= 0; i-- {
		if records[i].Kind == "send" && records[i].ID == id {
			return records[i].SwitchedAfterSHA256
		}
	}
	return ""
}
