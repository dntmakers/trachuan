package ocr

import (
	"errors"
	"path/filepath"
)

func (l *ledger) applyRecovery(plan *recoveryPlan) error {
	sequence, err := l.beginWriteSequence()
	if err != nil {
		return err
	}
	return sequence.applyRecovery(plan)
}

func (sequence *ledgerSequence) applyRecovery(plan *recoveryPlan) error {
	l := sequence.ledger
	if err := l.lock.verify(); err != nil {
		return err
	}
	if plan.calls != nil {
		if err := verifyDirectoryIdentity(filepath.Join(l.work, "ocr", "calls"), plan.calls); err != nil {
			return err
		}
	}
	if plan.pages != nil {
		if err := verifyDirectoryIdentity(filepath.Join(l.work, "ocr", "pages"), plan.pages); err != nil {
			return err
		}
	}
	if plan.review != nil {
		path := filepath.Join(l.work, "ocr", "review")
		if err := checkReviewDirectory(path); err != nil {
			return err
		}
		if err := verifyDirectoryIdentity(path, plan.review); err != nil {
			return err
		}
	}
	for _, name := range plan.managedTemps {
		if err := sequence.removePageTemporary(l.lock.dir, name); err != nil {
			return err
		}
	}
	for _, name := range plan.callTemps {
		if err := sequence.removePageTemporary(plan.calls, name); err != nil {
			return err
		}
	}
	for _, name := range plan.pageTemps {
		if err := sequence.removePageTemporary(plan.pages, name); err != nil {
			return err
		}
	}
	for _, name := range plan.reviewTemps {
		if err := sequence.removePageTemporary(plan.review, name); err != nil {
			return err
		}
	}
	for _, record := range plan.results {
		dir := plan.calls
		if record.Kind == "page" {
			dir = plan.pages
		}
		if dir == nil {
			return errors.New("missing OCR recovery directory")
		}
		if err := syncDirectory(dir); err != nil {
			return err
		}
		name := record.ID + ".json"
		if record.Kind == "page" {
			name = record.Reading + ".json"
		}
		if err := syncPrivateAt(dir, name); err != nil {
			return err
		}
		if err := sequence.append(record); err != nil {
			return err
		}
	}
	for _, record := range plan.unsent {
		if err := sequence.append(record); err != nil {
			return err
		}
	}
	for _, record := range plan.uncertain {
		if err := sequence.append(record); err != nil {
			return err
		}
	}
	return nil
}

func (p *recoveryPlan) currentAttempts(records []ledgerRecord) (map[string]ledgerAttempt, error) {
	attempts, err := replayLedger(records)
	if err != nil {
		return nil, err
	}
	for id, classified := range p.attempts {
		if classified.state != stateDamaged {
			continue
		}
		attempt := attempts[id]
		attempt.state = stateDamaged
		if attempt.cancelled {
			attempt.cancelled = false
			attempt.cost = attempt.record.Reserved
		}
		attempts[id] = attempt
	}
	return attempts, nil
}
