package ocr

import "time"

func (l *ledger) reconcilePublishedEvidence(now time.Time) error {
	if err := l.verifyBeforeCleanup(); err != nil {
		return err
	}
	plan, err := l.classifyRecovery(now, false)
	if err != nil {
		return err
	}
	defer plan.close()
	return l.applyRecovery(plan)
}
