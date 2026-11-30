package ocr

import "errors"

func replayUnsent(record ledgerRecord, sends *sendReplay, attempts map[string]ledgerAttempt) error {
	if record.Reason != "" {
		if err := sends.billingRefusal(record); err != nil {
			return err
		}
		return nil
	}
	if record != (ledgerRecord{Kind: "not_sent", RunID: record.RunID, Sequence: record.Sequence, Previous: record.Previous, ID: record.ID, Parent: record.Parent, At: record.At}) {
		return errors.New("invalid unsent OCR record")
	}
	at, err := utcTime(record.At)
	if err != nil {
		return err
	}
	if record.Parent != "" {
		send, ok := sends.sendRecords[record.Parent]
		if !ok || send.Operation == "oauth" || bodylessPreflight(send) || sends.closed[record.Parent] || send.Parent != record.ID || sends.preflightOK[record.Parent] || (record.RunID != send.RunID && sends.approved[record.Parent]) {
			return errors.New("invalid unsent OCR send")
		}
		started, parseErr := utcTime(send.At)
		if parseErr != nil || at.Before(started) {
			return errors.New("invalid unsent OCR time")
		}
		sends.closed[record.Parent] = true
	} else if record.ID == "" || sends.paidSendIDs[record.ID] != "" {
		return errors.New("missing unsent OCR send")
	}
	if record.ID == "" {
		return nil
	}
	previous, ok := attempts[record.ID]
	if !ok || previous.finished || previous.abandoned || previous.evidence != "" || previous.pageEvidence != "" || previous.breach != 0 {
		return errors.New("invalid unsent OCR attempt")
	}
	started, err := utcTime(previous.record.At)
	if err != nil || at.Before(started) {
		return errors.New("invalid unsent OCR time")
	}
	if err := previous.advance("not_sent"); err != nil {
		return err
	}
	previous.finished, previous.cancelled, previous.cost = true, true, 0
	attempts[record.ID] = previous
	return nil
}
