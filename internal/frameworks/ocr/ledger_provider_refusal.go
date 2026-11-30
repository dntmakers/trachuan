package ocr

import (
	"errors"
	"os"
	"path/filepath"
	"time"
)

var errCheckerProviderRefusal = errors.New("checker provider refused")

func replayProviderRefusal(record ledgerRecord, sends *sendReplay, attempts map[string]ledgerAttempt) error {
	attempt, ok := attempts[record.ID]
	sendID := sends.paidSendIDs[record.ID]
	if !ok || (attempt.record.Kind != "claude" && attempt.record.Kind != "openai") || attempt.record.RunID != record.RunID || attempt.finished || attempt.abandoned || attempt.uncertain || attempt.evidence != "" || attempt.breach != 0 || sendID == "" || !sends.approved[sendID] || record != (ledgerRecord{Kind: "unpriced", RunID: record.RunID, Sequence: record.Sequence, Previous: record.Previous, ID: record.ID, At: record.At, Failure: "provider_refusal"}) {
		return errors.New("invalid checker provider refusal")
	}
	at, err := utcTime(record.At)
	start, startErr := utcTime(attempt.record.At)
	if err != nil || startErr != nil || at.Before(start) || at.Before(sends.approvalAt[sendID]) {
		return errors.New("invalid checker provider refusal time")
	}
	if err := attempt.advance("unpriced"); err != nil {
		return err
	}
	attempt.finished = true
	attempt.failure = "provider_refusal"
	attempts[record.ID] = attempt
	sends.stopped[record.RunID] = true
	return nil
}

func settleProviderRefusal(l *ledger, id string, now time.Time) error {
	path := filepath.Join(l.work, "ocr", "calls", id+".json")
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return errors.New("checker refusal has result file")
	}
	if err := l.appendOne(ledgerRecord{Kind: "unpriced", ID: id, Failure: "provider_refusal", At: now.UTC().Format(time.RFC3339Nano)}); err != nil {
		return err
	}
	return errCheckerProviderRefusal
}
