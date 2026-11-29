package ocr

import (
	"encoding/hex"
	"errors"
	"strconv"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func retryState(l *ledger, cap registry.OCRCap, key checkerKey, pages []Page) (string, bool, error) {
	digest, err := key.digest()
	if err != nil {
		return "", false, err
	}
	attempts, err := l.attempts()
	if err != nil {
		return "", false, err
	}
	pairs, err := pageSetHash(pages)
	if err != nil {
		return "", false, err
	}
	identity := pageIdentity{CheckKey: digest, InputDigest: hex.EncodeToString(pairs[:])}
	decision, err := inspectAdmission(l.records, attempts, "claude", cap, identity, "", "")
	if err != nil {
		return "", false, err
	}
	return decision.token, decision.retry, nil
}

func checkRetryPolicy(l *ledger, cap registry.OCRCap, key checkerKey, pages []Page, retryFailed bool) error {
	token, needed, err := retryState(l, cap, key, pages)
	if err != nil {
		return err
	}
	if needed && (!retryFailed || l.retries[token]) {
		return errors.New("checker retry requires explicit approval")
	}
	return nil
}

func attemptRetryKey(kind string, cap registry.OCRCap, identity pageIdentity) string {
	prefix := cap.Code + "\x00" + cap.Version + "\x00" + cap.SourceSHA256 + "\x00"
	if kind == "claude" || kind == "openai" {
		if identity.InputDigest != "" {
			return prefix + identity.InputDigest
		}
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
		if kind == "vision" && record.Kind != "vision" || kind != "vision" && record.Kind != "claude" && record.Kind != "openai" {
			continue
		}
		if kind == "vision" {
			if record.Bundle != identity.Bundle || record.Page != identity.Page {
				continue
			}
			if record.Code != cap.Code || record.Version != cap.Version || record.PDF != cap.SourceSHA256 || record.Image != identity.Image || record.TermsID != termsID || record.TermsDigest != termsDigest {
				return decision, errors.New("OCR page identity mismatch")
			}
		} else if record.Code != cap.Code || record.Version != cap.Version || record.PDF != cap.SourceSHA256 || (identity.InputDigest != "" && record.InputDigest != identity.InputDigest) || (identity.InputDigest == "" && record.CheckKey != identity.CheckKey) {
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
			if !attempt.superseded && (kind == "vision" || record.CheckKey == identity.CheckKey) {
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
