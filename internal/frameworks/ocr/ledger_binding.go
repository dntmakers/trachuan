package ocr

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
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
	if !lock.created {
		binding, data, err := readLockBinding(lock)
		if err != nil || binding.WorkRoot != work {
			return lockBinding{}, errors.New("invalid OCR lock binding")
		}
		lock.binding = bytes.Clone(data)
		if verifyErr := lock.verify(); verifyErr != nil {
			return lockBinding{}, verifyErr
		}
		ledger, err := readOCRPrivateFile(filepath.Join(work, "ocr", "ledger.jsonl"), 32*1024*1024)
		if err != nil {
			return lockBinding{}, errors.New("bound OCR ledger missing")
		}
		records, _, err := readLedger(ledger, binding.LedgerID, work)
		if err != nil || len(records) != 1 {
			return lockBinding{}, errors.New("invalid bound OCR ledger")
		}
		return binding, nil
	}
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return lockBinding{}, errors.New("cannot generate ledger identity")
	}
	binding := lockBinding{Version: 1, WorkRoot: work, LedgerID: hex.EncodeToString(random)}
	data, err := json.Marshal(binding)
	if err != nil {
		return lockBinding{}, err
	}
	info, err := lock.file.Stat()
	if err != nil || info.Size() != 0 {
		return lockBinding{}, errors.New("invalid new OCR lock")
	}
	n, err := lock.file.WriteAt(data, 0)
	if err != nil || n != len(data) {
		return lockBinding{}, errors.New("cannot write OCR lock binding")
	}
	if syncFile(lock.file) != nil || syncDirectory(lock.dir) != nil || syncFile(lock.file) != nil {
		return lockBinding{}, errors.New("cannot sync OCR lock binding")
	}
	lock.binding = bytes.Clone(data)
	if err := lock.verify(); err != nil {
		return lockBinding{}, err
	}
	return binding, nil
}
