package ocr

import "errors"

func inputBreachReason(input, admitted int64) string {
	if input > 272000 {
		return "long_context"
	}
	if input > admitted {
		return "input_bound_exceeded"
	}
	return ""
}

func applyInputBreach(record ledgerRecord, attempts map[string]ledgerAttempt, sends *sendReplay) error {
	attempt, ok := attempts[record.ID]
	send, sendOK := sends.sendRecords[record.Parent]
	if !ok || attempt.record.Kind != "openai" || attempt.finished || attempt.abandoned || attempt.evidence != "" || attempt.breach != 0 || !sendOK || sends.paidSendIDs[record.ID] != record.Parent || !sends.approved[record.Parent] || send.RunID != record.RunID || attempt.record.RunID != record.RunID || inputBreachReason(record.Input, attempt.record.AdmittedInputTokens) == "" || record.Reason != inputBreachReason(record.Input, attempt.record.AdmittedInputTokens) {
		return errors.New("invalid input bound breach")
	}
	at, err := utcTime(record.At)
	approved := sends.approvalAt[record.Parent]
	if err != nil || at.Before(approved) || record != (ledgerRecord{Kind: "input_bound_breach", RunID: record.RunID, Sequence: record.Sequence, Previous: record.Previous, ID: record.ID, Parent: record.Parent, At: record.At, Input: record.Input, Reason: record.Reason}) {
		return errors.New("invalid input bound breach")
	}
	attempt.breach = record.Input
	attempts[record.ID] = attempt
	return nil
}
