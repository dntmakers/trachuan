package ocr

import (
	"errors"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func retryState(l *ledger, cap registry.OCRCap, key checkerKey) (string, bool, error) {
	digest, err := key.digest()
	if err != nil {
		return "", false, err
	}
	attempts, err := replayLedger(l.records)
	if err != nil {
		return "", false, err
	}
	billedFailures := 0
	latestUnbilled := false
	for _, record := range l.records {
		if record.Kind != "claude" || record.CheckKey != digest || record.Code != cap.Code || record.Version != cap.Version || record.PDF != cap.SourceSHA256 {
			continue
		}
		attempt := attempts[record.ID]
		latestUnbilled = attempt.finished && !attempt.cancelled && attempt.failure != "" && attempt.cost == 0
		if attempt.finished && attempt.failure != "" && attempt.cost > 0 {
			billedFailures++
		}
	}
	token := cap.Code + "\x00" + cap.Version + "\x00" + cap.SourceSHA256 + "\x00" + digest
	return token, billedFailures >= 2 || latestUnbilled, nil
}
func checkRetryPolicy(l *ledger, cap registry.OCRCap, key checkerKey, retryFailed bool) error {
	token, needed, err := retryState(l, cap, key)
	if err != nil {
		return err
	}
	if needed && (!retryFailed || l.retries[token]) {
		return errors.New("checker retry requires explicit approval")
	}
	return nil
}
