package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
)

type lockBinding struct {
	Version  int    `json:"version"`
	WorkRoot string `json:"work_root"`
	LedgerID string `json:"ledger_id"`
}

func readLockBinding(lock *managedLock) (lockBinding, []byte, error) {
	var binding lockBinding
	data, err := readPrivateAt(lock.dir, "lock", 65536)
	if err != nil {
		return binding, nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&binding) != nil {
		return binding, nil, errors.New("invalid OCR lock binding")
	}
	canonical, err := json.Marshal(binding)
	if err != nil || !bytes.Equal(canonical, data) || binding.Version != 1 || !filepath.IsAbs(binding.WorkRoot) || filepath.Clean(binding.WorkRoot) != binding.WorkRoot || len(binding.WorkRoot) > 4096 || !validHex(binding.LedgerID, 32) {
		return binding, nil, errors.New("invalid OCR lock binding")
	}
	return binding, data, nil
}

func bindInitialization(lock *managedLock, work string) (lockBinding, error) {
	binding, data, err := readLockBinding(lock)
	if err != nil || binding.WorkRoot != work {
		return lockBinding{}, errors.New("invalid OCR lock binding")
	}
	lock.binding = bytes.Clone(data)
	if verifyErr := lock.verify(); verifyErr != nil {
		return lockBinding{}, verifyErr
	}
	ledger, err := readOCRPrivateFile(filepath.Join(work, "ocr", "ledger.jsonl"), maxLedgerBytes)
	if err != nil {
		return lockBinding{}, errors.New("bound OCR ledger missing")
	}
	records, _, err := readLedger(ledger, binding.LedgerID, work, liveApprovalReader(work))
	if err != nil || len(records.records) != 1 {
		return lockBinding{}, errors.New("invalid bound OCR ledger")
	}
	return binding, nil
}
