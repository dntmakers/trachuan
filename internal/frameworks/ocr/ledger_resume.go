package ocr

import (
	"errors"
	"os"
	"path/filepath"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func resumeChecker(l *ledger, cap registry.OCRCap, key checkerKey, pages []Page) ([]byte, ClaudeUsage, bool, error) {
	keyDigest, err := key.digest()
	if err != nil {
		return nil, ClaudeUsage{}, false, err
	}
	receipt, err := makeCountReceipt(l, cap, pages, key, 1)
	if err != nil {
		return nil, ClaudeUsage{}, false, err
	}
	attempts, err := l.attempts()
	if err != nil {
		return nil, ClaudeUsage{}, false, err
	}
	for i := len(l.records) - 1; i >= 0; i-- {
		record := l.records[i]
		if record.Kind != "claude" || record.CheckKey != keyDigest || record.Code != cap.Code || record.Version != cap.Version || record.PDF != cap.SourceSHA256 {
			continue
		}
		attempt := attempts[record.ID]
		if attempt.state != stateSucceeded && attempt.state != stateInFlight && attempt.state != stateUncertain {
			continue
		}
		if record.InputDigest != hashReceipt(receipt) {
			return nil, ClaudeUsage{}, true, errors.New("checker input does not match evidence")
		}
		path := filepath.Join(l.work, "ocr", "calls", record.ID+".json")
		if _, statErr := os.Lstat(path); errors.Is(statErr, os.ErrNotExist) {
			return nil, ClaudeUsage{}, true, errors.New("checker attempt has no durable response")
		} else if statErr != nil {
			return nil, ClaudeUsage{}, true, errors.New("cannot inspect checker evidence")
		}
		evidence, digest, readErr := readCheckEvidence(l.work, record)
		if readErr != nil {
			return nil, ClaudeUsage{}, true, readErr
		}
		if evidence.Result != nil {
			if err := validateStoredCheck(*evidence.Result, pages); err != nil {
				return nil, ClaudeUsage{}, true, err
			}
		}
		if attempt.evidence == "" || attempt.evidence != digest {
			return nil, ClaudeUsage{}, true, errors.New("checker evidence digest mismatch")
		}
		if evidence.Usage.CacheRead != 0 || evidence.Usage.CacheCreation != 0 {
			return nil, evidence.Usage, true, errors.New("unexpected checker cache usage")
		}
		if attempt.finished && attempt.cost > claudeReservation {
			return nil, evidence.Usage, true, errors.New("checker usage exceeded reservation")
		}
		if !attempt.finished {
			return nil, evidence.Usage, true, errors.New("checker evidence requires ledger reopen")
		}
		if evidence.Failure != "" {
			return nil, evidence.Usage, true, errors.New("stored checker attempt failed")
		}
		result, err := encodeValidatedCheck(*evidence.Result)
		return result, evidence.Usage, true, err
	}
	return nil, ClaudeUsage{}, false, nil
}
