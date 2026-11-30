package ocr

import (
	"errors"
	"os"
	"path/filepath"
)

type evidenceClassification struct{ damaged, files map[string]bool }

func classifyLedgerEvidence(work string, records []ledgerRecord) (evidenceClassification, error) {
	attempts, err := replayLedger(records)
	if err != nil {
		return evidenceClassification{}, err
	}
	damaged, files := map[string]bool{}, map[string]bool{}
	if err := classifyCallFiles(work, attempts, damaged, files); err != nil {
		return evidenceClassification{}, err
	}
	for id, attempt := range attempts {
		if attempt.failure == "provider_refusal" {
			path := filepath.Join(work, "ocr", "calls", id+".json")
			if _, statErr := os.Lstat(path); !errors.Is(statErr, os.ErrNotExist) {
				return evidenceClassification{}, errors.New("checker refusal has result file")
			}
			continue
		}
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
				return evidenceClassification{}, statErr
			}
			files[id] = true
			if attempt.abandoned {
				damaged[id] = true
				continue
			}
			if _, readErr := readPage(work, digest, attempt.record); readErr != nil {
				damaged[id] = true
			}
		case "openai":
			path := filepath.Join(work, "ocr", "calls", id+".json")
			if _, statErr := os.Lstat(path); errors.Is(statErr, os.ErrNotExist) {
				if attempt.finished && !attempt.abandoned && !attempt.cancelled {
					damaged[id] = true
				}
				continue
			} else if statErr != nil {
				return evidenceClassification{}, statErr
			}
			files[id] = true
			evidence, digest, readErr := readOpenAIEvidence(work, attempt.record)
			if attempt.evidence == "" || attempt.abandoned || readErr != nil || digest != attempt.evidence {
				damaged[id] = true
				continue
			}
			if attempt.finished {
				if attempt.state == stateUnpriced {
					if evidence.Usage != nil {
						damaged[id] = true
					}
				} else if evidence.Usage == nil || attempt.usage == nil || *evidence.Usage != *attempt.usage || evidence.Failure != attempt.failure {
					damaged[id] = true
				}
			}
		case "claude":
			path := filepath.Join(work, "ocr", "calls", id+".json")
			if _, statErr := os.Lstat(path); errors.Is(statErr, os.ErrNotExist) {
				if attempt.finished && !attempt.abandoned && !attempt.cancelled {
					damaged[id] = true
				}
				continue
			} else if statErr != nil {
				return evidenceClassification{}, statErr
			}
			files[id] = true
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
			return evidenceClassification{}, errors.New("invalid OCR attempt")
		}
	}
	if err := classifyPageFiles(work, attempts, damaged, files); err != nil {
		return evidenceClassification{}, err
	}
	return evidenceClassification{damaged: damaged, files: files}, nil
}
