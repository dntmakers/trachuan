package ocr

import (
	"errors"
	"os"
	"path/filepath"
)

func classifyLedgerEvidence(work string, records []ledgerRecord) (map[string]bool, error) {
	attempts, err := replayLedger(records)
	if err != nil {
		return nil, err
	}
	damaged := map[string]bool{}
	for id, attempt := range attempts {
		if attempt.superseded {
			continue
		}
		switch attempt.record.Kind {
		case "vision":
			digest := attempt.pageEvidence
			if digest == "" {
				if attempt.state == stateSucceeded {
					damaged[id] = true
				}
				continue
			}
			path := filepath.Join(work, "ocr", "pages", digest+".json")
			if _, statErr := os.Lstat(path); errors.Is(statErr, os.ErrNotExist) {
				if attempt.state == stateSucceeded {
					damaged[id] = true
				}
				continue
			} else if statErr != nil {
				return nil, statErr
			}
			if attempt.abandoned {
				damaged[id] = true
				continue
			}
			if _, readErr := readPage(work, digest, attempt.record); readErr != nil {
				damaged[id] = true
			}
		case "claude":
			path := filepath.Join(work, "ocr", "calls", id+".json")
			if _, statErr := os.Lstat(path); errors.Is(statErr, os.ErrNotExist) {
				if attempt.finished && !attempt.abandoned && !attempt.cancelled {
					damaged[id] = true
				}
				continue
			} else if statErr != nil {
				return nil, statErr
			}
			if attempt.evidence == "" || attempt.abandoned {
				damaged[id] = true
				continue
			}
			evidence, digest, readErr := readCheckEvidence(work, attempt.record)
			if readErr != nil || digest != attempt.evidence {
				damaged[id] = true
				continue
			}
			if attempt.finished && attempt.state == stateUnpriced {
				_, pricingErr := checkerCost(evidence.Usage.Input, evidence.Usage.Output)
				if evidence.Usage.CacheRead == 0 && evidence.Usage.CacheCreation == 0 && pricingErr == nil {
					damaged[id] = true
				}
			} else if attempt.finished {
				cost, costErr := checkerCost(evidence.Usage.Input, evidence.Usage.Output)
				if costErr != nil || evidence.Usage.CacheRead != 0 || evidence.Usage.CacheCreation != 0 || cost != attempt.cost || evidence.Failure != attempt.failure {
					damaged[id] = true
				}
			}
		default:
			return nil, errors.New("invalid OCR attempt")
		}
	}
	if err := classifyPageFiles(work, attempts, damaged); err != nil {
		return nil, err
	}
	return damaged, nil
}
