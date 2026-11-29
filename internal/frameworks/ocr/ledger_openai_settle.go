package ocr

import (
	"path/filepath"
	"time"
)

func settleOpenAI(l *ledger, attempt ledgerRecord, pages []Page, data []byte, httpOK bool, now time.Time) error {
	result, usage, resultErr := parseOpenAIResponse(data, pages)
	cost, priced := openAIPrice(usage)
	evidence := openAICheckEvidence{Version: 2, Attempt: attempt.ID, CheckKey: attempt.CheckKey, InputDigest: attempt.InputDigest}
	if !priced {
		evidence.Failure = "unpriced_usage"
		evidence.Reason = "invalid_usage"
		if usage.Final {
			evidence.Reason = "unsupported_price"
		}
	} else {
		evidence.Usage = &usage
		if !httpOK || resultErr != nil || !validOpenAIResultUsage("completed", usage, attempt.AdmittedInputTokens) || cost > attempt.Reserved {
			evidence.Failure = "invalid_result"
		} else {
			evidence.Result = &result
		}
	}
	encoded, err := encodeOpenAIEvidence(evidence, attempt)
	if err != nil {
		return err
	}
	sequence, err := l.beginWriteSequence()
	if err != nil {
		return err
	}
	digest := hashLine(encoded)
	at := now.UTC().Format(time.RFC3339Nano)
	if reason := inputBreachReason(usage.Input, attempt.AdmittedInputTokens); usage.InputValid && reason != "" {
		var sendID string
		for _, record := range l.records {
			if record.Kind == "send" && record.Operation == "checker" && record.Parent == attempt.ID {
				sendID = record.ID
			}
		}
		if err = sequence.append(ledgerRecord{Kind: "input_bound_breach", ID: attempt.ID, Parent: sendID, At: at, Input: usage.Input, Reason: reason}); err != nil {
			return err
		}
	}
	if err = sequence.append(ledgerRecord{Kind: "evidence", ID: attempt.ID, At: at, Evidence: digest}); err != nil {
		return err
	}
	dir, err := sequence.checkEvidenceDir(l.work)
	if err != nil {
		return err
	}
	if err = sequence.publishState(filepath.Join(dir, attempt.ID+".json"), encoded, false); err != nil {
		return err
	}
	outcome := ledgerRecord{Kind: "unpriced", ID: attempt.ID, At: at, Evidence: digest}
	if priced {
		outcome.Kind, outcome.Cost, outcome.Usage, outcome.Failure = "complete", cost, &usage, evidence.Failure
	}
	if err = sequence.append(outcome); err != nil {
		return err
	}
	return nil
}
