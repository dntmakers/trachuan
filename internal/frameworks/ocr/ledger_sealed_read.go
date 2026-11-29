package ocr

import (
	"encoding/json"
	"errors"
	"path/filepath"
)

func readSealedLedger(sealed sealedFileReader, id string) (*verifiedRecords, error) {
	data, err := sealed.read("ocr/ledger.jsonl", maxLedgerBytes)
	if err != nil {
		return nil, err
	}
	line, _, err := nextLedgerLine(data)
	if err != nil {
		return nil, err
	}
	var genesis ledgerRecord
	if json.Unmarshal(line, &genesis) != nil || !filepath.IsAbs(genesis.WorkRoot) || filepath.Clean(genesis.WorkRoot) != genesis.WorkRoot || len(genesis.WorkRoot) > 4096 {
		return nil, errors.New("invalid sealed ledger genesis")
	}
	records, _, err := readLedger(data, id, genesis.WorkRoot, sealedApprovalReader(sealed))
	return records, err
}
