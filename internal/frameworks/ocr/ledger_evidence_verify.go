package ocr

import (
	"errors"
	"os"
	"path/filepath"
)

func verifyLedgerEvidence(work string, records []ledgerRecord) error {
	attempts, err := replayLedger(records)
	if err != nil {
		return err
	}
	for _, attempt := range attempts {
		if attempt.cancelled {
			continue
		}
		switch attempt.record.Kind {
		case "vision":
			if attempt.finished {
				if _, err := readPage(work, attempt.reading, attempt.record); err != nil {
					return err
				}
			}
		case "claude":
			if attempt.evidence == "" {
				if attempt.finished && !attempt.cancelled {
					return errors.New("missing checker evidence reference")
				}
				continue
			}
			path := filepath.Join(work, "ocr", "calls", attempt.record.ID+".json")
			if _, statErr := os.Lstat(path); errors.Is(statErr, os.ErrNotExist) {
				if attempt.finished {
					return errors.New("missing reconciled checker evidence")
				}
				continue
			} else if statErr != nil {
				return errors.New("cannot inspect checker evidence")
			}
			if attempt.abandoned {
				return errors.New("abandoned attempt has published evidence")
			}
			evidence, digest, err := readCheckEvidence(work, attempt.record)
			if err != nil || digest != attempt.evidence {
				return errors.New("invalid checker evidence")
			}
			if attempt.finished {
				cost, costErr := checkerCost(evidence.Usage.Input, evidence.Usage.Output)
				if costErr != nil || evidence.Usage.CacheRead != 0 || evidence.Usage.CacheCreation != 0 || cost != attempt.cost || evidence.Failure != attempt.failure {
					return errors.New("checker usage does not match ledger")
				}
			}
		default:
			return errors.New("invalid OCR attempt")
		}
	}
	return nil
}
