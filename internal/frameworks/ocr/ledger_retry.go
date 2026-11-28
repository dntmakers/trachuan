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
	identity := pageIdentity{CheckKey: digest}
	decision, err := inspectAdmission(l.records, attempts, "claude", cap, identity, "", "")
	if err != nil {
		return "", false, err
	}
	return decision.token, decision.retry, nil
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
	decision, err := inspectAdmission(l.records, attempts, "claude", cap, pageIdentity{CheckKey: key}, "", "")
	if err != nil {
		return err
	}
	for _, id := range decision.damaged {
		if err := l.supersede(id, now); err != nil {
			return err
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

type admissionDecision struct {
	token   string
	retry   bool
	success *ledgerAttempt
	damaged []string
}

func inspectAdmission(records []ledgerRecord, attempts map[string]ledgerAttempt, kind string, cap registry.OCRCap, identity pageIdentity, termsID, termsDigest string) (admissionDecision, error) {
	decision := admissionDecision{token: attemptRetryKey(kind, cap, identity)}
	for _, record := range records {
		if record.Kind != kind {
			continue
		}
		if kind == "vision" {
			if record.Bundle != identity.Bundle || record.Page != identity.Page {
				continue
			}
			if record.Code != cap.Code || record.Version != cap.Version || record.PDF != cap.SourceSHA256 || record.Image != identity.Image || record.TermsID != termsID || record.TermsDigest != termsDigest {
				return decision, errors.New("OCR page identity mismatch")
			}
		} else if record.Code != cap.Code || record.Version != cap.Version || record.PDF != cap.SourceSHA256 || record.CheckKey != identity.CheckKey {
			continue
		}
		attempt, ok := attempts[record.ID]
		if !ok {
			return decision, errors.New("missing OCR attempt")
		}
		switch attempt.state {
		case stateNotSent:
			continue
		case stateInFlight, stateUncertain:
			return decision, errors.New("unresolved OCR attempt")
		case stateSucceeded:
			if !attempt.superseded {
				if decision.success != nil {
					return decision, errors.New("duplicate OCR success")
				}
				copy := attempt
				decision.success = &copy
				decision.retry = false
			}
		case stateFailed, stateAbandoned, stateUnpriced, stateOverrun, stateDamaged:
			decision.retry = true
			if attempt.state == stateDamaged && !attempt.superseded {
				decision.damaged = append(decision.damaged, record.ID)
			}
		}
	}
	return decision, nil
}

func debitRetryNeeded(l *ledger, attempts map[string]ledgerAttempt, kind string, cap registry.OCRCap, identity pageIdentity, termsID, termsDigest string) (bool, error) {
	decision, err := inspectAdmission(l.records, attempts, kind, cap, identity, termsID, termsDigest)
	if err != nil {
		return false, err
	}
	if decision.success != nil {
		return false, errors.New("OCR attempt must be resumed")
	}
	if len(decision.damaged) != 0 {
		return false, errors.New("damaged OCR attempt requires supersession")
	}
	return decision.retry, nil
}
