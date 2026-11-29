package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
)

func readSealedLedger(root, id string) (*verifiedRecords, error) {
	data, err := readOCRPrivateFile(filepath.Join(root, "ocr", "ledger.jsonl"), maxLedgerBytes)
	if err != nil {
		return nil, err
	}
	end := bytes.IndexByte(data, '\n')
	var genesis ledgerRecord
	if end < 0 || json.Unmarshal(data[:end], &genesis) != nil || !filepath.IsAbs(genesis.WorkRoot) || filepath.Clean(genesis.WorkRoot) != genesis.WorkRoot || len(genesis.WorkRoot) > 4096 {
		return nil, errors.New("invalid sealed ledger genesis")
	}
	records, _, err := readLedger(data, id, genesis.WorkRoot, sealedApprovalReader(root))
	return records, err
}
