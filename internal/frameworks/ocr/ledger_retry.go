package ocr

import (
	"errors"
	"strconv"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func retryState(l *ledger, cap registry.OCRCap, key checkerKey) (string, bool, error) {
	digest, err := key.digest()
	if err != nil {
		return "", false, err
	}
	attempts, err := l.attempts()
	if err != nil {
		return "", false, err
	}
	needed := false
	for _, record := range l.records {
		if record.Kind != "claude" || record.CheckKey != digest || record.Code != cap.Code || record.Version != cap.Version || record.PDF != cap.SourceSHA256 {
			continue
		}
		attempt := attempts[record.ID]
		switch attempt.state {
		case stateInFlight, stateUncertain:
			return "", false, errors.New("unresolved OCR attempt")
		case stateFailed, stateAbandoned, stateUnpriced, stateOverrun, stateDamaged:
			needed = true
		case stateNotSent, stateSucceeded:
			needed = false
		}
	}
	token := cap.Code + "\x00" + cap.Version + "\x00" + cap.SourceSHA256 + "\x00" + digest
	return token, needed, nil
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

func supersedeDamagedChecker(l *ledger, cap registry.OCRCap, key string, now time.Time) error {
	attempts, err := l.attempts()
	if err != nil {
		return err
	}
	for id, attempt := range attempts {
		if attempt.record.Kind == "claude" && attempt.record.Code == cap.Code && attempt.record.Version == cap.Version && attempt.record.PDF == cap.SourceSHA256 && attempt.record.CheckKey == key && attempt.state == stateDamaged && !attempt.superseded {
			if err := l.supersede(id, now); err != nil {
				return err
			}
		}
	}
	return nil
}

func attemptRetryKey(kind string, cap registry.OCRCap, identity pageIdentity) string {
	prefix := cap.Code + "\x00" + cap.Version + "\x00" + cap.SourceSHA256 + "\x00"
	if kind == "claude" {
		return prefix + identity.CheckKey
	}
	return "vision\x00" + prefix + identity.Bundle + "\x00" + strconv.Itoa(identity.Page) + "\x00" + identity.Image
}

func debitRetryNeeded(l *ledger, attempts map[string]ledgerAttempt, kind string, cap registry.OCRCap, identity pageIdentity) (bool, error) {
	var latest attemptState
	for _, record := range l.records {
		if record.Kind != kind || record.Code != cap.Code || record.Version != cap.Version || record.PDF != cap.SourceSHA256 {
			continue
		}
		if kind == "claude" && record.CheckKey != identity.CheckKey {
			continue
		}
		if kind == "vision" && (record.Bundle != identity.Bundle || record.Page != identity.Page) {
			continue
		}
		attempt := attempts[record.ID]
		if kind == "vision" && record.Image != identity.Image {
			return false, errors.New("OCR page identity mismatch")
		}
		if attempt.state == stateDamaged && !attempt.superseded {
			return false, errors.New("damaged OCR attempt requires supersession")
		}
		latest = attempt.state
	}
	switch latest {
	case stateInFlight, stateUncertain, stateSucceeded:
		return false, errors.New("OCR attempt must be resumed")
	case stateFailed, stateAbandoned, stateUnpriced, stateOverrun, stateDamaged:
		return true, nil
	default:
		return false, nil
	}
}
