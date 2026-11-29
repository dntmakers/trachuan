package ocr

import (
	"errors"
	"time"
)

type attemptState string

const (
	stateInFlight  attemptState = "in_flight"
	stateUncertain attemptState = "uncertain"
	stateNotSent   attemptState = "not_sent"
	stateAbandoned attemptState = "abandoned"
	stateFailed    attemptState = "failed"
	stateUnpriced  attemptState = "unpriced"
	stateOverrun   attemptState = "overrun"
	stateSucceeded attemptState = "succeeded"
	stateDamaged   attemptState = "damaged"
)

func transitionAttempt(state attemptState, event string) (attemptState, error) {
	if state == "" && (event == "vision" || event == "claude" || event == "openai") {
		return stateInFlight, nil
	}
	if state == stateInFlight || state == stateUncertain {
		switch event {
		case "uncertain":
			if state == stateInFlight {
				return stateUncertain, nil
			}
		case "not_sent":
			return stateNotSent, nil
		case "abandon":
			return stateAbandoned, nil
		case "vision_failed", "failure":
			return stateFailed, nil
		case "page", "success":
			return stateSucceeded, nil
		case "unpriced":
			return stateUnpriced, nil
		case "overrun":
			return stateOverrun, nil
		case "damage":
			return stateDamaged, nil
		}
	}
	if event == "damage" && (state == stateSucceeded || state == stateFailed || state == stateUnpriced || state == stateOverrun || state == stateAbandoned || state == stateNotSent) {
		return stateDamaged, nil
	}
	if state == stateDamaged && event == "supersede" {
		return stateDamaged, nil
	}
	return "", errors.New("invalid OCR transition")
}

func (a *ledgerAttempt) advance(event string) error {
	state, err := transitionAttempt(a.state, event)
	if err != nil {
		return err
	}
	a.state = state
	return nil
}

func (l *ledger) attempts() (map[string]ledgerAttempt, error) {
	attempts, _, err := l.classifyAttempts()
	return attempts, err
}

func (l *ledger) classifyAttempts() (map[string]ledgerAttempt, map[string]bool, error) {
	attempts, err := replayLedger(l.records)
	if err != nil {
		return nil, nil, err
	}
	classification, err := classifyLedgerEvidence(l.work, l.records)
	if err != nil {
		return nil, nil, err
	}
	for id, attempt := range attempts {
		if attempt.superseded {
			attempt.state = stateDamaged
			if attempt.cancelled {
				attempt.cancelled = false
				attempt.cost = attempt.record.Reserved
			}
			attempts[id] = attempt
		}
	}
	for id := range classification.damaged {
		attempt := attempts[id]
		if err := attempt.advance("damage"); err != nil {
			return nil, nil, err
		}
		if attempt.cancelled {
			attempt.cancelled = false
			attempt.cost = attempt.record.Reserved
		}
		attempts[id] = attempt
	}
	return attempts, classification.files, nil
}

func (l *ledger) supersede(id string, now time.Time) error {
	attempts, err := l.attempts()
	if err != nil {
		return err
	}
	attempt, ok := attempts[id]
	if !ok || attempt.state != stateDamaged || attempt.superseded {
		return errors.New("invalid damaged OCR attempt")
	}
	return l.appendOne(ledgerRecord{Kind: "supersede", ID: id, At: now.UTC().Format(time.RFC3339Nano)})
}
